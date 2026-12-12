import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { flowWords, have, monthName, rm } from "../format";
import { cn } from "@/lib/utils";

// Small hand-drawn SVG charts. Amounts arrive in sen and only ever become pixels here; nothing is rounded before it
// is drawn, and every label is formatted from the exact figure.

/// The width of an element, kept current as the layout changes.
export function useWidth<T extends HTMLElement>(): [React.RefObject<T | null>, number] {
  const ref = useRef<T>(null);
  const [w, setW] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setW(Math.floor(e.contentRect.width)));
    ro.observe(el);
    setW(Math.floor(el.getBoundingClientRect().width));
    return () => ro.disconnect();
  }, []);
  return [ref, w];
}

/// RM in thousands for axes: "RM 12k", "RM 1.2k", "RM 800".
export function rmShort(sen: number): string {
  const v = Math.abs(sen) / 100;
  const s = sen < 0 ? "−" : "";
  if (v >= 100_000) return `${s}RM ${Math.round(v / 1000)}k`;
  if (v >= 1000) return `${s}RM ${(Math.round(v / 100) / 10).toString()}k`;
  return `${s}RM ${Math.round(v)}`;
}

/// Axis labels for what you have: below zero the value is money owed, "RM 2k owed" (04-UX §3, rule 10).
export function rmShortOwed(sen: number): string {
  return sen < 0 ? `${rmShort(-sen)} owed` : rmShort(sen);
}

