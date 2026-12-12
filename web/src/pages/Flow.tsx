import { useEffect, useId, useMemo, useState, type MouseEvent, type ReactNode } from "react";
import { api, type Provisional } from "../api";
import { accountLabel, counterpartyWords, flowWords, monthName, rm, shortDate } from "../format";
import { useQuery } from "../router";
import { CategoryTable } from "../components/categorytable";
import { Empty, ErrorNote, Money, Page, PageHeader, Pending, PendingKey, Section, Spinner, selectClass } from "../components/kit";
import { TipRow, useWidth } from "../components/charts";
import { bandPath, layout, preferredHeight, type Band, type FlowLink, type FlowNode } from "../flowLayout";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { cn } from "@/lib/utils";
import { PayCycles } from "./PayCycles";

// Spending (was "Where it went"): the period as one picture (a Sankey from where money came from, through your accounts, to where it
// ended up), the numbers behind it, the cards, and the books that tie the picture back to the banks' balances.

interface FlowPage {
  flow: {
    from: string;
    to: string;
    nodes: FlowNode[];
    links: FlowLink[];
    figures: { income: number; spending: number; unknown_in: number; unknown_out: number; rows: number; cards: Card[] };
    owed: Owed[];
    books: Book[];
  };
  // The picture as drawn: the statements' bands and, in violet, the bands of what Maybank2u lists that no statement
  // holds yet. Everything else on the page is the statements' alone.
  chart?: { nodes: FlowNode[]; links: FlowLink[] };
  waiting?: { income: number; spending: number; rows: number };
  months: string[];
}

// One credit card in the period, from its rows: spent on it (net of refunds), paid into it, everything else on it, and how
// what you owe on it changed (positive: you owe less).
interface Card {
  account: string;
  name: string;
  spent: number;
  paid_in: number;
  moved_out: number;
  other: number;
  change: number;
}

// What you owed on one card at the end of the period, from its statements. Not complete: no statement after the
// period's end is in yet, so this is the latest statement's figure, as of its date.
interface Owed {
  account: string;
  name: string;
  amount: number;
  as_of: string;
  complete: boolean;
}

// One account over the period: the opening and closing balances are the banks' (from the statements), money in and out
// is the rows'. In net-worth terms: a card's balance is minus what you owe, and its money in is what lowered that.
export interface Book {
  account: string;
  name: string;
  type: string;
  printed: boolean;
  opening: number;
  opening_at: string;
  in: number;
  out: number;
  rows: number;
  closing: number;
  closing_at: string;
  complete: boolean;
}

export const bookTies = (b: Book) => b.opening + b.in - b.out === b.closing;

// ── Colours ─────────────────────────────────────────────────────────────────────────────────────────────────────
//
// What money did has one colour each (web/DESIGN.md): money in teal, spending blue, moved to your own grey, debt
// brass, anything not yet explained orange. The accounts are ink; what only balances an account's own rise or fall
// ("From what you had", "Still in your accounts", "Owed on cards", "Paid down debt: cards") is muted. "No category yet" is
// outlined in orange, money the ledger can't place is dashed.

type PaintKey = "income" | "account" | "spending" | "own" | "debt" | "kept" | "attention" | "residual";

interface Paint {
  color: string;
  band: number; // a band's fill opacity at rest
  bar: number; // a node bar's fill opacity
  line?: "solid" | "dashed";
  legend: string;
}

const paints: Record<PaintKey, Paint> = {
  income: { color: "var(--flow-income)", band: 0.4, bar: 1, legend: flowWords.income },
  account: { color: "var(--foreground)", band: 0.11, bar: 0.85, legend: "Your accounts" },
  spending: { color: "var(--flow-expense)", band: 0.4, bar: 1, legend: flowWords.expense },
  own: { color: "var(--flow-internal)", band: 0.4, bar: 1, legend: flowWords.internal },
  debt: { color: "var(--flow-debt)", band: 0.4, bar: 1, legend: flowWords.debt_service },
  kept: { color: "var(--faint)", band: 0.28, bar: 0.7, legend: "Balances up or down" },
  attention: { color: "var(--flow-unknown)", band: 0.3, bar: 0.3, line: "solid", legend: "No category yet" },
  residual: { color: "var(--flow-unknown)", band: 0.16, bar: 0.2, line: "dashed", legend: flowWords.unknown },
};
const legendOrder: PaintKey[] = ["income", "account", "spending", "own", "debt", "kept", "attention", "residual"];

function paintKey(n: FlowNode): PaintKey {
  if (n.kind !== "balancing") return n.kind;
  if (n.id === "in.own" || n.id === "out.own") return "own";
  if (n.id === "in.debt" || n.id === "out.debt") return "debt";
  return "kept";
}

// A band takes its source's colour when it leaves the left column, its sink's when it reaches the right one, and is an
// account-to-account move otherwise (the same rule flowLayout uses for a band's tone).
function bandKey(b: Band, byId: Map<string, FlowNode>): PaintKey {
  const f = byId.get(b.from);
  const t = byId.get(b.to);
  if (f?.column === 0) return paintKey(f);
  if (t?.column === 2) return paintKey(t);
  return "account";
}

