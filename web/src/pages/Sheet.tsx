import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent as RPointerEvent, type ReactNode } from "react";
import {
  flexRender,
  getCoreRowModel,
  getSortedRowModel,
  useReactTable,
  type ColumnDef,
  type ColumnSizingState,
  type SortingState,
  type VisibilityState,
} from "@tanstack/react-table";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ArrowDown, ArrowUp, ArrowUpDown, Check, ChevronDown, Columns3, Copy, PanelRightOpen, Search, X } from "lucide-react";
import { api, provisionalAsRow, type Flow, type Provisional, type Row } from "../api";
import { NetScope } from "../components/netscope";
import { accountLabel, billKind, billKindWords, billTag, counterpartyWords, flowWords, foreignMoney, monthDays, monthName, rm, sourceWords, type BillKind } from "../format";
import { useQuery } from "../router";
import { Drawer, ErrorNote, FlowPill, Labels, PendingKey, PendingTag, RepeatTag, Spinner, flowVar, selectClass, useCategories } from "../components/kit";
import { RowPanel } from "../components/RowPanel";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";

// The spreadsheet: every row of the ledger in one grid, like Excel or Airtable. Filter it by account, what the money
// did, category, months or amount; drag across cells (or ⌘/Ctrl-click, Shift-click, click a column's header or a row's
// number) and the bar at the bottom adds up what you picked, to the sen. Every figure is integer sen, summed exactly;
// only a selection's average is rounded, to the nearest sen.

// ── Columns ─────────────────────────────────────────────────────────────────────────────────────────────────

type Kind = "text" | "money" | "date" | "flow";

interface Spec {
  id: string;
  label: string;
  size: number;
  kind: Kind;
  hidden?: boolean;
  hint?: string;
  /// What's copied, and what the column sorts by when it isn't money.
  text: (r: Row) => string;
  /// Sen, for money columns: what a selection adds up. null is an empty cell.
  sen?: (r: Row) => number | null;
  cell?: (r: Row) => ReactNode;
}

const day = (d: string) => {
  const [y, m, dd] = d.split("-").map(Number);
  return new Date(y, m - 1, dd).toLocaleDateString("en-MY", { day: "2-digit", month: "short", year: "numeric" });
};
const leaf = (p: string | null) => (p ? p.split(" > ").join(" › ") : "");
const plainSen = (sen: number) => `${sen < 0 ? "-" : ""}${Math.floor(Math.abs(sen) / 100)}.${String(Math.abs(sen) % 100).padStart(2, "0")}`;

const specs: Spec[] = [
  { id: "date", label: "Date", size: 108, kind: "date", text: (r) => r.date, cell: (r) => <span className="num text-muted-foreground">{day(r.date)}</span> },
  {
    id: "account",
    label: "Account",
    size: 160,
    kind: "text",
    text: (r) => accountLabel(r.account_type, r.account_name, r.account),
  },
  {
    id: "description",
    label: "Bank's wording",
    size: 300,
    kind: "text",
    text: (r) => r.description,
    cell: (r) =>
      r.provisional ? (
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate">{r.description}</span>
          <PendingTag />
        </span>
      ) : (
        <span className="truncate">{r.description}</span>
      ),
  },
  { id: "name", label: "Name", size: 170, kind: "text", text: (r) => r.display_name ?? "", cell: (r) => <span className="font-serif">{r.display_name ?? ""}</span> },
  {
    id: "flow",
    label: "What it did",
    size: 128,
    kind: "flow",
    text: (r) => flowWords[r.flow_type],
    cell: (r) => <FlowPill flow={r.flow_type} source={r.flow_source} />,
  },
  { id: "category", label: "Category", size: 180, kind: "text", text: (r) => leaf(r.category_path) },
  {
    id: "bill",
    label: "Bill",
    size: 150,
    kind: "text",
    hint: "Comes back every month",
    text: (r) => (r.commitment ? billTag(r.commitment, r.description) : ""),
    cell: (r) => (r.commitment ? <RepeatTag commitment={r.commitment} description={r.description} /> : null),
  },
  { id: "labels", label: "Labels", size: 130, kind: "text", text: (r) => r.labels.join(", "), cell: (r) => <Labels labels={r.labels} /> },
  {
    id: "amount",
    label: "Amount",
    size: 128,
    kind: "money",
    hint: "+ money in, − money out, cards included",
    text: (r) => plainSen(r.nwe),
    sen: (r) => r.nwe,
  },
  {
    id: "foreign",
    label: "Paid in another currency",
    size: 150,
    kind: "text",
    hidden: true,
    hint: "What it cost in the currency you paid in (rows not on a statement yet)",
    text: (r) => (r.foreign ? foreignMoney(r.foreign) : ""),
  },
  { id: "in", label: "Money in", size: 116, kind: "money", hidden: true, text: (r) => (r.nwe > 0 ? plainSen(r.nwe) : ""), sen: (r) => (r.nwe > 0 ? r.nwe : null) },
  { id: "out", label: "Money out", size: 116, kind: "money", hidden: true, text: (r) => (r.nwe < 0 ? plainSen(-r.nwe) : ""), sen: (r) => (r.nwe < 0 ? -r.nwe : null) },
  {
    id: "balance",
    label: "Balance after",
    size: 124,
    kind: "money",
    hidden: true,
    hint: "The balance the bank printed after this row",
    text: (r) => (r.balance == null ? "" : plainSen(r.balance)),
    sen: (r) => r.balance,
  },
  { id: "month", label: "Month", size: 96, kind: "text", hidden: true, text: (r) => r.date.slice(0, 7) },
  { id: "other", label: "Other side", size: 170, kind: "text", hidden: true, text: (r) => counterpartyWords(r.counterparty) },
  { id: "sure", label: "How we know", size: 150, kind: "text", hidden: true, text: (r) => sourceWords[r.flow_source] ?? r.flow_source },
  { id: "rule", label: "Rule", size: 180, kind: "text", hidden: true, text: (r) => r.rule_name ?? "" },
  { id: "note", label: "Note", size: 180, kind: "text", hidden: true, text: (r) => r.note ?? "" },
  { id: "statement", label: "Statement", size: 108, kind: "date", hidden: true, text: (r) => r.statement_date, cell: (r) => <span className="num text-muted-foreground">{day(r.statement_date)}</span> },
];
const specOf = Object.fromEntries(specs.map((s) => [s.id, s]));