/// A tiny line of the last months, the latest point marked. Values in sen.
export function Sparkline({
  values,
  color = "var(--foreground)",
  width = 84,
  height = 28,
  className,
}: {
  values: number[];
  color?: string;
  width?: number;
  height?: number;
  className?: string;
}) {
  if (values.length < 2) return null;
  const min = Math.min(...values, 0);
  const max = Math.max(...values, 1);
  const x = (i: number) => 2 + (i * (width - 4)) / (values.length - 1);
  const y = (v: number) => height - 3 - ((v - min) / (max - min || 1)) * (height - 6);
  const d = values.map((v, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join(" ");
  const last = values.length - 1;
  return (
    <svg width={width} height={height} className={cn("overflow-visible", className)} aria-hidden>
      {min < 0 && <line x1={0} x2={width} y1={y(0)} y2={y(0)} stroke="var(--border)" strokeDasharray="2 2" />}
      <path d={d} fill="none" stroke={color} strokeWidth={1.5} strokeLinejoin="round" strokeLinecap="round" />
      <circle cx={x(last)} cy={y(values[last])} r={2.5} fill={color} />
    </svg>
  );
}

export interface MonthPoint {
  month: string;
  income: number;
  spending: number;
  internal: number;
  debt: number;
  unknown: number;
  net: number;
  /// The statements reach the month's last day (decided in Go, internal/web/coverage.go).
  complete?: boolean;
}

/// What Maybank2u listed for a month that no statement holds yet: drawn striped violet on top of the month's bars.
export interface PendingPoint {
  income: number;
  spending: number;
  net: number;
}

/// Earned against spent, month by month, with what the month left you as a dot. Hover a month for its figures;
/// click it to open it.
export function MonthBars({
  data,
  pending = {},
  onPick,
  height = 240,
}: {
  data: MonthPoint[];
  pending?: Record<string, PendingPoint>;
  onPick?: (month: string) => void;
  height?: number;
}) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const pad = { l: 52, r: 8, t: 10, b: 24 };
  const w = Math.max(0, width - pad.l - pad.r);
  const h = height - pad.t - pad.b;
  const pv = (m: string) => pending[m] ?? { income: 0, spending: 0, net: 0 };
  const max = Math.max(1, ...data.flatMap((m) => [m.income + pv(m.month).income, m.spending + pv(m.month).spending, m.net + pv(m.month).net]));
  const min = Math.min(0, ...data.map((m) => m.net + pv(m.month).net));
  const span = max - min;
  const y = (v: number) => pad.t + ((max - v) / span) * h;
  const band = data.length ? w / data.length : 0;
  const bar = Math.max(1.5, Math.min(14, band * 0.32));
  const ticks = niceTicks(min, max, 4);
  const every = Math.max(1, Math.ceil(data.length / Math.max(1, Math.floor(w / 46))));
  const hm = hover !== null ? data[hover] : null;

  return (
    <div ref={ref} className="relative w-full select-none" style={{ height }}>
      {width > 0 && (
        <svg width={width} height={height} className="block" onMouseLeave={() => setHover(null)}>
          <defs>
            <pattern id="pv-stripes" patternUnits="userSpaceOnUse" width="5" height="5" patternTransform="rotate(45)">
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
            const cx = pad.l + band * i + band / 2;
            const p = pv(m.month);
            const net = m.net + p.net;
            const on = hover === i;
            const dim = hover !== null && !on;
            return (
              <g key={m.month} opacity={dim ? 0.45 : 1}>
                <rect x={pad.l + band * i} y={pad.t} width={band} height={h} fill={on ? "var(--muted)" : "transparent"} />
                <rect x={cx - bar - 1} y={y(m.income)} width={bar} height={Math.max(0, y(0) - y(m.income))} rx={Math.min(2, bar / 3)} fill="var(--flow-income)" />
                <rect x={cx + 1} y={y(m.spending)} width={bar} height={Math.max(0, y(0) - y(m.spending))} rx={Math.min(2, bar / 3)} fill="var(--flow-expense)" />
                {p.income > 0 && (
                  <rect x={cx - bar - 1} y={y(m.income + p.income)} width={bar} height={Math.max(0, y(m.income) - y(m.income + p.income))} rx={Math.min(2, bar / 3)} fill="url(#pv-stripes)" />
                )}
                {p.spending > 0 && (
                  <rect x={cx + 1} y={y(m.spending + p.spending)} width={bar} height={Math.max(0, y(m.spending) - y(m.spending + p.spending))} rx={Math.min(2, bar / 3)} fill="url(#pv-stripes)" />
                )}
                <circle cx={cx} cy={y(net)} r={band > 14 ? 3 : 2} fill="var(--card)" stroke={p.net ? "var(--provisional)" : "var(--foreground)"} strokeWidth={1.5} />
                {(i % every === 0 || i === data.length - 1) && (data.length - 1 - i >= every / 2 || i === data.length - 1) && (
                  <text x={cx} y={height - 6} textAnchor="middle" className="fill-muted-foreground text-[10.5px]">
                    {tickMonth(m.month, i === 0)}
                  </text>
                )}
                <rect
                  x={pad.l + band * i}
                  y={0}
                  width={band}
                  height={height}
                  fill="transparent"
                  className={onPick ? "cursor-pointer" : undefined}
                  onMouseEnter={() => setHover(i)}
                  onClick={() => onPick?.(m.month)}
                />
              </g>
            );
          })}
        </svg>
      )}
      {hm && hover !== null && (
        <ChartTip x={pad.l + band * hover + band / 2} width={width}>
          <div className="mb-1.5 font-medium">{monthName(hm.month)}</div>
          <TipRow color="var(--flow-income)" label="Earned" sen={hm.income} />
          {pv(hm.month).income !== 0 && <TipRow pending label="+ not on a statement yet" sen={pv(hm.month).income} />}
          <TipRow color="var(--flow-expense)" label="Spent" sen={hm.spending} />
          {pv(hm.month).spending !== 0 && <TipRow pending label="+ not on a statement yet" sen={pv(hm.month).spending} />}
          {hm.internal !== 0 && <TipRow color="var(--flow-internal)" label={flowWords.internal} sen={hm.internal} />}
          {hm.debt !== 0 && <TipRow color="var(--flow-debt)" label={flowWords.debt_service} sen={hm.debt} />}
          {hm.unknown !== 0 && <TipRow color="var(--flow-unknown)" label={flowWords.unknown} sen={hm.unknown} />}
          <div className="mt-1.5 border-t pt-1.5">
            <TipRow ring label="Left over" sen={hm.net + pv(hm.month).net} />
          </div>
        </ChartTip>
      )}
    </div>
  );
}

function tickMonth(m: string, first: boolean): string {
  const [yy, mm] = m.split("-").map(Number);
  const d = new Date(yy, mm - 1, 1);
  return mm === 1 || first ? d.toLocaleDateString("en-MY", { month: "short", year: "2-digit" }) : d.toLocaleDateString("en-MY", { month: "short" });
}

