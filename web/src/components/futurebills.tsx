import { useState } from "react";
import { rm } from "../format";
import { ChartTip, niceTicks, rmShort, useWidth } from "./charts";
import { cn } from "@/lib/utils";

// The months to come as stacked bars (internal/bills/future.go): what the running bills will take each month, by
// kind, with each plan and loan stopping after its last slice. As many months as the width fits.

export interface FutureMonth {
  month: string;
  loan: number;
  instalment: number;
  rent: number;
  subscriptions: number;
}
export interface Ending {
  bill: string;
  name: string;
  kind: string;
  amount: number;
  last: string;
}
export interface Future {
  months: FutureMonth[];
  ends: Ending[];
}

type Part = "subscriptions" | "rent" | "instalment" | "loan";
// Bottom up. Plans and loans are paying down debt (brass), rent and subscriptions are spending (blue).
const parts: { k: Part; label: string; color: string; opacity: number }[] = [
  { k: "subscriptions", label: "Subscriptions and bills", color: "var(--flow-expense)", opacity: 0.35 },
  { k: "rent", label: "Rent", color: "var(--flow-expense)", opacity: 0.85 },
  { k: "instalment", label: "Instalment plans", color: "var(--flow-debt)", opacity: 0.45 },
  { k: "loan", label: "Loans", color: "var(--flow-debt)", opacity: 0.9 },
];
const total = (m: FutureMonth) => m.loan + m.instalment + m.rent + m.subscriptions;
const month = (m: string, style: "short" | "long" = "short") =>
  new Date(+m.slice(0, 4), +m.slice(5, 7) - 1, 1).toLocaleDateString("en-MY", { month: style === "long" ? "long" : "short", year: "numeric" });
const letter = (m: string) => new Date(+m.slice(0, 4), +m.slice(5, 7) - 1, 1).toLocaleDateString("en-MY", { month: "narrow" });

/// The next change in what you pay each month, as a sentence: "RM 3,000.00 → RM 2,000.00 a month from March 2028,
/// once the car loan is paid off". `ms` is the months it reads (all of them by default). The Bills page and the
/// Overview both show it, so it is written once, here.
export function NextChange({ f, ms = f.months }: { f: Future; ms?: FutureMonth[] }) {
  const shown = ms.length ? ms[ms.length - 1].month : "";
  const ends = f.ends.filter((e) => e.last <= shown);
  const first = ms[0];
  const lastM = ms[ms.length - 1];
  const finalEnd = f.ends[f.ends.length - 1];
  if (!first || !lastM) return null;
  return (
    <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <span className="num font-serif text-[22px] leading-none">
        {rm(total(first))}
        {total(lastM) !== total(first) && <> → {rm(total(lastM))}</>}
      </span>
      <span className="text-[14px] text-muted-foreground">
        {finalEnd && finalEnd.last < shown
          ? `a month from ${month(ms.find((m) => m.month > finalEnd.last)!.month, "long")}, once ${finalEnd.name} is paid off`
          : ends.length
            ? `a month by ${month(lastM.month, "long")}`
            : "a month, with nothing ending in the months shown"}
      </span>
    </div>
  );
}

