import { useEffect, useState, type ReactNode } from "react";
import { Loader2, Repeat } from "lucide-react";
import type { Category, Flow, ForeignAmount } from "../api";
import { billTag, flowShort, flowWords, foreignMoney, have, rm, sourceWords, strength } from "../format";
import { cn } from "@/lib/utils";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";

// The app's own building blocks, on top of shadcn's primitives (components/ui). Every page is made of these:
// PageHeader, Section, Stat, Money, FlowPill, LayerTag, Chip, Empty. web/DESIGN.md says when to use which.

// ── Page structure ──────────────────────────────────────────────────────────────────────────────────────────────

/// The top of every page: an eyebrow (where it sits in the story), the title in Fraunces, a sentence, and actions.
export function PageHeader({
  eyebrow,
  title,
  description,
  actions,
  children,
}: {
  eyebrow?: ReactNode;
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <header className="flex flex-col gap-4 pb-6 md:flex-row md:items-end md:justify-between">
      <div className="min-w-0 space-y-1.5">
        {eyebrow && <div className="eyebrow">{eyebrow}</div>}
        <h1 className="text-[28px] leading-[1.1] md:text-[32px]">{title}</h1>
        {description && <p className="max-w-[68ch] text-[14px] text-muted-foreground">{description}</p>}
        {children}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2 md:justify-end">{actions}</div>}
    </header>
  );
}

/// The page body: a max width, side gutters that shrink on a phone, and the vertical rhythm between sections.
export function Page({ children, wide, className }: { children: ReactNode; wide?: boolean; className?: string }) {
  return (
    <div className={cn("mx-auto w-full px-4 pt-5 pb-16 md:px-6 md:pt-8 lg:px-8", wide ? "max-w-[1600px]" : "max-w-[1360px]", className)}>
      {children}
    </div>
  );
}

/// A card with a title row: the unit every page is built from. `flush` lets a table run edge to edge.
export function Section({
  title,
  description,
  action,
  children,
  flush,
  className,
  id,
}: {
  title?: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
  flush?: boolean;
  className?: string;
  id?: string;
}) {
  return (
    <section id={id} className={cn("min-w-0 rounded-xl border bg-card text-card-foreground", className)}>
      {(title || action) && (
        <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2 px-5 pt-4 pb-3">
          <div className="min-w-0 space-y-0.5">
            {title && <h2 className="text-[17px] leading-snug">{title}</h2>}
            {description && <p className="text-[13px] text-muted-foreground">{description}</p>}
          </div>
          {action && <div className="flex shrink-0 flex-wrap items-center gap-2">{action}</div>}
        </div>
      )}
      <div className={cn(flush ? "pb-1" : "px-5 pb-5", !title && !action && !flush && "pt-5")}>{children}</div>
    </section>
  );
}

/// The small uppercase label above a block.
export function Eyebrow({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn("eyebrow", className)}>{children}</div>;
}

/// A key figure: label, a big number in Fraunces, a line under it. `chart` sits to the right (a sparkline).
export function Stat({
  label,
  children,
  hint,
  chart,
  className,
}: {
  label: ReactNode;
  children: ReactNode;
  hint?: ReactNode;
  chart?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("flex min-w-0 flex-col gap-1 rounded-xl border bg-card px-4 py-3.5", className)}>
      <div className="flex items-start justify-between gap-2">
        <div className="eyebrow min-w-0">{label}</div>
        {chart && <div className="-mt-0.5 shrink-0 max-sm:hidden">{chart}</div>}
      </div>
      <div className="num text-[20px] leading-tight font-[450] break-words sm:text-[22px] md:text-[24px]">{children}</div>
      {hint && <div className="text-[12px] leading-snug text-muted-foreground">{hint}</div>}
    </div>
  );
}

// ── Money and what it did ─────────────────────────────────────────────────────────────────────────────────────

/// An amount in Fraunces with tabular digits. Money coming in is green; going out stays ink (spending is not an
/// alarm). `plain` drops the colour; `sign` shows a + on money in.
/// `owing`: a balance, so below zero it reads "You owe RM X" with no minus.
export function Money({ sen, sign, plain, owing, className }: { sen: number; sign?: boolean; plain?: boolean; owing?: boolean; className?: string }) {
  return (
    <span className={cn("num whitespace-nowrap", !plain && sen > 0 && "text-positive-ink", className)}>{owing ? have(sen) : rm(sen, { sign })}</span>
  );
}

