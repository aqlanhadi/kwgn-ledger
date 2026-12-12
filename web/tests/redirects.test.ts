import { test } from "node:test";
import assert from "node:assert/strict";
import { redirect } from "../src/redirects.ts";

const go = (path: string, qs = "") => redirect(path, new URLSearchParams(qs));
// Compare addresses without caring about the order of the parameters.
const same = (a: string | null, b: string) => {
  assert.ok(a, "no redirect");
  const [pa, qa] = a.split("?");
  const [pb, qb] = b.split("?");
  assert.equal(pa, pb);
  assert.deepEqual([...new URLSearchParams(qa)].sort(), [...new URLSearchParams(qb)].sort());
};

test("the new pages and the tree stay where they are", () => {
  for (const p of ["/", "/spending", "/rows", "/categories", "/bills", "/history", "/review"]) assert.equal(go(p), null, p);
});

test("/flow keeps its months", () => {
  same(go("/flow", "from=2026-09&to=2026-11"), "/spending?from=2026-09&to=2026-11");
  same(go("/flow"), "/spending");
});

test("/categories?month and ?year become a period on Spending", () => {
  same(go("/categories", "month=2026-11"), "/spending?from=2026-11&to=2026-11");
  same(go("/categories", "year=2026"), "/spending?from=2026-01&to=2026-12");
});

test("/ledger keeps every filter, and lands on the list", () => {
  same(go("/ledger", "flow=expense&need=category&from=2026-11-26&to=2026-12-10"), "/rows?flow=expense&need=category&from=2026-11-26&to=2026-12-10");
  same(go("/ledger", "month=2026-11&account=A1&q=grab"), "/rows?month=2026-11&account=A1&q=grab");
});

test("/sheet maps the Spreadsheet's names to Rows' and opens the table", () => {
  // acct → account; the months become the first and last day; the rest is carried as it is.
  same(go("/sheet", "acct=A1,A2&flow=expense,income&from=2026-11&to=2026-12&q=grab&cat=Food&bill=rent&stmt=waiting&min=5&max=100"),
    "/rows?view=table&account=A1,A2&flow=expense,income&from=2026-11-01&to=2026-12-31&q=grab&cat=Food&bill=rent&stmt=waiting&min=5&max=100");
  // a short month ends on its own last day, a leap year included
  same(go("/sheet", "to=2028-02"), "/rows?view=table&to=2028-02-29");
  same(go("/sheet", "to=2027-02"), "/rows?view=table&to=2027-02-28");
  // days already in the address stay as they are
  same(go("/sheet", "from=2026-11-05&to=2026-11-20"), "/rows?view=table&from=2026-11-05&to=2026-11-20");
  // nothing to carry
  same(go("/sheet"), "/rows?view=table");
});

test("the Ledger's own month link comes out of the Spreadsheet's as the same month", () => {
  // Ledger "Open as a spreadsheet" used to send month=M as from=M&to=M; it now lands on exactly that month's days.
  same(go("/sheet", "from=2026-11&to=2026-11"), "/rows?view=table&from=2026-11-01&to=2026-11-30");
});
