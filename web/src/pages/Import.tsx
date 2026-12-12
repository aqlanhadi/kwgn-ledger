import { useEffect, useRef, useState, type DragEvent } from "react";
import { FileUp, Loader2, Wallet } from "lucide-react";
import { api, type ImportReport } from "../api";
import { accountLabel, rm, shortDate } from "../format";
import { Link } from "../router";
import { useStatus } from "../App";
import { Chip, Empty, ErrorNote, LayerTag, Page, PageHeader, Section, Spinner } from "../components/kit";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { cn } from "@/lib/utils";

// Import: statements in (a dropzone for PDFs, the TnG sync), every account the ledger holds, and the change history.

interface Account {
  account_number: string;
  name: string;
  account_type: string;
  institution: string;
  statements: number;
  first: string;
  last: string;
  closing_balance: number | null;
  rows: number;
  printed: boolean;
}

interface Hist {
  at: string;
  kind: string;
  action: string;
  target: string;
  detail: string;
}

const kindWords: Record<string, string> = { cash: "bank account", credit_card: "credit card", ewallet: "e-wallet" };

// What became of each file, in plain words and a tone: added is settled, refused needs you, unreadable is wrong.
const outcome: Record<string, [string, "positive" | "warning" | "negative" | "neutral"]> = {
  added: ["Added", "positive"],
  already: ["Already held", "neutral"],
  refused: ["Refused", "warning"],
  failed: ["Unreadable", "negative"],
};

// Who changed the books, as the layer it touched: an import (the bank's facts), a rebuild (what it did), you.
const kindLayer: Record<string, 1 | 2 | 3> = { ledger: 1, rebuild: 2, you: 3 };
const kindTitle: Record<string, string> = { ledger: "An import", rebuild: "A rebuild", you: "You" };

const day = (iso: string) => new Date(iso).toLocaleDateString("en-MY", { day: "numeric", month: "short", year: "numeric" });
const time = (iso: string) => new Date(iso).toLocaleTimeString("en-MY", { hour: "2-digit", minute: "2-digit" });

