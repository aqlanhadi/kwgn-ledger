import type { Flow, ForeignAmount } from "./api";

// Ringgit from integer sen, exactly (no floating point).
export function rm(sen: number, opts: { sign?: boolean; bare?: boolean } = {}): string {
  const neg = sen < 0;
  const abs = Math.abs(sen);
  const whole = Math.floor(abs / 100).toLocaleString("en-MY");
  const frac = String(abs % 100).padStart(2, "0");
  const body = `${whole}.${frac}`;
  const prefix = opts.bare ? "" : "RM ";
  if (neg) return `−${prefix}${body}`;
  if (opts.sign && sen > 0) return `+${prefix}${body}`;
  return `${prefix}${body}`;
}

/// What you have, in words: below zero it is money owed, "You owe RM 40.00", never "−RM 40.00" (04-UX §3, rule 8).
/// A payment going out keeps its "−" through `rm`; this is for a balance.
export function have(sen: number): string {
  return sen < 0 ? `You owe ${rm(-sen)}` : rm(sen);
}

// The everyday sign for a currency; a code with none shows as itself.
const currencySigns: Record<string, string> = {
  SGD: "S$", USD: "US$", IDR: "Rp", AUD: "A$", HKD: "HK$", TWD: "NT$", NZD: "NZ$", CAD: "C$", EUR: "€", GBP: "£",
  JPY: "¥", CNY: "CN¥", THB: "฿", KRW: "₩", PHP: "₱", VND: "₫", INR: "₹",
};
// Currencies nobody counts in cents: whole amounts drop the ".00".
const wholeCurrencies = new Set(["IDR", "JPY", "KRW", "VND"]);

// An amount in another currency, from integer hundredths, without its sign (the RM amount beside it says which way
// it went): "S$ 45.15", "Rp 987,000".
export function foreignMoney(f: ForeignAmount): string {
  const abs = Math.abs(f.amount);
  const whole = Math.floor(abs / 100).toLocaleString("en-MY");
  const cents = abs % 100;
  const body = cents === 0 && wholeCurrencies.has(f.currency) ? whole : `${whole}.${String(cents).padStart(2, "0")}`;
  return `${currencySigns[f.currency] ?? f.currency} ${body}`;
}

// Plain words for each flow (04-UX §3: say what happened to the money).
export const flowWords: Record<Flow, string> = {
  expense: "Spent",
  income: "Earned",
  internal: "Moved to your own",
  debt_service: "Paid down debt",
  unknown: "Not yet explained",
};

export const flowShort: Record<Flow, string> = {
  expense: "Spent",
  income: "Earned",
  internal: "Moved",
  debt_service: "Debt",
  unknown: "Not explained",
};

export const sourceWords: Record<string, string> = {
  manual: "you decided",
  structural: "fact: account type",
  paired: "fact: both sides seen",
  counterparty: "the bank's wording",
  recurring: "regular payments",
  rule: "your rule",
  unknown: "nothing says yet",
};

// How strong a reading is: proven > inferred > rule > unknown.
export function strength(source: string): "proven" | "inferred" | "rule" | "unknown" {
  if (source === "manual" || source === "structural" || source === "paired") return "proven";
  if (source === "counterparty" || source === "recurring") return "inferred";
  if (source === "rule") return "rule";
  return "unknown";
}

export function monthName(m: string): string {
  const [y, mo] = m.split("-").map(Number);
  return new Date(y, mo - 1, 1).toLocaleDateString("en-MY", { month: "short", year: "numeric" });
}

/// "Sep", or "Sep 2025" when it isn't this year.
export function monthShort(m: string): string {
  const [y, mo] = m.split("-").map(Number);
  const d = new Date(y, mo - 1, 1);
  return d.toLocaleDateString("en-MY", y === new Date().getFullYear() ? { month: "short" } : { month: "short", year: "numeric" });
}

export function shortDate(d: string): string {
  const [y, m, day] = d.split("-").map(Number);
  return new Date(y, m - 1, day).toLocaleDateString("en-MY", { day: "numeric", month: "short", year: "2-digit" });
}