export const flowVar: Record<Flow, string> = {
  expense: "var(--flow-expense)",
  income: "var(--flow-income)",
  internal: "var(--flow-internal)",
  debt_service: "var(--flow-debt)",
  unknown: "var(--flow-unknown)",
};

const flowTint: Record<Flow, string> = {
  expense: "tint-flow-expense",
  income: "tint-flow-income",
  internal: "tint-flow-internal",
  debt_service: "tint-flow-debt",
  unknown: "tint-flow-unknown",
};

/// What a row's money did, as a capsule in its flow colour; a dot after it says how sure the reading is.
export function FlowPill({ flow, source, long }: { flow: Flow; source?: string; long?: boolean }) {
  const s = source ? strength(source) : undefined;
  return (
    <span
      className={cn("inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[12px] font-medium whitespace-nowrap", flowTint[flow])}
      title={source ? `${flowWords[flow]} · ${sourceWords[source] ?? source}` : flowWords[flow]}
    >
      {long ? flowWords[flow] : flowShort[flow]}
      {s && s !== "unknown" && <Sureness s={s} />}
    </span>
  );
}

/// How sure a reading is: a filled dot (proven), a ring (the bank's wording), a dashed ring (your rule).
export function Sureness({ s, className }: { s: "proven" | "inferred" | "rule" | "unknown"; className?: string }) {
  return (
    <span
      aria-label={s}
      className={cn(
        "inline-block size-[7px] shrink-0 rounded-full border-[1.5px] border-current",
        s === "proven" && "bg-current",
        s === "rule" && "border-dashed",
        s === "unknown" && "opacity-40",
        className,
      )}
    />
  );
}

/// A coloured dot for legends and lists.
export function Dot({ color, className }: { color: string; className?: string }) {
  return <span className={cn("inline-block size-2 shrink-0 rounded-full", className)} style={{ background: color }} />;
}

/// A row that comes back every month: a subscription, a card instalment, a loan or rent (see the Bills page).
export function RepeatTag({ commitment, description, className }: { commitment: string; description: string; className?: string }) {
  return (
    <span
      className={cn("inline-flex shrink-0 items-center gap-1 rounded-full px-1.5 py-px text-[11px] font-medium whitespace-nowrap tint-highlight", className)}
      title="Comes back every month: see Bills"
    >
      <Repeat className="size-3" strokeWidth={2.25} />
      {billTag(commitment, description)}
    </span>
  );
}

/// Money read from Maybank2u that isn't on a statement yet: violet, with a sign. `plus` writes it as "+ RM x" beside a
/// confirmed figure.
export function Pending({ sen, plus, sign, owing, className }: { sen: number; plus?: boolean; sign?: boolean; owing?: boolean; className?: string }) {
  if (!sen && plus) return null;
  return (
    <span className={cn("num whitespace-nowrap text-provisional-ink", className)} title="From Maybank2u, not on a statement yet">
      {plus ? (sen < 0 ? "− " : "+ ") + rm(Math.abs(sen)) : owing ? have(sen) : rm(sen, { sign })}
    </span>
  );
}

/// A row's amount in the currency it was paid in, shown under its RM amount; never added up.
export function Foreign({ f, className }: { f?: ForeignAmount; className?: string }) {
  if (!f) return null;
  return (
    <div className={cn("num whitespace-nowrap text-[11.5px] text-muted-foreground", className)} title="What it cost in the currency you paid in">
      {foreignMoney(f)}
    </div>
  );
}

/// The key to violet, for any block that shows it.
export function PendingKey({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex items-center gap-1.5 text-[12px] text-muted-foreground", className)}>
      <span className="size-2.5 shrink-0 rounded-[3px] stripes-provisional" />
      from Maybank2u, not on a statement yet
    </span>
  );
}

/// A row that's waiting for its statement.
export function PendingTag({ className }: { className?: string }) {
  return (
    <span
      className={cn("inline-flex shrink-0 items-center rounded-full px-1.5 py-px text-[11px] font-medium whitespace-nowrap tint-provisional", className)}
      title="Read from Maybank2u; it counts once the statement that holds it arrives"
    >
      not on a statement yet
    </span>
  );
}

