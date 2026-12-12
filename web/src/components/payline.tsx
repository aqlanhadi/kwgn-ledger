import { rm } from "../format";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";

// The pay cycle as a row of chips (internal/bills/ahead.go): what the bills took since the last salary, then each
// day with bills from today to the next salary (a guess), then the salary. Tap a chip for its bills.

export interface Due {
  date: string;
  bill: string;
  name: string;
  amount: number;
  card?: boolean;
  state: "paid" | "pending" | "expected" | "not_seen";
  late?: boolean;
}
export interface Ahead {
  today: string;
  from: string;
  to: string;
  pay_day: number;
  salary_late?: boolean;
  due: Due[];
  expected: number;
  expected_card: number;
}

type Kind = "not_seen" | "card" | "cash" | "pending" | "paid";
const kindOf = (d: Due): Kind => (d.state === "expected" ? (d.card ? "card" : "cash") : d.state);

const dayMs = 86_400_000;
const ordinal = (n: number) => `${n}${n % 10 === 1 && n !== 11 ? "st" : n % 10 === 2 && n !== 12 ? "nd" : n % 10 === 3 && n !== 13 ? "rd" : "th"}`;
const at = (s: string) => Date.UTC(+s.slice(0, 4), +s.slice(5, 7) - 1, +s.slice(8, 10));
const between = (a: string, b: string) => Math.round((at(b) - at(a)) / dayMs);
const dm = (s: string, weekday = false) =>
  new Date(at(s)).toLocaleDateString("en-MY", { timeZone: "UTC", day: "numeric", month: "short", ...(weekday ? { weekday: "short" } : {}) });

const said: Record<Kind, string> = {
  card: "on a card",
  cash: "from your accounts",
  pending: "from Maybank2u, not on a statement yet",
  paid: "paid",
  not_seen: "due, not seen yet",
};
const total = (ds: Due[]) => ds.reduce((s, d) => s + d.amount, 0);

export function PayLine({ a }: { a: Ahead }) {
  const left = between(a.today, a.to);
  const cash = a.expected - a.expected_card;
  const behind = a.due.filter((d) => d.date < a.today);
  const missing = behind.filter((d) => d.state === "not_seen").length;
  const gone = behind.length - missing;
  const byDay = new Map<string, Due[]>();
  for (const d of a.due) if (d.date >= a.today) byDay.set(d.date, [...(byDay.get(d.date) ?? []), d]);
  const tomorrow = new Date(at(a.today) + dayMs).toISOString().slice(0, 10);
  const when = (k: string) => (k === a.today ? "Today" : k === tomorrow ? "Tomorrow" : dm(k, true));

  return (
    <div>
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <span className="num font-serif text-[26px] leading-none">{rm(a.expected)}</span>
        <span className="text-[14px] text-muted-foreground">
          {a.salary_late
            ? `in bills by now; your salary usually comes by the ${ordinal(a.pay_day)} and hasn't shown up yet`
            : `in bills before your salary, about ${dm(a.to, true)} (${left === 1 ? "tomorrow" : `${left} days`})`}
        </span>
      </div>
      {a.expected > 0 && (
        <div className="mt-1.5 text-[13px] text-muted-foreground">
          <span className="num text-foreground">{rm(cash)}</span> from your accounts ·{" "}
          <span className="num text-foreground">{rm(a.expected_card)}</span> on your cards, paid later with the card bill
        </div>
      )}

      <div className="-mx-5 mt-2 flex gap-1.5 overflow-x-auto px-5 py-1 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
        {behind.length > 0 && (
          <Chip
            ds={behind}
            className="border-dashed"
            label={`Since ${dm(a.from)}`}
            figure={<Behind ds={behind} />}
            note={[gone && `${gone} gone`, missing && `${missing} not seen yet`].filter(Boolean).join(" · ")}
            title={`Since your salary on ${dm(a.from, true)}`}
          />
        )}
        {[...byDay.entries()].map(([k, ds]) => {
          const card = total(ds.filter((d) => d.card));
          return (
            <Chip
              key={k}
              ds={ds}
              className={cn(k === a.today && "border-highlight ring-1 ring-highlight")}
              label={<span className={cn(k === a.today && "font-medium text-highlight-ink")}>{when(k)}</span>}
              figure={<span className="num">{rm(total(ds))}</span>}
              note={`${ds.length} bill${ds.length === 1 ? "" : "s"}${card === total(ds) ? " · card" : card * 2 > total(ds) ? " · mostly card" : ""}`}
              title={dm(k, true)}
            />
          );
        })}
        <div className="flex shrink-0 flex-col justify-between rounded-[10px] border border-dashed px-3 py-2 text-[12px] text-muted-foreground">
          <span>{a.salary_late ? "Expected by now" : `About ${dm(a.to, true)}`}</span>
          <span className="font-serif text-[15px] text-foreground">Salary</span>
          <span>{a.salary_late ? "not seen yet" : `${left} day${left === 1 ? "" : "s"}`}</span>
        </div>
      </div>
    </div>
  );
}

