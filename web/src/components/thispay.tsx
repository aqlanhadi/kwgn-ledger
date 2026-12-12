import { useMemo, useState } from "react";
import { have, rm } from "../format";
import { PayLines, rmShortOwed, type AheadLine, type PayLine } from "./charts";
import { Link } from "../router";
import type { Ahead } from "./payline";
import { PendingKey, Pending, Section, Stat } from "./kit";
import { cn } from "@/lib/utils";

// "This pay" (internal/glance): three questions at a glance, from what you have (cash less what you owe on cards) day
// by day. How much a day until the next payday, when the money runs out, and this pay against the last twelve. The
// allowance is a rule (reach the next payday no lower than this one began), and everything ahead of today is an
// estimate, drawn dashed. Checks section 12 ties what you have now to the last statements plus the rows since.

interface Line {
  start: string;
  sen: number[];
}
export interface CategorySpend {
  id: number;
  name: string;
  sen: number;
  rows: number;
  wait_sen: number;
  wait_rows: number;
}
export interface PaySpend {
  from: string;
  to: string;
  conf: { sen: number; rows: number };
  wait: { sen: number; rows: number };
  last_from?: string;
  last_to?: string;
  last_conf: { sen: number; rows: number };
  last_wait: { sen: number; rows: number };
  vs: number;
  categories: CategorySpend[];
}
export interface Glance {
  today: string;
  confirmed: string;
  seen: string;
  waiting_n: number;
  spend?: PaySpend;
  ahead?: Ahead;
  payday: string;
  next_pay: string;
  day: number;
  now: number;
  cash: number;
  owed: number;
  holds: number;
  holds_n: number;
  bills: number;
  bills_n: number;
  floor: number;
  days_left: number;
  room: number;
  per_day: number;
  usual_spent: number;
  ran_out?: string;
  ran_out_day: number;
  usual_ran_out: number;
  will_run_out?: string;
  usual_pace: number;
  at_usual: number;
  at_allowance: number;
  days_to_next_pay: number;
  past: Line[];
  middle: number[];
  this: Line;
  middle_now: number;
  last_year?: Line;
  last_year_at?: number;
}

const dm = (d: string) => {
  const [y, m, day] = d.split("-").map(Number);
  return new Date(y, m - 1, day).toLocaleDateString("en-MY", { day: "numeric", month: "short" });
};
const addDays = (d: string, n: number) => {
  const [y, m, day] = d.split("-").map(Number);
  const t = new Date(Date.UTC(y, m - 1, day + n));
  return t.toISOString().slice(0, 10);
};
/// The k-th share of sorted values (no averaging, so figures stay whole sen).
const q = (xs: number[], p: number) => xs[Math.floor((xs.length - 1) * p)];

