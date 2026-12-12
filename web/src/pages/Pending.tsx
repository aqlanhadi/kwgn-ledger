import { useEffect, useRef, useState, type ReactNode } from "react";
import { CircleAlert, CircleCheck, CircleDashed, CircleX, Upload } from "lucide-react";
import { api, type ForeignAmount } from "../api";
import { accountLabel, rm, shortDate } from "../format";
import { useStatus } from "../App";
import { Chip, Empty, ErrorNote, Foreign, Money, Page, PageHeader, Section, Spinner } from "../components/kit";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { cn } from "@/lib/utils";

// Not on a statement yet: the rows Maybank2u listed since the last statements, kept apart from layer 1, matched to
// the statement's own rows when it arrives, and per account whether last statement + rows since = the balance shown.

interface Bridge {
  account: string;
  name: string;
  account_type: string;
  captured_at: string;
  as_of?: string;
  statement?: string;
  closing: number;
  rows: number;
  since: number;
  expected: number;
  shown?: number;
  held: number;
  held_sen: number;
  state: string;
  detail: string;
}

interface PRow {
  key: string;
  account: string;
  account_name: string;
  account_type: string;
  state: string;
  date: string;
  posting_date: string;
  nwe: number;
  description: string;
  status: string;
  basis: string;
  ledger_key: string | null;
  last_seen: string;
  foreign?: ForeignAmount;
}

interface PendingPage {
  bridges: Bridge[];
  rows: PRow[];
  counts: Record<string, number>;
  last_sync: string;
}

type Tone = "neutral" | "positive" | "warning" | "negative";

// Plain words for what became of a row (04-UX §3), and its tone: waiting is calm, on the statement is settled,
// a row the statement doesn't account for needs you.
const statusWords: Record<string, string> = {
  waiting: "Waiting for the statement",
  held: "Not charged yet",
  unclear: "Fits more than one statement row",
  not_on_statement: "Missing from the statement",
  matched: "On the statement",
  posted: "Charged",
  gone: "Dropped by the bank",
};
const statusTone: Record<string, Tone> = {
  waiting: "neutral",
  held: "neutral",
  unclear: "warning",
  not_on_statement: "warning",
  matched: "positive",
  posted: "positive",
  gone: "neutral",
};

const bridgeWords: Record<string, [string, Tone]> = {
  adds_up: ["Adds up", "positive"],
  off: ["Doesn't add up", "negative"],
  statement_differs: ["Statement disagrees", "negative"],
  not_far_enough: ["Not far enough back", "warning"],
  unclear: ["Can't tell yet", "warning"],
  newer_statement: ["Newer statement out", "warning"],
  not_opened: ["Not opened this time", "neutral"],
  no_statement: ["No statement yet", "neutral"],
  no_balance: ["No balance shown", "neutral"],
};
const toneIcon: Record<Tone, typeof CircleCheck> = {
  positive: CircleCheck,
  negative: CircleX,
  warning: CircleAlert,
  neutral: CircleDashed,
};

