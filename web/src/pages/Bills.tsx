import { useEffect, useMemo, useState } from "react";
import { ChevronDown, ChevronRight, Repeat } from "lucide-react";
import { api } from "../api";
import { accountLabel, monthName, rm, shortDate, type BillKind } from "../format";
import { Link } from "../router";
import { Chip, Empty, ErrorNote, Page, PageHeader, PendingKey, Section, Spinner, Stat } from "../components/kit";
import { PayLine, type Ahead } from "../components/payline";
import { FutureBills, type Future } from "../components/futurebills";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

// Bills: what you pay again and again, worked out from layer 2's standing commitments (internal/bills). Each bill
// shows what it costs, a year of months (paid, not seen, not on a statement yet), price changes, and for plans and
// loans how many payments are left. Every total here is a sum of the bills, which checks section 7 ties to the rows.

interface Month {
  month: string;
  paid: number;
  pending?: number;
  state: "paid" | "pending" | "missed" | "open" | "";
}
interface Bill {
  id: string;
  commitments: string[];
  kind: BillKind;
  name: string;
  account: string;
  account_type: string;
  account_name: string;
  amount: number;
  payments: number;
  total: number;
  first: string;
  last: string;
  day: number;
  next: string;
  covered: string;
  state: "on_track" | "late" | "stopped" | "finished";
  months: Month[];
  steps: { from: string; amount: number }[] | null;
  term: number;
  number: number;
  left: number;
  term_from?: string;
  pending?: number;
  pending_last?: string;
}
interface Bills {
  bills: Bill[];
  monthly: number;
  running: number;
  late: number;
  left: number;
  ahead: Ahead | null;
  future: Future;
}

const groups: { title: string; kinds: BillKind[] }[] = [
  { title: "Loans and rent", kinds: ["loan", "rent"] },
  { title: "Instalment plans", kinds: ["instalment"] },
  { title: "Subscriptions and bills", kinds: ["subscription", "bill"] },
];