/// Round axis values covering [min, max].
export function niceTicks(min: number, max: number, count: number): number[] {
  const span = max - min || 1;
  const raw = span / count;
  const mag = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => span / s <= count) ?? 10 * mag;
  const out: number[] = [];
  for (let v = Math.ceil(min / step) * step; v <= max + 1e-9; v += step) out.push(Math.round(v));
  if (!out.includes(0) && min <= 0 && max >= 0) out.push(0);
  return out;
}

/// The floating card a chart shows on hover, kept inside the chart's width.
export function ChartTip({ x, width, children, tipW = 236 }: { x: number; width: number; children: ReactNode; tipW?: number }) {
  const left = Math.min(Math.max(0, x + 14), Math.max(0, width - tipW));
  const flip = x + 14 + tipW > width && x - 14 - tipW >= 0;
  return (
    <div
      className="pointer-events-none absolute top-2 z-10 rounded-lg border bg-popover px-3 py-2.5 text-[12.5px] text-popover-foreground shadow-lg"
      style={{ left: flip ? x - 14 - tipW : left, width: tipW }}
    >
      {children}
    </div>
  );
}

export function TipRow({ color, ring, pending, label, sen, owing }: { color?: string; ring?: boolean; pending?: boolean; label: string; sen: number; owing?: boolean }) {
  return (
    <div className={cn("flex items-center justify-between gap-3 py-px", pending && "text-provisional-ink")}>
      <span className={cn("flex min-w-0 items-center gap-2", pending ? "text-provisional-ink" : "text-muted-foreground")}>
        {pending ? (
          <span className="size-2 shrink-0 rounded-[2px] stripes-provisional" />
        ) : ring ? (
          <span className="size-2 shrink-0 rounded-full border-[1.5px] border-foreground" />
        ) : (
          <span className="size-2 shrink-0 rounded-[2px]" style={{ background: color }} />
        )}
        <span className="truncate">{label}</span>
      </span>
      <span className="num whitespace-nowrap">{owing ? have(sen) : rm(sen)}</span>
    </div>
  );
}

export interface PayLine {
  id: string;
  /// Money left after each day: x = 0 is payday morning (the salary), x = d + 1 is the end of day d. In sen, or in
  /// percent of the pay when the chart says so.
  pts: { x: number; v: number; pv: boolean }[];
  current?: boolean;
}

/// A line drawn ahead of today: an estimate, never a figure (dashed, and the tip says so).
export interface AheadLine {
  id: string;
  label: string;
  color: string;
  dash: string;
  pts: { x: number; v: number }[];
}

