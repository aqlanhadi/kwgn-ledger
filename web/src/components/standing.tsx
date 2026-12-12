import { useState } from "react";
import { useStatus } from "../App";
import { rm } from "../format";
import { Link } from "../router";
import { Section } from "./kit";
import type { Glance } from "./thispay";

// Block 1 of the Overview, "Where you stand": what you have (the cash accounts) and what you owe (the cards), the two
// figures the sidebar shows (internal/glance ObservedNow), and under them when the bank showed them. Tap a figure for
// the accounts behind it, as the sidebar does. This is the one block that is not on the pay's clock: it is now.

/// "2026-12-11T20:30:00+08:00" or "2026-12-11" as a day and month in Kuala Lumpur.
const day = (d: string) => {
  if (d.length <= 10) {
    const [y, m, n] = d.split("-").map(Number);
    return new Date(y, m - 1, n).toLocaleDateString("en-MY", { day: "numeric", month: "short" });
  }
  return new Date(d).toLocaleDateString("en-MY", { day: "numeric", month: "short", timeZone: "Asia/Kuala_Lumpur" });
};

export function Standing({ g }: { g: Glance | null }) {
  const { status } = useStatus();
  const [open, setOpen] = useState<"cash" | "credit_card" | null>(null);
  const b = status?.balances;
  if (!b) return null;
  const fromBank = b.accounts.filter((a) => !a.from_statement);
  const fromStatement = b.accounts.filter((a) => a.from_statement && a.sen !== 0);
  // The sidebar's two figures against what This pay works from (the last statements plus the rows since). The check on
  // How we know says they agree; when they don't, say which way, without a second "what you have".
  const gap = g ? g.now - (b.have - b.owe) : 0;
  const list = (type: "cash" | "credit_card") =>
    open === type && (
      <ul className="mt-2 space-y-0.5 text-[12.5px] text-muted-foreground">
        {b.accounts
          .filter((a) => a.account_type === type && (a.sen !== 0 || !a.from_statement))
          .map((a) => (
            <li key={a.account} className="flex justify-between gap-3">
              <span className="truncate">
                {a.name.toLowerCase().replace(/^maybank 2 /, "")} ··{a.account.slice(-4)}
              </span>
              <span className="num shrink-0">{rm(a.sen)}</span>
            </li>
          ))}
      </ul>
    );
  const figure = (type: "cash" | "credit_card", label: string, sen: number) => (
    <div className="min-w-0">
      <button type="button" aria-expanded={open === type} onClick={() => setOpen(open === type ? null : type)} className="text-left">
        <div className="eyebrow">{label}</div>
        <div className="num mt-1 font-serif text-[34px] leading-none font-[450] hover:underline">{rm(sen)}</div>
      </button>
      {list(type)}
    </div>
  );
  return (
    <Section className="mb-4" title="Where you stand" description="Now, as the bank last showed it.">
      <div className="grid grid-cols-2 gap-x-8 gap-y-4">
        {figure("cash", "You have", b.have)}
        {figure("credit_card", "You owe", b.owe)}
      </div>
      <p className="mt-3 text-[12.5px] text-muted-foreground">
        {fromBank.length > 0 && <>As Maybank2u showed them on {day(b.as_of ?? fromBank[0].as_of)}.</>}
        {fromStatement.map((a) => (
          <span key={a.account}>
            {" "}
            ··{a.account.slice(-4)} from its statement of {day(a.as_of)}.
          </span>
        ))}
      </p>
      {g && gap !== 0 && (
        <p className="mt-1 text-[12.5px] text-warning-ink">
          The statements and the rows since add up to <span className="num">{rm(Math.abs(gap))}</span> {gap > 0 ? "more" : "less"} than those balances.{" "}
          <Link to="/checks" className="link">
            How we know →
          </Link>
        </p>
      )}
    </Section>
  );
}
