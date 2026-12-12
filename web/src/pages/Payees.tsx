import { useEffect, useState, type ReactNode } from "react";
import { ArrowRight, Search, X } from "lucide-react";
import { api, qs, type Category, type Flow, type Payee } from "../api";
import { flowWords, shortDate } from "../format";
import { Link, useQuery } from "../router";
import { CategoryPicker, Chip, Drawer, Empty, ErrorNote, FlowPill, Labels, Money, Page, PageHeader, Section, Spinner, selectClass, useCategories } from "../components/kit";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { cn } from "@/lib/utils";

// A payee is the key the ledger derives from a narration. Name it once
// ("Spotify") and give it a usual category; every past and future row from it
// follows, except rows you decided yourself.
export function Payees() {
  const [q, setQ] = useQuery();
  const [list, setList] = useState<Payee[] | null>(null);
  const [total, setTotal] = useState(0);
  const [matching, setMatching] = useState(0);
  const [err, setErr] = useState<string | null>(null);
  const [categories] = useCategories();
  const [search, setSearch] = useState(q.get("q") ?? "");
  const [n, setN] = useState(0);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const open = q.get("key");

  useEffect(() => {
    api
      .get<{ payees: Payee[]; total: number; matching: number }>("/api/payees" + qs({ q: q.get("q"), need: q.get("need"), sort: q.get("sort"), name: q.get("name"), limit: 400 }))
      .then((d) => {
        setList(d.payees);
        setTotal(d.total);
        setMatching(d.matching);
      })
      .catch((e) => setErr(e.message));
  }, [q.get("q"), q.get("need"), q.get("sort"), q.get("name"), n]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const t = setTimeout(() => (q.get("q") ?? "") !== search && setQ({ q: search }), 300);
    return () => clearTimeout(t);
  }, [search]); // eslint-disable-line react-hooks/exhaustive-deps

  const toggle = (k: string) => {
    const s = new Set(selected);
    s.has(k) ? s.delete(k) : s.add(k);
    setSelected(s);
  };

  return (
    <Page>
      <PageHeader
        eyebrow="Make it yours"
        title="Payees"
        description={
          <>
            Name a payee once and all its rows use that name. <span className="num">{total.toLocaleString()}</span> payees; different spellings of one
            shop can share a name.
          </>
        }
      />

      <div className="mb-3 flex flex-wrap items-center gap-2">
        <div className="relative w-full sm:w-72">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input type="search" className="pl-9" placeholder="Search payees or names…" value={search} onChange={(e) => setSearch(e.target.value)} />
        </div>
        <select className={cn(selectClass, "max-sm:flex-1")} value={q.get("need") ?? ""} onChange={(e) => setQ({ need: e.target.value })}>
          <option value="">All payees</option>
          <option value="name">Without a name</option>
          <option value="category">Without a usual category</option>
          <option value="named">Named</option>
        </select>
        <select className={cn(selectClass, "max-sm:flex-1")} value={q.get("sort") ?? ""} onChange={(e) => setQ({ sort: e.target.value })}>
          <option value="">Most money first</option>
          <option value="rows">Most rows first</option>
          <option value="recent">Most recent first</option>
          <option value="name">By name</option>
        </select>
        {q.get("name") && (
          <Chip tone="highlight" className="h-7 pr-1">
            name: {q.get("name")}
            <button className="rounded-full p-0.5 hover:bg-highlight/15" onClick={() => setQ({ name: null })} aria-label="Clear the name filter">
              <X className="size-3" />
            </button>
          </Chip>
        )}
      </div>

      {selected.size > 0 && (
        <MergeBar
          keys={[...selected]}
          categories={categories}
          onDone={() => {
            setSelected(new Set());
            setN((x) => x + 1);
          }}
        />
      )}
      {err && (
        <div className="mb-3">
          <ErrorNote error={err} />
        </div>
      )}

      {list && matching > list.length && (
        <p className="mb-2 text-[12.5px] text-muted-foreground">
          Showing the first <span className="num">{list.length.toLocaleString()}</span> of <span className="num">{matching.toLocaleString()}</span>. Name some and
          the rest move up.
        </p>
      )}

      <Section flush>
        {!list ? (
          <Spinner />
        ) : list.length === 0 ? (
          <Empty>No payees match.</Empty>
        ) : (
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead className="w-10 pl-5" />
                <TableHead>
                  <span className="max-md:hidden">Payee (as the bank wrote it)</span>
                  <span className="md:hidden">Payee</span>
                </TableHead>
                <TableHead className="max-md:hidden">Your name</TableHead>
                <TableHead className="max-lg:hidden">Usual category</TableHead>
                <TableHead className="text-right max-md:hidden">Rows</TableHead>
                <TableHead className="text-right">Out</TableHead>
                <TableHead className="text-right max-sm:pr-5">In</TableHead>
                <TableHead className="pr-5 max-sm:hidden">Last</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {list.map((p) => {
                const on = selected.has(p.payee_key);
                return (
                  <TableRow
                    key={p.payee_key}
                    onClick={() => setQ({ key: p.payee_key })}
                    data-state={on ? "selected" : undefined}
                    className={cn("cursor-pointer", open === p.payee_key && "bg-muted/60")}
                  >
                    <TableCell className="pl-5" onClick={(e) => e.stopPropagation()}>
                      <Checkbox checked={on} onCheckedChange={() => toggle(p.payee_key)} aria-label="Select payee" />
                    </TableCell>
                    <TableCell>
                      <div className="max-w-[11rem] truncate font-mono text-[12px] md:max-w-[22rem]" title={p.payee_key}>
                        {p.payee_key}
                      </div>
                      {/* On a phone the name and labels sit under the key. */}
                      {(p.display_name || p.labels.length > 0) && (
                        <div className="mt-0.5 flex max-w-[11rem] flex-wrap items-center gap-1 md:hidden">
                          {p.display_name && <span className="truncate font-serif text-[13.5px]">{p.display_name}</span>}
                          <Labels labels={p.labels} />
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="max-md:hidden">
                      <div className="flex flex-wrap items-center gap-1.5">
                        {p.display_name ? <span className="font-serif text-[14px]">{p.display_name}</span> : <span className="text-faint">—</span>}
                        <Labels labels={p.labels} />
                      </div>
                    </TableCell>
                    <TableCell className="text-[13px] max-lg:hidden">
                      <div className="max-w-[16rem] truncate">{p.category_path ?? <span className="text-faint">—</span>}</div>
                    </TableCell>
                    <TableCell className="num text-right text-muted-foreground max-md:hidden">{p.rows.toLocaleString()}</TableCell>
                    <TableCell className="text-right">{p.out ? <Money sen={-p.out} /> : ""}</TableCell>
                    <TableCell className="text-right max-sm:pr-5">{p.in ? <Money sen={p.in} /> : ""}</TableCell>
                    <TableCell className="pr-5 text-[12.5px] text-muted-foreground max-sm:hidden">
                      <span className="num">{shortDate(p.last)}</span>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </Section>

      <Drawer open={!!open} onClose={() => setQ({ key: null })} title="Payee">
        {open && <PayeePanel payeeKey={open} categories={categories} onSaved={() => setN((x) => x + 1)} />}
      </Drawer>
    </Page>
  );
}

function PayeePanel({ payeeKey, categories, onSaved }: { payeeKey: string; categories: Category[]; onSaved: () => void }) {
  const [p, setP] = useState<Payee | null>(null);
  const [same, setSame] = useState<string[]>([]);
  const [name, setName] = useState("");
  const [cat, setCat] = useState<number | null>(null);
  const [note, setNote] = useState("");
  const [labels, setLabels] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    api.get<{ payee: Payee; same_name: string[] | null }>(`/api/payee?key=${encodeURIComponent(payeeKey)}`).then((d) => {
      setP(d.payee);
      setSame(d.same_name ?? []);
      setName(d.payee.display_name ?? "");
      setCat(d.payee.category_id);
      setNote(d.payee.note ?? "");
      setLabels(d.payee.labels.join(" "));
    });
  }, [payeeKey]);

  if (!p) return <Spinner />;
  const flows = p.flows.split(",").filter(Boolean);
  const save = async () => {
    setErr(null);
    try {
      await api.put("/api/payee", { keys: [payeeKey], display_name: name, category_id: cat ?? 0, note, labels: labels.split(/[\s,]+/).filter(Boolean) });
      setSaved(true);
      onSaved();
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  return (
    <div className="space-y-5">
      <div className="space-y-3">
        <div className="font-mono text-[13px] break-all">{payeeKey}</div>
        <div className="grid grid-cols-3 gap-2">
          <Tile label="Rows">
            <span className="num">{p.rows.toLocaleString()}</span>
          </Tile>
          <Tile label="Out">
            <Money sen={-p.out} />
          </Tile>
          <Tile label="In">
            <Money sen={p.in} />
          </Tile>
        </div>
        <div className="text-[12.5px] text-muted-foreground">
          <span className="num">
            {p.first && shortDate(p.first)} – {p.last && shortDate(p.last)}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-1.5 text-[12.5px] text-muted-foreground">
          Its rows were:
          {flows.length === 0
            ? " —"
            : flows.map((f) => (f in flowWords ? <FlowPill key={f} flow={f as Flow} long /> : <span key={f}>{f}</span>))}
        </div>
      </div>

      <div className="space-y-4 border-t pt-5">
        <div className="space-y-1.5">
          <Label htmlFor="payee-name">Name</Label>
          <Input id="payee-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="e.g. Spotify" autoFocus />
        </div>
        <div className="space-y-1.5">
          <Label>Usual category</Label>
          <CategoryPicker categories={categories} value={cat} onChange={setCat} placeholder="None" className="w-full" />
          <p className="text-[12px] leading-snug text-muted-foreground">
            Used only on rows of the right kind (a refund isn't spending). Rows you set yourself keep your choice.
          </p>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="payee-labels">
            Labels <span className="font-normal text-muted-foreground">(on every row from this payee)</span>
          </Label>
          <Input id="payee-labels" value={labels} onChange={(e) => setLabels(e.target.value)} />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="payee-note">Note</Label>
          <Input id="payee-note" value={note} onChange={(e) => setNote(e.target.value)} />
        </div>
        <ErrorNote error={err} />
        <div className="flex flex-wrap items-center gap-3">
          <Button size="sm" onClick={save}>
            Save
          </Button>
          {saved && <span className="text-[12.5px] font-medium text-positive-ink">Saved</span>}
          <Link to={`/rows?payee=${encodeURIComponent(payeeKey)}`} className="link ml-auto inline-flex items-center gap-1 text-[13px]">
            See its rows <ArrowRight className="size-3.5" />
          </Link>
        </div>
      </div>

      {same.length > 0 && (
        <div className="space-y-2 rounded-lg bg-muted px-3 py-2.5 text-[12.5px]">
          <div className="text-muted-foreground">Also named “{p.display_name}”:</div>
          <div className="flex flex-wrap gap-x-3 gap-y-1">
            {same.map((k) => (
              <Link key={k} to={`/payees?key=${encodeURIComponent(k)}`} className="link font-mono text-[12px] break-all">
                {k}
              </Link>
            ))}
          </div>
          <Link to={`/rows?name=${encodeURIComponent(p.display_name ?? "")}`} className="link inline-flex items-center gap-1">
            all their rows <ArrowRight className="size-3.5" />
          </Link>
        </div>
      )}
    </div>
  );
}

/// A small figure tile inside the drawer: a label over a value, on the muted surface.
function Tile({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0 rounded-lg bg-muted px-3 py-2">
      <div className="eyebrow">{label}</div>
      <div className="truncate text-[15px]">{children}</div>
    </div>
  );
}

function MergeBar({ keys, categories, onDone }: { keys: string[]; categories: Category[]; onDone: () => void }) {
  const [name, setName] = useState("");
  const [cat, setCat] = useState<number | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const apply = async () => {
    try {
      const body: Record<string, unknown> = { keys };
      if (name.trim()) body.display_name = name;
      if (cat) body.category_id = cat;
      await api.put("/api/payee", body);
      onDone();
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  return (
    <div className="sticky top-2 z-10 mb-3 flex flex-wrap items-center gap-2 rounded-xl border border-highlight/40 bg-card px-4 py-3">
      <Chip tone="highlight">
        <span className="num">{keys.length}</span> payees
      </Chip>
      <Input className="w-full sm:w-64" placeholder="One name for all of them" value={name} onChange={(e) => setName(e.target.value)} />
      <CategoryPicker categories={categories} value={cat} onChange={setCat} placeholder="Usual category…" className="max-sm:flex-1" />
      <Button size="sm" onClick={apply} disabled={!name.trim() && !cat}>
        Apply
      </Button>
      {err && (
        <div className="basis-full">
          <ErrorNote error={err} />
        </div>
      )}
    </div>
  );
}
