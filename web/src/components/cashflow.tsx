import { useState } from "react";
import { flowWords, monthName } from "../format";
import { ChartTip, niceTicks, rmShort, rmShortOwed, TipRow, useWidth } from "./charts";
import { Money, Pending, PendingKey, Section } from "./kit";
import { Link } from "../router";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { cn } from "@/lib/utils";

// "Cash flow" (internal/cashflow): the money that came into and went out of your bank accounts each month, and the
// cash they held at each month's end. Cards and Touch 'n Go are outside it: paying a card bill is money out here.
// Checks section 12 ties each month's start + in − out to its statements' closing balances.

export interface CashParts {
  earned: number;
  from_own: number;
  other_in: number;
  spent: number;
  card_bills: number;
  loans: number;
  to_own: number;
  unknown: number;
  between: number;
}
export interface CashMonth {
  month: string;
  start: number;
  end: number;
  parts: CashParts;
  waiting: CashParts;
  seen: boolean;
  in: number;
  out: number;
  net: number;
  owed: number;
  position: number;
  owed_seen: boolean;
}

type Key = Exclude<keyof CashParts, "between">;
const IN: { k: Key; short: string; label: string; color: string }[] = [
  { k: "earned", short: flowWords.income, label: flowWords.income, color: "var(--flow-income)" },
  { k: "from_own", short: "From own accounts", label: "From your own accounts", color: "var(--flow-internal)" },
  { k: "other_in", short: "Refunds, other", label: "Refunds and other", color: "color-mix(in oklab, var(--flow-income) 45%, transparent)" },
];
const OUT: { k: Key; short: string; label: string; color: string }[] = [
  { k: "spent", short: flowWords.expense, label: flowWords.expense, color: "var(--flow-expense)" },
  { k: "card_bills", short: "Debt: cards", label: `${flowWords.debt_service}: cards`, color: "var(--flow-debt)" },
  { k: "loans", short: "Debt: loans", label: `${flowWords.debt_service}: loans`, color: "color-mix(in oklab, var(--flow-debt) 55%, transparent)" },
  { k: "to_own", short: "Moved: own accounts", label: `${flowWords.internal}: accounts`, color: "var(--flow-internal)" },
  { k: "unknown", short: flowWords.unknown, label: flowWords.unknown, color: "var(--flow-unknown)" },
];
const sumIn = (p: CashParts) => p.earned + p.from_own + p.other_in;
const sumOut = (p: CashParts) => p.spent + p.card_bills + p.loans + p.to_own + p.unknown;

