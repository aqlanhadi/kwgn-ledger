import { List, Table2 } from "lucide-react";
import { useQuery } from "../router";
import { Page, PageHeader } from "../components/kit";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { Ledger } from "./Ledger";
import { Sheet } from "./Sheet";

// Rows: every row from your statements (and the ones Maybank2u lists that no statement holds yet, in violet), in two
// views of the same rows: a List, which opens a row and lets you name and file it, and a Table, which adds up
// whatever you select. `view=list|table` is in the address, and the filters both views can say (search, account, what it
// did, category, dates) carry across the toggle; where one view has a filter the other doesn't, a line says so.
//
// The address (docs: the old /ledger and /sheet redirect here, see redirects.ts):
//   shared      q, account, flow, category (a number, or none), month (YYYY-MM), from and to (days, YYYY-MM-DD)
//   list only   need, source, commitment, payee, name, label, counterparty, rule, type, sort, row, offset
//   table only  cat, bill, stmt, min, max

const LIST_ONLY: Record<string, string> = {
  need: "what needs you",
  source: "how we know",
  commitment: "bill",
  payee: "payee",
  name: "name",
  label: "label",
  counterparty: "other side",
  rule: "rule",
  type: "type",
};
const TABLE_ONLY: Record<string, string> = {
  cat: "category by name",
  bill: "kind of bill",
  stmt: "statement",
  min: "amount",
  max: "amount",
};

/// The words for the filters in the address that this view can't use ("what needs you, payee"), or "" when none.
export function droppedBy(view: "list" | "table", q: URLSearchParams): string {
  const ones = view === "table" ? LIST_ONLY : TABLE_ONLY;
  const names = Object.keys(ones)
    .filter((k) => q.get(k))
    .map((k) => ones[k]);
  return [...new Set(names)].join(", ");
}

export function Rows() {
  const [q, setQ] = useQuery();
  const view = q.get("view") === "table" ? "table" : "list";
  const dropped = droppedBy(view, q);
  const header = (
    <PageHeader
      title="Rows"
      description="Every row from your statements, as a list you can open and sort out or a table you can add up. Both show the same rows."
      actions={
        <ToggleGroup type="single" variant="outline" size="sm" value={view} onValueChange={(v) => v && setQ({ view: v === "list" ? null : v, offset: null, row: null })}>
          <ToggleGroupItem value="list" className="gap-1.5 px-3 text-[12px]">
            <List className="size-3.5" /> List
          </ToggleGroupItem>
          <ToggleGroupItem value="table" className="gap-1.5 px-3 text-[12px]">
            <Table2 className="size-3.5" /> Table
          </ToggleGroupItem>
        </ToggleGroup>
      }
    >
      {dropped && (
        <p className="text-[12.5px] text-warning-ink">
          The {view} can't filter by {dropped}; showing all.
        </p>
      )}
    </PageHeader>
  );
  if (view === "table")
    return (
      <div className="flex h-[calc(100svh-3rem)] min-h-[420px] flex-col">
        <div className="shrink-0 border-b px-4 pt-5 pb-3 md:px-6 [&>header]:pb-0">{header}</div>
        <Sheet embedded />
      </div>
    );
  return (
    <Page wide>
      {header}
      <Ledger embedded />
    </Page>
  );
}