const ROW_H = 32;
const NUM_W = 52; // the row numbers

// ── Filters (in the URL, so a filtered sheet is a link you can keep) ───────────────────────────────────────

interface Filters {
  q: string;
  /// The unified address (Rows): one month ("2026-11"), and a category by its number, or "none".
  month: string;
  category: string;
  /// The category's path, for the number above (rows carry the path).
  categoryPath: string;
  acct: string[];
  flow: string[];
  cat: string[];
  bill: string[];
  stmt: string[];
  from: string;
  to: string;
  min: number | null;
  max: number | null;
}

const list = (v: string | null) => (v ? v.split(",").filter(Boolean) : []);
/// "12.30" → 1230, exactly; null when it isn't an amount.
function toSen(s: string | null): number | null {
  const m = (s ?? "").trim().replace(/,/g, "").match(/^(\d+)(?:\.(\d{0,2}))?$/);
  return m ? Number(m[1]) * 100 + Number((m[2] ?? "").padEnd(2, "0")) : null;
}
const catOf = (r: Row) => r.category_path ?? "—";
const billOf = (r: Row): BillKind | "none" => (r.commitment ? billKind(r.commitment) : "none");
const stmtOf = (r: Row) => (r.provisional ? "waiting" : "on");

function passes(r: Row, f: Filters, hay: string, skip?: keyof Filters): boolean {
  if (skip !== "acct" && f.acct.length && !f.acct.includes(r.account)) return false;
  if (skip !== "flow" && f.flow.length && !f.flow.includes(r.flow_type)) return false;
  if (skip !== "cat" && f.cat.length && !f.cat.includes(catOf(r))) return false;
  if (skip !== "bill" && f.bill.length && !f.bill.includes(billOf(r))) return false;
  if (skip !== "stmt" && f.stmt.length && !f.stmt.includes(stmtOf(r))) return false;
  const m = r.date.slice(0, 7);
  if (f.month && m !== f.month) return false;
  if (f.from && r.date < f.from) return false;
  if (f.to && r.date > f.to) return false;
  if (skip !== "category" && f.category === "none" && r.category_id !== null) return false;
  if (skip !== "category" && f.categoryPath) {
    const p = (r.category_path ?? "").split(" > ").join(" › ");
    if (p !== f.categoryPath && !p.startsWith(f.categoryPath + " › ")) return false;
  }
  const a = Math.abs(r.nwe);
  if (f.min != null && a < f.min) return false;
  if (f.max != null && a > f.max) return false;
  if (f.q) for (const w of f.q.toLowerCase().split(/\s+/).filter(Boolean)) if (!hay.includes(w)) return false;
  return true;
}

// ── Selection: rectangles of cells over the rows as shown ─────────────────────────────────────────────────

interface Rect {
  r0: number;
  c0: number;
  r1: number;
  c1: number;
}
const norm = (x: Rect) => ({ r0: Math.min(x.r0, x.r1), r1: Math.max(x.r0, x.r1), c0: Math.min(x.c0, x.c1), c1: Math.max(x.c0, x.c1) });
const within = (x: Rect, r: number, c: number) => {
  const n = norm(x);
  return r >= n.r0 && r <= n.r1 && c >= n.c0 && c <= n.c1;
};

const store = {
  get<T>(k: string, d: T): T {
    try {
      const v = localStorage.getItem(k);
      return v ? (JSON.parse(v) as T) : d;
    } catch {
      return d;
    }
  },
  set(k: string, v: unknown) {
    try {
      localStorage.setItem(k, JSON.stringify(v));
    } catch {
      // A private window: the layout lasts until the tab closes.
    }
  },
};