/// "How fast each pay goes": one line per pay, all starting at day 0, with the usual range (the middle half of the
/// finished pays) shaded and their middle dashed. Lines below the floor are cut; the table under it has their figures.
/// `ahead` draws estimates past the running pay's last day.
export function PayLines({
  lines,
  band,
  fmt,
  axis,
  hot,
  onHot,
  floor,
  ahead = [],
  usual = "Usually left",
  height = 280,
}: {
  lines: PayLine[];
  band: { x: number; lo: number; mid: number; hi: number }[];
  fmt: (v: number) => string;
  axis: (v: number) => string;
  hot: string | null;
  onHot: (id: string | null) => void;
  floor: number;
  ahead?: AheadLine[];
  usual?: string;
  height?: number;
}) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [at, setAt] = useState<number | null>(null);
  const pad = { l: 52, r: 12, t: 10, b: 24 };
  const w = Math.max(0, width - pad.l - pad.r);
  const h = height - pad.t - pad.b;
  const maxX = Math.max(1, ...lines.flatMap((l) => l.pts.map((p) => p.x)), ...ahead.flatMap((l) => l.pts.map((p) => p.x)));
  const vals = [...lines, ...ahead].flatMap((l) => l.pts.map((p) => p.v));
  const max = Math.max(1, ...vals);
  const min = Math.min(0, Math.max(floor, Math.min(...vals)));
  const X = (x: number) => pad.l + (x / maxX) * w;
  const Y = (v: number) => pad.t + ((max - v) / (max - min || 1)) * h;
  const ticks = niceTicks(min, max, 4);
  const xStep = maxX > 40 || w < 420 ? 10 : 5;
  const path = (pts: PayLine["pts"]) => pts.map((p, i) => `${i ? "L" : "M"}${X(p.x).toFixed(1)},${Y(p.v).toFixed(1)}`).join(" ");
  const area = band.length
    ? band.map((b, i) => `${i ? "L" : "M"}${X(b.x).toFixed(1)},${Y(b.hi).toFixed(1)}`).join(" ") +
      [...band].reverse().map((b) => `L${X(b.x).toFixed(1)},${Y(b.lo).toFixed(1)}`).join(" ") +
      "Z"
    : "";
  const valueAt = (l: PayLine, x: number) => l.pts.find((p) => p.x === x);
  const move = (e: React.PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    const x = Math.round(((e.clientX - r.left - pad.l) / (w || 1)) * maxX);
    if (x < 0 || x > maxX) return;
    setAt(x);
    // The line nearest the pointer at that day.
    const py = e.clientY - r.top;
    let best: string | null = null;
    let dist = 18;
    for (const l of lines) {
      const p = valueAt(l, x);
      if (p && Math.abs(Y(p.v) - py) < dist) {
        dist = Math.abs(Y(p.v) - py);
        best = l.id;
      }
    }
    onHot(best);
  };
  const order = [...lines].sort((a, b) => Number(a.id === hot || !!a.current) - Number(b.id === hot || !!b.current));
  const hl = lines.find((l) => l.id === hot) ?? lines.find((l) => l.current);
  const hp = hl && at !== null ? valueAt(hl, at) : undefined;
  const bp = at !== null ? band.find((b) => b.x === at) : undefined;
  // An estimate between two of its points is read off the straight line (whole sen).
  const ap =
    at === null
      ? []
      : ahead.flatMap((l) => {
          const i = l.pts.findIndex((p, j) => j > 0 && p.x >= at);
          if (i < 1 || at <= l.pts[0].x) return [];
          const [a, b] = [l.pts[i - 1], l.pts[i]];
          return [{ l, v: Math.round(a.v + ((b.v - a.v) * (at - a.x)) / (b.x - a.x || 1)) }];
        });

  return (
    <div ref={ref} className="relative w-full select-none" style={{ height }}>
      {width > 0 && (
        <svg
          width={width}
          height={height}
          className="block touch-pan-y"
          onPointerMove={move}
          onPointerLeave={() => {
            setAt(null);
            onHot(null);
          }}
        >
          <defs>
            <clipPath id="pay-clip">
              <rect x={pad.l} y={0} width={w + pad.r} height={pad.t + h + 1} />
            </clipPath>
          </defs>
          {ticks.map((t) => (
            <g key={t}>
              <line x1={pad.l} x2={width - pad.r} y1={Y(t)} y2={Y(t)} stroke="var(--border)" strokeDasharray={t === 0 ? undefined : "2 3"} />
              <text x={pad.l - 8} y={Y(t)} dy="0.32em" textAnchor="end" className="num fill-muted-foreground text-[10.5px]">
                {axis(t)}
              </text>
            </g>
          ))}
          {min < 0 && <rect x={pad.l} y={Y(0)} width={w} height={Math.max(0, Y(min) - Y(0))} fill="var(--negative)" opacity={0.05} />}
          {Array.from({ length: Math.floor(maxX / xStep) + 1 }, (_, i) => i * xStep).map((x) => (
            <text key={x} x={X(x)} y={height - 6} textAnchor="middle" className="fill-muted-foreground text-[10.5px]">
              {x === 0 ? "payday" : `day ${x}`}
            </text>
          ))}
          <g clipPath="url(#pay-clip)">
            {area && <path d={area} fill="var(--muted-foreground)" opacity={0.13} />}
            {band.length > 1 && (
              <path d={path(band.map((b) => ({ x: b.x, v: b.mid, pv: false })))} fill="none" stroke="var(--muted-foreground)" strokeWidth={1.25} strokeDasharray="4 3" />
            )}
            {order.map((l) => {
              const on = l.id === hot;
              const strong = on || l.current;
              const k = l.pts.findIndex((p) => p.pv);
              const color = l.current ? "var(--highlight)" : "var(--foreground)";
              return (
                <g key={l.id} opacity={strong ? 1 : hot ? 0.12 : 0.22}>
                  <path d={path(k < 0 ? l.pts : l.pts.slice(0, Math.max(1, k)))} fill="none" stroke={color} strokeWidth={strong ? 2.25 : 1.25} strokeLinejoin="round" />
                  {k >= 0 && (
                    <path d={path(l.pts.slice(Math.max(0, k - 1)))} fill="none" stroke="var(--provisional)" strokeWidth={strong ? 2.25 : 1.25} strokeLinejoin="round" strokeDasharray={strong ? "5 3" : undefined} />
                  )}
                  {l.current && l.pts.length > 0 && (
                    <circle cx={X(l.pts[l.pts.length - 1].x)} cy={Y(l.pts[l.pts.length - 1].v)} r={3.5} fill={l.pts[l.pts.length - 1].pv ? "var(--provisional)" : color} />
                  )}
                </g>
              );
            })}
            {ahead.map((l) => (
              <g key={l.id}>
                <path d={path(l.pts.map((p) => ({ ...p, pv: false })))} fill="none" stroke={l.color} strokeWidth={1.75} strokeDasharray={l.dash} strokeLinecap="round" />
                {l.pts.length > 0 && <circle cx={X(l.pts[l.pts.length - 1].x)} cy={Y(l.pts[l.pts.length - 1].v)} r={3} fill="var(--card)" stroke={l.color} strokeWidth={1.5} />}
              </g>
            ))}
          </g>
          {at !== null && <line x1={X(at)} x2={X(at)} y1={pad.t} y2={pad.t + h} stroke="var(--foreground)" opacity={0.25} />}
        </svg>
      )}
      {at !== null && (hp || bp || ap.length > 0) && (
        <ChartTip x={X(at)} width={width}>
          <div className="mb-1.5 font-medium">{at === 0 ? "Payday morning" : `End of day ${at - 1}`}</div>
          {hp && hl && (
            <div className={cn("flex items-center justify-between gap-3 py-px", hp.pv && "text-provisional-ink")}>
              <span className={cn("flex min-w-0 items-center gap-2", !hp.pv && "text-muted-foreground")}>
                {hp.pv ? (
                  <span className="size-2 shrink-0 rounded-[2px] stripes-provisional" />
                ) : (
                  <span className="size-2 shrink-0 rounded-[2px]" style={{ background: hl.current ? "var(--highlight)" : "var(--foreground)" }} />
                )}
                <span className="truncate">{hl.current ? "This pay" : `Pay of ${shortDateLabel(hl.id)}`}</span>
              </span>
              <span className={cn("num shrink-0 whitespace-nowrap", hp.v < 0 && !hp.pv && "text-negative-ink")}>{fmt(hp.v)}</span>
            </div>
          )}
          {bp && (
            <div className="flex items-center justify-between gap-3 border-t pt-1.5 text-muted-foreground">
              <span>{usual}</span>
              <span className="num shrink-0 whitespace-nowrap">{fmt(bp.mid)}</span>
            </div>
          )}
          {bp && (
            <div className="flex items-center justify-between gap-3 text-[11.5px] text-faint">
              <span className="shrink-0">middle half</span>
              <span className="num whitespace-nowrap">
                {fmt(bp.lo)} – {fmt(bp.hi)}
              </span>
            </div>
          )}
          {ap.map(({ l, v }) => (
            <div key={l.id} className="flex items-center justify-between gap-3 border-t pt-1.5 text-muted-foreground">
              <span className="flex min-w-0 items-center gap-2">
                <span className="w-3 shrink-0 border-t-2" style={{ borderColor: l.color, borderTopStyle: "dashed" }} />
                <span className="truncate">{l.label} (estimate)</span>
              </span>
              <span className="num shrink-0 whitespace-nowrap">{fmt(v)}</span>
            </div>
          ))}
        </ChartTip>
      )}
    </div>
  );
}

function shortDateLabel(d: string): string {
  const [y, m, day] = d.split("-").map(Number);
  return new Date(y, m - 1, day).toLocaleDateString("en-MY", { day: "numeric", month: "short" });
}