/// A small square in a node's colour, outlined for the two kinds the chart outlines.
function Swatch({ k, className }: { k: PaintKey; className?: string }) {
  const p = paints[k];
  return (
    <span
      className={cn("inline-block size-2.5 shrink-0 rounded-[3px]", className)}
      style={
        p.line
          ? { border: `1.5px ${p.line} ${p.color}`, background: `color-mix(in oklab, ${p.color} 18%, transparent)` }
          : { background: p.color, opacity: k === "kept" ? 0.85 : 1 }
      }
    />
  );
}

// ── Words ───────────────────────────────────────────────────────────────────────────────────────────────────────

const Amt = ({ children }: { children: ReactNode }) => <span className="num font-medium text-foreground">{children}</span>;

function OwedSentence({ owed, to }: { owed: Owed[]; to: string }) {
  if (!owed.length) return null;
  const total = owed.reduce((s, o) => s + o.amount, 0);
  const each =
    owed.length > 1 ? ` (${owed.map((o) => `${accountLabel("credit_card", o.name, o.account)} ${rm(o.amount)}`).join(", ")})` : "";
  if (owed.every((o) => o.complete)) {
    return (
      <>
        At the end of {monthName(to)} you owed <Amt>{rm(total)}</Amt> on {owed.length > 1 ? "them" : "it"}
        {each}.
      </>
    );
  }
  const dates = [...new Set(owed.map((o) => o.as_of))].sort();
  return (
    <>
      Your latest card {owed.length > 1 ? "statements" : "statement"}, on {dates.map(shortDate).join(" and ")}, show <Amt>{rm(total)}</Amt> owed
      {each}. Anything spent since isn't on a statement yet.
    </>
  );
}

function joined(xs: string[]) {
  return xs.length < 2 ? xs.join("") : xs.slice(0, -1).join(", ") + (xs.length > 2 ? "," : "") + " and " + xs[xs.length - 1];
}

function owedWords(change: number) {
  if (change > 0) return `you owe ${rm(change)} less on them`;
  if (change < 0) return `you owe ${rm(-change)} more on them`;
  return "what you owe on them didn't change";
}

// The cards, all together: how much of the spending went on them, and whether it was paid for or is still owed.
function CardLine({ cards, owed, period, to }: { cards: Card[]; owed: Owed[]; period: string; to: string }) {
  if (!cards.length) {
    return owed.length ? (
      <CardSection>
        <OwedSentence owed={owed} to={to} />
      </CardSection>
    ) : null;
  }
  const sum = (k: "spent" | "paid_in" | "moved_out" | "other" | "change") => cards.reduce((s, c) => s + c[k], 0);
  const [spent, paidIn, movedOut, other, change] = [sum("spent"), sum("paid_in"), sum("moved_out"), sum("other"), sum("change")];
  // Each card rises or falls on its own (the chart draws them apart), so these are not netted.
  const rose = cards.reduce((s, c) => s + Math.max(0, -c.change), 0);
  const fell = cards.reduce((s, c) => s + Math.max(0, c.change), 0);
  const up = cards.filter((c) => c.change < 0).length;
  const down = cards.filter((c) => c.change > 0).length;
  const parts = [
    `you spent ${rm(spent)} on them in ${period}`,
    movedOut > 0 && `${rm(movedOut)} went to your own wallet or accounts (e.g. Touch 'n Go reloads)`,
    other > 0 && `${rm(other)} came back (e.g. cashback)`,
    other < 0 && `${rm(-other)} went out that isn't explained yet`,
    `you paid in ${rm(paidIn)}`,
  ].filter((x): x is string => !!x);
  return (
    <CardSection>
      {joined(parts)}, so {owedWords(change)}
      {rose > 0 && fell > 0 ? " overall" : ""}.{" "}
      {rose > 0 && fell > 0
        ? `${rm(rose)} was bought on credit on the ${up > 1 ? "cards" : "card"} that went up (left, "Owed on cards"), and you paid off ${rm(fell)} on the ${down > 1 ? "others" : "other"} (right, "Paid down debt: cards").`
        : rose > 0
          ? `That ${rm(rose)} was bought on credit. It shows on the left as "Owed on cards".`
          : fell > 0
            ? `Overall, none of it was on credit. What you paid off shows on the right as "Paid down debt: cards".`
            : null}{" "}
      <OwedSentence owed={owed} to={to} />
    </CardSection>
  );
}

function CardSection({ children }: { children: ReactNode }) {
  return (
    <Section title="On your cards">
      <p className="max-w-[90ch] text-[13.5px] leading-relaxed text-muted-foreground">{children}</p>
    </Section>
  );
}

function shortRM(sen: number) {
  return "RM " + Math.round(sen / 100).toLocaleString("en-MY");
}

function periodWords(from: string, to: string) {
  return from === to ? monthName(from) : `${monthName(from)} – ${monthName(to)}`;
}