export function Sheet({ embedded = false }: { embedded?: boolean }) {
  const [rows, setRows] = useState<Row[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [n, setN] = useState(0);
  const [q, setQ] = useQuery();
  const [categories, reloadCats] = useCategories();
  useEffect(() => {
    // Every statement row, and the rows Maybank2u listed that no statement holds yet (violet).
    Promise.all([
      api.get<{ rows: Row[] }>("/api/ledger?all=1&sort=date"),
      api.get<Provisional>("/api/provisional").catch(() => null),
    ])
      .then(([d, p]) => setRows([...(p ? p.rows.map(provisionalAsRow) : []), ...d.rows]))
      .catch((e) => setErr(e.message));
  }, [n]);

  const f: Filters = {
    q: q.get("q") ?? "",
    month: q.get("month") ?? "",
    category: q.get("category") ?? "",
    categoryPath: ((categories.find((c) => String(c.id) === q.get("category"))?.path ?? "").split(" > ").join(" › ")),
    acct: list(q.get("account")),
    flow: list(q.get("flow")),
    cat: list(q.get("cat")),
    bill: list(q.get("bill")),
    stmt: list(q.get("stmt")),
    from: q.get("from") ?? "",
    to: q.get("to") ?? "",
    min: toSen(q.get("min")),
    max: toSen(q.get("max")),
  };
  const fkey = q.toString();

  const hay = useMemo(() => {
    const m = new Map<Row, string>();
    for (const r of rows ?? [])
      m.set(r, [r.description, r.display_name, r.category_path, r.labels.join(" "), r.note, counterpartyWords(r.counterparty), r.rule_name, r.payee_key].join(" ").toLowerCase());
    return m;
  }, [rows]);

  // eslint-disable-next-line react-hooks/exhaustive-deps
  const shown = useMemo(() => (rows ?? []).filter((r) => passes(r, f, hay.get(r)!)), [rows, hay, fkey]);

  // Each filter's choices, counted against every other filter, as in Airtable and the reference table.
  const facets = useMemo(() => {
    const count = (skip: keyof Filters, key: (r: Row) => string) => {
      const m = new Map<string, { n: number; label: string; r: Row }>();
      for (const r of rows ?? []) {
        if (!passes(r, f, hay.get(r)!, skip)) continue;
        const k = key(r);
        const e = m.get(k);
        if (e) e.n++;
        else m.set(k, { n: 1, label: k, r });
      }
      return m;
    };
    return { acct: count("acct", (r) => r.account), flow: count("flow", (r) => r.flow_type), cat: count("cat", catOf), bill: count("bill", billOf), stmt: count("stmt", stmtOf) };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rows, hay, fkey]);

  const accounts = useMemo(() => {
    const m = new Map<string, Row>();
    for (const r of rows ?? []) if (!m.has(r.account)) m.set(r.account, r);
    return [...m.values()].map((r) => ({ id: r.account, label: accountLabel(r.account_type, r.account_name, r.account) }));
  }, [rows]);
  const months = useMemo(() => [...new Set((rows ?? []).map((r) => r.date.slice(0, 7)))].sort(), [rows]);
  const cats = useMemo(() => [...new Set((rows ?? []).map(catOf))].sort((a, b) => (a === "—" ? -1 : b === "—" ? 1 : a.localeCompare(b))), [rows]);

  // ── The table: columns, sorting, sizes and which columns show (kept in this browser) ──
  const [sorting, setSorting] = useState<SortingState>(() => store.get("kwgn-sheet-sort", [{ id: "date", desc: true }]));
  const [visibility, setVisibility] = useState<VisibilityState>(() =>
    store.get("kwgn-sheet-cols", Object.fromEntries(specs.map((s) => [s.id, !s.hidden]))),
  );
  const [sizing, setSizing] = useState<ColumnSizingState>(() => store.get("kwgn-sheet-sizes", {}));
  useEffect(() => store.set("kwgn-sheet-sort", sorting), [sorting]);
  useEffect(() => store.set("kwgn-sheet-cols", visibility), [visibility]);
  useEffect(() => store.set("kwgn-sheet-sizes", sizing), [sizing]);

  const columns = useMemo<ColumnDef<Row>[]>(
    () =>
      specs.map((s) => ({
        id: s.id,
        header: s.label,
        size: s.size,
        minSize: 60,
        accessorFn: (r) => (s.sen ? (s.sen(r) ?? Number.NEGATIVE_INFINITY) : s.text(r)),
        sortingFn: s.sen || s.kind === "date" ? "basic" : "text",
        sortDescFirst: s.kind !== "text",
      })),
    [],
  );
  const table = useReactTable({
    data: shown,
    columns,
    state: { sorting, columnVisibility: visibility, columnSizing: sizing },
    onSortingChange: setSorting,
    onColumnVisibilityChange: setVisibility,
    onColumnSizingChange: setSizing,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    columnResizeMode: "onChange",
    enableColumnResizing: true,
    enableMultiSort: true,
  });
  const view = table.getRowModel().rows;
  const cols = table.getVisibleLeafColumns();
  const width = NUM_W + cols.reduce((s, c) => s + c.getSize(), 0);
  const lefts = useMemo(() => {
    const out: number[] = [];
    let x = NUM_W;
    for (const c of cols) {
      out.push(x);
      x += c.getSize();
    }
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [cols.map((c) => c.id + c.getSize()).join()]);

  // ── Selection ──
  const [sel, setSel] = useState<Rect[]>([]);
  const [active, setActive] = useState<{ r: number; c: number } | null>(null);
  const anchor = useRef<{ r: number; c: number } | null>(null);
  const dragging = useRef(false);
  const scroller = useRef<HTMLDivElement>(null);
  const viewKey = `${fkey}|${JSON.stringify(sorting)}|${cols.map((c) => c.id).join()}`;
  useEffect(() => {
    setSel([]);
    setActive(null);
  }, [viewKey]);
  useEffect(() => {
    const up = () => (dragging.current = false);
    window.addEventListener("pointerup", up);
    return () => window.removeEventListener("pointerup", up);
  }, []);

  const lastR = view.length - 1;
  const lastC = cols.length - 1;
  const pick = useCallback((rect: Rect, mode: "set" | "add" | "extend") => {
    setSel((s) => {
      if (mode === "add") {
        // ⌘/Ctrl on a single cell that is already picked on its own takes it out again.
        const same = s.findIndex((x) => x.r0 === rect.r0 && x.r1 === rect.r1 && x.c0 === rect.c0 && x.c1 === rect.c1);
        if (same >= 0 && rect.r0 === rect.r1 && rect.c0 === rect.c1) return s.filter((_, i) => i !== same);
        return [...s, rect];
      }
      if (mode === "extend" && s.length) return [...s.slice(0, -1), rect];
      return [rect];
    });
  }, []);

  // A finger on the sheet may be the start of a swipe, so touch picks nothing on the way down: the cell is picked
  // when the finger lifts, and only if it stayed put (a swipe moves it, or the browser cancels it to scroll).
  const tap = useRef<{ id: number; x: number; y: number; run: () => void } | null>(null);
  useEffect(() => {
    const move = (e: PointerEvent) => {
      const t = tap.current;
      if (t && t.id === e.pointerId && Math.hypot(e.clientX - t.x, e.clientY - t.y) > 10) tap.current = null;
    };
    const up = (e: PointerEvent) => {
      const t = tap.current;
      tap.current = null;
      if (t && t.id === e.pointerId) t.run();
    };
    const cancel = () => (tap.current = null);
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", cancel);
    return () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", cancel);
    };
  }, []);
  const onTap = (e: RPointerEvent, run: () => void) => {
    tap.current = { id: e.pointerId, x: e.clientX, y: e.clientY, run };
  };

  const down = (e: RPointerEvent, r: number, c: number) => {
    if (e.button !== 0) return;
    const touch = e.pointerType === "touch";
    if (touch) {
      onTap(e, () => {
        anchor.current = { r, c };
        // A tap adds the cell to what's picked, so amounts can be added up one by one.
        pick({ r0: r, c0: c, r1: r, c1: c }, "add");
        setActive({ r, c });
      });
      return;
    }
    e.preventDefault();
    scroller.current?.focus({ preventScroll: true });
    if (e.shiftKey && anchor.current) {
      pick({ r0: anchor.current.r, c0: anchor.current.c, r1: r, c1: c }, "extend");
    } else {
      anchor.current = { r, c };
      pick({ r0: r, c0: c, r1: r, c1: c }, e.metaKey || e.ctrlKey ? "add" : "set");
      dragging.current = true;
    }
    setActive({ r, c });
  };
  const enter = (r: number, c: number) => {
    if (!dragging.current || !anchor.current) return;
    if (active && active.r === r && active.c === c) return;
    pick({ r0: anchor.current.r, c0: anchor.current.c, r1: r, c1: c }, "extend");
    setActive({ r, c });
  };
  const pickColumn = (c: number, e: React.MouseEvent) => {
    const rect = { r0: 0, c0: c, r1: lastR, c1: c };
    if (e.shiftKey && anchor.current) pick({ r0: 0, c0: anchor.current.c, r1: lastR, c1: c }, "extend");
    else {
      anchor.current = { r: 0, c };
      pick(rect, e.metaKey || e.ctrlKey ? "add" : "set");
    }
    setActive({ r: 0, c });
    scroller.current?.focus({ preventScroll: true });
  };
  const pickRow = (e: RPointerEvent, r: number) => {
    if (e.button !== 0) return;
    if (e.pointerType === "touch") {
      onTap(e, () => {
        anchor.current = { r, c: 0 };
        pick({ r0: r, c0: 0, r1: r, c1: lastC }, "add");
        setActive({ r, c: 0 });
      });
      return;
    }
    e.preventDefault();
    if (e.shiftKey && anchor.current) pick({ r0: anchor.current.r, c0: 0, r1: r, c1: lastC }, "extend");
    else {
      anchor.current = { r, c: 0 };
      pick({ r0: r, c0: 0, r1: r, c1: lastC }, e.metaKey || e.ctrlKey ? "add" : "set");
    }
    setActive({ r, c: 0 });
    scroller.current?.focus({ preventScroll: true });
  };

  // What is picked: each cell once, however the rectangles overlap.
  const stats = useMemo(() => {
    if (!sel.length) return null;
    const seen = new Set<string>();
    let cells = 0;
    let nums = 0;
    let sum = 0;
    let min = Infinity;
    let max = -Infinity;
    let waiting = 0;
    for (const x of sel.map(norm)) {
      for (let r = x.r0; r <= x.r1; r++) {
        const row = view[r]?.original;
        if (!row) continue;
        for (let c = x.c0; c <= x.c1; c++) {
          const col = cols[c];
          if (!col) continue;
          const k = r + ":" + c;
          if (seen.has(k)) continue;
          seen.add(k);
          const s = specOf[col.id];
          const v = s.sen ? s.sen(row) : null;
          if (v != null) {
            nums++;
            sum += v;
            if (row.provisional) waiting += v;
            if (v < min) min = v;
            if (v > max) max = v;
            cells++;
          } else if (s.text(row) !== "") cells++;
        }
      }
    }
    return { cells, nums, sum, min, max, waiting, avg: nums ? Math.round(sum / nums) : 0 };
  }, [sel, view, cols]);

  const totals = useMemo(() => {
    let inn = 0;
    let out = 0;
    let waiting = 0;
    for (const r of shown) {
      if (r.provisional) {
        waiting += r.nwe; // kept apart: never inside money in, money out or the net
        continue;
      }
      if (r.nwe > 0) inn += r.nwe;
      else out -= r.nwe;
    }
    return { inn, out, net: inn - out, waiting, waitingRows: shown.filter((r) => r.provisional).length };
  }, [shown]);

  // ── The grid's rows, drawn only where you can see them ──
  const virt = useVirtualizer({ count: view.length, getScrollElement: () => scroller.current, estimateSize: () => ROW_H, overscan: 12 });

  const reveal = (r: number, c: number) => {
    virt.scrollToIndex(r, { align: "auto" });
    const el = scroller.current;
    if (!el) return;
    const x0 = lefts[c];
    const x1 = x0 + (cols[c]?.getSize() ?? 0);
    if (x0 - NUM_W < el.scrollLeft) el.scrollLeft = x0 - NUM_W;
    else if (x1 > el.scrollLeft + el.clientWidth) el.scrollLeft = x1 - el.clientWidth;
  };

  // While the button is held: the cell under the pointer ends the range, and dragging past an edge keeps scrolling.
  const edge = (e: React.PointerEvent) => {
    const el = scroller.current;
    if (!dragging.current || !el) return;
    if (!(e.buttons & 1)) {
      dragging.current = false;
      return;
    }
    const hit = document.elementFromPoint(e.clientX, e.clientY)?.closest<HTMLElement>("[data-cell]");
    if (hit) {
      const [r, c] = hit.dataset.cell!.split(":").map(Number);
      enter(r, c);
    }
    const b = el.getBoundingClientRect();
    const dy = e.clientY < b.top + 48 ? -18 : e.clientY > b.bottom - 36 ? 18 : 0;
    const dx = e.clientX < b.left + NUM_W + 20 ? -18 : e.clientX > b.right - 24 ? 18 : 0;
    if (dx || dy) el.scrollBy(dx, dy);
  };

  const [openKey, setOpenKey] = useState<string | null>(null);
  const openRow = openKey ? rows?.find((r) => r.key === openKey) : undefined;

  const copy = () => {
    if (!sel.length) return;
    const blocks = sel.map(norm).map((x) => {
      const lines: string[] = [];
      for (let r = x.r0; r <= x.r1; r++) {
        const row = view[r]?.original;
        if (!row) continue;
        const cells: string[] = [];
        for (let c = x.c0; c <= x.c1; c++) cells.push(specOf[cols[c].id].text(row).replace(/\s+/g, " "));
        lines.push(cells.join("\t"));
      }
      return lines.join("\n");
    });
    navigator.clipboard?.writeText(blocks.join("\n")).then(
      () => flash("Copied"),
      () => flash("Couldn't copy"),
    );
  };
  const [note, setNote] = useState<string | null>(null);
  const flash = (s: string) => {
    setNote(s);
    window.setTimeout(() => setNote(null), 1400);
  };

  const key = (e: React.KeyboardEvent) => {
    const mod = e.metaKey || e.ctrlKey;
    if (mod && e.key.toLowerCase() === "a") {
      e.preventDefault();
      anchor.current = { r: 0, c: 0 };
      setSel([{ r0: 0, c0: 0, r1: lastR, c1: lastC }]);
      return;
    }
    if (mod && e.key.toLowerCase() === "c") {
      e.preventDefault();
      copy();
      return;
    }
    if (e.key === "Escape") {
      setSel([]);
      setActive(null);
      return;
    }
    if (!active) return;
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      const row = view[active.r]?.original;
      if (row && !row.provisional) setOpenKey(row.key);
      return;
    }
    const move: Record<string, [number, number]> = { ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1] };
    let d = move[e.key];
    if (e.key === "PageDown") d = [Math.floor((scroller.current?.clientHeight ?? 320) / ROW_H) - 1, 0];
    if (e.key === "PageUp") d = [-(Math.floor((scroller.current?.clientHeight ?? 320) / ROW_H) - 1), 0];
    if (!d) return;
    e.preventDefault();
    const from = e.shiftKey ? (sel.length ? { r: sel[sel.length - 1].r1, c: sel[sel.length - 1].c1 } : active) : active;
    let r = from.r + d[0];
    let c = from.c + d[1];
    if (mod) {
      if (d[0]) r = d[0] > 0 ? lastR : 0;
      if (d[1]) c = d[1] > 0 ? lastC : 0;
    }
    r = Math.max(0, Math.min(lastR, r));
    c = Math.max(0, Math.min(lastC, c));
    if (e.shiftKey && anchor.current) pick({ r0: anchor.current.r, c0: anchor.current.c, r1: r, c1: c }, "extend");
    else {
      anchor.current = { r, c };
      setSel([{ r0: r, c0: c, r1: r, c1: c }]);
      setActive({ r, c });
    }
    reveal(r, c);
  };

  if (err) return <div className="p-6"><ErrorNote error={err} /></div>;
  if (!rows) return <Spinner className="py-40" />;

  const filtered = f.q || f.month || f.category || f.acct.length || f.flow.length || f.cat.length || f.bill.length || f.stmt.length || f.from || f.to || f.min != null || f.max != null;
  const inSel = (r: number, c: number) => sel.some((x) => within(x, r, c));

  return (
    <div className={cn("flex min-h-[420px] flex-col", embedded ? "min-h-0 flex-1" : "h-[calc(100svh-3rem)]")}>
      {/* Title and filters */}
      <div className="shrink-0 space-y-3 border-b bg-background px-4 pt-4 pb-3 md:px-6">
        <div className="flex flex-wrap items-end justify-between gap-x-6 gap-y-1">
          <div className="min-w-0">
            {!embedded && <h1 className="text-[24px] leading-tight md:text-[26px]">Spreadsheet</h1>}
            <p className="text-[13px] text-muted-foreground max-sm:hidden">
              Drag across amounts to total them. ⌘ or Ctrl-click to add more; click a column name to select all of it.
            </p>
          </div>
          <div className="flex items-center gap-3">
            {rows.some((r) => r.provisional) && <PendingKey className="max-md:hidden" />}
            <ColumnsMenu table={table} />
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-full sm:w-64">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={f.q}
              onChange={(e) => setQ({ q: e.target.value || null })}
              placeholder="Search wording, names, labels…"
              className="h-8 pl-8 text-[13px]"
            />
          </div>
          <Facet
            label="Account"
            chosen={f.acct}
            options={accounts.map((a) => ({ value: a.id, label: a.label, n: facets.acct.get(a.id)?.n ?? 0 }))}
            onChange={(v) => setQ({ account: v.join(",") || null })}
          />
          <Facet
            label="What it did"
            chosen={f.flow}
            options={(["expense", "income", "internal", "debt_service", "unknown"] as Flow[]).map((k) => ({
              value: k,
              label: flowWords[k],
              n: facets.flow.get(k)?.n ?? 0,
              dot: flowVar[k],
            }))}
            onChange={(v) => setQ({ flow: v.join(",") || null })}
          />
          <Facet
            label="Category"
            searchable
            chosen={f.cat}
            options={cats.map((k) => ({ value: k, label: k === "—" ? "No category" : leaf(k), n: facets.cat.get(k)?.n ?? 0 }))}
            onChange={(v) => setQ({ cat: v.join(",") || null })}
          />
          <Facet
            label="Bill"
            chosen={f.bill}
            options={(["subscription", "instalment", "loan", "rent", "bill", "none"] as const)
              .map((k) => ({ value: k, label: k === "none" ? "Not a bill" : billKindWords[k], n: facets.bill.get(k)?.n ?? 0 }))
              .filter((o) => o.n > 0 || f.bill.includes(o.value))}
            onChange={(v) => setQ({ bill: v.join(",") || null })}
          />
          <Facet
            label="Statement"
            chosen={f.stmt}
            options={[
              { value: "on", label: "On a statement", n: facets.stmt.get("on")?.n ?? 0 },
              { value: "waiting", label: "Not on a statement yet", n: facets.stmt.get("waiting")?.n ?? 0, dot: "var(--provisional)" },
            ]}
            onChange={(v) => setQ({ stmt: v.join(",") || null })}
          />
          <MonthRange
            months={months}
            from={f.from.slice(0, 7)}
            to={f.to.slice(0, 7)}
            onChange={(a, b) => setQ({ month: null, from: a ? `${a}-01` : null, to: b ? monthDays(b, b)[1] : null })}
          />
          <AmountRange min={q.get("min") ?? ""} max={q.get("max") ?? ""} onChange={(a, b) => setQ({ min: a || null, max: b || null })} />
          {filtered && (
            <Button
              variant="ghost"
              size="sm"
              className="h-8 text-muted-foreground"
              onClick={() => setQ({ q: null, account: null, month: null, category: null, flow: null, cat: null, bill: null, stmt: null, from: null, to: null, min: null, max: null })}
            >
              <X /> Clear
            </Button>
          )}
        </div>
      </div>

      {/* The grid */}
      <div
        ref={scroller}
        tabIndex={0}
        onKeyDown={key}
        onPointerMove={edge}
        className="no-scrollbar relative min-h-0 flex-1 overflow-auto bg-card outline-none select-none [overscroll-behavior:contain]"
        aria-label="Transactions spreadsheet"
        role="grid"
        aria-rowcount={view.length}
      >
        <div style={{ width, minWidth: "100%" }}>
          {/* Header */}
          <div className="sticky top-0 z-20 flex h-9 border-b bg-muted/95 text-[12px] backdrop-blur" style={{ width }}>
            <div
              className="sticky left-0 z-10 flex shrink-0 items-center justify-center border-r bg-muted text-[11px] text-faint"
              style={{ width: NUM_W }}
              title="Select all (⌘A)"
              onClick={() => {
                anchor.current = { r: 0, c: 0 };
                setSel([{ r0: 0, c0: 0, r1: lastR, c1: lastC }]);
              }}
            >
              #
            </div>
            {table.getHeaderGroups()[0].headers.map((h, c) => {
              const s = specOf[h.column.id];
              const sorted = h.column.getIsSorted();
              const colOn = sel.some((x) => {
                const k = norm(x);
                return c >= k.c0 && c <= k.c1;
              });
              return (
                <div
                  key={h.id}
                  role="columnheader"
                  className={cn(
                    "group/h relative flex shrink-0 cursor-pointer items-center gap-1 border-r px-2.5 font-medium text-muted-foreground hover:bg-accent",
                    s.kind === "money" && "justify-end",
                    colOn && "bg-highlight-soft text-foreground",
                  )}
                  style={{ width: h.getSize() }}
                  title={s.hint ? `${s.label}: ${s.hint}. Click to select the column.` : `Click to select the column`}
                  onClick={(e) => pickColumn(c, e)}
                >
                  <span className="truncate">{flexRender(h.column.columnDef.header, h.getContext())}</span>
                  <button
                    className={cn(
                      "flex size-5 shrink-0 items-center justify-center rounded text-faint hover:bg-background hover:text-foreground",
                      !sorted && "opacity-0 group-hover/h:opacity-100",
                    )}
                    aria-label={`Sort by ${s.label}`}
                    onClick={(e) => {
                      e.stopPropagation();
                      h.column.toggleSorting(undefined, e.shiftKey);
                    }}
                  >
                    {sorted === "asc" ? <ArrowUp className="size-3.5" /> : sorted === "desc" ? <ArrowDown className="size-3.5" /> : <ArrowUpDown className="size-3.5" />}
                  </button>
                  <div
                    onPointerDown={(e) => e.stopPropagation()}
                    onClick={(e) => e.stopPropagation()}
                    onMouseDown={h.getResizeHandler()}
                    onTouchStart={h.getResizeHandler()}
                    onDoubleClick={() => h.column.resetSize()}
                    className={cn(
                      "absolute top-0 -right-[3px] z-10 h-full w-[6px] cursor-col-resize",
                      h.column.getIsResizing() ? "bg-highlight" : "hover:bg-highlight/50",
                    )}
                  />
                </div>
              );
            })}
          </div>

          {/* Rows */}
          <div className="relative" style={{ height: virt.getTotalSize() }}>
            {virt.getVirtualItems().map((vi) => {
              const row = view[vi.index];
              const r = row.original;
              const rowOn = active?.r === vi.index;
              return (
                <div
                  key={r.key}
                  className={cn("absolute left-0 flex border-b text-[13px]", r.provisional && "bg-provisional/[0.05]")}
                  style={{ top: vi.start, height: ROW_H, width }}
                  onDoubleClick={() => !r.provisional && setOpenKey(r.key)}
                  title={r.provisional ? "From Maybank2u, not on a statement yet" : undefined}
                >
                  <div
                    className={cn(
                      "sticky left-0 z-10 flex shrink-0 cursor-pointer items-center justify-end border-r bg-card pr-2 text-[11px] text-faint tabular-nums hover:text-foreground",
                      rowOn && "bg-muted text-foreground",
                      r.provisional && "shadow-[inset_3px_0_0_var(--provisional)]",
                    )}
                    style={{ width: NUM_W }}
                    onPointerDown={(e) => pickRow(e, vi.index)}
                  >
                    {vi.index + 1}
                  </div>
                  {cols.map((col, c) => {
                    const s = specOf[col.id];
                    const on = inSel(vi.index, c);
                    const isActive = active?.r === vi.index && active?.c === c;
                    const v = s.sen ? s.sen(r) : null;
                    return (
                      <div
                        key={col.id}
                        role="gridcell"
                        aria-selected={on}
                        className={cn(
                          "relative flex shrink-0 items-center overflow-hidden border-r px-2.5 whitespace-nowrap",
                          s.kind === "money" && "justify-end",
                          on && "bg-highlight-soft/80",
                          isActive && "z-[1] outline-2 -outline-offset-2 outline-highlight",
                        )}
                        style={{ width: col.getSize() }}
                        data-cell={`${vi.index}:${c}`}
                        onPointerDown={(e) => down(e, vi.index, c)}
                      >
                        {s.sen ? (
                          v == null ? null : (
                            <span
                              className={cn(
                                "num",
                                s.id === "amount" && v > 0 && "text-positive-ink",
                                s.id === "amount" && r.flow_type === "unknown" && "text-warning-ink",
                                r.provisional && "text-provisional-ink",
                              )}
                            >
                              {rm(v, { sign: s.id === "amount" })}
                            </span>
                          )
                        ) : s.cell ? (
                          s.cell(r)
                        ) : (
                          <span className="truncate">{s.text(r)}</span>
                        )}
                      </div>
                    );
                  })}
                </div>
              );
            })}
          </div>

          {/* What each column adds up to, over the rows shown */}
          <div className="sticky bottom-0 z-20 flex h-9 border-t bg-muted/95 text-[12px] backdrop-blur" style={{ width }}>
            <div className="sticky left-0 z-10 flex shrink-0 items-center justify-end border-r bg-muted pr-2 text-[11px] text-faint" style={{ width: NUM_W }}>
              Σ
            </div>
            {cols.map((col) => {
              const s = specOf[col.id];
              let body: ReactNode = null;
              if (s.sen) {
                let sum = 0;
                for (const r of shown) sum += s.sen(r) ?? 0;
                body = s.id === "balance" ? null : <span className="num font-medium text-foreground">{rm(sum, { sign: s.id === "amount" })}</span>;
              } else if (s.id === "description") body = <span className="text-muted-foreground">{shown.length.toLocaleString()} rows</span>;
              else if (s.id === "date" && shown.length)
                body = (
                  <span className="truncate text-muted-foreground">
                    {monthName(shown.reduce((a, r) => (r.date < a ? r.date : a), shown[0].date).slice(0, 7))} –{" "}
                    {monthName(shown.reduce((a, r) => (r.date > a ? r.date : a), shown[0].date).slice(0, 7))}
                  </span>
                );
              return (
                <div key={col.id} className={cn("flex shrink-0 items-center overflow-hidden border-r px-2.5", s.kind === "money" && "justify-end")} style={{ width: col.getSize() }}>
                  {body}
                </div>
              );
            })}
          </div>
        </div>
        {!view.length && <div className="absolute inset-x-0 top-24 text-center text-[13px] text-muted-foreground">No rows match these filters.</div>}
      </div>

      {/* The status bar: what's picked, or what's shown */}
      <div className="flex min-h-10 shrink-0 flex-wrap items-center gap-x-5 gap-y-1 border-t bg-background px-4 py-1.5 text-[12.5px] md:px-6">
        {stats ? (
          <>
            <Stat label="Selected" value={`${stats.cells.toLocaleString()} ${stats.cells === 1 ? "cell" : "cells"}`} />
            {stats.nums > 0 && (
              <>
                <Stat label="Sum" value={rm(stats.sum)} strong />
                {stats.waiting !== 0 && <Stat label="of which not on a statement yet" value={rm(stats.waiting)} pending />}
                {stats.nums > 1 && <Stat label="Average" value={rm(stats.avg)} />}
                {stats.nums > 1 && <Stat label="Min" value={rm(stats.min)} />}
                {stats.nums > 1 && <Stat label="Max" value={rm(stats.max)} />}
                <Stat label="Amounts" value={stats.nums.toLocaleString()} />
              </>
            )}
            <div className="ml-auto flex items-center gap-1">
              {note && <span className="text-positive-ink">{note}</span>}
              <Button variant="ghost" size="sm" className="h-7 text-muted-foreground" onClick={copy} title="Copy for Excel (⌘C)">
                <Copy /> Copy
              </Button>
              {active && view[active.r] && !view[active.r].original.provisional && (
                <Button variant="ghost" size="sm" className="h-7 text-muted-foreground" onClick={() => setOpenKey(view[active.r].original.key)} title="Open this row (Enter)">
                  <PanelRightOpen /> Open row
                </Button>
              )}
              <Button variant="ghost" size="sm" className="h-7 text-muted-foreground" onClick={() => (setSel([]), setActive(null))} title="Esc">
                <X />
              </Button>
            </div>
          </>
        ) : (
          <>
            <Stat label="Rows" value={shown.length.toLocaleString()} />
            <Stat label="Money in" value={rm(totals.inn)} />
            <Stat label="Money out" value={rm(totals.out)} />
            <Stat label="Net" value={rm(totals.net, { sign: true })} strong />
            {totals.waitingRows > 0 && (
              <Stat label={`${totals.waitingRows} not on a statement yet`} value={rm(totals.waiting, { sign: true })} pending />
            )}
            <span className="ml-auto text-faint max-md:hidden">Drag over cells to total them · Enter opens a row · ⌘C copies</span>
            <span className="ml-auto text-faint md:hidden">Tap amounts to total them</span>
          </>
        )}
      </div>

      <NetScope show={!filtered && !sel.length} />

      <Drawer
        open={!!openKey}
        onClose={() => setOpenKey(null)}
        title={openRow ? (openRow.display_name ?? openRow.description) : "Row"}
        description={openRow ? `${day(openRow.date)} · ${accountLabel(openRow.account_type, openRow.account_name, openRow.account)}` : undefined}
      >
        {openKey && (
          <RowPanel
            rowKey={openKey}
            categories={categories}
            onChanged={() => {
              setN((x) => x + 1);
              reloadCats();
            }}
            onOpen={(k) => setOpenKey(k)}
          />
        )}
      </Drawer>
    </div>
  );
}

