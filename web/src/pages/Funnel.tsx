import type { ReactNode } from "react";
import { Check } from "lucide-react";
import { rm } from "../format";
import { Link } from "../router";
import { Chip, Section } from "../components/kit";
import { cn } from "@/lib/utils";

// The funnel on How we know (Checks.tsx; it used to sit on the Overview): the road from statement to clean figure, one stage per line, each with how far
// it has got and its own share of the checks (internal/web/funnel.go groups the check sections into stages).

export interface FunnelData {
  rows: number;
  statements: number;
  accounts: number;
  waiting: number;
  printed: number;
  unprinted: number;
  unknown: number;
  payees: number;
  named: number;
  spend_rows: number;
  spend_uncat_rows: number;
  spend_sen: number;
  spend_uncat_sen: number;
  checks: Record<string, { passed: number; failed: number; warned: number }>;
}

type Tone = "done" | "todo" | "bad" | "clean";

const n = (x: number) => x.toLocaleString("en-MY");
// A share, rounded down to a tenth: never shows 100% while anything is left.
const pct = (part: number, whole: number) => (whole > 0 ? Math.floor((part * 1000) / whole) / 10 : 100);

const markTone: Record<Tone, string> = {
  done: "bg-foreground text-background",
  todo: "tint-warning ring-1 ring-warning/40",
  bad: "tint-negative ring-1 ring-negative/40",
  clean: "tint-positive",
};
const barTone: Record<Tone, string> = {
  done: "bg-highlight",
  todo: "bg-warning",
  bad: "bg-negative",
  clean: "bg-positive",
};

// pair: one chip for two stages side by side on a wide screen; on a phone each chip sits on its own line, so it
// spans nothing there (an inline span pushed the next stage into the number column).
function ChecksChip({ c, pair }: { c?: { passed: number; failed: number; warned: number }; pair?: boolean }) {
  const span = pair ? "md:row-span-2" : "";
  if (!c) return <div className={span} />;
  const all = c.passed + c.failed + c.warned;
  const tone = c.failed ? "negative" : c.warned ? "warning" : "positive";
  return (
    <div className={cn("flex items-center justify-end max-md:col-start-2 max-md:justify-start max-md:pt-0", span)}>
      <Link to="/checks" className="rounded-full">
        <Chip tone={tone} className="hover:brightness-95">
          {c.failed ? `${c.failed} of ${all} checks failing` : c.warned ? `${c.warned} of ${all} to look at` : (
            <>
              <Check className="size-3" strokeWidth={2.5} /> {all} checks
            </>
          )}
        </Chip>
      </Link>
    </div>
  );
}

function Stage({
  mark,
  tone,
  title,
  sub,
  done,
  of,
  last,
}: {
  mark: ReactNode;
  tone: Tone;
  title: ReactNode;
  sub?: ReactNode;
  done?: number;
  of?: number;
  last?: boolean;
}) {
  return (
    <>
      <div className="relative flex justify-center pt-0.5">
        {!last && <span className="absolute top-8 -bottom-3 left-1/2 w-px -translate-x-1/2 bg-border max-md:hidden" aria-hidden />}
        <span className={cn("relative z-[1] flex size-6 items-center justify-center rounded-full text-[11.5px] font-semibold", markTone[tone])}>{mark}</span>
      </div>
      <div className="min-w-0 pb-1">
        <div className="num text-[16px] leading-snug font-[480]">{title}</div>
        {sub && <div className="mt-0.5 text-[12.5px] text-muted-foreground">{sub}</div>}
        {of !== undefined && (
          <div className="mt-2 h-1 overflow-hidden rounded-full bg-muted">
            <div className={cn("h-full rounded-full", barTone[tone])} style={{ width: `${of > 0 ? Math.min(100, ((done ?? 0) / of) * 100) : 100}%` }} />
          </div>
        )}
      </div>
    </>
  );
}