/// "28 Oct": a day, with the year only when asked ("28 Oct 2026") or when it isn't this year's.
export function dayMonth(d: string, always = false): string {
  const [y, m, day] = d.split("-").map(Number);
  const here = new Date().getFullYear();
  return new Date(y, m - 1, day).toLocaleDateString("en-MY", { day: "numeric", month: "short", ...(always || y !== here ? { year: "numeric" } : {}) });
}

export function accountLabel(type: string, name: string, number: string): string {
  const tail = number.replace(/\D/g, "").slice(-4);
  if (type === "ewallet") return `TnG eWallet`;
  return `${titleCase(name)} ··${tail}`;
}

export function titleCase(s: string): string {
  return s
    .toLowerCase()
    .replace(/\b([a-z])/g, (c) => c.toUpperCase())
    .replace(/\bMae\b/, "MAE")
    .replace(/\bAmex\b/, "AMEX")
    .replace(/-I\b/, "-i");
}

// A counterparty key in plain words.
export function counterpartyWords(cp: string | null): string {
  if (!cp) return "";
  const [kind, ...rest] = cp.split(":");
  const v = rest.join(":");
  switch (kind) {
    case "merchant":
      return v === "?" ? "payee not printed" : v;
    case "pocket":
      return `savings pocket ${v}`;
    case "wallet":
      return v === "tng" ? "your TnG eWallet" : v === "physical-cash" ? "cash in hand" : v;
    case "account":
      if (v === "own-untracked") return "your own account (not loaded)";
      return /\d/.test(v) ? `your account ··${v.slice(-4)}` : `your ${v.toUpperCase()} account`;
    case "lent":
      return `money you lent to ${v.charAt(0).toUpperCase()}${v.slice(1)}`;
    case "card":
      return v === "unmatched" ? "a card (statement not loaded)" : v;
    case "payroll":
      return `employer ${v}`;
    case "loan":
      return `loan ${v}`;
    case "instrument":
      return v === "egold" ? "Maybank gold" : v;
    default:
      return cp;
  }
}

// The identity's five readings (the checks' labels name the model's terms), in plain words with their flow colour.
const identityWords: [string, string, string][] = [
  ["earned", flowWords.income, "var(--flow-income)"],
  ["spent", flowWords.expense, "var(--flow-expense)"],
  ["moved", flowWords.internal, "var(--flow-internal)"],
  ["paid", flowWords.debt_service, "var(--flow-debt)"],
  ["not yet", flowWords.unknown, "var(--flow-unknown)"],
];
/// [key, plain words, colour] for one identity line.
export const identityOf = (label: string): [string, string, string] =>
  identityWords.find(([k]) => label.startsWith(k)) ?? [label, label, "var(--faint)"];

// ── Bills: standing payments (layer 2's commitments) ──

export type BillKind = "loan" | "rent" | "instalment" | "subscription" | "bill";

/// A commitment's kind, from its prefix (the same table as internal/bills.KindOf).
export function billKind(commitment: string): BillKind {
  const p = commitment.split(":")[0];
  if (p === "card-installment") return "instalment";
  if (p === "recurring") return "subscription";
  if (p === "rent") return "rent";
  if (["car-hp", "hp", "loan", "mortgage", "ptptn"].includes(p)) return "loan";
  return "bill";
}

export const billKindWords: Record<BillKind, string> = {
  loan: "Loan",
  rent: "Rent",
  instalment: "Instalment plan",
  subscription: "Every month",
  bill: "Bill",
};

/// The tag a row of a bill carries: "monthly", "instalment 19 of 36", "loan", "rent".
export function billTag(commitment: string, description: string): string {
  const k = billKind(commitment);
  if (k === "instalment") {
    const m = description.match(/:(\d{1,3})\/(\d{1,3})\s*$/);
    return m ? `instalment ${Number(m[1])} of ${Number(m[2])}` : "instalment";
  }
  return { loan: "loan", rent: "rent", subscription: "monthly", bill: "bill" }[k];
}

/// The first and last day of a run of months ("2026-11", "2026-12") as days: ["2026-11-01", "2026-12-31"].
export function monthDays(from: string, to: string): [string, string] {
  const [y, m] = to.split("-").map(Number);
  const last = new Date(y, m, 0).getDate();
  return [`${from}-01`, `${to}-${String(last).padStart(2, "0")}`];
}
