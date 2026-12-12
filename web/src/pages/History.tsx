import { useEffect, useMemo, useState } from "react";
import { ArrowDownRight, ArrowUpRight, ChevronDown } from "lucide-react";
import { api, type ProvisionalMonth } from "../api";
import { flowWords, monthName, monthShort, rm, dayMonth } from "../format";
import { Link, useRouter } from "../router";
import { ErrorNote, Money, Page, PageHeader, Pending, PendingKey, Section, Spinner, Stat } from "../components/kit";
import { MonthBars, Sparkline, type MonthPoint, type PendingPoint } from "../components/charts";
import { CashFlow, type CashMonth } from "../components/cashflow";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { cn } from "@/lib/utils";

// History: whole months. The last whole month at a glance, what is still waiting on a statement, then every month side
// by side and the cash that moved. Its clock is the calendar month, and a month counts once every account's statement
// for it is in; the Overview's clock is this pay. The proof that the numbers are right lives on "How we know" (Checks.tsx).

interface Overview {
  counts: { Rows: number; Statements: number; Accounts: number; Payees: number; Named: number; Rules: number; Open: number; Flagged: number };
  months: MonthPoint[];
  /// How far every live account's statements go; a month is complete when they reach its last day.
  statements_to: string;
  review: number;
  cashflow?: CashMonth[];
  checks: { figures: Record<string, number> };
  last_rebuild?: { At: string; Version: string };
  provisional?: { months: ProvisionalMonth[]; rows: number; held: number; held_sen: number };
}


