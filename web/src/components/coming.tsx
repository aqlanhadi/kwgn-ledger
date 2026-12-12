import { rm } from "../format";
import { Link } from "../router";
import { Section } from "./kit";
import { NextChange, type Future } from "./futurebills";
import type { Ahead, Due } from "./payline";

// Block 4 of the Overview, "What's coming": the bills expected before the next payday, the same Due lines the cycle
// chips on the Bills page use (internal/bills Ahead), and the next change in what you pay each month. All of it is
// expected, never a figure from a statement. Checks section 7 ties the total to what This pay's working takes off.

const shown = 5;
const dm = (s: string) => new Date(+s.slice(0, 4), +s.slice(5, 7) - 1, +s.slice(8, 10)).toLocaleDateString("en-MY", { day: "numeric", month: "short" });

export function Coming({ a, future }: { a: Ahead; future: Future | null }) {
  const due: Due[] = a.due.filter((d) => d.state === "expected");
  return (
    <Section className="mb-4" title="What's coming" description="Bills expected before payday. They come from each bill's usual day and latest amount, not from a statement.">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <span className="eyebrow w-full">Bills expected before payday on {dm(a.to)}</span>
        <span className="num font-serif text-[28px] leading-none font-[450]">{rm(a.expected)}</span>
        <span className="text-[13px] text-muted-foreground">
          {due.length === 0 ? "Nothing more is expected before payday" : `in ${due.length} ${due.length === 1 ? "bill" : "bills"}, expected`}
        </span>
      </div>
      {due.length > 0 && (
        <ul className="mt-3 divide-y text-[13px]">
          {due.slice(0, shown).map((d, i) => (
            <li key={`${d.bill}-${d.date}-${i}`} className="flex items-baseline justify-between gap-3 py-1.5">
              <span className="min-w-0 truncate">
                <span className="text-muted-foreground">{dm(d.date)}</span>{" "}
                <Link to={`/rows?commitment=${encodeURIComponent(d.bill)}`} className="hover:underline">
                  {d.name}
                </Link>
                {d.card && <span className="text-muted-foreground"> · on a card</span>}
              </span>
              <span className="num shrink-0">{rm(d.amount)}</span>
            </li>
          ))}
          {due.length > shown && (
            <li className="py-1.5 text-muted-foreground">
              and {due.length - shown} more, <Link to="/bills" className="link">on Bills</Link>
            </li>
          )}
        </ul>
      )}
      {future && future.months.length > 0 && (
        <div className="mt-4 border-t pt-3">
          <div className="eyebrow mb-1">What you pay each month, expected</div>
          <NextChange f={future} />
        </div>
      )}
      <p className="mt-3 text-[12.5px]">
        <Link to="/bills" className="link">
          All your bills →
        </Link>
      </p>
    </Section>
  );
}
