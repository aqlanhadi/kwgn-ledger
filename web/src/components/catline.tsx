import type { ReactNode } from "react";
import { rm } from "../format";

// A share, rounded down to a tenth, from integer sen: never shows 100% while anything else is left.
export const pct = (part: number, whole: number) => (whole > 0 ? `${Math.floor((Math.max(0, part) * 1000) / whole) / 10}%` : "");
export const width = (part: number, whole: number) => (whole > 0 ? `${Math.min(100, (Math.max(0, part) * 100) / whole)}%` : "0%");

/// One line of the tree: the name and its row count, a thin bar for its share of the column's total, the amount and
/// the share as a figure, then the actions. Every line keeps the same right-hand columns so amounts line up at any
/// depth.
export function Line({
  name,
  rows,
  showZeroRows,
  sen,
  whole,
  color,
  actions,
  bare,
}: {
  name: ReactNode;
  rows: number;
  showZeroRows?: boolean;
  sen: number;
  whole: number;
  color: string;
  actions: ReactNode;
  /// Just the name and how many rows: no bar, no amount (Categories, where the tree is made, has no period).
  bare?: boolean;
}) {
  return (
    <div className="group flex items-center gap-3 py-2">
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-baseline gap-2">
          {name}
          {(rows > 0 || showZeroRows) && <span className="num shrink-0 text-[11.5px] text-muted-foreground">{rows.toLocaleString()} rows</span>}
        </div>
        {!bare && (
          <div className="mt-1.5 h-1 w-full overflow-hidden rounded-full bg-muted">
            <div className="h-full rounded-full" style={{ width: width(sen, whole), background: color }} />
          </div>
        )}
      </div>
      {!bare && (
        <div className="w-[96px] shrink-0 text-right sm:w-[112px]">
          <div className="num text-[14px] leading-tight">{sen ? rm(sen) : <span className="text-faint">—</span>}</div>
          <div className="num text-[11px] leading-tight text-muted-foreground">{sen ? pct(sen, whole) : ""}</div>
        </div>
      )}
      <div className="w-6 shrink-0 md:w-[78px]">{actions}</div>
    </div>
  );
}