export function CashFlow({ months }: { months: CashMonth[] }) {
  const [range, setRange] = useState<"12" | "36" | "all">("12");
  if (!months.length) return null;
  const shown = range === "all" ? months : months.slice(-Number(range));
  const anySeen = shown.some((m) => m.seen || sumIn(m.waiting) || sumOut(m.waiting));
  return (
    <Section
      className="mt-4"
      title="Cash flow"
      description="Money into and out of your bank accounts each month. Paying a card bill is money out; cards and Touch 'n Go aside."
      action={
        <ToggleGroup type="single" variant="outline" size="sm" value={range} onValueChange={(v) => v && setRange(v as typeof range)}>
          <ToggleGroupItem value="12" className="px-3 text-[12px]">12 months</ToggleGroupItem>
          <ToggleGroupItem value="36" className="px-3 text-[12px]">3 years</ToggleGroupItem>
          <ToggleGroupItem value="all" className="px-3 text-[12px]">All</ToggleGroupItem>
        </ToggleGroup>
      }
    >
      <div className="mb-2 flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-muted-foreground">
        {[...IN, ...OUT].map((p) => (
          <span key={p.k} className="flex items-center gap-1.5">
            <span className="size-2 rounded-[2px]" style={{ background: p.color }} /> {p.label}
          </span>
        ))}
        {anySeen && <PendingKey />}
      </div>
      <CashBars data={shown} />

      {/* The net position: card debt isn't money you have, so take what you owe on cards off the cash. */}
      <div className="mt-5 flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <div className="eyebrow">At each month's end</div>
        <div className="flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <span className="w-3.5 border-t-2 border-foreground" /> Cash
          </span>
          <span className="flex items-center gap-1.5">
            <span className="w-3.5 border-t-2" style={{ borderColor: "var(--highlight)" }} /> If you paid off your cards
          </span>
        </div>
      </div>
      <PositionLines data={shown} />
      <p className="mt-1 text-[12px] text-muted-foreground">Loans aren't taken off: no statement prints what's left on them.</p>

      <div className="-mx-5 mt-4 border-t">
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead className="pl-5">Month</TableHead>
              <TableHead className="text-right max-sm:hidden">Cash at the start</TableHead>
              <TableHead className="text-right">Came in</TableHead>
              <TableHead className="text-right">Went out</TableHead>
              <TableHead className="text-right max-md:hidden">Cash at the end</TableHead>
              <TableHead className="text-right max-lg:hidden">Owed on cards</TableHead>
              <TableHead className="pr-5 text-right">If you paid off your cards</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {[...shown].reverse().map((m) => (
              <TableRow key={m.month}>
                <TableCell className="pl-5">
                  <Link to={`/rows?month=${m.month}`} className="link">
                    {monthName(m.month)}
                  </Link>
                </TableCell>
                <TableCell className="text-right text-muted-foreground max-sm:hidden">
                  <Money sen={m.start} plain />
                </TableCell>
                <TableCell className="text-right">
                  <Figure confirmed={sumIn(m.parts)} waiting={sumIn(m.waiting)} />
                </TableCell>
                <TableCell className="text-right">
                  <Figure confirmed={sumOut(m.parts)} waiting={sumOut(m.waiting)} />
                </TableCell>
                <TableCell className="text-right max-md:hidden">
                  <End sen={m.end} seen={m.seen} />
                </TableCell>
                <TableCell className="text-right text-muted-foreground max-lg:hidden">
                  <End sen={m.owed} seen={m.owed_seen} muted />
                </TableCell>
                <TableCell className="pr-5 text-right">
                  <End sen={m.position} seen={m.seen || m.owed_seen} owing />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </Section>
  );
}

/// A month-end figure: violet when it leans on Maybank2u, red when below zero.
function End({ sen, seen, muted, owing }: { sen: number; seen: boolean; muted?: boolean; owing?: boolean }) {
  if (seen) return <Pending sen={sen} owing={owing} className="text-[14px]" />;
  return <Money sen={sen} plain owing={owing} className={cn(!muted && sen < 0 && "text-negative-ink")} />;
}

/// A statement figure with what Maybank2u adds beside it; a month only Maybank2u has is all violet.
function Figure({ confirmed, waiting }: { confirmed: number; waiting: number }) {
  if (!confirmed && waiting) return <Pending sen={waiting} />;
  return (
    <>
      <Money sen={confirmed} plain />
      {waiting ? <Pending sen={waiting} plus className="block text-[12px]" /> : null}
    </>
  );
}

/// Money in stacked above the line, money out below it, by kind; what only Maybank2u lists striped violet on the end of
/// each stack.
function CashBars({ data, height = 260 }: { data: CashMonth[]; height?: number }) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const pad = { l: 52, r: 8, t: 10, b: 24 };
  const w = Math.max(0, width - pad.l - pad.r);
  const h = height - pad.t - pad.b;
  const max = Math.max(1, ...data.map((m) => m.in));
  const min = Math.min(0, ...data.map((m) => -m.out));
  const span = max - min || 1;
  const y = (v: number) => pad.t + ((max - v) / span) * h;
  const band = data.length ? w / data.length : 0;
  const bar = Math.max(2, Math.min(22, band * 0.56));
  const ticks = niceTicks(min, max, 5);
  const every = Math.max(1, Math.ceil(data.length / Math.max(1, Math.floor(w / 46))));
  const cx = (i: number) => pad.l + band * i + band / 2;
  const hm = hover !== null ? data[hover] : null;

  return (
    <div ref={ref} className="relative w-full select-none" style={{ height }}>
      {width > 0 && (
        <svg width={width} height={height} className="block" onMouseLeave={() => setHover(null)}>
          <defs>
            <pattern id="cf-stripes" patternUnits="userSpaceOnUse" width="5" height="5" patternTransform="rotate(45)">
              <rect width="5" height="5" fill="color-mix(in oklab, var(--provisional) 35%, transparent)" />
              <rect width="2" height="5" fill="var(--provisional)" />
            </pattern>
          </defs>
          {ticks.map((t) => (
            <g key={t}>
              <line x1={pad.l} x2={width - pad.r} y1={y(t)} y2={y(t)} stroke="var(--border)" strokeDasharray={t === 0 ? undefined : "2 3"} />
              <text x={pad.l - 8} y={y(t)} dy="0.32em" textAnchor="end" className="num fill-muted-foreground text-[10.5px]">
                {rmShort(t)}
              </text>
            </g>
          ))}
          {data.map((m, i) => {
            const on = hover === i;
            const dim = hover !== null && !on;
            const x = cx(i) - bar / 2;
            // Stack up from 0 for money in, down from 0 for money out; the waiting share last, striped.
            let up = 0;
            let down = 0;
            const segs: { y0: number; y1: number; fill: string; key: string }[] = [];
            for (const p of IN) {
              const v = m.parts[p.k];
              if (v > 0) segs.push({ y0: y(up + v), y1: y(up), fill: p.color, key: "i" + p.k }), (up += v);
            }
            const wi = sumIn(m.waiting);
            if (wi > 0) segs.push({ y0: y(up + wi), y1: y(up), fill: "url(#cf-stripes)", key: "iw" }), (up += wi);
            for (const p of OUT) {
              const v = m.parts[p.k];
              if (v > 0) segs.push({ y0: y(-down), y1: y(-down - v), fill: p.color, key: "o" + p.k }), (down += v);
            }
            const wo = sumOut(m.waiting);
            if (wo > 0) segs.push({ y0: y(-down), y1: y(-down - wo), fill: "url(#cf-stripes)", key: "ow" }), (down += wo);
            return (
              <g key={m.month} opacity={dim ? 0.45 : 1}>
                <rect x={pad.l + band * i} y={pad.t} width={band} height={h} fill={on ? "var(--muted)" : "transparent"} />
                {segs.map((s) => (
                  <rect key={s.key} x={x} y={s.y0} width={bar} height={Math.max(0, s.y1 - s.y0)} fill={s.fill} />
                ))}
                {(i % every === 0 || i === data.length - 1) && (data.length - 1 - i >= every / 2 || i === data.length - 1) && (
                  <text x={cx(i)} y={height - 6} textAnchor="middle" className="fill-muted-foreground text-[10.5px]">
                    {tickMonth(m.month, i === 0)}
                  </text>
                )}
              </g>
            );
          })}
          {data.map((m, i) => (
            <rect key={m.month} x={pad.l + band * i} y={0} width={band} height={height} fill="transparent" onMouseEnter={() => setHover(i)} />
          ))}
        </svg>
      )}
      {hm && hover !== null && (
        <ChartTip x={cx(hover)} width={width}>
          <div className="mb-1.5 font-medium">{monthName(hm.month)}</div>
          <TipRow color="transparent" label="Cash at the start" sen={hm.start} />
          <Parts parts={hm.parts} />
          {(sumIn(hm.waiting) > 0 || sumOut(hm.waiting) > 0) && (
            <>
              <div className="mt-1.5 text-[11.5px] text-provisional-ink">Not on a statement yet</div>
              <Parts parts={hm.waiting} pending />
            </>
          )}
          {hm.parts.between + hm.waiting.between !== 0 && (
            <TipRow color="var(--flow-internal)" label="Between your accounts, in transit" sen={hm.parts.between + hm.waiting.between} />
          )}
          <div className="mt-1.5 border-t pt-1.5">
            <TipRow ring pending={hm.seen} label="Cash at the end" sen={hm.end} />
          </div>
        </ChartTip>
      )}
    </div>
  );
}

/// Cash and the net position at each month's end, on their own scale; violet and dashed where they lean on Maybank2u.
function PositionLines({ data, height = 170 }: { data: CashMonth[]; height?: number }) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const pad = { l: 78, r: 8, t: 10, b: 24 };
  const w = Math.max(0, width - pad.l - pad.r);
  const h = height - pad.t - pad.b;
  const vals = data.flatMap((m) => [m.end, m.position]);
  const max = Math.max(0, ...vals);
  const min = Math.min(0, ...vals);
  const span = max - min || 1;
  const y = (v: number) => pad.t + ((max - v) / span) * h;
  const band = data.length ? w / data.length : 0;
  const cx = (i: number) => pad.l + band * i + band / 2;
  const ticks = niceTicks(min, max, 4);
  const every = Math.max(1, Math.ceil(data.length / Math.max(1, Math.floor(w / 46))));
  const hm = hover !== null ? data[hover] : null;

  const line = (key: "end" | "position", seenOf: (m: CashMonth) => boolean, color: string) => {
    const pts = data.map((m, i) => ({ x: cx(i), y: y(m[key]), seen: seenOf(m) }));
    const d = (ps: typeof pts) => ps.map((p, i) => `${i ? "L" : "M"}${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(" ");
    const firstSeen = pts.findIndex((p) => p.seen);
    const solid = firstSeen < 0 ? pts : pts.slice(0, firstSeen);
    const seen = firstSeen < 0 ? [] : pts.slice(Math.max(0, firstSeen - 1));
    return (
      <g key={key}>
        {solid.length > 1 && <path d={d(solid)} fill="none" stroke={color} strokeWidth={1.75} strokeLinejoin="round" />}
        {seen.length > 1 && <path d={d(seen)} fill="none" stroke="var(--provisional)" strokeWidth={1.75} strokeDasharray="4 3" strokeLinejoin="round" />}
        {pts.map((p, i) => (
          <circle key={i} cx={p.x} cy={p.y} r={band > 14 ? 2.5 : 1.5} fill="var(--card)" stroke={p.seen ? "var(--provisional)" : color} strokeWidth={1.5} />
        ))}
      </g>
    );
  };

  return (
    <div ref={ref} className="relative mt-1 w-full select-none" style={{ height }}>
      {width > 0 && (
        <svg width={width} height={height} className="block" onMouseLeave={() => setHover(null)}>
          {ticks.map((t) => (
            <g key={t}>
              <line x1={pad.l} x2={width - pad.r} y1={y(t)} y2={y(t)} stroke="var(--border)" strokeDasharray={t === 0 ? undefined : "2 3"} />
              <text x={pad.l - 8} y={y(t)} dy="0.32em" textAnchor="end" className="num fill-muted-foreground text-[10.5px]">
                {rmShortOwed(t)}
              </text>
            </g>
          ))}
          {hover !== null && <rect x={pad.l + band * hover} y={pad.t} width={band} height={h} fill="var(--muted)" />}
          {line("end", (m) => m.seen, "var(--foreground)")}
          {line("position", (m) => m.seen || m.owed_seen, "var(--highlight)")}
          {data.map(
            (m, i) =>
              (i % every === 0 || i === data.length - 1) &&
              (data.length - 1 - i >= every / 2 || i === data.length - 1) && (
                <text key={m.month} x={cx(i)} y={height - 6} textAnchor="middle" className="fill-muted-foreground text-[10.5px]">
                  {tickMonth(m.month, i === 0)}
                </text>
              ),
          )}
          {data.map((m, i) => (
            <rect key={m.month} x={pad.l + band * i} y={0} width={band} height={height} fill="transparent" onMouseEnter={() => setHover(i)} />
          ))}
        </svg>
      )}
      {hm && hover !== null && (
        <ChartTip x={cx(hover)} width={width} tipW={300}>
          <div className="mb-1.5 font-medium">End of {monthName(hm.month)}</div>
          <TipRow color="var(--foreground)" pending={hm.seen} label="Cash" sen={hm.end} />
          <TipRow color="var(--muted-foreground)" pending={hm.owed_seen} label="Less owed on cards" sen={-hm.owed} />
          <div className="mt-1.5 border-t pt-1.5">
            <TipRow color="var(--highlight)" pending={hm.seen || hm.owed_seen} label="If you paid off your cards" sen={hm.position} owing />
          </div>
        </ChartTip>
      )}
    </div>
  );
}

function Parts({ parts, pending }: { parts: CashParts; pending?: boolean }) {
  const ins = IN.filter((p) => parts[p.k]);
  const outs = OUT.filter((p) => parts[p.k]);
  const head = (t: string) => <div className={cn("mt-1 text-[11px] uppercase tracking-wide", pending ? "text-provisional-ink" : "text-faint")}>{t}</div>;
  return (
    <>
      {ins.length > 0 && head("Came in")}
      {ins.map((p) => (
        <TipRow key={p.k} color={p.color} pending={pending} label={p.short} sen={parts[p.k]} />
      ))}
      {outs.length > 0 && head("Went out")}
      {outs.map((p) => (
        <TipRow key={p.k} color={p.color} pending={pending} label={p.short} sen={parts[p.k]} />
      ))}
    </>
  );
}

function tickMonth(m: string, first: boolean): string {
  const [yy, mm] = m.split("-").map(Number);
  const d = new Date(yy, mm - 1, 1);
  return mm === 1 || first ? d.toLocaleDateString("en-MY", { month: "short", year: "2-digit" }) : d.toLocaleDateString("en-MY", { month: "short" });
}