/// Who decided a value: you, a payee's default, or a rule.
export function Source({ source }: { source: "you" | "payee" | "rule" | null }) {
  if (!source) return null;
  const words = { you: "you", payee: "payee", rule: "auto" }[source];
  return (
    <span
      className={cn(
        "rounded-full px-1.5 py-px text-[10.5px] font-medium tracking-wide uppercase",
        source === "you" ? "tint-highlight" : "bg-muted text-muted-foreground",
      )}
    >
      {words}
    </span>
  );
}

export function Labels({ labels }: { labels: string[] }) {
  if (!labels.length) return null;
  return (
    <span className="inline-flex flex-wrap gap-1">
      {labels.map((l) => (
        <span key={l} className="rounded-full bg-muted px-1.5 py-px text-[11.5px] text-muted-foreground">
          #{l}
        </span>
      ))}
    </span>
  );
}

/// The three layers of a row, as a numbered tag: 1 the bank's facts, 2 what the money did, 3 yours.
export const layerWords = { 1: "From the bank", 2: "What it did", 3: "Yours" } as const;
export function LayerTag({ n, words, className }: { n: 1 | 2 | 3; words?: boolean; className?: string }) {
  return (
    <span className={cn("inline-flex items-center gap-1.5 text-[11px] font-medium text-muted-foreground", className)}>
      <span
        className={cn(
          "inline-flex size-[18px] items-center justify-center rounded-[5px] font-mono text-[10.5px]",
          n === 1 && "bg-foreground/8 text-foreground",
          n === 2 && "tint-highlight",
          n === 3 && "border border-foreground/25 text-foreground",
        )}
      >
        {n}
      </span>
      {words && layerWords[n]}
    </span>
  );
}

/// A small capsule: a status, a count, a filter.
export function Chip({
  tone = "neutral",
  children,
  className,
}: {
  tone?: "neutral" | "positive" | "warning" | "negative" | "highlight";
  children: ReactNode;
  className?: string;
}) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[12px] font-medium whitespace-nowrap",
        tone === "neutral" && "bg-muted text-muted-foreground",
        tone === "positive" && "tint-positive",
        tone === "warning" && "tint-warning",
        tone === "negative" && "tint-negative",
        tone === "highlight" && "tint-highlight",
        className,
      )}
    >
      {children}
    </span>
  );
}

// ── States ──────────────────────────────────────────────────────────────────────────────────────────────────

export function Spinner({ className }: { className?: string }) {
  return (
    <div className={cn("flex justify-center py-16 text-muted-foreground", className)} aria-label="Loading">
      <Loader2 className="size-5 animate-spin" />
    </div>
  );
}

export function ErrorNote({ error }: { error: string | null }) {
  if (!error) return null;
  return <div className="rounded-lg border border-negative/30 tint-negative px-3 py-2 text-[13px]">{error}</div>;
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="px-4 py-10 text-center text-[13px] text-muted-foreground">{children}</div>;
}

// ── Inputs ──────────────────────────────────────────────────────────────────────────────────────────────────

/// A native select styled like the inputs: right for long grouped lists (categories) and on a phone.
export const selectClass =
  "h-9 min-w-0 rounded-lg border border-input bg-card px-2.5 pr-8 text-[13px] outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/40 appearance-none bg-[length:14px] bg-[right_0.6rem_center] bg-no-repeat bg-[url(\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='%238a8a85' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m6 9 6 6 6-6'/%3E%3C/svg%3E\")]";

