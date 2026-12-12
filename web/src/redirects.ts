// Old links keep working. A page that moved or merged is a redirect to the new page with the same period and filters,
// not a second copy of it. This is plain code with no imports so a test can run it (web/tests/redirects.test.ts).
//
//   /flow?from=M&to=M              → /spending?from=M&to=M        (Where it went became Spending; same months)
//   /categories?month=M | ?year=Y  → /spending?from=…&to=…        (the period totals moved to Spending)
//
//   /ledger?…                      → /rows?…                      (the list; its filters are Rows' own, unchanged)
//   /sheet?…                       → /rows?view=table&…           (the Spreadsheet's names mapped to Rows':
//        acct=A,B → account=A,B      cat, bill, stmt, min, max, q, flow stay
//        from=2026-11 → from=2026-11-01     to=2026-12 → to=2026-12-31     (months became days)

/// The new address for an old one, or null when the path isn't an old one.
export function redirect(path: string, query: URLSearchParams): string | null {
  const q = new URLSearchParams(query);
  switch (path) {
    case "/flow":
      return "/spending" + suffix(q);
    case "/categories": {
      const month = q.get("month");
      const year = q.get("year");
      if (!month && !year) return null; // the tree itself stays
      const out = new URLSearchParams();
      if (month) {
        out.set("from", month);
        out.set("to", month);
      } else if (year) {
        out.set("from", `${year}-01`);
        out.set("to", `${year}-12`);
      }
      return "/spending" + suffix(out);
    }
    case "/ledger":
      return "/rows" + suffix(q);
    case "/sheet": {
      const out = new URLSearchParams();
      out.set("view", "table");
      for (const [k, v] of q) {
        if (k === "acct") out.set("account", v);
        else if (k === "from") out.set("from", MONTH.test(v) ? `${v}-01` : v);
        else if (k === "to") out.set("to", MONTH.test(v) ? monthEnd(v) : v);
        else out.set(k, v);
      }
      return "/rows" + suffix(out);
    }
    default:
      return null;
  }
}

const MONTH = /^\d{4}-\d{2}$/;

/// The last day of a month ("2026-02" → "2026-02-28").
function monthEnd(m: string): string {
  const [y, mo] = m.split("-").map(Number);
  return `${m}-${String(new Date(y, mo, 0).getDate()).padStart(2, "0")}`;
}

function suffix(q: URLSearchParams): string {
  const s = q.toString();
  return s ? "?" + s : "";
}