export function ThisPay({ g }: { g: Glance | null }) {
  const [hot, setHot] = useState<string | null>(null);

  // A point is violet once its day rests on rows only Maybank2u has (after some account's last statement).
  const toLine = (l: Line, current?: boolean): PayLine => ({
    id: l.start,
    current,
    pts: l.sen.map((v, x) => ({ x, v, pv: !!g?.confirmed && addDays(l.start, x - 1) > g.confirmed })),
  });
  const band = useMemo(() => {
    if (!g || g.past.length < 3) return [];
    const out: { x: number; lo: number; mid: number; hi: number }[] = [];
    for (let x = 0; ; x++) {
      const vs = g.past.filter((l) => x < l.sen.length).map((l) => l.sen[x]).sort((a, b) => a - b);
      if (vs.length < Math.max(3, g.past.length / 2)) break;
      out.push({ x, lo: q(vs, 0.25), mid: q(vs, 0.5), hi: q(vs, 0.75) });
    }
    return out;
  }, [g]);

  if (!g) return null;
  const k = g.day + 1; // "now" on the chart
  const lines = [...g.past.map((l) => toLine(l)), toLine(g.this, true)];
  const ahead: AheadLine[] = [
    {
      id: "usual",
      label: "At your usual pace",
      color: "var(--muted-foreground)",
      dash: "5 4",
      pts: [
        { x: k, v: g.now },
        { x: g.days_to_next_pay, v: g.at_usual },
      ],
    },
    ...(g.per_day > 0
      ? [
          {
            id: "allowance",
            label: `At ${rm(g.per_day)} a day`,
            color: "var(--positive)",
            dash: "1.5 3.5",
            pts: [
              { x: k, v: g.now },
              { x: g.days_to_next_pay, v: g.at_allowance },
            ],
          },
        ]
      : []),
  ];
  // Cut a past pay that fell far below zero (a one-off) so it doesn't flatten the rest, but never this pay or what's ahead.
  const top = Math.max(...lines.flatMap((l) => l.pts.map((p) => p.v)));
  const floor = Math.min(-Math.round(top * 0.66), ...g.this.sen, g.at_usual, g.at_allowance);
  const lastDay = addDays(g.next_pay, -1);
  const after = g.now - g.holds - g.bills;
  const thisPv = lines[lines.length - 1].pts.some((p) => p.pv);

  return (
    <Section
      className="mb-4"
      title="This pay"
      description={`From payday on ${dm(g.payday)} to the next, expected ${dm(g.next_pay)}. What you have is your cash less what you owe on cards.`}
      action={<PendingKey />}
    >
      {/* The goal first, then the answer to it. */}
      <p className="mb-4 text-[14px] text-foreground">
        The goal: end this pay no lower than it began. On the morning of {dm(g.payday)} {g.floor < 0 ? "you owed" : "you had"}{" "}
        <span className="num">{rm(Math.abs(g.floor))}</span>.
      </p>
      <div className="min-w-0">
        <div className="eyebrow">You can spend</div>
        <div className="num mt-1 font-serif text-[44px] leading-none font-[450]">{rm(g.per_day)}</div>
        <div className="mt-2 text-[13px] text-muted-foreground">
          a day until {dm(lastDay)}, bills aside ({g.days_left} {g.days_left === 1 ? "day" : "days"})
        </div>
        {g.waiting_n > 0 && (
          <div className="mt-1 text-[13px] text-provisional-ink">
            counting {g.waiting_n.toLocaleString()} {g.waiting_n === 1 ? "row" : "rows"} not on a statement yet
          </div>
        )}
        {g.per_day === 0 && (
          <div className="mt-1 text-[13px] text-negative-ink">
            Even spending nothing, you'd reach payday {rm(-g.room)} lower than this one began.
          </div>
        )}
        {g.usual_spent > 0 && (
          <div className="mt-1 text-[13px] text-muted-foreground">
            From this point of a pay you usually spend <span className="num text-foreground">{rm(g.usual_spent)}</span> a day.
          </div>
        )}
      </div>

      {g.spend && <SpentSoFar s={g.spend} day={g.day} waiting={g.waiting_n} />}

      <details className="group mt-3 text-[13px]">
        <summary className="link cursor-pointer select-none list-none">
          <span className="group-open:hidden">How this is worked out ▸</span>
          <span className="hidden group-open:inline">How this is worked out ▾</span>
        </summary>
        <table className="mt-2 w-full max-w-xl text-[13px]">
          <tbody className="[&_td]:py-1 [&_td:last-child]:num [&_td:last-child]:text-right [&_td:last-child]:whitespace-nowrap">
            <tr>
              <td className="text-muted-foreground">
                What you have now <span className="text-faint">(cash {rm(g.cash)}, cards {rm(g.owed)})</span>
              </td>
              <td className={cn(g.now < 0 && "text-negative-ink")}>{have(g.now)}</td>
            </tr>
            <tr>
              <td className="text-muted-foreground">Less card charges still on hold ({g.holds_n})</td>
              <td>{rm(-g.holds)}</td>
            </tr>
            <tr>
              <td className="text-muted-foreground">
                Less bills due before {dm(g.next_pay)} ({g.bills_n})
              </td>
              <td>{rm(-g.bills)}</td>
            </tr>
            <tr className="border-t">
              <td>After those</td>
              <td className={cn(after < 0 && "text-negative-ink")}>{have(after)}</td>
            </tr>
            <tr>
              <td className="text-muted-foreground">Don’t end the pay lower than it began, the morning of {dm(g.payday)}</td>
              <td>{have(g.floor)}</td>
            </tr>
            <tr className="border-t font-medium">
              <td>
                Room to spend, over {g.days_left} {g.days_left === 1 ? "day" : "days"}
              </td>
              <td className={cn(g.room < 0 && "text-negative-ink")}>{g.room < 0 ? `${rm(-g.room)} short` : rm(g.room)}</td>
            </tr>
          </tbody>
        </table>
      </details>

      {/* 2 and 3. When it runs out, then and now */}
      <div className="mt-5 grid grid-cols-1 gap-3 sm:grid-cols-3">
        {g.ran_out ? (
          <Stat label="The money ran out" hint={`day ${g.ran_out_day} of this pay; usually day ${g.usual_ran_out}`}>
            <span className="text-negative-ink">{dm(g.ran_out)}</span>
          </Stat>
        ) : g.will_run_out ? (
          <Stat label="Runs out, at your usual pace" hint={`an estimate; usually day ${g.usual_ran_out} of a pay`}>
            {dm(g.will_run_out)}
          </Stat>
        ) : (
          <Stat label="Runs out" hint={`not before payday at your usual pace; usually day ${g.usual_ran_out}`}>
            After payday
          </Stat>
        )}
        <Stat
          label={`The morning of ${dm(g.next_pay)}`}
          hint={`an estimate, at your usual pace of ${rm(g.usual_pace)} a day, bills in`}
        >
          <span className={cn(g.at_usual < 0 && "text-negative-ink")}>{have(g.at_usual)}</span>
        </Stat>
        <Stat
          label={`Day ${g.day} of the pay`}
          hint={
            <>
              usually {g.middle_now < 0 ? `you owe ${rm(-g.middle_now)}` : rm(g.middle_now)} by day {g.day}
              {g.last_year_at !== undefined && <> · {g.last_year_at < 0 ? `you owed ${rm(-g.last_year_at)}` : rm(g.last_year_at)} a year ago</>}
            </>
          }
        >
          <span className={cn(g.now < 0 && "text-negative-ink")}>{have(g.now)}</span>
        </Stat>
      </div>

      <div className="mt-5">
        <PayLines
          lines={lines}
          band={band}
          fmt={have}
          axis={rmShortOwed}
          hot={hot}
          onHot={setHot}
          floor={floor}
          ahead={ahead}
          usual="Usually"
          height={260}
        />
        <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <span className="w-3.5 border-t-2" style={{ borderColor: thisPv ? "var(--provisional)" : "var(--highlight)", borderTopStyle: thisPv ? "dashed" : "solid" }} />
            This pay
          </span>
          <span className="flex items-center gap-1.5">
            <span className="w-3.5 border-t-2 opacity-30" style={{ borderColor: "var(--foreground)" }} />
            The last {g.past.length} pays
          </span>
          <span className="flex items-center gap-1.5">
            <span className="h-2 w-3.5 rounded-[2px] bg-muted-foreground/20" />
            Their middle half
          </span>
          <span className="flex items-center gap-1.5">
            <span className="w-3.5 border-t-2" style={{ borderColor: "var(--muted-foreground)", borderTopStyle: "dashed" }} />
            Ahead, at your usual pace
          </span>
          {g.per_day > 0 && (
            <span className="flex items-center gap-1.5">
              <span className="w-3.5 border-t-2" style={{ borderColor: "var(--positive)", borderTopStyle: "dotted" }} />
              Ahead, at {rm(g.per_day)} a day
            </span>
          )}
        </div>
      </div>
    </Section>
  );
}