export function CategoryPicker({
  categories,
  value,
  onChange,
  flow,
  allowNone = true,
  placeholder = "No category",
  className,
}: {
  categories: Category[];
  value: number | null;
  onChange: (id: number | null) => void;
  flow?: Flow;
  allowNone?: boolean;
  placeholder?: string;
  className?: string;
}) {
  // Only offer categories for the kind of money this row is, when known.
  const options = categories.filter((c) => !flow || flow === "unknown" || c.flow_type === flow);
  const groups = new Map<string, Category[]>();
  for (const c of options) {
    const k = c.flow_type;
    groups.set(k, [...(groups.get(k) ?? []), c]);
  }
  const groupName: Record<string, string> = {
    expense: flowWords.expense,
    income: flowWords.income,
    internal: flowWords.internal,
    debt_service: flowWords.debt_service,
  };
  return (
    <select
      className={cn(selectClass, className)}
      value={value ?? ""}
      onChange={(e) => onChange(e.target.value ? Number(e.target.value) : null)}
    >
      {allowNone && <option value="">{placeholder}</option>}
      {[...groups.entries()].map(([g, cs]) => (
        <optgroup key={g} label={groupName[g] ?? g}>
          {cs.map((c) => (
            <option key={c.id} value={c.id}>
              {"  ".repeat(c.depth)}
              {c.name}
            </option>
          ))}
        </optgroup>
      ))}
    </select>
  );
}

export function useCategories(): [Category[], () => void] {
  const [cats, setCats] = useState<Category[]>([]);
  const [n, setN] = useState(0);
  useEffect(() => {
    fetch("/api/categories")
      .then((r) => r.json())
      .then((d) => setCats(d.categories ?? []))
      .catch(() => {});
  }, [n]);
  return [cats, () => setN((x) => x + 1)];
}

// ── Overlays ────────────────────────────────────────────────────────────────────────────────────────────────

/// A panel from the right (full width on a phone) for one thing's details: a row, a payee.
export function Drawer({
  open,
  onClose,
  children,
  title,
  description,
  wide,
  srDescription,
}: {
  open: boolean;
  onClose: () => void;
  children: ReactNode;
  title: ReactNode;
  description?: ReactNode;
  /// Up to 1080px from md: a form with its preview beside it. The body has no bottom padding, for a pinned footer.
  wide?: boolean;
  /// What the panel is, for screen readers, when there's no visible description.
  srDescription?: string;
}) {
  return (
    <Sheet open={open} onOpenChange={(o) => !o && onClose()}>
      <SheetContent
        side="right"
        className={cn("w-full gap-0 border-l p-0", wide ? "sm:max-w-[620px] md:max-w-[min(1080px,calc(100vw-2rem))]" : "sm:max-w-[560px]")}
      >
        <SheetHeader className="border-b px-5 py-4">
          <SheetTitle className="pr-8 font-serif text-[19px] font-medium">{title}</SheetTitle>
          <SheetDescription className={description ? "" : "sr-only"}>{description ?? srDescription ?? "Details"}</SheetDescription>
        </SheetHeader>
        <div className={cn("flex-1 overflow-y-auto px-5", wide ? "pt-5" : "py-5")}>{children}</div>
      </SheetContent>
    </Sheet>
  );
}

// ── Data helpers ────────────────────────────────────────────────────────────────────────────────────────────

/// A thin bar of shares, for coverage and mixes: [{ value, color, label }].
export function ShareBar({
  parts,
  className,
}: {
  parts: { value: number; color: string; label: string }[];
  className?: string;
}) {
  const total = parts.reduce((s, p) => s + Math.max(0, p.value), 0);
  return (
    <div className={cn("flex h-2.5 w-full gap-[2px] overflow-hidden rounded-full", className)}>
      {parts
        .filter((p) => p.value > 0)
        .map((p) => (
          <div key={p.label} title={p.label} style={{ flex: total ? p.value / total : 0, background: p.color }} />
        ))}
    </div>
  );
}

/// The three layers every row has, as a key: 1 from the bank, 2 what it did, 3 yours. Never coloured like flows.
export function LayersKey({ className }: { className?: string }) {
  const layers = [
    { n: 1, words: "From the bank", cls: "bg-foreground/8 text-foreground" },
    { n: 2, words: "What it did", cls: "tint-highlight" },
    { n: 3, words: "Yours", cls: "border border-foreground/25 text-foreground" },
  ];
  return (
    <div className={cn("space-y-1", className)}>
      <div className="eyebrow text-[10px]">Every row has three layers</div>
      {layers.map((l) => (
        <div key={l.n} className="flex items-center gap-2 text-[12px] text-muted-foreground">
          <span className={cn("inline-flex size-[16px] items-center justify-center rounded-[4px] font-mono text-[10px]", l.cls)}>{l.n}</span>
          {l.words}
        </div>
      ))}
    </div>
  );
}