function addMonths(m: string, k: number) {
  const [y, mo] = m.split("-").map(Number);
  const d = new Date(y, mo - 1 + k, 1);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}`;
}

// ── The page ────────────────────────────────────────────────────────────────────────────────────────────────────

export function Flow() {
  const [q, setQ] = useQuery();
  const [page, setPage] = useState<FlowPage | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const from = q.get("from") ?? "";
  const to = q.get("to") ?? "";

  useEffect(() => {
    setErr(null);
    const qs = from ? `?from=${from}&to=${to || from}` : "";
    api
      .get<FlowPage>("/api/flow" + qs)
      .then((p) => {
        // Accounts by the app's own words, not the bank's capitals.
        for (const n of [...p.flow.nodes, ...(p.chart?.nodes ?? [])])
          if (n.column === 1 && n.account) n.name = accountLabel(n.account_type ?? "", n.name, n.account);
        setPage(p);
      })
      .catch((e) => setErr(e.message));
  }, [from, to]);

  const months = page?.months ?? [];
  const latest = months[months.length - 1];
  const choice = !page ? "" : page.flow.from === page.flow.to ? page.flow.from : `${page.flow.from}..${page.flow.to}`;
  const presets = latest
    ? [
        { v: `${addMonths(latest, -2)}..${latest}`, l: "Last 3 months" },
        { v: `${addMonths(latest, -11)}..${latest}`, l: "Last 12 months" },
        { v: `${months[0]}..${latest}`, l: "All time" },
      ]
    : [];
  const pick = (v: string) => {
    if (!v) return;
    const [f, t] = v.split("..");
    setQ({ from: f, to: t ?? f });
  };
  const isPreset = presets.some((p) => p.v === choice);

  return (
    <Page>
      <PageHeader
        eyebrow={page ? periodWords(page.flow.from, page.flow.to) : "Spending"}
        title="Spending"
        description="Where your money came from, where it went and what each category took, for the months you pick. Both sides add up to the same total."
        actions={
          page && (
            <>
              <ToggleGroup type="single" variant="outline" size="sm" value={isPreset ? choice : ""} onValueChange={pick}>
                {presets.map((p) => (
                  <ToggleGroupItem key={p.v} value={p.v} className="px-3 text-[12px]">
                    {p.l}
                  </ToggleGroupItem>
                ))}
              </ToggleGroup>
              <select
                className={cn(selectClass, "w-[150px]")}
                aria-label="Month"
                value={isPreset ? "" : choice}
                onChange={(e) => pick(e.target.value)}
              >
                <option value="" disabled>
                  A month
                </option>
                {choice.includes("..") && !isPreset && <option value={choice}>{periodWords(page.flow.from, page.flow.to)}</option>}
                {[...months].reverse().map((m) => (
                  <option key={m} value={m}>
                    {monthName(m)}
                  </option>
                ))}
              </select>
            </>
          )
        }
      />
      <ErrorNote error={err} />
      {!page ? err ? null : <Spinner /> : <FlowBody page={page} />}
      {page && <PayCycles />}
      {page && <NotYet from={page.flow.from} to={page.flow.to} />}
    </Page>
  );
}

function FlowBody({ page }: { page: FlowPage }) {
  const { flow } = page;
  const period = periodWords(flow.from, flow.to);
  const chart = page.chart ?? { nodes: flow.nodes, links: flow.links };
  const waiting = page.waiting;
  const violet = chart.links.some((l) => l.pending);
  if (!chart.links.length)
    return (
      <Section>
        <Empty>Nothing moved in {period}.</Empty>
      </Section>
    );
  const unknownIn = flow.figures.unknown_in;
  const unknownOut = flow.figures.unknown_out;
  const cards = flow.figures.cards ?? [];
  const owed = flow.owed ?? [];
  return (
    <div className="flex flex-col gap-4">
      <Section>
        <FlowChart nodes={chart.nodes} links={chart.links} cards={cards} owed={owed} />
        <p className="mt-4 border-t pt-3 text-[13px] leading-relaxed text-muted-foreground">
          Spending here adds up to the <Amt>{rm(flow.figures.spending)}</Amt> spent in {period}
          {flow.figures.income > 0 && (
            <>
              , and money in to the <Amt>{rm(flow.figures.income)}</Amt> earned
            </>
          )}
          .
          {(unknownIn > 0 || unknownOut > 0) && (
            <>
              {" "}
              {unknownIn > 0 && unknownOut > 0 ? (
                <>
                  <Amt>{rm(unknownIn)}</Amt> came in and <Amt>{rm(unknownOut)}</Amt> went out that isn't explained yet.
                </>
              ) : unknownIn > 0 ? (
                <>
                  <Amt>{rm(unknownIn)}</Amt> came in that isn't explained yet.
                </>
              ) : (
                <>
                  <Amt>{rm(unknownOut)}</Amt> went out that isn't explained yet.
                </>
              )}
            </>
          )}{" "}
          A transfer between your accounts is drawn once, from the account it left.
          {violet && waiting && (
            <>
              {" "}
              Violet is what Maybank2u shows that isn't on a statement yet, read the same way
              {waiting.spending !== 0 && (
                <>
                  : <Pending sen={waiting.spending} /> spent
                </>
              )}
              {waiting.income !== 0 && (
                <>
                  {waiting.spending !== 0 ? " and " : ": "}
                  <Pending sen={waiting.income} /> in
                </>
              )}
              . It isn't in the figures here until the statement arrives.
            </>
          )}
        </p>
      </Section>
      <CategoryTable from={flow.from} to={flow.to} period={period} />
      <CardLine cards={cards} owed={owed} period={period} to={flow.to} />
      <NumbersList nodes={flow.nodes} cards={cards} owed={owed} />
      <Books flow={flow} period={period} />
    </div>
  );
}

// ── The picture ─────────────────────────────────────────────────────────────────────────────────────────────────

const columnWords = ["Came from", "Went through", "Went to"] as const;

// The words under a node: a card's own story, money moved within an account, or the payees and categories in it.
function nodeDetail(n: FlowNode, cards: Card[], owed: Owed[]): string | null {
  const card = n.column === 1 ? cards.find((c) => c.account === n.account) : undefined;
  if (card) {
    const owe = card.change > 0 ? `owe ${shortRM(card.change)} less` : card.change < 0 ? `owe ${shortRM(-card.change)} more` : "owe the same";
    const moved = card.moved_out > 0 ? ` · to your own ${shortRM(card.moved_out)}` : "";
    const o = owed.find((x) => x.account === card.account);
    const end = !o ? "" : o.complete ? ` · owed ${shortRM(o.amount)} at the end` : ` · owed ${shortRM(o.amount)} on ${shortDate(o.as_of)}`;
    return `Spent ${shortRM(card.spent)}${moved} · paid in ${shortRM(card.paid_in)} · ${owe}${end}`;
  }
  if (n.column === 1 && n.moved_within) return `${rm(n.moved_within)} moved within the account`;
  if (!n.members?.length) return null;
  return n.members.map((m) => (m.key.includes(":") ? counterpartyWords(m.key) : m.name) + " " + shortRM(m.amount)).join(" · ");
}

type Hover = { node: string } | { from: string; to: string; pending: boolean };

// Below md the picture keeps this width and scrolls sideways inside its card: a Sankey squeezed to a phone's width has
// no room for its labels, and every figure in it is also listed under it (the chart's max-md:min-w-[720px]).

// A node's amount beside its name: the statements' figure, and what Maybank2u adds beside it in violet ("+ RM x"), or
// only the violet when that is all it holds.
function labelParts(n: FlowNode): { conf: string; pend: string } {
  const pend = n.pending ?? 0;
  const conf = n.amount - pend;
  return { conf: conf ? shortRM(conf) : "", pend: pend ? (conf ? "+ " : "") + shortRM(pend) : "" };
}

function FlowChart({ nodes, links, cards, owed }: { nodes: FlowNode[]; links: FlowLink[]; cards: Card[]; owed: Owed[] }) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const stripes = "pending" + useId().replace(/[^a-zA-Z0-9]/g, "");
  const violet = links.some((l) => l.pending);
  const [hover, setHover] = useState<Hover | null>(null);
  const [at, setAt] = useState({ x: 0, y: 0 });
  const height = preferredHeight(nodes);
  const byId = useMemo(() => new Map(nodes.map((n) => [n.id, n])), [nodes]);
  // Labels are in the sans font and amounts in Fraunces: measure in the sans and allow for Fraunces' wider digits.
  const measure = useMemo(() => {
    const c = document.createElement("canvas").getContext("2d")!;
    c.font = "12px Fraunces, ui-serif, Georgia, serif";
    const serifDigit = c.measureText("0123456789").width / 10;
    c.font = "12px system-ui, -apple-system, BlinkMacSystemFont, sans-serif";
    const sansDigit = c.measureText("0123456789").width / 10;
    const extra = Math.max(0, serifDigit - sansDigit);
    return (t: string) => c.measureText(t).width + (t.match(/\d/g)?.length ?? 0) * extra;
  }, []);
  const lay = useMemo(
    () =>
      layout(nodes, links, width, height, measure, (n) => {
        const t = labelParts(n);
        return { name: n.name, amount: [t.conf, t.pend].filter(Boolean).join("  ") };
      }),
    [nodes, links, width, height, measure],
  );
  // What a hover lights: a node lights its bands and the nodes at their other ends; a band lights itself and its ends.
  const near = useMemo(() => {
    if (!hover) return null;
    if ("node" in hover) {
      const s = new Set([hover.node]);
      for (const l of links) if (l.amount > 0 && (l.from === hover.node || l.to === hover.node)) s.add(l.from).add(l.to);
      return s;
    }
    return new Set([hover.from, hover.to]);
  }, [hover, links]);
  const bandLit = (b: Band) =>
    !hover || ("node" in hover ? hover.node === b.from || hover.node === b.to : hover.from === b.from && hover.to === b.to && hover.pending === b.pending);
  const nodeLit = (id: string) => !near || near.has(id);
  const track = (e: MouseEvent<HTMLDivElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    setAt({ x: e.clientX - r.left, y: e.clientY - r.top });
  };
  const present = new Set(lay.boxes.map((b) => paintKey(b.node)));

  let tip: ReactNode = null;
  if (hover && "node" in hover) {
    const n = byId.get(hover.node);
    const d = n && nodeDetail(n, cards, owed);
    const pend = n?.pending ?? 0;
    if (n)
      tip = (
        <>
          <div className="eyebrow mb-0.5">{columnWords[n.column]}</div>
          {n.amount !== pend && <TipRow color={paints[paintKey(n)].color} label={n.name} sen={n.amount - pend} />}
          {pend !== 0 && <TipRow pending label={n.amount !== pend ? "Not on a statement yet" : n.name} sen={pend} />}
          {d && <div className="mt-1.5 border-t pt-1.5 text-[11.5px] leading-snug text-muted-foreground">{d}</div>}
        </>
      );
  } else if (hover) {
    const f = byId.get(hover.from);
    const t = byId.get(hover.to);
    const b = lay.bands.find((x) => x.from === hover.from && x.to === hover.to && x.pending === hover.pending);
    if (f && t && b)
      tip = (
        <>
          <div className="font-medium">{f.name}</div>
          <div className="mb-1.5 text-muted-foreground">to {t.name}</div>
          <div className="flex items-center gap-2">
            {b.pending ? <span className="size-2.5 shrink-0 rounded-[3px] stripes-provisional" /> : <Swatch k={bandKey(b, byId)} />}
            {b.pending ? <Pending sen={b.amount} className="text-[15px]" /> : <span className="num text-[15px]">{rm(b.amount)}</span>}
          </div>
          {b.pending && <div className="mt-1 text-[11.5px] text-muted-foreground">From Maybank2u, not on a statement yet</div>}
        </>
      );
  }

  return (
    <div>
      <p className="mb-2 text-[12px] text-muted-foreground md:hidden">Scroll sideways to see it all. Every figure is also listed below.</p>
      <div className="-mx-5 overflow-x-auto px-5 md:mx-0 md:overflow-visible md:px-0">
        <div
          ref={ref}
          className="relative w-full select-none max-md:min-w-[720px]"
          style={{ height }}
          onMouseMove={track}
          onMouseLeave={() => setHover(null)}
        >
          {width > 0 && (
            <svg width={width} height={height} className="block" role="img" aria-label="Where the money came from and where it went">
              <defs>
                <pattern id={stripes} patternUnits="userSpaceOnUse" width="5" height="5" patternTransform="rotate(45)">
                  <rect width="5" height="5" style={{ fill: "var(--provisional)", fillOpacity: 0.2 }} />
                  <rect width="2" height="5" style={{ fill: "var(--provisional)", fillOpacity: 0.65 }} />
                </pattern>
              </defs>
              {[...lay.bands]
                .sort((a, b) => Number(b.arc) - Number(a.arc))
                .map((b) => {
                  const p = paints[bandKey(b, byId)];
                  const lit = bandLit(b);
                  const on = !!hover && lit;
                  if (b.pending)
                    return (
                      <path
                        key={b.from + ">" + b.to + "~"}
                        d={bandPath(b)}
                        onMouseEnter={() => setHover({ from: b.from, to: b.to, pending: true })}
                        style={{
                          fill: `url(#${stripes})`,
                          fillOpacity: !lit ? 0.2 : on ? 1 : 0.85,
                          stroke: "var(--provisional)",
                          strokeOpacity: lit ? 0.55 : 0.15,
                          strokeWidth: 0.75,
                          transition: "fill-opacity 120ms, stroke-opacity 120ms",
                        }}
                      />
                    );
                  return (
                    <path
                      key={b.from + ">" + b.to}
                      d={bandPath(b)}
                      onMouseEnter={() => setHover({ from: b.from, to: b.to, pending: false })}
                      style={{
                        fill: p.color,
                        fillOpacity: !lit ? 0.05 : on ? Math.min(0.7, p.band + 0.25) : p.band,
                        stroke: p.line ? p.color : "none",
                        strokeOpacity: lit ? 0.6 : 0.15,
                        strokeDasharray: p.line === "dashed" ? "3 2" : undefined,
                        strokeWidth: 0.75,
                        transition: "fill-opacity 120ms, stroke-opacity 120ms",
                      }}
                    />
                  );
                })}
              {lay.boxes.map((b) => {
                const k = paintKey(b.node);
                const p = paints[k];
                const lit = nodeLit(b.id);
                // A node only Maybank2u's rows reach is violet all through.
                const allPending = !!b.node.pending && b.node.pending === b.node.amount;
                const lbl = labelParts(b.node);
                return (
                  <g
                    key={b.id}
                    onMouseEnter={() => setHover({ node: b.id })}
                    style={{ opacity: lit ? 1 : 0.35, transition: "opacity 120ms" }}
                  >
                    <rect
                      x={b.x}
                      y={b.y}
                      width={b.w}
                      height={b.h}
                      rx={Math.min(1.5, b.h / 2)}
                      style={{
                        fill: allPending ? "var(--provisional)" : p.color,
                        fillOpacity: allPending ? 0.75 : p.bar,
                        stroke: p.line ? p.color : "none",
                        strokeDasharray: p.line === "dashed" ? "3 2" : undefined,
                        strokeWidth: 1,
                      }}
                    />
                    {/* A wider, invisible target so a thin bar is easy to point at. */}
                    <rect x={b.x - 4} y={b.y - 2} width={b.w + 8} height={b.h + 4} fill="transparent" />
                    {b.label && (
                      <text
                        x={b.label.x}
                        y={b.label.y}
                        textAnchor={b.label.anchor}
                        dominantBaseline="central"
                        className={cn("text-[12px]", k === "attention" ? "fill-warning-ink" : "fill-foreground")}
                        style={{ paintOrder: "stroke", stroke: "var(--card)", strokeWidth: 3, strokeLinejoin: "round" }}
                      >
                        {b.node.name}
                        {b.label.full && lbl.conf && <tspan className="num fill-muted-foreground">{"  " + lbl.conf}</tspan>}
                        {b.label.full && lbl.pend && <tspan className="num fill-provisional-ink">{"  " + lbl.pend}</tspan>}
                      </text>
                    )}
                  </g>
                );
              })}
            </svg>
          )}
          {tip && <SankeyTip x={at.x} y={at.y} width={width} height={height}>{tip}</SankeyTip>}
        </div>
      </div>
      <div className="mt-3 flex flex-wrap gap-x-4 gap-y-1.5 text-[12px] text-muted-foreground">
        {legendOrder
          .filter((k) => present.has(k))
          .map((k) => (
            <span key={k} className="flex items-center gap-1.5">
              <Swatch k={k} /> {paints[k].legend}
            </span>
          ))}
        {violet && <PendingKey />}
      </div>
    </div>
  );
}

