import { useEffect, useState } from "react";
import { CircleAlert, CircleCheck, CircleX, RefreshCw, RotateCw } from "lucide-react";
import { api, type CheckResult } from "../api";
import { counterpartyWords, flowWords, identityOf, rm } from "../format";
import { useStatus } from "../App";
import { Chip, Dot, ErrorNote, LayersKey, Money, Page, PageHeader, Section, ShareBar, Spinner, Stat } from "../components/kit";
import { Link } from "../router";
import { Funnel, type FunnelData } from "./Funnel";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { cn } from "@/lib/utils";

// How we know (the /checks route): the proof behind every figure, on one page. The verdict, the road from statement to
// clean figure (the funnel), the identity that ties every reading to the bank, how sure each row is, then every check
// by section, and where unmatched money sits. Every check is two independent roads to the same number; a failure
// stands out, a pass stays quiet. The Overview only tells; this page shows the working.

const meaning: Record<number, string> = {
  1: "If one fails, a statement was read wrong. Check the import; never edit a number to make it match.",
  4: "If one fails, a row was worked out wrong. Fix the rule, then rebuild.",
  10: "A warning here is one of your decisions to look at again.",
};

type Status = CheckResult["checks"][number]["status"];
const statusIcon: Record<Status, typeof CircleCheck> = { PASS: CircleCheck, FAIL: CircleX, WARN: CircleAlert };
const statusInk: Record<Status, string> = { PASS: "text-positive-ink", FAIL: "text-negative-ink", WARN: "text-warning-ink" };
const statusWords: Record<Status, string> = { PASS: "Passed", FAIL: "Failed", WARN: "To look at" };

const coverageWords: Record<string, [string, string]> = {
  proven: ["Certain", "var(--foreground)"],
  inferred: ["From the bank's wording", "var(--highlight)"],
  rule: ["From your rules", "color-mix(in oklab, var(--highlight) 40%, var(--muted))"],
  unknown: [flowWords.unknown, "var(--flow-unknown)"],
};