/// "Spent so far this pay": the rows that did Spent (not paying down debt), from payday to the last day seen, on
/// statements only, against the last pay by the same day. Rows only Maybank2u has are a violet line under it.
function SpentSoFar({ s, day, waiting }: { s: PaySpend; day: number; waiting: number }) {
  // Like for like: both pays counting the rows not on a statement yet (the server's `vs`). With none waiting, that is
  // the figure above against the last pay's.
  const d = s.vs;
  const counting = s.wait.sen !== 0 || s.last_wait.sen !== 0;
  const open = `/rows?from=${s.from}&to=${s.to}&flow=expense`;
  return (
    <div className="mt-5 border-t pt-4">
      <div className="eyebrow">Spent so far this pay</div>
      <div className="mt-1 flex flex-wrap items-baseline gap-x-3">
        <Link to={open} className="num font-serif text-[28px] leading-none font-[450] hover:underline">
          {rm(s.conf.sen)}
        </Link>
        {s.last_from && (
          <span className={cn("text-[13px]", counting ? "text-provisional-ink" : "text-muted-foreground")}>
            {counting && "Counting rows not on a statement yet, "}
            {d === 0 ? (counting ? "the same as" : "The same as") : <><span className="num">{rm(Math.abs(d))}</span> {d > 0 ? "more" : "less"} than</>} by day {day} of the last pay
          </span>
        )}
      </div>
      {s.wait.sen !== 0 && (
        <div className="mt-1 text-[13px]">
          <span className="text-provisional-ink">plus</span> <Pending sen={s.wait.sen} /> <span className="text-provisional-ink">not on a statement yet</span>{" "}
          <Link to="/pending" className="link">
            see all {waiting.toLocaleString()} waiting
          </Link>
        </div>
      )}
    </div>
  );
}