/// What already went since payday: the confirmed part, then Maybank2u's in violet, then what hasn't shown up.
function Behind({ ds }: { ds: Due[] }) {
  const paid = total(ds.filter((d) => d.state === "paid"));
  const pend = total(ds.filter((d) => d.state === "pending"));
  const missing = ds.some((d) => d.state === "not_seen");
  if (!paid && !pend) return <span className="text-muted-foreground">none seen</span>;
  return (
    <span className="num">
      {paid > 0 && rm(paid)}
      {paid > 0 && pend > 0 && " + "}
      {pend > 0 && <span className="text-provisional-ink">{rm(pend)}</span>}
      {missing && <span className="sr-only">, and some not seen yet</span>}
    </span>
  );
}

function Chip({ ds, label, figure, note, title, className }: { ds: Due[]; label: React.ReactNode; figure: React.ReactNode; note: string; title: string; className?: string }) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className={cn(
            "flex shrink-0 flex-col items-start rounded-[10px] border px-3 py-2 text-left text-[12px] leading-snug text-muted-foreground transition-colors hover:bg-muted",
            className,
          )}
        >
          <span>{label}</span>
          <span className="font-serif text-[15px] text-foreground">{figure}</span>
          <span>{note}</span>
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-3 text-[12.5px]">
        <div className="mb-1.5 text-[11.5px] text-muted-foreground">{title}</div>
        {ds.map((d) => {
          const k = kindOf(d);
          return (
            <div key={d.bill + d.date + d.state} className="flex items-start justify-between gap-3 py-0.5">
              <span className="flex min-w-0 items-start gap-2">
                <Swatch k={k} />
                <span className="min-w-0">
                  <span className="block truncate">{d.name}</span>
                  <span className={cn("block text-[11px]", k === "pending" ? "text-provisional-ink" : "text-muted-foreground")}>
                    {said[k]}
                    {d.late && " · an earlier one wasn't seen"}
                  </span>
                </span>
              </span>
              <span className={cn("num shrink-0", k === "pending" && "text-provisional-ink")}>{rm(d.amount)}</span>
            </div>
          );
        })}
      </PopoverContent>
    </Popover>
  );
}

function Swatch({ k }: { k: Kind }) {
  return (
    <span
      className={cn(
        "mt-1 size-2.5 shrink-0 rounded-full",
        k === "cash" && "bg-foreground",
        k === "card" && "border-[1.5px] border-foreground/55 bg-card",
        k === "paid" && "border border-muted-foreground/60 bg-muted-foreground/35",
        k === "pending" && "stripes-provisional border border-provisional",
        k === "not_seen" && "border-[1.5px] border-dashed border-muted-foreground bg-card",
      )}
    />
  );
}