export function Checks() {
  const [r, setR] = useState<(CheckResult & { funnel: FunnelData }) | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const { refresh } = useStatus();
  const run = () => {
    setBusy(true);
    api
      .get<CheckResult & { funnel: FunnelData }>("/api/checks")
      .then(setR)
      .catch((e) => setErr(e.message))
      .finally(() => setBusy(false));
  };
  const rebuild = async () => {
    setBusy(true);
    try {
      await api.post("/api/rebuild");
    } finally {
      refresh();
      run();
    }
  };
  useEffect(run, []);
  if (!r) return err ? <Page><ErrorNote error={err} /></Page> : <Spinner className="py-40" />;

  const sections = [...new Set(r.checks.map((c) => c.section))];
  const total = r.passed + r.failed + r.warned;
  const tone = r.failed ? "negative" : r.warned ? "warning" : "positive";
  const VerdictIcon = r.failed ? CircleX : r.warned ? CircleAlert : CircleCheck;
  const failing = sections.filter((s) => r.checks.some((c) => c.section === s && c.status === "FAIL"));
  const identitySum = r.identity.reduce((a, l) => a + l.sen, 0);

  return (
    <Page>
      <PageHeader
        eyebrow="How we know"
        title="How we know"
        description={
          <>
            How kwgn knows your numbers are right: each check works out one number two ways and expects them to match. Ran {new Date(r.ran_at).toLocaleString()} in{" "}
            <span className="num">{r.took}</span>.
          </>
        }
        actions={
          <>
            <Button variant="outline" size="sm" onClick={rebuild} disabled={busy} title="Work out every row again from the statements and your rules">
              <RefreshCw />
              Rebuild
            </Button>
            <Button size="sm" onClick={run} disabled={busy}>
              <RotateCw className={cn(busy && "animate-spin")} />
              {busy ? "Running…" : "Run again"}
            </Button>
          </>
        }
      >
        <LayersKey className="pt-2" />
      </PageHeader>
      <ErrorNote error={err} />

      <div className={cn("grid grid-cols-3 gap-3 xl:grid-cols-4", err && "mt-3")}>
        <div className={cn("col-span-3 flex min-w-0 items-start gap-3 rounded-xl px-4 py-3.5 xl:col-span-1", `tint-${tone}`)}>
          <VerdictIcon className="mt-0.5 size-6 shrink-0" strokeWidth={2} />
          <div className="min-w-0">
            <div className="num text-[20px] leading-tight font-[450] sm:text-[22px]">
              {r.failed ? `${r.failed} failed` : r.warned ? `${r.warned} to look at` : "All passed"}
            </div>
            <div className="mt-1 text-[12px] leading-snug opacity-90">
              {total} checks: {r.passed} passed{r.warned ? `, ${r.warned} to look at` : ""}
              {r.failed ? `, ${r.failed} failed` : ""}
              {failing.length > 0 && (
                <>
                  {" · in "}
                  {failing.map((s, i) => (
                    <span key={s}>
                      {i > 0 && ", "}
                      <a href={`#checks-${s}`} className="underline underline-offset-2">
                        section {s}
                      </a>
                    </span>
                  ))}
                </>
              )}
            </div>
          </div>
        </div>
        <Stat label="Passed" hint={`of ${total}`}>
          {r.passed}
        </Stat>
        <Stat label="To look at" hint="worth a second look">
          <span className={cn(r.warned > 0 && "text-warning-ink")}>{r.warned}</span>
        </Stat>
        <Stat label="Failed" hint={r.failed ? "a number doesn't agree" : "both ways agree every time"}>
          <span className={cn(r.failed > 0 && "text-negative-ink")}>{r.failed}</span>
        </Stat>
      </div>

      {r.notes.length > 0 && (
        <ul className="mt-3 space-y-1 rounded-lg bg-muted px-4 py-3 text-[13px] text-muted-foreground">
          {r.notes.map((n) => (
            <li key={n}>{n}</li>
          ))}
        </ul>
      )}

      <div className="mt-4">
        <Funnel f={r.funnel} />
      </div>

      <div className="mt-4 grid items-start gap-4 md:grid-cols-2">
    <Section title="Does it add up?" description="Every row is one of these five. Together they must match what your statements say changed." flush>
      <Table>
        <TableBody>
          {r.identity.map((l) => {
            const [, words, color] = identityOf(l.label);
            return (
              <TableRow key={l.label} className="hover:bg-transparent">
                <TableCell className="pl-5">
                  <span className="flex min-w-0 items-center gap-2">
                    <Dot color={color} />
                    <span className="truncate">{words}</span>
                  </span>
                </TableCell>
                <TableCell className="num text-right text-[12px] text-muted-foreground">{l.rows.toLocaleString()}</TableCell>
                <TableCell className="pr-5 text-right">
                  <Money sen={l.sen} sign plain />
                </TableCell>
              </TableRow>
            );
          })}
          <TableRow className="font-medium hover:bg-transparent">
            <TableCell className="pl-5" colSpan={2}>
              Together
            </TableCell>
            <TableCell className="pr-5 text-right">
              <Money sen={identitySum} sign plain />
            </TableCell>
          </TableRow>
          <TableRow className="font-medium hover:bg-transparent">
            <TableCell className="pl-5 whitespace-normal" colSpan={2}>
              What the statements say changed
            </TableCell>
            <TableCell className="pr-5 text-right">
              <Money sen={r.bank_movement} sign plain />
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <div className="px-5 pt-2 pb-4">
        <div className={cn("rounded-lg px-3 py-2 text-[12.5px] font-medium", identitySum === r.bank_movement ? "tint-positive" : "tint-negative")}>
          {identitySum === r.bank_movement ? "✓ Matches to the sen" : `✗ Off by ${rm(identitySum - r.bank_movement)}`}
        </div>
      </div>
    </Section>

    <Section title="How sure each row is" flush>
        <div className="px-5 pb-3">
          <ShareBar
            parts={r.coverage.map((l) => ({ value: l.rows, color: (coverageWords[l.label] ?? ["", "var(--faint)"])[1], label: (coverageWords[l.label] ?? [l.label])[0] }))}
          />
        </div>
      <Table>
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            <TableHead className="pl-5">Rests on</TableHead>
            <TableHead className="text-right">Rows</TableHead>
            <TableHead className="pr-5 text-right">Money</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {r.coverage.map((l) => {
            const [words, color] = coverageWords[l.label] ?? [l.label, "var(--faint)"];
            return (
              <TableRow key={l.label} className="hover:bg-transparent">
                <TableCell className="pl-5">
                  <span className="flex min-w-0 items-center gap-2">
                    <Dot color={color} />
                    <span className="truncate">
                  {l.label === "unknown" && l.rows > 0 ? (
                    <Link to="/rows?flow=unknown&sort=amount" className="link">
                      {words}
                    </Link>
                  ) : (
                    words
                  )}
                </span>
                  </span>
                </TableCell>
                <TableCell className="num text-right text-muted-foreground">{l.rows.toLocaleString()}</TableCell>
                <TableCell className="num pr-5 text-right">{rm(l.sen)}</TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </Section>

      </div>

      <div className="mt-4 flex min-w-0 flex-col gap-4">
      {sections.map((s) => {
        const cs = r.checks.filter((c) => c.section === s);
        const [name, ...sub] = cs[0].title.split(" · ");
        const failed = cs.filter((c) => c.status === "FAIL").length;
        const warned = cs.filter((c) => c.status === "WARN").length;
        return (
          <Section
            key={s}
            id={`checks-${s}`}
            className={cn("scroll-mt-20", failed > 0 && "border-negative/50")}
            title={
              <>
                <span className="num text-muted-foreground">{s}.</span> {name}
              </>
            }
            description={
              (sub.length > 0 || meaning[s]) && (
                <>
                  {sub.length > 0 && <span className="block">{sub.join(" · ")}</span>}
                  {meaning[s] && <span className="mt-1 block text-[12.5px]">{meaning[s]}</span>}
                </>
              )
            }
            action={
              failed ? (
                <Chip tone="negative">{failed} failed</Chip>
              ) : warned ? (
                <Chip tone="warning">{warned} to look at</Chip>
              ) : (
                <Chip>
                  <CircleCheck className="size-3 text-positive-ink" strokeWidth={2.5} />
                  {cs.length} passed
                </Chip>
              )
            }
          >
            <ul className="divide-y">
              {cs.map((c, i) => {
                const Icon = statusIcon[c.status];
                return (
                  <li
                    key={i}
                    className={cn(
                      "flex min-w-0 items-start gap-3 py-2",
                      c.status === "FAIL" && "-mx-3 rounded-lg border-transparent tint-negative px-3",
                      c.status === "WARN" && "-mx-3 rounded-lg border-transparent bg-warning/[0.07] px-3",
                    )}
                  >
                    <Icon className={cn("mt-0.5 size-4 shrink-0", statusInk[c.status])} strokeWidth={2.25} aria-label={statusWords[c.status]} />
                    <div className="min-w-0 flex-1 text-[13.5px] leading-snug">
                      <div className={cn(c.status === "FAIL" && "font-medium text-negative-ink")}>{c.name}</div>
                      {c.detail && (
                        <div className={cn("num mt-0.5 text-[12.5px] break-words", c.status === "FAIL" ? "text-negative-ink/85" : "text-muted-foreground")}>
                          {c.detail}
                        </div>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          </Section>
        );
      })}
      </div>

      <div className="mt-4">
      <Section
        title="Where unmatched money sits"
        description={`${flowWords.internal}, out of kwgn's sight: pockets, loans and investments. A minus means it came back out, or was there before your first statement.`}
        flush
      >
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead className="pl-5">Where</TableHead>
              <TableHead className="text-right">Rows</TableHead>
              <TableHead className="pr-5 text-right">Money</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {r.buckets.map((b) => (
              <TableRow key={b.label} className="hover:bg-transparent">
                <TableCell className="max-w-[200px] truncate pl-5 text-[13px]" title={counterpartyWords(b.label)}>
                  {counterpartyWords(b.label)}
                </TableCell>
                <TableCell className="num text-right text-muted-foreground">{b.rows}</TableCell>
                <TableCell className="pr-5 text-right">
                  <Money sen={b.sen} plain />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Section>
      </div>
    </Page>
  );
}