export function FutureBills({ f }: { f: Future }) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const pad = { l: 44, r: 4, t: 18, b: 34 };
  const height = 210;
  const fit = Math.max(6, Math.floor((width - pad.l - pad.r) / 13));
  const ms = f.months.slice(0, fit);
  const shown = ms.length ? ms[ms.length - 1].month : "";
  const ends = f.ends.filter((e) => e.last <= shown);
  const later = f.ends.length - ends.length;
  const max = Math.max(1, ...ms.map(total));
  const ticks = niceTicks(0, max, 4);
  if (ticks.length > 1 && ticks[ticks.length - 1] < max) ticks.push(ticks[ticks.length - 1] + ticks[1] - ticks[0]); // a line above the tallest bar
  const top = Math.max(max, ticks[ticks.length - 1]);
  const ih = height - pad.t - pad.b;
  const band = (width - pad.l - pad.r) / Math.max(1, ms.length);
  const y = (v: number) => pad.t + ih - (ih * v) / top;
  const presentParts = parts.filter((p) => ms.some((m) => m[p.k] > 0));

  return (
    <div>
      <NextChange f={f} ms={ms} />

      <div ref={ref} className="relative mt-3" onMouseLeave={() => setHover(null)}>
        {width > 0 && (
          <svg width={width} height={height} className="block">
            {ticks.map((t) => (
              <g key={t}>
                <line x1={pad.l} x2={width - pad.r} y1={y(t)} y2={y(t)} style={{ stroke: "var(--border)" }} />
                <text x={pad.l - 6} y={y(t) + 4} textAnchor="end" className="num fill-muted-foreground text-[11px]">
                  {t ? rmShort(t) : "0"}
                </text>
              </g>
            ))}
            {ms.map((m, i) => {
              let acc = 0;
              const x = pad.l + i * band;
              const ended = ends.filter((e) => e.last === m.month);
              return (
                <g key={m.month} style={{ opacity: hover !== null && hover !== i ? 0.5 : 1 }}>
                  {parts.map((p) => {
                    if (!m[p.k]) return null;
                    const y0 = y(acc);
                    acc += m[p.k];
                    return <rect key={p.k} x={x + 1} width={Math.max(1, band - 2)} y={y(acc)} height={y0 - y(acc)} style={{ fill: p.color, fillOpacity: p.opacity }} />;
                  })}
                  {ended.length > 0 && (
                    <line x1={x + band} x2={x + band} y1={y(total(m)) - 3} y2={y(total(m)) - 13} strokeWidth={1.25} style={{ stroke: "var(--muted-foreground)" }} />
                  )}
                  {(m.month.endsWith("-01") || (i === 0 && !ms.slice(1, 3).some((n) => n.month.endsWith("-01")))) && (
                    <text x={x + 1} y={height - 6} className="num fill-foreground text-[11px]">
                      {m.month.slice(0, 4)}
                    </text>
                  )}
                  {band >= 11 && (
                    <text x={x + band / 2} y={height - pad.b + 14} textAnchor="middle" className="fill-muted-foreground text-[10px]">
                      {letter(m.month)}
                    </text>
                  )}
                  <rect x={x} y={0} width={band} height={height} fill="transparent" onMouseEnter={() => setHover(i)} onClick={() => setHover(hover === i ? null : i)} />
                </g>
              );
            })}
          </svg>
        )}
        {hover !== null && ms[hover] && (
          <ChartTip x={pad.l + hover * band + band / 2} width={width}>
            <div className="mb-1 flex items-baseline justify-between gap-3">
              <span className="font-medium">{month(ms[hover].month, "long")}</span>
              <span className="num">{rm(total(ms[hover]))}</span>
            </div>
            {[...parts].reverse().map((p) =>
              ms[hover][p.k] ? (
                <div key={p.k} className="flex items-center justify-between gap-3 py-px">
                  <span className="flex min-w-0 items-center gap-2 truncate text-muted-foreground">
                    <span className="size-2 rounded-[2px]" style={{ background: p.color, opacity: p.opacity }} />
                    {p.label}
                  </span>
                  <span className="num shrink-0 whitespace-nowrap">{rm(ms[hover][p.k])}</span>
                </div>
              ) : null,
            )}
            {ends.filter((e) => e.last === ms[hover].month).map((e) => (
              <div key={e.bill} className="mt-1 text-[11.5px] text-muted-foreground">
                Last payment of {e.name}
              </div>
            ))}
          </ChartTip>
        )}
      </div>

      <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-muted-foreground">
        {[...presentParts].reverse().map((p) => (
          <span key={p.k} className="inline-flex items-center gap-1.5">
            <span className="size-2.5 rounded-[3px]" style={{ background: p.color, opacity: p.opacity }} />
            {p.label}
          </span>
        ))}
      </div>

      {ends.length > 0 && (
        <div className="mt-4 divide-y border-t text-[13px]">
          {ends.map((e) => (
            <div key={e.bill} className="flex items-baseline justify-between gap-3 py-2">
              <span className="min-w-0">
                <span className="text-muted-foreground">Last payment {month(e.last)}</span> · <span className={cn("font-medium")}>{e.name}</span>
              </span>
              <span className="num shrink-0 text-muted-foreground">− {rm(e.amount)} a month after</span>
            </div>
          ))}
          {later > 0 && (
            <div className="py-2 text-muted-foreground">
              {later} more end{later === 1 ? "s" : ""} after {month(shown)}, past what fits here.
            </div>
          )}
        </div>
      )}
    </div>
  );
}