export function HistoryPage() {
  const [o, setO] = useState<Overview | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [range, setRange] = useState<"12" | "36" | "all">("12");
  const [allMonths, setAllMonths] = useState(false);
  const { go } = useRouter();
  useEffect(() => {
    api.get<Overview>("/api/overview").then(setO).catch((e) => setErr(e.message));
  }, []);

  // The last month that is over: the current calendar month is still being written.
  const full = useMemo(() => {
    if (!o) return [];
    const now = new Date();
    const cur = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}`;
    return o.months.filter((m) => m.month < cur);
  }, [o]);

  if (err) return <Page><ErrorNote error={err} /></Page>;
  if (!o) return <Spinner className="py-40" />;
  const c = o.checks;
  // The tiles read the latest whole month against the one before it; a newer month still short of its statements is
  // told about under them, as so far. (With no whole month at all, the newest stands, saying how far it goes.)
  const wholeAt = full.map((m) => m.complete).lastIndexOf(true);
  const last = full[wholeAt >= 0 ? wholeAt : full.length - 1];
  const prev = wholeAt > 0 ? full[wholeAt - 1] : undefined;
  const newer = wholeAt >= 0 && wholeAt < full.length - 1 ? full[full.length - 1] : undefined;
  const recent = full.slice(-12);
  // Months with rows only Maybank2u has so far join the chart and the table, their figures in violet.
  const pmonths = o.provisional?.months ?? [];
  const pending: Record<string, PendingPoint> = Object.fromEntries(pmonths.map((m) => [m.month, { income: m.income, spending: m.spending, net: m.income - m.spending }]));
  const pmap = Object.fromEntries(pmonths.map((m) => [m.month, m]));
  const zero = (month: string): MonthPoint => ({ month, income: 0, spending: 0, internal: 0, debt: 0, unknown: 0, net: 0 });
  const allM = [...o.months, ...pmonths.filter((p) => !o.months.some((m) => m.month === p.month)).map((p) => zero(p.month))].sort((a, b) =>
    a.month < b.month ? -1 : 1,
  );
  const shown = range === "all" ? allM : allM.slice(-Number(range));
  const table = [...allM].reverse();
  const now = new Date();
  const cur = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}`;
  const curC = allM.find((m) => m.month === cur);
  const curP = pmap[cur];
  const kept = (m: MonthPoint) => m.income - m.spending;
  const upTo =
    last && !last.complete && o.statements_to
      ? o.statements_to < `${last.month}-01`
        ? ", no statements yet"
        : `, statements to ${dayMonth(o.statements_to, true)}`
      : "";
  const compare = last?.complete ? prev : undefined;

  return (
    <Page>
      <PageHeader
        eyebrow="Month by month"
        title="History"
        description="Month by month. A month counts once every account's statement for it is in."
      />

      {last && (
        <div className="mb-4 grid grid-cols-2 gap-3 xl:grid-cols-4">
          <Stat
            label={`Spent in ${monthName(last.month)}${upTo}`}
            chart={<Sparkline values={recent.map((m) => m.spending)} color="var(--flow-expense)" width={64} height={22} />}
            hint={compare && <Change now={last.spending} before={compare.spending} what={monthShort(compare.month)} upIsGood={false} />}
          >
            {rm(last.spending)}
          </Stat>
          <Stat
            label={`Earned in ${monthName(last.month)}${upTo}`}
            chart={<Sparkline values={recent.map((m) => m.income)} color="var(--flow-income)" width={64} height={22} />}
            hint={compare && <Change now={last.income} before={compare.income} what={monthShort(compare.month)} upIsGood />}
          >
            {rm(last.income)}
          </Stat>
          <Stat
            label={`Left over in ${monthName(last.month)}${upTo}`}
            chart={<Sparkline values={recent.map(kept)} width={64} height={22} />}
            hint={last.complete ? "earned, less what you spent" : `so far in ${monthShort(last.month)}`}
          >
            <span className={cn(kept(last) < 0 && "text-negative-ink")}>{kept(last) < 0 ? `${rm(-kept(last))} short` : rm(kept(last))}</span>
          </Stat>
          <Stat
            label="Owed on cards"
            hint={
              <Link to="/spending" className="link">
                on the latest card statements →
              </Link>
            }
          >
            {rm(c.figures.card_debt ?? 0)}
          </Stat>
        </div>
      )}

      {newer && (
        <p className="-mt-2 mb-4 text-[12.5px] text-muted-foreground">
          {monthName(newer.month)} is still short of its statements{o.statements_to ? ` (they go to ${dayMonth(o.statements_to, true)})` : ""}: so far{" "}
          <span className="num">{rm(newer.spending)}</span> spent and <span className="num">{rm(newer.income)}</span> earned.
        </p>
      )}

      {(curC || curP) && (
        <Section
          className="mb-4"
          title={`${monthName(cur)} so far`}
          description="Its statements aren't out yet. Violet is what Maybank2u shows, read the same way; it counts once the statement arrives."
          action={<PendingKey />}
        >
          <div className="grid grid-cols-2 gap-x-6 gap-y-4 lg:grid-cols-5">
            {(
              [
                [flowWords.income, curC?.income ?? 0, curP?.income ?? 0, false],
                [flowWords.expense, curC?.spending ?? 0, curP?.spending ?? 0, false],
                [flowWords.internal, curC?.internal ?? 0, curP?.internal ?? 0, false],
                [flowWords.debt_service, curC?.debt ?? 0, curP?.debt ?? 0, false],
                // Earned − spent, as the tile above reads a whole month.
                ["Left over so far (earned − spent)", curC ? kept(curC) : 0, curP ? curP.income - curP.spending : 0, true],
              ] as const
            ).map(([label, confirmed, waiting, sign]) => (
              <div key={label} className={cn("min-w-0", sign && "max-lg:col-span-2 lg:border-l lg:pl-6")}>
                <div className="eyebrow">{label}</div>
                {sign ? (
                  // The one figure that adds the two: what's left counting what Maybank2u shows, with the parts below.
                  <>
                    <div className="mt-1 text-[20px] leading-tight">
                      <Money sen={confirmed + waiting} sign plain className={cn(confirmed + waiting < 0 && "text-negative-ink")} />
                    </div>
                    <div className="mt-0.5 text-[12px] text-muted-foreground">
                      <Money sen={confirmed} sign plain className="text-foreground" /> on statements <Pending sen={waiting} plus /> from Maybank2u
                    </div>
                  </>
                ) : (
                  <div className="mt-1 flex flex-wrap items-baseline gap-x-2 text-[20px] leading-tight">
                    <Money sen={confirmed} plain className={cn(!confirmed && waiting !== 0 && "text-faint")} />
                    <Pending sen={waiting} plus />
                  </div>
                )}
              </div>
            ))}
          </div>
          <p className="mt-3 text-[12.5px] text-muted-foreground">
            {(o.provisional?.rows ?? 0).toLocaleString()} rows wait for their statement
            {(o.provisional?.held ?? 0) > 0 && (
              <>
                {" · "}
                <span className="num">{rm(Math.abs(o.provisional!.held_sen))}</span> on cards not charged yet, left out
              </>
            )}
            {" · "}
            <Link to="/pending" className="link">
              see them
            </Link>
          </p>
        </Section>
      )}

      <Section
        className="mt-4"
        title="Month by month"
        description="Earned and spent each month; the ring is what was left. Click a month to see where it went."
        action={
          <ToggleGroup type="single" variant="outline" size="sm" value={range} onValueChange={(v) => v && setRange(v as typeof range)}>
            <ToggleGroupItem value="12" className="px-3 text-[12px]">12 months</ToggleGroupItem>
            <ToggleGroupItem value="36" className="px-3 text-[12px]">3 years</ToggleGroupItem>
            <ToggleGroupItem value="all" className="px-3 text-[12px]">All</ToggleGroupItem>
          </ToggleGroup>
        }
      >
        <div className="mb-2 flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <span className="size-2 rounded-[2px] bg-flow-income" /> Earned
          </span>
          <span className="flex items-center gap-1.5">
            <span className="size-2 rounded-[2px] bg-flow-expense" /> Spent
          </span>
          <span className="flex items-center gap-1.5">
            <span className="size-2 rounded-full border-[1.5px] border-foreground" /> Left over
          </span>
          {pmonths.length > 0 && <PendingKey />}
        </div>
        <MonthBars data={shown.map((m) => ({ ...m, net: kept(m) }))} pending={pending} onPick={(m) => go(`/spending?from=${m}&to=${m}`)} />
      </Section>

      <CashFlow months={o.cashflow ?? []} />

      <Section className="mt-4" title="Every month" description="Click a figure to see its rows." flush>
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead className="pl-5">Month</TableHead>
              <TableHead className="text-right">{flowWords.income}</TableHead>
              <TableHead className="text-right">{flowWords.expense}</TableHead>
              <TableHead className="text-right max-md:hidden">{flowWords.internal}</TableHead>
              <TableHead className="text-right max-md:hidden">{flowWords.debt_service}</TableHead>
              <TableHead className="text-right max-lg:hidden">{flowWords.unknown}</TableHead>
              <TableHead className="pr-5 text-right">Net change</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {(allMonths ? table : table.slice(0, 12)).map((m) => (
              <TableRow key={m.month}>
                <TableCell className="pl-5">
                  <Link to={`/rows?month=${m.month}`} className="link">
                    {monthName(m.month)}
                  </Link>
                </TableCell>
                <TableCell className="text-right">
                  {m.income ? (
                    <Link to={`/rows?month=${m.month}&flow=income`} className="num hover:underline">
                      {rm(m.income, { bare: true })}
                    </Link>
                  ) : (
                    <span className="text-faint">—</span>
                  )}
                  {pmap[m.month]?.income ? <Pending sen={pmap[m.month].income} plus className="block text-[12px]" /> : null}
                </TableCell>
                <TableCell className="text-right">
                  <Link to={`/spending?from=${m.month}&to=${m.month}`} className="num hover:underline">
                    {rm(m.spending, { bare: true })}
                  </Link>
                  {pmap[m.month]?.spending ? <Pending sen={pmap[m.month].spending} plus className="block text-[12px]" /> : null}
                </TableCell>
                <TableCell className="num text-right text-muted-foreground max-md:hidden">{rm(m.internal, { bare: true })}</TableCell>
                <TableCell className="num text-right text-muted-foreground max-md:hidden">{rm(m.debt, { bare: true })}</TableCell>
                <TableCell className="text-right max-lg:hidden">
                  {m.unknown ? (
                    <Link to={`/rows?month=${m.month}&flow=unknown`} className="num text-warning-ink hover:underline">
                      {rm(m.unknown, { bare: true, sign: true })}
                    </Link>
                  ) : (
                    <span className="text-faint">—</span>
                  )}
                </TableCell>
                <TableCell className="pr-5 text-right">
                  <Money sen={m.net} sign />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {table.length > 12 && (
          <div className="border-t px-5 py-2">
            <Button variant="ghost" size="sm" className="text-muted-foreground" onClick={() => setAllMonths((v) => !v)}>
              <ChevronDown className={cn("transition-transform", allMonths && "rotate-180")} />
              {allMonths ? "Show the last 12" : `Show all ${table.length} months`}
            </Button>
          </div>
        )}
      </Section>
    </Page>
  );
}

/// "RM 300.00 less than Sep 2026", with an arrow whose colour says whether that is good.
function Change({ now, before, what, upIsGood }: { now: number; before: number; what: string; upIsGood: boolean }) {
  const d = now - before;
  if (d === 0) return <>same as {what}</>;
  const good = d > 0 === upIsGood;
  const Icon = d > 0 ? ArrowUpRight : ArrowDownRight;
  return (
    <span>
      <Icon className={cn("mr-0.5 inline size-3.5 align-[-2px]", good ? "text-positive-ink" : "text-warning-ink")} />
      <span className="num">{rm(Math.abs(d))}</span> {d > 0 ? "more" : "less"} than {what}
    </span>
  );
}
