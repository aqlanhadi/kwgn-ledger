import { useEffect, useMemo, useState } from "react";
import { api } from "../api";
import { have, rm, shortDate } from "../format";
import { PayLines, rmShortOwed, type PayLine } from "../components/charts";
import { PendingKey, Section, Stat } from "../components/kit";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { cn } from "@/lib/utils";

// "How fast each pay goes" (internal/cycles): one line per pay from the day the salary landed to the day before the
// next, so a salary on the 23rd and one on the 29th both start at day 0. The line is the salary, less what was spent
// and paid on bills and debt, plus anything else earned; moving money between your own accounts doesn't count, and
// card spending counts on the day of the charge. Checks section 7 ties the cycles to the rows.

interface Day {
  day: number;
  bills: number;
  spent: number;
  earned: number;
  other: number;
}
interface Cycle {
  start: string;
  end?: string;
  days: number;
  salary: number;
  payer: string;
  rows: number;
  moves: Day[];
  pending: Day[];
  open?: boolean;
  salary_pending?: boolean;
}

interface Shaped {
  c: Cycle;
  pts: { x: number; v: number; pv: boolean }[]; // sen left
  bills: number;
  spent: number;
  earned: number;
  other: number;
  left: number;
  ranOut: number | null; // the day the money left first went below zero
  pending: boolean;
}

function shape(c: Cycle): Shaped {
  const by = new Map<number, { d: number; pv: boolean }>();
  let bills = 0,
    spent = 0,
    earned = 0,
    other = 0;
  for (const [ds, pv] of [
    [c.moves, false],
    [c.pending, true],
  ] as const) {
    for (const d of ds) {
      const x = by.get(d.day) ?? { d: 0, pv: false };
      x.d += d.earned - d.bills - d.spent + d.other;
      x.pv = x.pv || pv;
      by.set(d.day, x);
      bills += d.bills;
      spent += d.spent;
      earned += d.earned;
      other += d.other;
    }
  }
  let v = c.salary;
  let pv = !!c.salary_pending;
  let ranOut: number | null = null;
  const pts = [{ x: 0, v, pv }];
  for (let d = 0; d < c.days; d++) {
    const m = by.get(d);
    if (m) {
      v += m.d;
      pv = pv || m.pv;
    }
    if (v < 0 && ranOut === null) ranOut = d;
    pts.push({ x: d + 1, v, pv });
  }
  return { c, pts, bills, spent, earned, other, left: v, ranOut, pending: pv || c.pending.length > 0 };
}

/// The k-th share of sorted values (no averaging, so figures stay whole sen).
const q = (xs: number[], p: number) => xs[Math.floor((xs.length - 1) * p)];