/// ChartTip's card, placed by the pointer on both axes (the Sankey is tall, so a tip pinned to the top would sit far
/// from what it describes). Kept inside the chart.
function SankeyTip({ x, y, width, height, children }: { x: number; y: number; width: number; height: number; children: ReactNode }) {
  const tipW = 240;
  const right = x + 14 + tipW <= width || x - 14 - tipW < 0;
  const left = right ? Math.min(x + 14, Math.max(0, width - tipW)) : x - 14 - tipW;
  const below = y < height / 2;
  return (
    <div
      className="pointer-events-none absolute z-10 rounded-lg border bg-popover px-3 py-2.5 text-[12.5px] text-popover-foreground shadow-lg"
      style={{ left, width: tipW, top: below ? y + 14 : undefined, bottom: below ? undefined : height - y + 14 }}
    >
      {children}
    </div>
  );
}

// Every node, so nothing depends on a label fitting the chart.
function NumbersList({ nodes, cards, owed }: { nodes: FlowNode[]; cards: Card[]; owed: Owed[] }) {
  return (
    <div className="grid gap-4 lg:grid-cols-3">
      {([0, 1, 2] as const).map((col) => {
        const shown = nodes.filter((n) => n.column === col && n.amount > 0);
        return (
          <Section key={col} title={columnWords[col]}>
            <div className="-my-2 divide-y">
              {shown.map((n) => {
                const d = nodeDetail(n, cards, owed);
                return (
                  <div key={n.id} className="flex items-start gap-3 py-2">
                    <Swatch k={paintKey(n)} className="mt-[5px]" />
                    <div className="min-w-0 flex-1">
                      <div className="text-[13.5px] leading-snug break-words">{n.name}</div>
                      {d && <div className="mt-0.5 text-[12px] leading-snug break-words text-muted-foreground">{d}</div>}
                    </div>
                    <span className="num shrink-0 text-[13.5px] whitespace-nowrap">{rm(n.amount)}</span>
                  </div>
                );
              })}
            </div>
          </Section>
        );
      })}
    </div>
  );
}