export function Funnel({ f, className }: { f: FunnelData; className?: string }) {
  const ck = f.checks;
  const tone = (finished: boolean, stage: string): Tone => (ck[stage]?.failed ? "bad" : finished ? "done" : "todo");
  const explained = f.rows - f.unknown;
  const categorised = f.spend_rows - f.spend_uncat_rows;
  const addsUp = !ck.adds_up?.failed;
  return (
    <Section
      className={className}
      title="From statements to clean numbers"
      description="Each step has its own checks."
    >
      <div className="grid grid-cols-[24px_minmax(0,1fr)] gap-x-3.5 gap-y-4 md:grid-cols-[24px_minmax(0,1fr)_auto]">
        <Stage
          mark="1"
          tone={tone(true, "extracted")}
          title={
            <>
              {n(f.rows)} rows extracted from{" "}
              <Link to="/import" className="link">
                {n(f.statements)} statements
              </Link>
            </>
          }
          sub={
            <>
              {f.accounts} accounts
              {f.waiting > 0 && (
                <>
                  {" · "}
                  <Link to="/pending" className="link">
                    {n(f.waiting)} more from Maybank2u
                  </Link>
                  , waiting for their statement
                </>
              )}
            </>
          }
          done={1}
          of={1}
        />
        <ChecksChip c={ck.extracted} />

        <Stage
          mark="2"
          tone={tone(addsUp, "adds_up")}
          title={addsUp ? "Every statement adds up to the sen" : "A statement doesn't add up"}
          sub={
            <>
              Checked on all {n(f.printed)} statements with a printed balance
              {f.unprinted > 0 && <> · {n(f.unprinted)} Touch 'n Go months have none</>}
            </>
          }
          done={addsUp ? f.printed : 0}
          of={f.statements}
        />
        <ChecksChip c={ck.adds_up} />

        <Stage
          mark="3"
          tone={tone(f.unknown === 0, "explained")}
          title={
            <>
              {n(explained)} of {n(f.rows)} rows explained
            </>
          }
          sub={
            <>
              Spent, earned, moved to your own or paid down debt ·{" "}
              {f.unknown ? (
                <Link to="/rows?flow=unknown&sort=amount" className="link">
                  {n(f.unknown)} not yet explained
                </Link>
              ) : (
                "none left"
              )}
            </>
          }
          done={explained}
          of={f.rows}
        />
        <ChecksChip c={ck.explained} />

        <Stage
          mark="4"
          tone={tone(f.named === f.payees, "yours")}
          title={
            <>
              {n(f.named)} of {n(f.payees)} payees named
            </>
          }
          sub={
            f.payees > f.named && (
              <Link to="/payees?need=name" className="link">
                {n(f.payees - f.named)} still go by the bank's wording
              </Link>
            )
          }
          done={f.named}
          of={f.payees}
        />
        <ChecksChip c={ck.yours} pair />

        <Stage
          mark="5"
          tone={tone(f.spend_uncat_rows === 0, "yours")}
          title={
            <>
              {n(categorised)} of {n(f.spend_rows)} spending rows categorised
            </>
          }
          sub={
            f.spend_uncat_rows > 0 && (
              <>
                {pct(f.spend_sen - f.spend_uncat_sen, f.spend_sen)}% of the money ·{" "}
                <Link to="/rows?flow=expense&need=category&sort=amount" className="link">
                  {rm(f.spend_uncat_sen)} across {n(f.spend_uncat_rows)} rows
                </Link>{" "}
                still has no category
              </>
            )
          }
          done={f.spend_sen - f.spend_uncat_sen}
          of={f.spend_sen}
        />

        <Stage
          last
          mark={<Check className="size-3.5" strokeWidth={2.75} />}
          tone={ck.figures?.failed ? "bad" : "clean"}
          title={
            <>
              Clean:{" "}
              <Link to="/rows" className="link">
                Rows
              </Link>{" "}
              ·{" "}
              <Link to="/spending" className="link">
                Spending
              </Link>
            </>
          }
          sub="Every total traces back to its rows"
        />
        <ChecksChip c={ck.figures} />
      </div>
    </Section>
  );
}
