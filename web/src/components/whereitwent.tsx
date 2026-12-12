import type { ReactNode } from "react";
import { rm } from "../format";
import { Link } from "../router";
import { Pending, Section } from "./kit";
import type { CategorySpend, PaySpend } from "./thispay";

// Block 3 of the Overview, "Where it went": this pay's spending by category, the five largest and everything else,
// largest first. The total is the "Spent so far this pay" figure (internal/cycles Spent), so a reader sees one number
// for one idea. Money Maybank2u lists that no statement holds yet is drawn in violet at the end of each bar and
// under the total. Checks section 7 ties the bars to the total, and the violet to the waiting rows.

interface Bar {
  key: string;
  name: string;
  conf: number;
  wait: number;
  href: string;
  note?: ReactNode;
}

/// One sentence about the data, made from the confirmed figures, the ones the block's total states. Never calls a category
/// the biggest when the spending with no category is bigger; says so when most of it has none.
export function headline(named: CategorySpend[], none: number, all: number): string {
  if (all <= 0) return "";
  if (none * 2 >= all) return "Most of it has no category yet";
  const top = [...named].filter((c) => c.sen > 0).sort((x, y) => y.sen - x.sen);
  if (top.length === 0) return "";
  let run = 0;
  const names: string[] = [];
  for (const c of top.slice(0, 3)) {
    run += c.sen;
    names.push(c.name);
    if (run * 2 >= all) {
      const list = names.length > 1 ? `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}` : names[0];
      return `Most of it went on ${list}`;
    }
  }
  return none > top[0].sen ? "No one thing took most of it, and the largest part has no category yet" : `No one thing took most of it. ${top[0].name} was the biggest`;
}

export function WhereItWent({ s }: { s: PaySpend }) {
  const everything = s.conf.sen + s.wait.sen;
  if (everything === 0 && s.conf.rows + s.wait.rows === 0) return null;
  const range = `from=${s.from}&to=${s.to}&flow=expense`;
  const named = s.categories.filter((c) => c.id !== 0);
  const none = s.categories.find((c) => c.id === 0);
  const top = named.slice(0, 5);
  const rest = [...named.slice(5), ...(none ? [none] : [])];
  // A bar with nothing on a statement yet has no rows to open: it opens the waiting rows instead.
  const bars: Bar[] = top.map((c) => ({ key: String(c.id), name: c.name, conf: c.sen, wait: c.wait_sen, href: c.sen === 0 && c.wait_sen !== 0 ? "/pending" : `/rows?${range}&category=${c.id}` }));
  if (rest.length > 0) {
    const sum = (f: (c: CategorySpend) => number) => rest.reduce((a, c) => a + f(c), 0);
    bars.push({
      key: "rest",
      name: "Everything else",
      conf: sum((c) => c.sen),
      wait: sum((c) => c.wait_sen),
      // Only rows without a category: Rows can show exactly those. Otherwise it shows all of the pay's spending, and says so.
      href: named.length <= 5 ? (none && none.sen !== 0 ? `/rows?${range}&need=category` : "/pending") : `/rows?${range}`,
      note: (
        <>
          {none && none.sen !== 0 && <>{rm(none.sen)} of it has no category yet</>}
          {none && none.wait_sen !== 0 && (
            <>
              {none.sen !== 0 ? ", " : ""}
              <span className="text-provisional-ink">
                {none.sen !== 0 ? "plus " : ""}
                <span className="num">{rm(none.wait_sen)}</span> {none.sen !== 0 ? "not on a statement yet" : "with no category, not on a statement yet"}
              </span>
            </>
          )}
          {named.length > 5 && <>{none ? ". " : ""}Its link shows all of this pay's spending.</>}
        </>
      ),
    });
  }
  const max = Math.max(1, ...bars.map((b) => b.conf + b.wait));
  const message = headline(named, none?.sen ?? 0, s.conf.sen);
  return (
    <Section className="mb-4" title={message || "Where it went this pay"} description={`What this pay spent, by category, from ${s.from.slice(8)} ${month(s.from)} to ${s.to.slice(8)} ${month(s.to)}. Bills are in it; paying off a card is not.`}>
      <div className="mb-3">
        <div className="eyebrow">Spent this pay</div>
        <Link to={`/rows?${range}`} className="num mt-1 block font-serif text-[28px] leading-none font-[450] hover:underline">
          {rm(s.conf.sen)}
        </Link>
        {s.wait.sen !== 0 && (
          <div className="mt-1 text-[13px]">
            <span className="text-provisional-ink">plus</span> <Pending sen={s.wait.sen} /> <span className="text-provisional-ink">not on a statement yet</span>
          </div>
        )}
      </div>
      <ul className="space-y-2.5">
        {bars.map((b) => (
          <li key={b.key}>
            <div className="mb-1 flex items-baseline justify-between gap-3 text-[13px]">
              <Link to={b.href} className="min-w-0 truncate hover:underline">
                {b.name}
              </Link>
              <span className="num shrink-0">
                <span className={b.conf === 0 && b.wait !== 0 ? "text-faint" : undefined}>{rm(b.conf)}</span>
                {b.wait !== 0 && (
                  <>
                    {" "}
                    <span className="text-provisional-ink">plus</span> <Pending sen={b.wait} />
                  </>
                )}
              </span>
            </div>
            <div className="flex h-2.5 w-full overflow-hidden rounded-full bg-muted/50">
              <div style={{ width: `${(Math.max(0, b.conf) / max) * 100}%`, background: "var(--flow-expense)" }} />
              <div className="stripes-provisional" style={{ width: `${(Math.max(0, b.wait) / max) * 100}%` }} />
            </div>
            {b.note && b.key === "rest" && <div className="mt-0.5 text-[12px] text-muted-foreground">{b.note}</div>}
          </li>
        ))}
      </ul>
      <p className="mt-3 text-[12.5px]">
        <Link to="/spending" className="link">
          Month by month, on Spending →
        </Link>
      </p>
    </Section>
  );
}

const month = (d: string) => new Date(Number(d.slice(0, 4)), Number(d.slice(5, 7)) - 1, 1).toLocaleDateString("en-MY", { month: "short" });