export function PayCycles() {
  const [cs, setCs] = useState<Cycle[] | null>(null);
  const [seen, setSeen] = useState({ seen: "", today: "" });
  const [span, setSpan] = useState("12");
  const [unit, setUnit] = useState<"rm" | "pct">("rm");
  const [hot, setHot] = useState<string | null>(null);
  useEffect(() => {
    api
      .get<{ cycles: Cycle[]; seen: string; today: string }>("/api/cycles")
      .then((d) => {
        setCs(d.cycles);
        setSeen({ seen: d.seen, today: d.today });
      })
      .catch(() => setCs([]));
  }, []);

  const all = useMemo(() => (cs ?? []).map(shape), [cs]);
  const open = all.find((s) => s.c.open);
  const done = all.filter((s) => !s.c.open);
  const shown = span === "all" ? done : done.slice(-Number(span));

  // In percent of the salary that began each pay.
  const val = (s: Shaped, v: number) => (unit === "pct" ? Math.round((v * 100) / s.c.salary) : v);
  const fmt = (v: number) => (unit === "pct" ? `${v}%` : have(v));
  const axis = (v: number) => (unit === "pct" ? `${v}%` : rmShortOwed(v));

  const band = useMemo(() => {
    if (shown.length < 3) return [];
    const maxX = Math.max(...shown.map((s) => s.c.days));
    const out: { x: number; lo: number; mid: number; hi: number }[] = [];
    for (let x = 0; x <= maxX; x++) {
      const vs = shown
        .filter((s) => s.c.days >= x)
        .map((s) => val(s, s.pts[x].v))
        .sort((a, b) => a - b);
      if (vs.length < 3) break;
      out.push({ x, lo: q(vs, 0.25), mid: q(vs, 0.5), hi: q(vs, 0.75) });
    }
    return out;
  }, [shown, unit]);

  if (!cs || !all.length) return null;

  const lines: PayLine[] = [...shown, ...(open ? [open] : [])].map((s) => ({
    id: s.c.start,
    current: s.c.open,
    pts: s.pts.map((p) => ({ ...p, v: val(s, p.v) })),
  }));
  // The floor: a pay that went far below zero (a one-off) would flatten every other line, so the chart stops at
  // two-thirds of a pay below zero and says so.
  const top = Math.max(...lines.flatMap((l) => l.pts.map((p) => p.v)));
  const floor = -Math.round(top * 0.66);
  const cut = shown.filter((s) => val(s, Math.min(...s.pts.map((p) => p.v))) < floor);

  const today = open ? open.c.days - 1 : 0;
  const usualToday = open ? band.find((b) => b.x === today + 1) : undefined;
  const ran = shown.filter((s) => s.ranOut !== null);
  const ranDays = ran.map((s) => s.ranOut!).sort((a, b) => a - b);
  const billsMid = q(shown.map((s) => s.bills).sort((a, b) => a - b), 0.5) ?? 0;
  const leftMid = q(shown.map((s) => s.left).sort((a, b) => a - b), 0.5) ?? 0;
  const anyPending = all.some((s) => s.pending);
  const nowLeft = open ? open.pts[open.pts.length - 1] : undefined;

  return (
    <Section
      className="mt-4"
      title="How fast each pay goes"
      description="Each line is one pay, from the day the salary landed to the next payday. It drops as you spend and pay bills, and rises with any other money in. Moving money between your own accounts doesn't count, and card spending counts on the day you used the card, not when you paid the bill."
      action={
        <div className="flex flex-wrap items-center gap-2">
          <ToggleGroup type="single" variant="outline" size="sm" value={unit} onValueChange={(v) => v && setUnit(v as "rm" | "pct")}>
            <ToggleGroupItem value="rm" className="px-3 text-[12px]">
              RM
            </ToggleGroupItem>
            <ToggleGroupItem value="pct" className="px-3 text-[12px]">
              % of pay
            </ToggleGroupItem>
          </ToggleGroup>
          <ToggleGroup type="single" variant="outline" size="sm" value={span} onValueChange={(v) => v && setSpan(v)}>
            {[
              ["6", "Last 6"],
              ["12", "Last 12"],
              ["all", "All"],
            ].map(([v, l]) => (
              <ToggleGroupItem key={v} value={v} className="px-3 text-[12px]">
                {l}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </div>
      }
    >
      <div className="mb-4 grid grid-cols-2 gap-3 xl:grid-cols-4">
        <Stat
          label={open ? `This pay, day ${today}` : "This pay"}
          hint={
            open
              ? `${rm(open.c.salary)} landed ${shortDate(open.c.start)}`
              : "no payday since the last one shown"
          }
        >
          {nowLeft ? <span className={cn(nowLeft.pv && "text-provisional-ink", !nowLeft.pv && nowLeft.v < 0 && "text-negative-ink")}>{fmt(val(open!, nowLeft.v))}</span> : "—"}
        </Stat>
        <Stat label={open ? `Usually left by day ${today}` : "Usually left at the end"} hint={`the middle of your last ${shown.length} pays`}>
          {usualToday ? fmt(usualToday.mid) : have(leftMid)}
        </Stat>
        <Stat
          label="Ran out before the next pay"
          hint={ran.length ? `around day ${q(ranDays, 0.5)} (day ${ranDays[0]}–${ranDays[ranDays.length - 1]})` : "every pay lasted to the next"}
        >
          <span className={cn(ran.length > 0 && "text-warning-ink")}>
            {ran.length} of {shown.length}
          </span>
        </Stat>
        <Stat label="Bills each pay" hint={`usually; ${Math.round((billsMid * 100) / (q(shown.map((s) => s.c.salary).sort((a, b) => a - b), 0.5) || 1))}% of the salary`}>
          {rm(billsMid)}
        </Stat>
      </div>

      <PayLines lines={lines} band={band} fmt={fmt} axis={axis} hot={hot} onHot={setHot} floor={floor} />

      <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px] text-muted-foreground">
        {open && (
          <span className="inline-flex items-center gap-1.5">
            <span className="h-0.5 w-4 rounded bg-highlight" /> this pay
          </span>
        )}
        <span className="inline-flex items-center gap-1.5">
          <span className="h-0.5 w-4 rounded bg-foreground/30" /> earlier pays
        </span>
        {band.length > 0 && (
          <span className="inline-flex items-center gap-1.5">
            <span className="h-2.5 w-4 rounded-[3px] bg-muted-foreground/20" /> the usual range (middle half)
          </span>
        )}
        {anyPending && <PendingKey />}
      </div>
      {open && seen.seen < seen.today && (
        <p className="mt-2 text-[12px] text-muted-foreground">
          This pay stops at {shortDate(seen.seen)}, the last day anything was read. Open Maybank2u with the extension on to bring it up to
          date.
        </p>
      )}
      {cut.length > 0 && (
        <p className="mt-2 text-[12px] text-muted-foreground">
          {cut.map((s, i) => (
            <span key={s.c.start}>
              {i > 0 && "; "}the pay of {shortDate(s.c.start)} went down to{" "}
              <span className="num text-negative-ink">{fmt(val(s, Math.min(...s.pts.map((p) => p.v))))}</span>
            </span>
          ))}
          , below the bottom of the chart.
        </p>
      )}

      <div className="-mx-5 -mb-4 mt-4 border-t">
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead className="pl-5">Payday</TableHead>
              <TableHead className="text-right">Salary</TableHead>
              <TableHead className="text-right max-sm:hidden">Bills</TableHead>
              <TableHead className="text-right max-sm:hidden">Everything else</TableHead>
              <TableHead className="text-right max-md:hidden">Other money in</TableHead>
              <TableHead className="pr-5 text-right">Left at the end</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {[...(open ? [open] : []), ...[...shown].reverse()].map((s) => (
              <TableRow
                key={s.c.start}
                className={cn("cursor-default", hot === s.c.start && "bg-muted/60")}
                onMouseEnter={() => setHot(s.c.start)}
                onMouseLeave={() => setHot(null)}
                onClick={() => setHot(hot === s.c.start ? null : s.c.start)}
              >
                <TableCell className="pl-5">
                  <div className={cn(s.c.salary_pending && "text-provisional-ink")}>{shortDate(s.c.start)}</div>
                  <div className="text-[11.5px] text-muted-foreground">
                    {s.c.open ? `day ${s.c.days - 1} so far` : `${s.c.days} days`} · {s.c.payer}
                  </div>
                </TableCell>
                <TableCell className={cn("num text-right", s.c.salary_pending && "text-provisional-ink")}>{rm(s.c.salary)}</TableCell>
                <TableCell className="num text-right max-sm:hidden">{rm(s.bills)}</TableCell>
                <TableCell className="num text-right max-sm:hidden">{rm(s.spent)}</TableCell>
                <TableCell className="num text-right text-muted-foreground max-md:hidden">{s.earned + s.other ? rm(s.earned + s.other) : "—"}</TableCell>
                <TableCell className="pr-5 text-right">
                  <div className={cn("num", s.pending ? "text-provisional-ink" : s.left < 0 && "text-negative-ink")}>
                    {have(s.left)}
                  </div>
                  <div className="text-[11.5px] text-muted-foreground">
                    {s.c.open ? "so far" : s.ranOut !== null ? <span className="text-warning-ink">ran out on day {s.ranOut}</span> : "lasted"}
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </Section>
  );
}