function when(iso: string): string {
  if (!iso) return "never";
  const d = new Date(iso);
  return d.toLocaleString("en-MY", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

export function Pending() {
  const [page, setPage] = useState<PendingPage | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [all, setAll] = useState(false);
  const [n, setN] = useState(0);
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const { refresh } = useStatus();

  useEffect(() => {
    api
      .get<PendingPage>("/api/pending" + (all ? "?all=1" : ""))
      .then(setPage)
      .catch((e) => setErr(e.message));
  }, [all, n]);

  const upload = async (files: FileList | null) => {
    if (!files?.length) return;
    const fd = new FormData();
    for (const f of Array.from(files)) fd.append("files", f);
    setBusy(true);
    setErr(null);
    try {
      await api.post("/api/import-pending", fd);
      setN((x) => x + 1);
      refresh();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
      if (input.current) input.current.value = "";
    }
  };

  return (
    <Page>
      <PageHeader
        eyebrow="From the bank"
        title="Not on a statement yet"
        description="What Maybank2u showed since your last statements. Kept apart and not counted in your totals. When the statement arrives, each row is matched to it."
        actions={
          <>
            <input ref={input} type="file" accept=".json" multiple hidden disabled={busy} onChange={(e) => upload(e.target.files)} />
            <Button variant="outline" size="sm" onClick={() => input.current?.click()} disabled={busy}>
              <Upload />
              {busy ? "Adding…" : "Add a saved reading"}
            </Button>
          </>
        }
      />

      <Section>
        <p className="text-[13.5px] leading-relaxed">
          Last read from Maybank2u: <span className="num font-medium">{page ? when(page.last_sync) : "…"}</span>.{" "}
          <span className="text-muted-foreground">
            To read it again: log in to Maybank2u in Chrome with the kwgn extension, open each account's history and each card's
            Pending Transactions, then press <em>Send to kwgn-ledger</em> in the extension.
          </span>
        </p>
      </Section>

      {err && (
        <div className="mt-3">
          <ErrorNote error={err} />
        </div>
      )}
      {!page ? (
        <Spinner />
      ) : (
        <>
          <Section
            className="mt-4"
            title="Does it add up?"
            description="Last statement's balance + everything since should equal what Maybank2u showed."
          >
            {page.bridges.length === 0 ? (
              <Empty>Nothing read from Maybank2u yet.</Empty>
            ) : (
              <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
                {page.bridges.map((b) => (
                  <BridgeCard key={b.account} b={b} />
                ))}
              </div>
            )}
          </Section>

          <Section
            className="mt-4"
            title="Rows"
            description={Object.entries(page.counts)
              .map(([k, v]) => `${v} ${(statusWords[k] ?? k).toLowerCase()}`)
              .join(" · ")}
            action={
              <Label className="cursor-pointer text-[13px] leading-snug font-normal">
                <Checkbox checked={all} onCheckedChange={(c) => setAll(c === true)} />
                Also show rows already on a statement, charged or dropped
              </Label>
            }
            flush
          >
            {page.rows.length === 0 ? (
              <Empty>{all ? "No rows read yet." : "Nothing waiting: every row read so far is on a statement."}</Empty>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow className="hover:bg-transparent">
                    <TableHead className="pl-5">Date</TableHead>
                    <TableHead>Narration</TableHead>
                    <TableHead className="text-right max-md:pr-5">Amount</TableHead>
                    <TableHead className="pr-5 max-md:hidden">What became of it</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {page.rows.map((r) => {
                    const tone = statusTone[r.status] ?? "neutral";
                    const status = (
                      <Chip tone={tone} className="max-w-full">
                        <span className="truncate">{statusWords[r.status] ?? r.status}</span>
                      </Chip>
                    );
                    const basis = r.status !== "waiting" && r.status !== "held" && (
                      <div className="mt-0.5 text-[12px] whitespace-normal text-muted-foreground">{r.basis}</div>
                    );
                    return (
                      <TableRow key={r.key} className={cn(tone === "warning" && "bg-warning/[0.05]")}>
                        <TableCell className="min-w-[104px] pl-5 align-top whitespace-normal">
                          <div className="num whitespace-nowrap">{shortDate(r.date)}</div>
                          <div className="text-[12px] text-muted-foreground">{accountLabel(r.account_type, r.account_name, r.account)}</div>
                        </TableCell>
                        <TableCell className="min-w-[180px] align-top whitespace-normal">
                          <div className="line-clamp-2 font-mono text-[12px] break-words" title={r.description}>
                            {r.description}
                          </div>
                          <div className="mt-1 md:hidden" title={r.basis}>
                            {status}
                            {basis}
                          </div>
                        </TableCell>
                        <TableCell className="text-right align-top max-md:pr-5">
                          <Money sen={r.nwe} sign />
                          <Foreign f={r.foreign} className="mt-0.5" />
                        </TableCell>
                        <TableCell className="max-w-[280px] pr-5 align-top max-md:hidden" title={r.basis}>
                          {status}
                          {basis}
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            )}
          </Section>
        </>
      )}
    </Page>
  );
}

/// One account's add-up: last statement + rows since = what it should be, against what Maybank2u showed.
function BridgeCard({ b }: { b: Bridge }) {
  const [word, tone] = bridgeWords[b.state] ?? [b.state, "neutral" as Tone];
  const Icon = toneIcon[tone];
  const card = b.account_type === "credit_card";
  return (
    <div
      title={b.detail}
      className={cn(
        "flex min-w-0 flex-col gap-3 rounded-lg bg-muted px-4 py-3.5",
        tone === "negative" && "ring-1 ring-negative/40",
        tone === "warning" && "ring-1 ring-warning/30",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="truncate font-serif text-[15px] font-medium">{accountLabel(b.account_type, b.name, b.account)}</div>
          <div className="text-[12px] text-muted-foreground">
            {card ? "what you owe" : "what you have"} · read {when(b.captured_at)}
          </div>
        </div>
        <Chip tone={tone} className="shrink-0">
          <Icon className="size-3.5" strokeWidth={2.25} />
          {word}
        </Chip>
      </div>
      <dl className="space-y-1 text-[13px]">
        <Line label={b.statement ? <>Last statement · {shortDate(b.statement)}</> : "Last statement"}>{b.statement ? rm(b.closing) : "—"}</Line>
        <Line label={<>Since · <span className="num">{b.rows}</span> rows</>}>
          {/* On a card, more owed is not good news: no colour. */}
          {card ? <Money sen={b.since} sign plain /> : <Money sen={b.since} sign />}
        </Line>
        <Line label="Should be" strong rule>
          {b.statement ? rm(b.expected) : "—"}
        </Line>
        <Line label="Maybank showed" strong>
          {b.shown !== undefined && b.shown !== null ? rm(b.shown) : "—"}
        </Line>
        {b.held > 0 && (
          <Line label={<>Not charged yet · <span className="num">{b.held}</span></>}>{rm(b.held_sen)}</Line>
        )}
      </dl>
      {b.state !== "adds_up" && b.detail && <p className="text-[12px] text-muted-foreground">{b.detail}</p>}
    </div>
  );
}

function Line({ label, children, strong, rule }: { label: ReactNode; children: ReactNode; strong?: boolean; rule?: boolean }) {
  return (
    <div className={cn("flex items-baseline justify-between gap-3", strong && "font-medium", rule && "border-t border-foreground/10 pt-1")}>
      <dt className={cn("min-w-0 truncate", !strong && "text-muted-foreground")}>{label}</dt>
      <dd className="num shrink-0 text-right whitespace-nowrap">{children}</dd>
    </div>
  );
}
