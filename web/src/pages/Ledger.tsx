import { useEffect, useState, type ReactNode } from "react";
import { ChevronLeft, ChevronRight, Search, X } from "lucide-react";
import { api, provisionalAsRow, qs, type Category, type LedgerPage, type Provisional, type Row } from "../api";
import { accountLabel, counterpartyWords, flowWords, monthName, rm, shortDate, sourceWords } from "../format";
import { useQuery } from "../router";
import {
  CategoryPicker,
  Chip,
  Drawer,
  Empty,
  ErrorNote,
  FlowPill,
  Foreign,
  Labels,
  Money,
  Page,
  Section,
  selectClass,
  Pending,
  PendingTag,
  RepeatTag,
  Source,
  Spinner,
  useCategories,
} from "../components/kit";
import { NetScope } from "../components/netscope";
import { RowPanel } from "../components/RowPanel";
import { bookTies, type Book } from "./Flow";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { cn } from "@/lib/utils";

interface Account {
  account_number: string;
  name: string;
  account_type: string;
}

const FILTERS = ["q", "account", "month", "from", "to", "flow", "source", "category", "need", "payee", "name", "label", "commitment", "counterparty", "rule", "type", "sort"];

// The filters that arrive from links elsewhere (a payee, a rule, a standing bill) and have no control of their own:
// shown as chips you can remove, named in plain words.
const chipWords: Record<string, string> = {
  source: "How we know",
  payee: "Payee",
  name: "Name",
  label: "Label",
  commitment: "Bill",
  counterparty: "Other side",
  rule: "Rule",
  type: "Type",
  from: "From",
  to: "To",
};
const chipValue = (f: string, v: string) =>
  f === "source"
    ? sourceWords[v] ?? v
    : f === "counterparty"
      ? counterpartyWords(v) || v
      : f === "commitment"
        ? v === "any"
          ? "any"
          : v
              .split("|")
              .map((c) => c.replace(/^recurring:merchant:|^recurring:|^card-installment:|^car-hp:|^rent:/, ""))
              .join(", ")
        : v;