function Stat({ label, value, strong, pending }: { label: string; value: string; strong?: boolean; pending?: boolean }) {
  return (
    <span className="flex items-baseline gap-1.5 whitespace-nowrap">
      <span className={pending ? "text-provisional-ink" : "text-muted-foreground"}>{label}</span>
      <span className={cn("num", strong ? "text-[14px] font-semibold" : pending ? "text-provisional-ink" : "text-foreground")}>{value}</span>
    </span>
  );
}

// ── Filter controls ───────────────────────────────────────────────────────────────────────────────────────────

/// A filter button that opens a list of choices with how many rows each would show.
function Facet({
  label,
  chosen,
  options,
  onChange,
  searchable,
}: {
  label: string;
  chosen: string[];
  options: { value: string; label: string; n: number; dot?: string }[];
  onChange: (v: string[]) => void;
  searchable?: boolean;
}) {
  const [find, setFind] = useState("");
  const shownOpts = options.filter((o) => !find || o.label.toLowerCase().includes(find.toLowerCase()));
  const toggle = (v: string) => onChange(chosen.includes(v) ? chosen.filter((x) => x !== v) : [...chosen, v]);
  const one = chosen.length === 1 ? options.find((o) => o.value === chosen[0])?.label : null;
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm" className={cn("h-8 max-w-[15rem] gap-1.5 text-[13px] font-normal", chosen.length && "border-highlight/50 bg-highlight-soft/60")}>
          <span className="text-muted-foreground">{label}</span>
          {chosen.length > 0 && <span className="truncate font-medium">{one ?? `${chosen.length} selected`}</span>}
          <ChevronDown className="size-3.5 text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 rounded-xl p-0">
        {searchable && (
          <div className="border-b p-2">
            <Input autoFocus value={find} onChange={(e) => setFind(e.target.value)} placeholder={`Find a ${label.toLowerCase()}`} className="h-8 text-[13px]" />
          </div>
        )}
        <div className="max-h-[320px] overflow-y-auto p-1">
          {shownOpts.map((o) => (
            <label key={o.value} className="flex cursor-pointer items-center gap-2.5 rounded-md px-2 py-1.5 text-[13px] hover:bg-accent">
              <Checkbox checked={chosen.includes(o.value)} onCheckedChange={() => toggle(o.value)} />
              {o.dot && <span className="size-2 shrink-0 rounded-full" style={{ background: o.dot }} />}
              <span className={cn("min-w-0 flex-1 truncate", o.n === 0 && !chosen.includes(o.value) && "text-faint")}>{o.label}</span>
              <span className="num text-[12px] text-muted-foreground">{o.n.toLocaleString()}</span>
            </label>
          ))}
          {!shownOpts.length && <div className="px-2 py-3 text-center text-[12.5px] text-muted-foreground">Nothing matches.</div>}
        </div>
        {chosen.length > 0 && (
          <div className="border-t p-1">
            <Button variant="ghost" size="sm" className="h-7 w-full justify-start text-muted-foreground" onClick={() => onChange([])}>
              <X /> Clear {label.toLowerCase()}
            </Button>
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}

function MonthRange({ months, from, to, onChange }: { months: string[]; from: string; to: string; onChange: (from: string, to: string) => void }) {
  const on = !!(from || to);
  const words = from && to ? (from === to ? monthName(from) : `${monthName(from)} – ${monthName(to)}`) : from ? `from ${monthName(from)}` : to ? `to ${monthName(to)}` : "";
  const last = months[months.length - 1];
  const back = (k: number) => {
    if (!last) return "";
    const [y, m] = last.split("-").map(Number);
    const d = new Date(y, m - 1 - k, 1);
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}`;
  };
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm" className={cn("h-8 gap-1.5 text-[13px] font-normal", on && "border-highlight/50 bg-highlight-soft/60")}>
          <span className="text-muted-foreground">Months</span>
          {on && <span className="font-medium">{words}</span>}
          <ChevronDown className="size-3.5 text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 space-y-3 rounded-xl">
        <div className="flex flex-wrap gap-1.5">
          {[
            ["Last month", back(0), back(0)],
            ["Last 3", back(2), last],
            ["Last 12", back(11), last],
          ].map(([l, a, b]) => (
            <Button key={l} variant="outline" size="xs" onClick={() => onChange(a ?? "", b ?? "")}>
              {l}
            </Button>
          ))}
        </div>
        <div className="grid grid-cols-2 gap-2">
          {(
            [
              ["From", from, (v: string) => onChange(v, to)],
              ["To", to, (v: string) => onChange(from, v)],
            ] as const
          ).map(([l, v, set]) => (
            <label key={l} className="grid gap-1 text-[12px] text-muted-foreground">
              {l}
              <select className={cn(selectClass, "w-full")} value={v} onChange={(e) => set(e.target.value)}>
                <option value="">Any</option>
                {[...months].reverse().map((m) => (
                  <option key={m} value={m}>
                    {monthName(m)}
                  </option>
                ))}
              </select>
            </label>
          ))}
        </div>
        {on && (
          <Button variant="ghost" size="sm" className="h-7 w-full justify-start text-muted-foreground" onClick={() => onChange("", "")}>
            <X /> Any month
          </Button>
        )}
      </PopoverContent>
    </Popover>
  );
}

function AmountRange({ min, max, onChange }: { min: string; max: string; onChange: (min: string, max: string) => void }) {
  const [a, setA] = useState(min);
  const [b, setB] = useState(max);
  useEffect(() => {
    setA(min);
    setB(max);
  }, [min, max]);
  const on = !!(min || max);
  const bad = (s: string) => s !== "" && toSen(s) == null;
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm" className={cn("h-8 gap-1.5 text-[13px] font-normal", on && "border-highlight/50 bg-highlight-soft/60")}>
          <span className="text-muted-foreground">Amount</span>
          {on && <span className="num font-medium">{min && max ? `${min}–${max}` : min ? `≥ ${min}` : `≤ ${max}`}</span>}
          <ChevronDown className="size-3.5 text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-64 space-y-3 rounded-xl">
        <p className="text-[12px] text-muted-foreground">In or out, in ringgit.</p>
        <form
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (!bad(a) && !bad(b)) onChange(a.trim(), b.trim());
          }}
        >
          <div className="grid grid-cols-2 gap-2">
            {(
              [
                ["At least", a, setA],
                ["At most", b, setB],
              ] as const
            ).map(([l, v, set]) => (
              <label key={l} className="grid gap-1 text-[12px] text-muted-foreground">
                {l}
                <Input value={v} inputMode="decimal" placeholder="0.00" onChange={(e) => set(e.target.value)} aria-invalid={bad(v)} className="h-8 text-[13px]" />
              </label>
            ))}
          </div>
          {(bad(a) || bad(b)) && <p className="text-[12px] text-negative-ink">Write an amount like 12.50</p>}
          <div className="flex gap-2">
            <Button type="submit" size="sm" className="h-7">
              <Check /> Apply
            </Button>
            {on && (
              <Button type="button" variant="ghost" size="sm" className="h-7 text-muted-foreground" onClick={() => onChange("", "")}>
                Any amount
              </Button>
            )}
          </div>
        </form>
      </PopoverContent>
    </Popover>
  );
}

function ColumnsMenu({ table }: { table: ReturnType<typeof useReactTable<Row>> }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="sm" className="h-8 text-[13px] font-normal">
          <Columns3 /> Columns
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56">
        <DropdownMenuLabel className="text-[12px] text-muted-foreground">Show columns</DropdownMenuLabel>
        <DropdownMenuSeparator />
        {table.getAllLeafColumns().map((c) => (
          <DropdownMenuCheckboxItem
            key={c.id}
            checked={c.getIsVisible()}
            onCheckedChange={(v) => c.toggleVisibility(!!v)}
            onSelect={(e) => e.preventDefault()}
            className="text-[13px]"
          >
            {specOf[c.id].label}
          </DropdownMenuCheckboxItem>
        ))}
        <DropdownMenuSeparator />
        <DropdownMenuCheckboxItem
          checked={false}
          onSelect={(e) => {
            e.preventDefault();
            table.resetColumnVisibility();
            table.setColumnVisibility(Object.fromEntries(specs.map((s) => [s.id, !s.hidden])));
            table.resetColumnSizing();
          }}
          className="text-[13px] text-muted-foreground"
        >
          Back to the usual columns
        </DropdownMenuCheckboxItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