export function Import() {
  const [accounts, setAccounts] = useState<Account[] | null>(null);
  const [history, setHistory] = useState<Hist[]>([]);
  const [report, setReport] = useState<ImportReport | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [over, setOver] = useState(false);
  const [n, setN] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const { refresh } = useStatus();

  useEffect(() => {
    api.get<Account[]>("/api/accounts").then(setAccounts);
    api.get<Hist[]>("/api/history").then(setHistory);
  }, [n]);

  const upload = async (files: FileList | null) => {
    if (!files?.length) return;
    const fd = new FormData();
    for (const f of Array.from(files)) fd.append("files", f);
    setBusy(true);
    setErr(null);
    try {
      setReport(await api.post<ImportReport>("/api/import", fd));
      setN((x) => x + 1);
      refresh();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
      if (input.current) input.current.value = "";
    }
  };
  const tng = async () => {
    setBusy(true);
    setErr(null);
    try {
      setReport(await api.post<ImportReport>("/api/import-tng"));
      setN((x) => x + 1);
      refresh();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const drag = (e: DragEvent<HTMLElement>, on: boolean) => {
    e.preventDefault();
    // Leaving for a child of the tile is not leaving the tile.
    if (!on && e.currentTarget.contains(e.relatedTarget as Node | null)) return;
    setOver(on);
  };

  // The history as a timeline, grouped by day.
  const days: [string, Hist[]][] = [];
  for (const h of history.slice(0, 80)) {
    const d = day(h.at);
    const last = days[days.length - 1];
    if (last && last[0] === d) last[1].push(h);
    else days.push([d, [h]]);
  }

  return (
    <Page>
      <PageHeader
        eyebrow="From the bank"
        title="Import"
        description="Statements are only ever added. One you already have is skipped; a different version of it is refused."
      />

      <section
        aria-label="Drop statements here"
        className={cn(
          "flex flex-col items-center gap-3 rounded-xl border-2 border-dashed bg-card px-5 py-8 text-center transition-colors md:py-10",
          over ? "border-highlight bg-highlight-soft/40" : "border-input",
        )}
        onDragEnter={(e) => drag(e, true)}
        onDragOver={(e) => drag(e, true)}
        onDragLeave={(e) => drag(e, false)}
        onDrop={(e) => {
          e.preventDefault();
          setOver(false);
          upload(e.dataTransfer.files);
        }}
      >
        <span className={cn("flex size-11 items-center justify-center rounded-full", over ? "tint-highlight" : "bg-muted text-muted-foreground")}>
          {busy ? <Loader2 className="size-5 animate-spin" /> : <FileUp className="size-5" />}
        </span>
        <p className="text-[15px]">
          Drop Maybank statement PDFs here, or{" "}
          <button type="button" className="link font-medium" onClick={() => input.current?.click()} disabled={busy}>
            choose files
          </button>
          .
        </p>
        <input ref={input} type="file" accept=".pdf,.csv" multiple hidden onChange={(e) => upload(e.target.files)} />
        <div className="mt-1 flex max-w-[60ch] flex-wrap items-center justify-center gap-x-2 gap-y-2 border-t pt-4 text-[13px] text-muted-foreground">
          <Wallet className="size-4 shrink-0" />
          <span>
            TnG eWallet: run <code className="rounded bg-muted px-1 py-px font-mono text-[12px] text-foreground">kwgn tng sync</code> first, then
          </span>
          <Button variant="outline" size="sm" onClick={tng} disabled={busy}>
            bring in the synced history
          </Button>
        </div>
      </section>
      {err && (
        <div className="mt-3">
          <ErrorNote error={err} />
        </div>
      )}

      {report && (
        <Section
          className="mt-4"
          title={`${report.added} statements added (${report.rows_added} rows)`}
          description={
            <>
              Every row was worked out again.{" "}
              <Link to="/checks" className="link">
                How we know
              </Link>{" "}
              shows it all adds up.
            </>
          }
          action={
            <>
              <Chip>{report.already} already held</Chip>
              <Chip tone={report.refused ? "warning" : "neutral"}>{report.refused} refused</Chip>
              <Chip tone={report.failed ? "negative" : "neutral"}>{report.failed} unreadable</Chip>
            </>
          }
          flush
        >
          {report.outcomes.filter((o) => o.status !== "already").length === 0 ? (
            <Empty>Nothing new: you already had every file.</Empty>
          ) : (
            <Table>
              <TableHeader>
                <TableRow className="hover:bg-transparent">
                  <TableHead className="pl-5">What happened</TableHead>
                  <TableHead>File</TableHead>
                  <TableHead className="max-md:hidden">Account</TableHead>
                  <TableHead className="max-md:hidden">Statement</TableHead>
                  <TableHead className="pr-5 text-right">Rows</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {report.outcomes
                  .filter((o) => o.status !== "already")
                  .map((o, i) => {
                    const [words, tone] = outcome[o.status] ?? [o.status, "neutral"];
                    return (
                      <TableRow key={i} className={cn(o.status === "failed" && "bg-negative/[0.04]", o.status === "refused" && "bg-warning/[0.04]")}>
                        <TableCell className="pl-5 align-top">
                          <Chip tone={tone}>{words}</Chip>
                        </TableCell>
                        <TableCell className="max-w-[420px] align-top whitespace-normal">
                          <div className="text-[13px] break-all">{o.file}</div>
                          {o.detail && <div className="mt-0.5 text-[12px] text-muted-foreground">{o.detail}</div>}
                        </TableCell>
                        <TableCell className="align-top font-mono text-[12px] max-md:hidden">{o.account}</TableCell>
                        <TableCell className="align-top text-[13px] max-md:hidden">{o.statement}</TableCell>
                        <TableCell className="num pr-5 text-right align-top">{o.rows}</TableCell>
                      </TableRow>
                    );
                  })}
              </TableBody>
            </Table>
          )}
        </Section>
      )}

      <Section className="mt-4" title="Accounts" description="Each account, and the balance on its latest statement." flush>
        {!accounts ? (
          <Spinner />
        ) : (
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead className="pl-5">Account</TableHead>
                <TableHead className="max-md:hidden">Kind</TableHead>
                <TableHead className="text-right max-md:hidden">Statements</TableHead>
                <TableHead className="max-lg:hidden">From</TableHead>
                <TableHead className="max-md:hidden">To</TableHead>
                <TableHead className="text-right max-md:hidden">Rows</TableHead>
                <TableHead className="pr-5 text-right">Latest balance</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {accounts.map((a) => (
                <TableRow key={a.account_number}>
                  <TableCell className="pl-5">
                    <div className="font-medium">{accountLabel(a.account_type, a.name, a.account_number)}</div>
                    <div className="font-mono text-[11.5px] text-muted-foreground">{a.account_number}</div>
                    <div className="text-[12px] text-muted-foreground md:hidden">
                      <span className="num">{a.statements}</span> statements · to {shortDate(a.last)}
                    </div>
                  </TableCell>
                  <TableCell className="text-[13px] text-muted-foreground max-md:hidden">{kindWords[a.account_type]}</TableCell>
                  <TableCell className="num text-right max-md:hidden">{a.statements}</TableCell>
                  <TableCell className="text-[13px] max-lg:hidden">{shortDate(a.first)}</TableCell>
                  <TableCell className="text-[13px] max-md:hidden">{shortDate(a.last)}</TableCell>
                  <TableCell className="num text-right max-md:hidden">{a.rows.toLocaleString()}</TableCell>
                  <TableCell className="pr-5 text-right">
                    {a.printed && a.closing_balance !== null ? (
                      <span className="num">{rm(a.closing_balance)}</span>
                    ) : (
                      <span className="text-[13px] text-muted-foreground">not printed</span>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Section>

      <Section
        className="mt-4"
        title="History"
        description={
          <span className="inline-flex flex-wrap items-center gap-x-3 gap-y-1">
            <span>Every change, newest first.</span>
            <LayerTag n={1} words />
            <LayerTag n={2} words />
            <LayerTag n={3} words />
          </span>
        }
      >
        {days.length === 0 ? (
          <Empty>Nothing has changed yet.</Empty>
        ) : (
          <div className="space-y-5">
            {days.map(([d, hs]) => (
              <div key={d}>
                <div className="eyebrow mb-1.5">{d}</div>
                <ol className="relative ml-[9px] border-l">
                  {hs.map((h, i) => (
                    <li key={i} className="relative flex min-w-0 gap-3 py-1.5 pl-5">
                      <span className="absolute top-1.5 -left-[9px] rounded-[5px] bg-card" aria-hidden>
                        <LayerTag n={kindLayer[h.kind] ?? 1} />
                      </span>
                      <span className="sr-only">{kindTitle[h.kind] ?? h.kind}:</span>
                      <span className="num w-[62px] shrink-0 pt-px text-[12px] text-muted-foreground">{time(h.at)}</span>
                      <div className="min-w-0 flex-1 text-[13px]">
                        <div className="flex min-w-0 flex-wrap items-baseline gap-x-2">
                          <span className="shrink-0">{h.action}</span>
                          {h.target && <span className="min-w-0 truncate font-mono text-[12px] text-muted-foreground" title={h.target}>{h.target}</span>}
                        </div>
                        {h.kind !== "rebuild" && h.detail && (
                          <div className="truncate font-mono text-[11.5px] text-faint" title={h.detail}>
                            {h.detail}
                          </div>
                        )}
                      </div>
                    </li>
                  ))}
                </ol>
              </div>
            ))}
          </div>
        )}
      </Section>
    </Page>
  );
}