export function Ledger({ embedded = false }: { embedded?: boolean }) {
  const [q, setQ] = useQuery();
  const [page, setPage] = useState<LedgerPage | null>(null);
  // Rows Maybank2u listed that no statement holds yet, read like statement rows: shown first, in violet.
  const [prov, setProv] = useState<Row[]>([]);
  const [provAll, setProvAll] = useState(false);
  useEffect(() => {
    api
      .get<Provisional>("/api/provisional")
      .then((p) => setProv(p.rows.map(provisionalAsRow)))
      .catch(() => {});
  }, []);
  const [err, setErr] = useState<string | null>(null);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [months, setMonths] = useState<string[]>([]);
  const [categories, reloadCats] = useCategories();
  const [n, setN] = useState(0);
  const [search, setSearch] = useState(q.get("q") ?? "");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const open = q.get("row");
  const offset = Number(q.get("offset") ?? 0);

  useEffect(() => {
    api.get<Account[]>("/api/accounts").then(setAccounts).catch(() => {});
    api.get<{ months: { month: string }[] }>("/api/overview").then((o) => setMonths(o.months.map((m) => m.month).reverse())).catch(() => {});
  }, []);

  const params: Record<string, string> = {};
  for (const f of FILTERS) if (q.get(f)) params[f] = q.get(f)!;
  const key = JSON.stringify(params) + offset;

  useEffect(() => {
    setErr(null);
    api
      .get<LedgerPage>("/api/ledger" + qs({ ...params, offset, limit: 200 }))
      .then(setPage)
      .catch((e) => setErr(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, n]);

  useEffect(() => {
    const t = setTimeout(() => {
      if ((q.get("q") ?? "") !== search) setQ({ q: search, offset: null });
    }, 300);
    return () => clearTimeout(t);
  }, [search]); // eslint-disable-line react-hooks/exhaustive-deps

  const active = FILTERS.filter((f) => f !== "sort" && q.get(f));
  // "Bills only" is the need select's own choice, so it gets no chip of its own.
  // Only on the newest-first first page, and only under filters a waiting row can answer.
  const provOK =
    offset === 0 &&
    !q.get("sort") &&
    active.every((f) => ["q", "account", "month", "flow", "commitment"].includes(f)) &&
    (!q.get("commitment") || q.get("commitment") === "any");
  const words = (q.get("q") ?? "").toLowerCase().split(/\s+/).filter(Boolean);
  const provShown = provOK
    ? prov.filter(
        (r) =>
          (!q.get("account") || r.account === q.get("account")) &&
          (!q.get("month") || r.date.startsWith(q.get("month")!)) &&
          (!q.get("flow") || q.get("flow")!.split(",").includes(r.flow_type)) &&
          (q.get("commitment") !== "any" || !!r.commitment) &&
          words.every((w) => [r.description, r.display_name, r.category_path, r.payee_key].join(" ").toLowerCase().includes(w)),
      )
    : [];
  const chips = active.filter((f) => !["q", "account", "month", "flow", "category", "need"].includes(f) && !(f === "commitment" && q.get(f) === "any"));

  // One account in one month, nothing else filtered: the rows shown are all of that account's money in and out, so they
  // can be tied to the bank's balances at the start and end ("Where it went", the books).
  const bookAccount = active.length === 2 && q.get("account") && q.get("month") ? q.get("account")! : null;
  const bookMonth = q.get("month") ?? "";
  const [book, setBook] = useState<Book | null>(null);
  useEffect(() => {
    setBook(null);
    if (!bookAccount) return;
    api
      .get<{ flow: { books: Book[] } }>("/api/flow" + qs({ from: bookMonth, to: bookMonth }))
      .then((p) => setBook(p.flow.books.find((b) => b.account === bookAccount && b.printed) ?? null))
      .catch(() => {});
  }, [bookAccount, bookMonth, n]);
  const toggle = (k: string) => {
    const s = new Set(selected);
    if (s.has(k)) s.delete(k);
    else s.add(k);
    setSelected(s);
  };

  // The drawer's title: the open row's name, when it is on this page.
  const openRow = open ? page?.rows.find((r) => r.key === open) : undefined;

  // Inside Rows the page around it is Rows'; on its own it is a page.
  const wrap = (n: ReactNode) => (embedded ? n : <Page wide>{n}</Page>);
  return wrap(
    <>

      <Section flush>
        {/* Filters */}
        <div className="flex flex-wrap items-center gap-2 border-b px-4 py-3 md:px-5">
          <div className="relative w-full sm:w-64">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              className="h-9 pl-8 text-[13px] md:text-[13px]"
              placeholder="Search wording, names, payees…"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
          <select
            className={cn(selectClass, "max-sm:flex-1 max-sm:basis-[40%]")}
            value={q.get("account") ?? ""}
            onChange={(e) => setQ({ account: e.target.value, offset: null })}
          >
            <option value="">All accounts</option>
            {accounts.map((a) => (
              <option key={a.account_number} value={a.account_number}>
                {accountLabel(a.account_type, a.name, a.account_number)}
              </option>
            ))}
          </select>
          <select
            className={cn(selectClass, "max-sm:flex-1 max-sm:basis-[40%]")}
            value={q.get("month") ?? ""}
            onChange={(e) => setQ({ month: e.target.value, offset: null })}
          >
            <option value="">All months</option>
            {months.map((m) => (
              <option key={m} value={m}>
                {monthName(m)}
              </option>
            ))}
          </select>
          <select
            className={cn(selectClass, "max-sm:flex-1 max-sm:basis-[40%]")}
            value={q.get("flow") ?? ""}
            onChange={(e) => setQ({ flow: e.target.value, offset: null })}
          >
            <option value="">Any kind</option>
            {(["expense", "income", "internal", "debt_service", "unknown"] as const).map((f) => (
              <option key={f} value={f}>
                {flowWords[f]}
              </option>
            ))}
          </select>
          <CategoryPicker
            className="max-w-[14rem] max-sm:max-w-none max-sm:flex-1 max-sm:basis-[40%]"
            categories={categories}
            value={q.get("category") && q.get("category") !== "none" ? Number(q.get("category")) : null}
            onChange={(id) => setQ({ category: id ? String(id) : null, offset: null })}
            placeholder="Any category"
          />
          <select
            className={cn(selectClass, "max-sm:flex-1 max-sm:basis-[40%]")}
            value={q.get("commitment") === "any" ? "bill" : (q.get("need") ?? "")}
            onChange={(e) =>
              e.target.value === "bill"
                ? setQ({ commitment: "any", need: null, offset: null })
                : setQ({ need: e.target.value, commitment: q.get("commitment") === "any" ? null : q.get("commitment"), offset: null })
            }
          >
            <option value="">Everything</option>
            <option value="bill">Bills only</option>
            <option value="name">Without a name</option>
            <option value="category">Without a category</option>
            <option value="conflict">Category disagrees</option>
            <option value="override">Decided by you</option>
          </select>
          <select
            className={cn(selectClass, "max-sm:flex-1 max-sm:basis-[40%]")}
            value={q.get("sort") ?? ""}
            onChange={(e) => setQ({ sort: e.target.value })}
          >
            <option value="">Newest first</option>
            <option value="date">Oldest first</option>
            <option value="amount">Largest first</option>
          </select>
          {active.length > 0 && (
            <Button
              variant="ghost"
              size="sm"
              className="text-muted-foreground"
              onClick={() => {
                setSearch("");
                setQ(Object.fromEntries(FILTERS.map((f) => [f, null]).concat([["offset", null]])));
              }}
            >
              <X />
              Clear filters
            </Button>
          )}
          {chips.length > 0 && (
            <div className="flex w-full flex-wrap gap-1.5">
              {chips.map((f) => (
                <Chip key={f} tone="highlight" className="max-w-full pr-1">
                  <span className="min-w-0 truncate">
                    {chipWords[f] ?? f}: {chipValue(f, q.get(f)!)}
                  </span>
                  <button
                    className="inline-flex size-4 shrink-0 items-center justify-center rounded-full hover:bg-highlight/15"
                    aria-label={`Remove ${chipWords[f] ?? f}`}
                    onClick={() => setQ({ [f]: null, offset: null })}
                  >
                    <X className="size-3" />
                  </button>
                </Chip>
              ))}
            </div>
          )}
        </div>

        {err && (
          <div className="px-4 pt-3 md:px-5">
            <ErrorNote error={err} />
          </div>
        )}

        {!page ? (
          <Spinner />
        ) : (
          <>
            {/* What the rows shown add up to */}
            <div className="flex flex-wrap items-center gap-x-5 gap-y-1 px-4 py-2.5 text-[13px] text-muted-foreground md:px-5">
              <span>
                <span className="num font-medium text-foreground">{page.total.rows.toLocaleString()}</span> rows
              </span>
              <span>
                out <Money sen={-page.total.out} className="text-foreground" />
              </span>
              <span>
                in <Money sen={page.total.in} />
              </span>
              <span>
                net <Money sen={page.total.nwe} sign className={cn(page.total.nwe <= 0 && "text-foreground")} />
              </span>
              {page.total.unknown > 0 && <Chip tone="warning">{page.total.unknown} not yet explained</Chip>}
            </div>
            <NetScope show={active.length === 0} />

            {book && (
              <div className="px-4 pb-3 md:px-5">
                <BookLine book={book} />
              </div>
            )}

            {selected.size > 0 && (
              <BulkBar
                keys={[...selected]}
                categories={categories}
                onDone={() => {
                  setSelected(new Set());
                  setN((x) => x + 1);
                }}
              />
            )}

            {page.rows.length === 0 && provShown.length === 0 ? (
              <div className="border-t">
                <Empty>No rows match.</Empty>
              </div>
            ) : (
              <>
                {/* From md up: the table */}
                <div className="border-t max-md:hidden">
                  <Table className="text-[13px]">
                    <TableHeader>
                      <TableRow className="hover:bg-transparent">
                        <TableHead className="w-0 pl-5">
                          <Checkbox
                            aria-label="Select all"
                            checked={selected.size > 0 && selected.size === page.rows.length}
                            onCheckedChange={(v) => setSelected(v === true ? new Set(page.rows.map((r) => r.key)) : new Set())}
                          />
                        </TableHead>
                        <TableHead>Date</TableHead>
                        <TableHead className="w-full">What</TableHead>
                        <TableHead>What it did</TableHead>
                        <TableHead className="max-lg:hidden">Category</TableHead>
                        <TableHead className="pr-5 text-right">Amount</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {provShown.length > 0 && <ProvisionalHead rows={provShown} colSpan={6} />}
                      {(provAll ? provShown : provShown.slice(0, 8)).map((r) => (
                        <ProvisionalLedgerRow key={r.key} r={r} />
                      ))}
                      {provShown.length > 8 && (
                        <TableRow className="hover:bg-transparent">
                          <TableCell colSpan={6} className="py-1.5 pl-5 shadow-[inset_3px_0_0_var(--provisional)]">
                            <Button variant="ghost" size="sm" className="h-7 text-provisional-ink" onClick={() => setProvAll((v) => !v)}>
                              {provAll ? "Show the newest 8" : `Show all ${provShown.length} not on a statement yet`}
                            </Button>
                          </TableCell>
                        </TableRow>
                      )}
                      {page.rows.map((r) => (
                        <LedgerRow key={r.key} r={r} checked={selected.has(r.key)} onCheck={() => toggle(r.key)} onOpen={() => setQ({ row: r.key })} />
                      ))}
                    </TableBody>
                  </Table>
                </div>

                {/* Below md: a list of two-line rows */}
                <div className="divide-y border-t md:hidden">
                  {provShown.length > 0 && <ProvisionalHead rows={provShown} />}
                  {(provAll ? provShown : provShown.slice(0, 5)).map((r) => (
                    <ProvisionalPhoneRow key={r.key} r={r} />
                  ))}
                  {provShown.length > 5 && (
                    <div className="px-4 py-1.5 shadow-[inset_3px_0_0_var(--provisional)]">
                      <Button variant="ghost" size="sm" className="h-7 text-provisional-ink" onClick={() => setProvAll((v) => !v)}>
                        {provAll ? "Show the newest 5" : `Show all ${provShown.length}`}
                      </Button>
                    </div>
                  )}
                  {page.rows.map((r) => (
                    <PhoneRow key={r.key} r={r} checked={selected.has(r.key)} onCheck={() => toggle(r.key)} onOpen={() => setQ({ row: r.key })} />
                  ))}
                </div>
              </>
            )}

            <div className="flex items-center justify-between gap-2 border-t px-2 py-1.5 md:px-3">
              <Button variant="ghost" size="sm" disabled={offset === 0} onClick={() => setQ({ offset: String(Math.max(0, offset - 200)) })}>
                <ChevronLeft />
                Newer
              </Button>
              <span className="text-[12.5px] text-muted-foreground">
                <span className="num">
                  {offset + 1}–{Math.min(offset + 200, page.total.rows)}
                </span>{" "}
                of <span className="num">{page.total.rows.toLocaleString()}</span>
              </span>
              <Button variant="ghost" size="sm" disabled={offset + 200 >= page.total.rows} onClick={() => setQ({ offset: String(offset + 200) })}>
                Older
                <ChevronRight />
              </Button>
            </div>
          </>
        )}
      </Section>

      <Drawer
        open={!!open}
        onClose={() => setQ({ row: null })}
        title={openRow ? openRow.display_name ?? openRow.description : "Row"}
        description={openRow ? `${shortDate(openRow.date)} · ${accountLabel(openRow.account_type, openRow.account_name, openRow.account)}` : undefined}
      >
        {open && (
          <RowPanel
            rowKey={open}
            categories={categories}
            onChanged={() => {
              setN((x) => x + 1);
              reloadCats();
            }}
            onOpen={(k) => setQ({ row: k })}
          />
        )}
      </Drawer>
    </>,
  );
}

// The account's books for the month: the bank's balance at the start, plus what came in and went out, against the bank's
// balance at the end.
function BookLine({ book }: { book: Book }) {
  const ties = bookTies(book);
  return (
    <div className="flex flex-wrap items-center gap-x-1 gap-y-1 rounded-lg bg-muted px-3 py-2 text-[12.5px] text-muted-foreground">
      <span>
        Bank's balance at the start <Money sen={book.opening} plain className="text-foreground" /> ({shortDate(book.opening_at)}) + in{" "}
        <span className="num text-foreground">{rm(book.in, { bare: true })}</span> − out{" "}
        <span className="num text-foreground">{rm(book.out, { bare: true })}</span> ={" "}
        <Money sen={book.opening + book.in - book.out} plain className="text-foreground" />. Bank's balance at the end{" "}
        <Money sen={book.closing} plain className="text-foreground" /> ({shortDate(book.closing_at)}
        {book.complete ? "" : ", latest statement"}){" "}
      </span>
      <Chip tone={ties ? "positive" : "negative"}>{ties ? "✓ matches" : "✗ off"}</Chip>
      {book.type === "credit_card" && <span>· a card's balance is minus what you owe</span>}
    </div>
  );
}

/// What a row is called: your name for it when there is one, otherwise the bank's narration.
function What({ r, className }: { r: Row; className?: string }) {
  return (
    <div className={cn("min-w-0", className)}>
      <div className="flex min-w-0 items-center gap-1.5">
        {r.display_name ? (
          <>
            <span className="truncate font-medium">{r.display_name}</span>
            <Source source={r.name_source} />
          </>
        ) : (
          <span className="truncate text-[12.5px] tracking-[0.01em] text-foreground/85">{r.description}</span>
        )}
        {r.commitment && <RepeatTag commitment={r.commitment} description={r.description} />}
      </div>
      {r.display_name && <div className="truncate text-[11.5px] tracking-[0.01em] text-muted-foreground">{r.description}</div>}
    </div>
  );
}

function otherSide(r: Row): ReactNode {
  return r.counterparty?.startsWith("merchant:") ? r.payee_key : counterpartyWords(r.counterparty);
}

function LedgerRow({ r, checked, onCheck, onOpen }: { r: Row; checked: boolean; onCheck: () => void; onOpen: () => void }) {
  const other = otherSide(r);
  return (
    <TableRow
      data-state={checked ? "selected" : undefined}
      className="cursor-pointer"
      tabIndex={0}
      onClick={onOpen}
      onKeyDown={(e) => {
        if (e.key === "Enter") onOpen();
      }}
    >
      <TableCell className="w-0 pl-5 align-top" onClick={(e) => e.stopPropagation()}>
        <Checkbox className="mt-0.5" checked={checked} onCheckedChange={onCheck} aria-label="Select row" />
      </TableCell>
      <TableCell className="align-top">
        <div className="text-muted-foreground tabular-nums">{shortDate(r.date)}</div>
        <div className="max-w-[9.5rem] truncate text-[11.5px] text-faint">{accountLabel(r.account_type, r.account_name, r.account)}</div>
      </TableCell>
      <TableCell className="max-w-0 align-top">
        <What r={r} />
        {r.labels.length > 0 && (
          <div className="mt-1">
            <Labels labels={r.labels} />
          </div>
        )}
      </TableCell>
      <TableCell className="align-top">
        <FlowPill flow={r.flow_type} source={r.flow_source} />
        {other && <div className="mt-0.5 max-w-[11rem] truncate text-[11.5px] text-muted-foreground">{other}</div>}
      </TableCell>
      <TableCell className="align-top max-lg:hidden">
        <CategoryCell r={r} />
      </TableCell>
      <TableCell className="pr-5 text-right align-top">
        <Money sen={r.nwe} sign plain={r.flow_type === "unknown"} className={cn("text-[14px]", r.flow_type === "unknown" && "text-muted-foreground")} />
      </TableCell>
    </TableRow>
  );
}

/// The band above the waiting rows: how many, and what they come to.
function ProvisionalHead({ rows, colSpan }: { rows: Row[]; colSpan?: number }) {
  const inn = rows.reduce((s, r) => s + Math.max(0, r.nwe), 0);
  const out = rows.reduce((s, r) => s + Math.min(0, r.nwe), 0);
  const body = (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-5 py-2 text-[12.5px] max-md:px-4">
      <span className="size-2.5 shrink-0 rounded-[3px] stripes-provisional" />
      <span className="font-medium text-provisional-ink">Not on a statement yet</span>
      <span className="text-muted-foreground">
        {rows.length} {rows.length === 1 ? "row" : "rows"} from Maybank2u, read the same way; they count once the statement arrives
      </span>
      <span className="ml-auto flex gap-3">
        {inn > 0 && <Pending sen={inn} sign />}
        {out < 0 && <Pending sen={out} />}
      </span>
    </div>
  );
  if (colSpan)
    return (
      <TableRow className="hover:bg-transparent tint-provisional [&]:text-foreground">
        <TableCell colSpan={colSpan} className="p-0">
          {body}
        </TableCell>
      </TableRow>
    );
  return <div className="tint-provisional [&]:text-foreground">{body}</div>;
}

function ProvisionalLedgerRow({ r }: { r: Row }) {
  const other = otherSide(r);
  return (
    <TableRow className="bg-provisional/[0.035] hover:bg-provisional/[0.07]" title="From Maybank2u, not on a statement yet">
      <TableCell className="w-0 pl-5 align-top shadow-[inset_3px_0_0_var(--provisional)]" />
      <TableCell className="align-top">
        <div className="text-muted-foreground tabular-nums">{shortDate(r.date)}</div>
        <div className="max-w-[9.5rem] truncate text-[11.5px] text-faint">{accountLabel(r.account_type, r.account_name, r.account)}</div>
      </TableCell>
      <TableCell className="max-w-0 align-top">
        <What r={r} />
        <div className="mt-1">
          <PendingTag />
        </div>
      </TableCell>
      <TableCell className="align-top">
        <FlowPill flow={r.flow_type} source={r.flow_source} />
        {other && <div className="mt-0.5 max-w-[11rem] truncate text-[11.5px] text-muted-foreground">{other}</div>}
      </TableCell>
      <TableCell className="align-top max-lg:hidden">
        <CategoryCell r={r} />
      </TableCell>
      <TableCell className="pr-5 text-right align-top">
        <Pending sen={r.nwe} sign className="text-[14px]" />
        <Foreign f={r.foreign} className="mt-0.5" />
      </TableCell>
    </TableRow>
  );
}

function ProvisionalPhoneRow({ r }: { r: Row }) {
  return (
    <div className="flex items-start gap-3 bg-provisional/[0.035] px-4 py-2.5 shadow-[inset_3px_0_0_var(--provisional)]">
      <div className="min-w-0 flex-1">
        <div className="truncate text-[14px] font-medium">{r.display_name ?? r.description}</div>
        <div className="truncate text-[12px] text-muted-foreground">
          {shortDate(r.date)} · {accountLabel(r.account_type, r.account_name, r.account)}
        </div>
      </div>
      <div className="flex shrink-0 flex-col items-end gap-1">
        <Pending sen={r.nwe} sign className="text-[14.5px]" />
        <Foreign f={r.foreign} className="-mt-0.5" />
        <FlowPill flow={r.flow_type} source={r.flow_source} />
      </div>
    </div>
  );
}

function CategoryCell({ r }: { r: Row }) {
  if (!r.category_path) return <span className="text-faint">—</span>;
  return (
    <span className="inline-flex max-w-[12rem] items-center gap-1.5">
      <span
        className={cn("truncate", r.category_conflict && "text-warning-ink underline decoration-dotted underline-offset-2")}
        title={r.category_conflict ? `${r.category_path} · this category is for a different kind of money` : r.category_path}
      >
        {r.category_path.split(" › ").slice(-1)[0]}
      </span>
      <Source source={r.category_source} />
    </span>
  );
}

function PhoneRow({ r, checked, onCheck, onOpen }: { r: Row; checked: boolean; onCheck: () => void; onOpen: () => void }) {
  return (
    <div className={cn("flex items-start gap-3 px-4 py-2.5", checked && "bg-muted")}>
      <Checkbox className="mt-1" checked={checked} onCheckedChange={onCheck} aria-label="Select row" />
      <button className="flex min-w-0 flex-1 items-start gap-3 text-left" onClick={onOpen}>
        <div className="min-w-0 flex-1">
          <div className="truncate text-[14px] font-medium">{r.display_name ?? r.description}</div>
          <div className="truncate text-[12px] text-muted-foreground">
            {shortDate(r.date)} · {accountLabel(r.account_type, r.account_name, r.account)}
            {r.category_path && <> · {r.category_path.split(" › ").slice(-1)[0]}</>}
          </div>
        </div>
        <div className="flex shrink-0 flex-col items-end gap-1">
          <Money sen={r.nwe} sign plain={r.flow_type === "unknown"} className={cn("text-[14.5px]", r.flow_type === "unknown" && "text-muted-foreground")} />
          <FlowPill flow={r.flow_type} source={r.flow_source} />
        </div>
      </button>
    </div>
  );
}

function BulkBar({ keys, categories, onDone }: { keys: string[]; categories: Category[]; onDone: () => void }) {
  const [label, setLabel] = useState("");
  const [cat, setCat] = useState<number | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const apply = async () => {
    setErr(null);
    try {
      if (cat) for (const k of keys) await api.put("/api/row", { key: k, category_id: cat });
      if (label.trim()) await api.put("/api/row/labels", { keys, labels: label.split(/[\s,]+/), mode: "add" });
      onDone();
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  return (
    <div className="space-y-2 border-t bg-highlight-soft/40 px-4 py-3 md:px-5">
      <div className="flex flex-wrap items-center gap-2">
        <Chip tone="highlight" className="num">
          {keys.length} selected
        </Chip>
        <CategoryPicker className="max-sm:flex-1" categories={categories} value={cat} onChange={setCat} placeholder="Set category…" />
        <Input className="h-9 w-full text-[13px] sm:w-48 md:text-[13px]" placeholder="Add labels…" value={label} onChange={(e) => setLabel(e.target.value)} />
        <Button size="sm" onClick={apply} disabled={!cat && !label.trim()}>
          Apply to these rows
        </Button>
      </div>
      <ErrorNote error={err} />
      <p className="text-[12px] text-muted-foreground">This sets each row on its own. To set a payee's usual category, use Payees.</p>
    </div>
  );
}

