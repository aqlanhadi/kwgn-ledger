import { useEffect, useState, type ReactNode } from "react";
import { api, type Category } from "../api";
import { flowWords, monthDays, rm } from "../format";
import { Link } from "../router";
import { Section, flowVar } from "./kit";
import { Line } from "./catline";
import { cn } from "@/lib/utils";

// Spending's categories: what each category took in the period the page is showing, spending and earning side by
// side, each line with its share of the column. The rows not in a category are a line of their own, so the parts add
// up to the same total the picture above states. This is Categories' read side; making the tree yours (adding,
// renaming, deleting) is on Categories.

interface Data {
  categories: Category[];
  uncategorised: { expense: number; income: number; expense_rows: number; income_rows: number };
}

export function CategoryTable({ from, to, period: words }: { from: string; to: string; period: string }) {
  const [d, setD] = useState<Data | null>(null);
  const [showEmpty, setShowEmpty] = useState(false);
  useEffect(() => {
    setD(null);
    api.get<Data>(`/api/categories?from=${from}&to=${to}`).then(setD).catch(() => setD(null));
  }, [from, to]);
  if (!d) return null;
  const [day0, day1] = monthDays(from, to);
  const period = `&from=${day0}&to=${day1}`;
  const roots = d.categories.filter((c) => c.parent_id === null);
  // A category with no rows in the period isn't listed; a parent shows when any child has rows. The totals are the
  // server's and don't change: an empty category adds nothing to them.
  const kidsAll = (id: number) => d.categories.filter((c) => c.parent_id === id);
  const hasData = (c: Category): boolean => c.rows > 0 || kidsAll(c.id).some(hasData);
  const hasRows = (c: Category): boolean => showEmpty || hasData(c);
  const nothing = d.categories.filter((c) => !hasData(c)).length;
  const byFlow = (f: string) => roots.filter((c) => c.flow_type === f && hasRows(c));
  const total = (f: string) => byFlow(f).reduce((a, c) => a + c.subtotal, 0) + (f === "expense" ? d.uncategorised.expense : d.uncategorised.income);
  const kids = (id: number) => kidsAll(id).filter(hasRows);

  const renderCat = (c: Category, whole: number): ReactNode => (
    <div key={c.id}>
      <Line
        name={
          <Link
            to={`/rows?category=${c.id}${period}&flow=${c.flow_type}`}
            className={cn("truncate hover:underline", c.depth === 0 ? "text-[14px] font-medium" : "text-[13.5px]")}
          >
            {c.name}
          </Link>
        }
        rows={c.rows}
        sen={c.subtotal}
        whole={whole}
        color={flowVar[c.flow_type]}
        actions={null}
      />
      {kids(c.id).length > 0 && <div className="ml-2 border-l pl-3">{kids(c.id).map((k) => renderCat(k, whole))}</div>}
    </div>
  );

  return (
    <div>
      <div className="mb-3">
        <h2 className="text-[17px]">What each category took</h2>
        <p className="text-[13px] text-muted-foreground">In {words}: spending and earning, each line with its share of the column.</p>
      </div>
      {(nothing > 0 || showEmpty) && (
        <p className="mb-3 text-[12.5px] text-muted-foreground">
          {showEmpty ? "Showing every category. " : `${nothing} ${nothing === 1 ? "category has" : "categories have"} nothing in this period. `}
          <button type="button" className="link" onClick={() => setShowEmpty((v) => !v)}>
            {showEmpty ? "Hide the empty ones" : "Show them"}
          </button>
        </p>
      )}
      <div className="grid items-start gap-4 lg:grid-cols-2">
        {(["expense", "income"] as const).map((f) => {
          const whole = total(f);
          const uncatSen = f === "expense" ? d.uncategorised.expense : d.uncategorised.income;
          const uncatRows = f === "expense" ? d.uncategorised.expense_rows : d.uncategorised.income_rows;
          return (
            <Section key={f} title={flowWords[f]} action={<span className="num text-[19px] leading-snug">{rm(whole)}</span>}>
              <div className="divide-y">
                {byFlow(f).map((c) => renderCat(c, whole))}
                <Line
                  name={
                    <Link
                      to={`/rows?flow=${f}&category=none${period}`}
                      className={cn("truncate text-[14px] font-medium hover:underline", uncatRows > 0 ? "text-warning-ink" : "text-muted-foreground")}
                    >
                      Not in a category
                    </Link>
                  }
                  rows={uncatRows}
                  showZeroRows
                  sen={uncatSen}
                  whole={whole}
                  color="var(--warning)"
                  actions={null}
                />
              </div>
            </Section>
          );
        })}
      </div>
    </div>
  );
}
