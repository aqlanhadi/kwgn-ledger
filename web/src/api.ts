// Typed access to the kwgn-ledger API. Amounts are integer sen everywhere.

export type Flow = "expense" | "income" | "internal" | "debt_service" | "unknown";

export interface Row {
  key: string;
  date: string;
  account: string;
  account_name: string;
  account_type: string;
  type: "debit" | "credit";
  amount: number;
  nwe: number;
  balance: number | null;
  description: string;
  descriptions: string[];
  statement_date: string;
  printed: boolean;
  op_code?: string;
  flow_type: Flow;
  flow_source: string;
  flow_basis: string | null;
  counterparty: string | null;
  counterpart_key: string | null;
  rule_id: number | null;
  rule_name: string | null;
  commitment: string | null;
  commitment_basis: string | null;
  payee_key: string;
  rail: string;
  memo: string;
  display_name: string | null;
  name_source: "you" | "payee" | "rule" | null;
  category_id: number | null;
  category_path: string | null;
  category_source: "you" | "payee" | "rule" | null;
  category_conflict: boolean;
  labels: string[];
  note: string | null;
  has_override: boolean;
  /// Read from Maybank2u, not on a statement yet (the provisional rows; no row panel, never in a confirmed total).
  provisional?: boolean;
  /// The amount in the currency it was paid in, where Maybank2u said (rows not on a statement yet only).
  foreign?: ForeignAmount;
}

export interface LedgerPage {
  rows: Row[];
  total: { rows: number; nwe: number; out: number; in: number; unknown: number };
  limit: number;
  offset: number;
}

export interface Suggestion {
  id: number;
  key: string;
  source: string;
  field: string;
  value: string;
  status: string;
  detail: string;
  date?: string;
  description?: string;
  display_name?: string | null;
  nwe?: number;
  flow_type?: Flow;
  category_path?: string | null;
}

export interface RowDetail {
  row: Row;
  counterpart?: Row;
  suggestions: Suggestion[];
  override?: {
    display_name: string | null;
    flow_type: string | null;
    destination: string | null;
    note: string | null;
    category_id: number | null;
    stale: boolean;
  };
  row_labels: string[];
}

export interface Category {
  id: number;
  parent_id: number | null;
  name: string;
  path: string;
  flow_type: Flow;
  depth: number;
  sort: number;
  rows: number;
  sen: number;
  subtotal: number;
}

export interface Payee {
  payee_key: string;
  display_name: string | null;
  category_id: number | null;
  category_path: string | null;
  note: string | null;
  rows: number;
  out: number;
  in: number;
  first: string;
  last: string;
  flows: string;
  labels: string[];
  orphan: boolean;
}

export interface Condition {
  field: string;
  op: string;
  value: unknown;
}

export interface Rule {
  id: number;
  name: string;
  rationale: string;
  layer: 2 | 3;
  conditions: Condition[];
  actions: {
    flow_type?: string;
    counterparty?: string;
    commitment?: string;
    name?: string;
    category_id?: number;
    labels?: string[];
  };
  priority: number;
  enabled: boolean;
  origin: string;
  hits?: number;
  sen?: number;
}

export interface FieldSpec {
  label: string;
  kind: "text" | "enum" | "amount";
  values?: string[];
  layer3_only?: boolean;
}

export interface Line {
  label: string;
  rows: number;
  sen: number;
}

export interface CheckResult {
  ran_at: string;
  took: string;
  ledger: Record<string, number>;
  checks: { section: number; title: string; name: string; status: "PASS" | "FAIL" | "WARN"; detail: string }[];
  passed: number;
  failed: number;
  warned: number;
  identity: Line[];
  bank_movement: number;
  coverage: Line[];
  buckets: Line[];
  figures: Record<string, number>;
  notes: string[];
}

export interface ImportReport {
  outcomes: { file: string; account?: string; statement?: string; rows: number; status: string; detail?: string }[];
  added: number;
  already: number;
  refused: number;
  failed: number;
  rows_added: number;
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export const authEvents = new EventTarget();

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, headers: {} };
  if (body instanceof FormData) {
    init.body = body;
  } else if (body !== undefined) {
    init.body = JSON.stringify(body);
    (init.headers as Record<string, string>)["Content-Type"] = "application/json";
  }
  const res = await fetch(path, init);
  const text = await res.text();
  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = { error: text };
  }
  if (!res.ok) {
    if (res.status === 401) authEvents.dispatchEvent(new Event("signed-out"));
    const msg = (data as { error?: string })?.error ?? res.statusText;
    throw new ApiError(res.status, msg);
  }
  return data as T;
}

export const api = {
  get: <T>(path: string) => call<T>("GET", path),
  post: <T>(path: string, body?: unknown) => call<T>("POST", path, body ?? {}),
  put: <T>(path: string, body: unknown) => call<T>("PUT", path, body),
  del: <T>(path: string) => call<T>("DELETE", path),
};

export function qs(params: Record<string, string | number | undefined | null>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== "") p.set(k, String(v));
  }
  const s = p.toString();
  return s ? "?" + s : "";
}

// ── Not on a statement yet, read like statement rows (internal/provisional) ──

/// An amount in another currency: hundredths of it, in the row's own sign. Never added up: the RM amount is what the
/// bank charged.
export interface ForeignAmount {
  amount: number;
  currency: string;
}

export interface ProvisionalRow {
  key: string;
  account: string;
  account_type: string;
  account_name: string;
  date: string;
  type: "debit" | "credit";
  amount: number;
  nwe: number;
  description: string;
  flow_type: Flow;
  flow_source: string;
  flow_basis: string;
  counterparty: string;
  commitment: string;
  payee_key: string;
  display_name: string;
  category_id: number | null;
  category_path: string | null;
  foreign?: ForeignAmount;
}

export interface ProvisionalMonth {
  month: string;
  income: number;
  spending: number;
  internal: number;
  debt: number;
  unknown: number;
  net: number;
}

export interface Bridge {
  account: string;
  name: string;
  account_type: string;
  statement?: string;
  closing: number;
  rows: number;
  since: number;
  expected: number;
  shown?: number;
  state: string;
  detail: string;
  as_of?: string;
}

export interface Provisional {
  rows: ProvisionalRow[];
  months: ProvisionalMonth[];
  held: number;
  held_sen: number;
  bridges: Bridge[];
}

/// A provisional row in the ledger's Row shape, so tables can list both.
export function provisionalAsRow(p: ProvisionalRow): Row {
  return {
    key: "pending:" + p.key,
    date: p.date,
    account: p.account,
    account_name: p.account_name,
    account_type: p.account_type,
    type: p.type,
    amount: p.amount,
    nwe: p.nwe,
    balance: null,
    description: p.description,
    descriptions: [p.description],
    statement_date: "",
    printed: false,
    flow_type: p.flow_type,
    flow_source: p.flow_source,
    flow_basis: p.flow_basis || null,
    counterparty: p.counterparty || null,
    counterpart_key: null,
    rule_id: null,
    rule_name: null,
    commitment: p.commitment || null,
    commitment_basis: null,
    payee_key: p.payee_key,
    rail: "",
    memo: "",
    display_name: p.display_name || null,
    name_source: p.display_name ? "payee" : null,
    category_id: p.category_id,
    category_path: p.category_path,
    category_source: p.category_id ? "payee" : null,
    category_conflict: false,
    labels: [],
    note: null,
    has_override: false,
    provisional: true,
    foreign: p.foreign,
  };
}