const ordinal = (n: number) => `${n}${n % 10 === 1 && n !== 11 ? "st" : n % 10 === 2 && n !== 12 ? "nd" : n % 10 === 3 && n !== 13 ? "rd" : "th"}`;
const monthLetter = (m: string) => new Date(Number(m.slice(0, 4)), Number(m.slice(5, 7)) - 1, 1).toLocaleDateString("en-MY", { month: "narrow" });
const today = () => {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
const ledgerLink = (b: Bill) => `/rows?commitment=${encodeURIComponent(b.commitments.join("|"))}`;

/// The month a plan's last payment falls in.
function endsIn(b: Bill): string {
  if (!b.next || b.term <= b.number) return "";
  const [y, m] = b.next.split("-").map(Number);
  const d = new Date(y, m - 1 + (b.term - b.number - 1), 1);
  return d.toLocaleDateString("en-MY", { month: "short", year: "numeric" });
}

export function BillsPage() {
  const [d, setD] = useState<Bills | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [showEnded, setShowEnded] = useState(false);
  useEffect(() => {
    api.get<Bills>("/api/bills").then(setD).catch((e) => setErr(e.message));
  }, []);

  const yearPaid = useMemo(() => (d ? d.bills.reduce((s, b) => s + b.months.reduce((t, m) => t + m.paid, 0), 0) : 0), [d]);

  if (err) return <Page><ErrorNote error={err} /></Page>;
  if (!d) return <Spinner className="py-40" />;
  const running = d.bills.filter((b) => b.state === "on_track" || b.state === "late");
  const ended = d.bills.filter((b) => b.state === "stopped" || b.state === "finished");
  const late = d.bills.filter((b) => b.state === "late");
  const months = d.bills[0]?.months.map((m) => m.month) ?? [];

  return (
    <Page>
      <PageHeader
        eyebrow="Your money"
        title="Bills"
        description="What you pay every month: subscriptions, instalment plans, loans and rent."
        actions={
          <Button variant="outline" size="sm" asChild>
            <Link to="/rows?commitment=any">
              <Repeat /> All their payments
            </Link>
          </Button>
        }
      />

      {d.ahead && (
        <Section title="Until your next salary" className="mb-4">
          <PayLine a={d.ahead} />
        </Section>
      )}

      <div className="mb-4 grid grid-cols-2 gap-3 xl:grid-cols-4">
        <Stat label="Bills each month" hint={`${d.running} still running`}>
          {rm(d.monthly)}
        </Stat>
        <Stat label="Left on plans and loans" hint="if each runs to its end">
          {rm(d.left)}
        </Stat>
        <Stat label="Paid in the last 12 months" hint={months.length ? `${monthName(months[0])} – ${monthName(months[months.length - 1])}` : undefined}>
          {rm(yearPaid)}
        </Stat>
        <Stat
          label="Not seen yet"
          hint={late.length ? late.map((b) => b.name).join(", ") : "every bill due so far has shown up"}
        >
          <span className={cn(late.length > 0 && "text-warning-ink")}>{late.length}</span>
        </Stat>
      </div>

      {d.future.months.length > 0 && (
        <Section
          title="Bills in the months to come"
          description="If every bill carries on as now, and each plan and loan stops after its last payment."
          className="mb-4"
        >
          <FutureBills f={d.future} />
        </Section>
      )}

      <div className="space-y-4">
        {groups.map((g) => {
          const bs = running.filter((b) => g.kinds.includes(b.kind));
          if (!bs.length) return null;
          const sum = bs.reduce((s, b) => s + b.amount, 0);
          return (
            <Section key={g.title} title={g.title} action={<span className="num text-[14px] text-muted-foreground">{rm(sum)} a month</span>} flush>
              <StripHead months={months} />
              <div className="divide-y border-t">
                {bs.map((b) => (
                  <BillRow key={b.id} b={b} />
                ))}
              </div>
            </Section>
          );
        })}

        {!running.length && (
          <Section>
            <Empty>No bills found yet. A payment shows here once it has come back at about the same amount for a few months.</Empty>
          </Section>
        )}

        {ended.length > 0 && (
          <Section
            title="Stopped or paid off"
            description="Not seen for two months or more, or every instalment paid."
            action={
              <Button variant="ghost" size="sm" className="text-muted-foreground" onClick={() => setShowEnded((v) => !v)}>
                <ChevronDown className={cn("transition-transform", showEnded && "rotate-180")} />
                {showEnded ? "Hide" : `Show ${ended.length}`}
              </Button>
            }
            flush
          >
            {showEnded && (
              <div className="divide-y border-t">
                {ended.map((b) => (
                  <Link key={b.id} to={ledgerLink(b)} className="flex items-center gap-3 px-5 py-2.5 text-[13.5px] hover:bg-muted/40">
                    <span className="min-w-0 flex-1 truncate font-serif">{b.name}</span>
                    <span className="text-[12.5px] text-muted-foreground max-sm:hidden">
                      {b.state === "finished" ? "paid off" : `last paid ${shortDate(b.last)}`} · {b.payments} payments
                    </span>
                    <span className="num w-28 text-right">{rm(b.total)}</span>
                    <ChevronRight className="size-4 text-faint" />
                  </Link>
                ))}
              </div>
            )}
          </Section>
        )}

        {d.bills.some((b) => b.pending) && <PendingKey className="px-1" />}
        <p className="px-1 text-[12.5px] text-muted-foreground">
          A payment counts as a bill once it comes back at about the same amount (within 5%) for several months, or when a rule of
          yours says so. One with a changing amount, like electricity, needs a rule.
        </p>
      </div>
    </Page>
  );
}

/// The month letters above the strips, lined up with them.
function StripHead({ months }: { months: string[] }) {
  return (
    <div className="hidden grid-cols-[minmax(0,1fr)_120px_172px_150px] items-end gap-4 px-5 pb-1.5 md:grid">
      <span />
      <span />
      <span className="flex gap-[3px]">
        {months.map((m, i) => (
          <span key={m} className="w-[11px] text-center text-[10px] text-faint" title={monthName(m)}>
            {i === 0 || m.endsWith("-01") ? monthLetter(m) : monthLetter(m)}
          </span>
        ))}
      </span>
      <span />
    </div>
  );
}

function Strip({ months }: { months: Month[] }) {
  return (
    <span className="flex gap-[3px]" aria-hidden>
      {months.map((m) => (
        <span
          key={m.month}
          title={
            m.state === "paid"
              ? `${monthName(m.month)}: ${rm(m.paid)}`
              : m.state === "pending"
                ? `${monthName(m.month)}: ${rm(m.pending ?? 0)} from Maybank2u, not on a statement yet`
              : m.state === "missed"
                ? `${monthName(m.month)}: not seen`
                : m.state === "open"
                  ? `${monthName(m.month)}: not on a statement yet`
                  : monthName(m.month)
          }
          className={cn(
            "size-[11px] rounded-[3px]",
            m.state === "paid" && "bg-foreground/75",
            m.state === "pending" && "stripes-provisional",
            m.state === "missed" && "border-[1.5px] border-dashed border-warning",
            m.state === "open" && "border border-dotted border-foreground/35",
            m.state === "" && "bg-muted",
          )}
        />
      ))}
    </span>
  );
}

function BillRow({ b }: { b: Bill }) {
  const plan = b.term > 0;
  const sub = [
    accountLabel(b.account_type, b.account_name, b.account),
    `usually the ${ordinal(b.day)}`,
    `since ${monthName(b.first.slice(0, 7))}`,
  ];
  const was = b.steps && b.steps.length > 1 ? b.steps : null;
  return (
    <Link
      to={ledgerLink(b)}
      className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-2 px-5 py-3 hover:bg-muted/40 md:grid-cols-[minmax(0,1fr)_120px_172px_150px]"
    >
      <div className="min-w-0">
        <div className="truncate font-serif text-[15px] font-medium">{b.name}</div>
        <div className="truncate text-[12px] text-muted-foreground">{sub.join(" · ")}</div>
        {was && (
          <div className="mt-0.5 text-[12px] text-muted-foreground">
            Was{" "}
            {was.slice(0, -1).map((s, i) => (
              <span key={s.from}>
                {i > 0 && " → "}
                <span className="num">{rm(s.amount)}</span>
              </span>
            ))}
            , <span className="num text-foreground">{rm(was[was.length - 1].amount)}</span> since {shortDate(was[was.length - 1].from)}
          </div>
        )}
      </div>
      <div className="num text-right text-[15px]">{rm(b.amount)}</div>
      <div className="col-span-2 md:col-span-1">
        {plan ? (
          <div>
            <div className="flex items-baseline justify-between text-[12px] text-muted-foreground">
              <span>
                <span className="num text-foreground">{b.number}</span> of <span className="num">{b.term}</span>
              </span>
              <span className="num">{rm(b.left)} left</span>
            </div>
            <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-muted">
              <div className="h-full rounded-full bg-highlight" style={{ width: `${Math.min(100, (b.number / b.term) * 100)}%` }} />
            </div>
            {b.term_from === "your transfer note" && <div className="mt-0.5 text-[11px] text-faint">counted from your transfer note</div>}
          </div>
        ) : (
          <Strip months={b.months} />
        )}
      </div>
      <div className="col-span-2 text-[12.5px] leading-snug text-muted-foreground md:col-span-1 md:text-right">
        {b.state === "late" ? (
          <Chip tone="warning">{monthName(b.next.slice(0, 7))} not seen</Chip>
        ) : (
          <>
            {b.pending_last && (
              <div className="text-provisional-ink">
                <span className="num">{rm(b.pending ?? 0)}</span> seen on Maybank2u, {shortDate(b.pending_last)}
              </div>
            )}
            {/* A due day already gone, but after the account's latest statement: it can't show up yet. */}
            {b.next <= today() ? (
              <div>
                due {shortDate(b.next)} · <span className="text-faint">not on a statement yet</span>
              </div>
            ) : (
              <div>next {shortDate(b.next)}</div>
            )}
            {plan && endsIn(b) && <div className="text-faint">ends {endsIn(b)}</div>}
          </>
        )}
      </div>
    </Link>
  );
}