// ── The books ───────────────────────────────────────────────────────────────────────────────────────────────────

const Tick = ({ ok }: { ok: boolean }) =>
  ok ? <span className="font-medium text-positive-ink">✓</span> : <span className="font-medium whitespace-nowrap text-negative-ink">✗ off</span>;

const Sub = ({ children }: { children: ReactNode }) => <div className="text-[11.5px] font-normal text-muted-foreground">{children}</div>;

// The period in accounting terms. First each account, where the banks' balances (opening and closing) meet the rows (money
// in and out); then the chart as a trial balance, where what went out (debit) equals where it came from (credit).
function Books({ flow, period }: { flow: FlowPage["flow"]; period: string }) {
  const books = flow.books ?? [];
  const printed = books.filter((b) => b.printed);
  const sum = (xs: Book[], k: "opening" | "in" | "out" | "closing") => xs.reduce((s, b) => s + b[k], 0);
  const debit = flow.nodes.filter((n) => n.column === 2 && n.amount > 0);
  const credit = flow.nodes.filter((n) => n.column === 0 && n.amount > 0);
  const dr = debit.reduce((s, n) => s + n.amount, 0);
  const cr = credit.reduce((s, n) => s + n.amount, 0);
  // The trial balance's own-money lines against the accounts table: what the accounts rose or fell by, both ways.
  const amt = (id: string) => flow.nodes.find((n) => n.id === id)?.amount ?? 0;
  const kept = amt("out.still") + amt("out.cardpaid") - amt("in.had") - amt("in.owed");
  const banked = sum(printed, "closing") - sum(printed, "opening");
  const unprinted = books.filter((b) => !b.printed).reduce((s, b) => s + b.in - b.out, 0);
  const label = (b: Book) => accountLabel(b.type, b.name, b.account);
  const at = (d: string) => (d ? shortDate(d) : "");
  const ties = kept === banked + unprinted;
  return (
    <>
      <Section
        flush
        title={`The books for ${period}`}
        description="Start and end balances come from the statements; money in and out comes from the rows. Start + in − out must equal the end balance. Cards show what you owe as a minus."
      >
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead className="pl-5">Account</TableHead>
              <TableHead className="text-right max-md:hidden">At the start</TableHead>
              <TableHead className="text-right max-lg:hidden">Money in</TableHead>
              <TableHead className="text-right max-lg:hidden">Money out</TableHead>
              <TableHead className="text-right">Start + in − out</TableHead>
              <TableHead className="text-right">Bank's balance at the end</TableHead>
              <TableHead className="w-12 pr-5">
                <span className="sr-only">Adds up</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {books.map((b) => (
              <TableRow key={b.account} className="align-top">
                <TableCell className="pl-5">
                  <div className="text-[13.5px]">{label(b)}</div>
                  <Sub>
                    <span className="num">{b.rows.toLocaleString()}</span> rows
                  </Sub>
                </TableCell>
                <TableCell className="text-right max-md:hidden">
                  {b.printed ? (
                    <>
                      <Money sen={b.opening} plain />
                      <Sub>{at(b.opening_at)}</Sub>
                    </>
                  ) : (
                    <span className="text-faint">—</span>
                  )}
                </TableCell>
                <TableCell className="num text-right max-lg:hidden">{rm(b.in, { bare: true })}</TableCell>
                <TableCell className="num text-right max-lg:hidden">{rm(b.out, { bare: true })}</TableCell>
                <TableCell className="text-right">
                  {b.printed ? (
                    <Money sen={b.opening + b.in - b.out} plain />
                  ) : (
                    <>
                      <Money sen={b.in - b.out} sign />
                      <Sub>change</Sub>
                    </>
                  )}
                </TableCell>
                <TableCell className="text-right">
                  {b.printed ? (
                    <>
                      <Money sen={b.closing} plain />
                      <Sub>{b.complete ? at(b.closing_at) : `${at(b.closing_at)}, latest statement`}</Sub>
                    </>
                  ) : (
                    <span className="text-[11.5px] text-muted-foreground">no balance printed</span>
                  )}
                </TableCell>
                <TableCell className="pr-5 text-center">{b.printed ? <Tick ok={bookTies(b)} /> : null}</TableCell>
              </TableRow>
            ))}
            {printed.length > 1 && (
              <TableRow className="border-t bg-muted/50 font-medium hover:bg-muted/50">
                <TableCell className="pl-5">Accounts with a printed balance</TableCell>
                <TableCell className="text-right max-md:hidden">
                  <Money sen={sum(printed, "opening")} plain />
                </TableCell>
                <TableCell className="num text-right max-lg:hidden">{rm(sum(printed, "in"), { bare: true })}</TableCell>
                <TableCell className="num text-right max-lg:hidden">{rm(sum(printed, "out"), { bare: true })}</TableCell>
                <TableCell className="text-right">
                  <Money sen={sum(printed, "opening") + sum(printed, "in") - sum(printed, "out")} plain />
                </TableCell>
                <TableCell className="text-right">
                  <Money sen={sum(printed, "closing")} plain />
                </TableCell>
                <TableCell className="pr-5 text-center">
                  <Tick ok={printed.every(bookTies)} />
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
        <p className="border-t px-5 pt-3 pb-3 text-[12.5px] text-muted-foreground">
          A transfer between your accounts shows in both. If the latest statement ends before the period does, its balance is as of that date.
        </p>
      </Section>

      <Section
        title="Debit and credit"
        description="The chart as a trial balance: debit is where money went (the right side), credit is where it came from (the left). Transfers between your own accounts cancel out, so they're left off."
      >
        <div className="grid gap-x-6 gap-y-4 md:grid-cols-2">
          <TrialSide title="Debit" nodes={debit} total={dr} ok={dr === cr} />
          <TrialSide title="Credit" nodes={credit} total={cr} ok={dr === cr} />
        </div>
        <p
          className={cn(
            "mt-4 rounded-lg px-3 py-2.5 text-[12.5px] leading-relaxed",
            ties ? "bg-muted text-muted-foreground" : "tint-negative",
          )}
        >
          Still in your accounts + {flowWords.debt_service}: cards − from what you had − owed on cards = <Money sen={kept} sign />: what your accounts and cards
          changed by in the table above (<Money sen={banked} sign /> from the banks' balances
          {unprinted !== 0 && (
            <>
              , <Money sen={unprinted} sign /> on accounts with no printed balance
            </>
          )}
          ) <Tick ok={ties} />
        </p>
      </Section>
    </>
  );
}

/// One side of the trial balance: its lines, then its total, tinted green when both sides are equal.
function TrialSide({ title, nodes, total, ok }: { title: string; nodes: FlowNode[]; total: number; ok: boolean }) {
  return (
    <div className="min-w-0">
      <div className="eyebrow border-b pb-1.5">{title}</div>
      <div className="divide-y">
        {nodes.map((n) => (
          <div key={n.id} className="flex items-baseline justify-between gap-3 py-1.5 text-[13px]">
            <span className="flex min-w-0 items-center gap-2">
              <Swatch k={paintKey(n)} className="self-center" />
              <span className="min-w-0 break-words">{n.name}</span>
            </span>
            <span className="num shrink-0 whitespace-nowrap">{rm(n.amount, { bare: true })}</span>
          </div>
        ))}
      </div>
      <div
        className={cn(
          "mt-1 flex items-baseline justify-between gap-3 rounded-lg px-3 py-2 text-[13.5px] font-medium",
          ok ? "tint-positive" : "tint-negative",
        )}
      >
        <span>
          Total <Tick ok={ok} />
        </span>
        <span className="num whitespace-nowrap">{rm(total)}</span>
      </div>
    </div>
  );
}

/// What Maybank2u lists that no statement holds yet, beside the period's picture and never inside it: the period's
/// share in violet, and per account the bridge from its last statement to the balance Maybank2u showed.
function NotYet({ from, to }: { from: string; to: string }) {
  const [p, setP] = useState<Provisional | null>(null);
  useEffect(() => {
    api.get<Provisional>("/api/provisional").then(setP).catch(() => {});
  }, []);
  if (!p) return null;
  const months = p.months.filter((m) => m.month >= from && m.month <= to);
  if (!months.length) return null;
  const sum = (k: "income" | "spending" | "internal" | "debt" | "unknown") => months.reduce((s, m) => s + m[k], 0);
  const rows = p.rows.filter((r) => r.date.slice(0, 7) >= from && r.date.slice(0, 7) <= to).length;
  const parts: [string, number][] = [
    ["earned", sum("income")],
    ["spent", sum("spending")],
    ["moved to your own", sum("internal")],
    ["paid down debt", sum("debt")],
    ["not yet explained", sum("unknown")],
  ];
  return (
    <Section
      className="mt-4"
      title="Not on a statement yet"
      description={`${rows} ${rows === 1 ? "row" : "rows"} in this period that Maybank2u lists and no statement holds yet, read the same way. Drawn in violet in the picture above, and left out of its figures and the books; they join once the statement arrives.`}
      action={<PendingKey />}
      flush
    >
      <div className="flex flex-wrap gap-x-6 gap-y-2 px-5 pb-4">
        {parts
          .filter(([, v]) => v !== 0)
          .map(([label, v]) => (
            <div key={label}>
              <div className="eyebrow">{label}</div>
              <Pending sen={v} className="text-[18px]" />
            </div>
          ))}
      </div>
      <Table>
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            <TableHead className="pl-5">Account</TableHead>
            <TableHead className="text-right">Last statement</TableHead>
            <TableHead className="text-right">+ rows since</TableHead>
            <TableHead className="text-right">= Maybank2u showed</TableHead>
            <TableHead className="w-0 pr-5" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {p.bridges.map((b) => {
            const card = b.account_type === "credit_card";
            const ok = b.state === "adds_up";
            return (
              <TableRow key={b.account}>
                <TableCell className="pl-5">
                  <div>{accountLabel(b.account_type, b.name, b.account)}</div>
                  <div className="text-[11.5px] text-muted-foreground">
                    {card ? "what you owe" : "what you have"} · {b.rows} {b.rows === 1 ? "row" : "rows"} since
                  </div>
                </TableCell>
                <TableCell className="text-right">
                  <Money sen={b.closing} plain />
                  {b.statement && <div className="text-[11.5px] text-muted-foreground">{shortDate(b.statement)}</div>}
                </TableCell>
                <TableCell className="text-right">
                  <Pending sen={b.since} sign />
                </TableCell>
                <TableCell className="text-right">
                  {b.shown != null ? <Pending sen={b.shown} /> : <span className="text-faint">—</span>}
                </TableCell>
                <TableCell className="pr-5 text-right">
                  {ok ? <span className="text-positive-ink">✓</span> : <span className="text-[12px] text-muted-foreground">{b.detail}</span>}
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
      {p.held > 0 && (
        <p className="border-t px-5 py-3 text-[12.5px] text-muted-foreground">
          Also <span className="num">{rm(Math.abs(p.held_sen))}</span> on cards not charged yet ({p.held}), left out until the charge is made.
        </p>
      )}
    </Section>
  );
}
