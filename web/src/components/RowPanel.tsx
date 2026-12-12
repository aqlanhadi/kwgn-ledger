import { useEffect, useState, type ReactNode } from "react";
import { ArrowRight, ChevronDown } from "lucide-react";
import { api, type Category, type Flow, type RowDetail } from "../api";
import { accountLabel, counterpartyWords, flowWords, rm, shortDate, sourceWords, strength } from "../format";
import { Link } from "../router";
import { CategoryPicker, Chip, ErrorNote, FlowPill, Labels, LayerTag, Money, RepeatTag, selectClass, Source, Spinner, Sureness } from "./kit";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { cn } from "@/lib/utils";

// One row, three layers: what the bank printed, what the ledger worked out
// from it (and why), and what you decided. Only the third is editable.
export function RowPanel({
  rowKey,
  categories,
  onChanged,
  onOpen,
}: {
  rowKey: string;
  categories: Category[];
  onChanged: () => void;
  onOpen: (key: string) => void;
}) {
  const [d, setD] = useState<RowDetail | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [n, setN] = useState(0);

  useEffect(() => {
    setD(null);
    api
      .get<RowDetail>(`/api/row?key=${encodeURIComponent(rowKey)}`)
      .then(setD)
      .catch((e) => setErr(e.message));
  }, [rowKey, n]);

  if (err) return <ErrorNote error={err} />;
  if (!d) return <Spinner />;
  const r = d.row;
  const refresh = () => {
    setN((x) => x + 1);
    onChanged();
  };

  return (
    <div className="divide-y text-[13.5px]">
      <Layer n={1} note="as printed, never changed" className="pt-0">
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
          <Money sen={r.nwe} sign className="text-[30px] leading-none font-[450]" />
          <span className="text-[12.5px] text-muted-foreground">to your net worth</span>
        </div>
        <Facts>
          <Fact label="Date">{shortDate(r.date)}</Fact>
          <Fact label="Account">{accountLabel(r.account_type, r.account_name, r.account)}</Fact>
          <Fact label="Printed as">
            {r.type} of <span className="num">{rm(Math.abs(r.amount))}</span>
            {r.balance !== null && (
              <span className="text-muted-foreground">
                {" "}
                · balance after <span className="num">{rm(r.balance)}</span>
              </span>
            )}
          </Fact>
          <Fact label="Narration">
            <div className="font-mono text-[12.5px] leading-relaxed break-words">
              {r.descriptions.map((l, i) => (
                <div key={i}>{l}</div>
              ))}
            </div>
          </Fact>
          <Fact label="Statement">
            {r.printed ? `statement of ${shortDate(r.statement_date)}` : "TnG feed (no printed balance)"}
            {r.op_code && (
              <span className="text-muted-foreground">
                {" "}
                · code <span className="font-mono text-[12px]">{r.op_code}</span>
              </span>
            )}
          </Fact>
          <Fact label="Row key">
            <span className="font-mono text-[11.5px] break-all text-muted-foreground">{r.key}</span>
          </Fact>
        </Facts>
      </Layer>

      <Layer n={2} note="worked out from the statement">
        <div className="flex items-center gap-2">
          <FlowPill flow={r.flow_type} source={r.flow_source} long />
        </div>
        <Facts>
          <Fact label="How we know">
            <span className="inline-flex items-center gap-1.5 font-medium">
              <Sureness s={strength(r.flow_source)} />
              {sourceWords[r.flow_source] ?? r.flow_source}
            </span>
            {r.flow_basis && <div className="mt-0.5 text-[12.5px] text-muted-foreground">{r.flow_basis}</div>}
          </Fact>
          {r.counterparty && <Fact label="Other side">{counterpartyWords(r.counterparty)}</Fact>}
          {d.counterpart && (
            <Fact label="Other leg">
              <button className="link inline-flex flex-wrap items-center gap-x-1 text-left" onClick={() => onOpen(d.counterpart!.key)}>
                {shortDate(d.counterpart.date)} · {accountLabel(d.counterpart.account_type, d.counterpart.account_name, d.counterpart.account)} ·{" "}
                <Money sen={d.counterpart.nwe} sign />
              </button>
            </Fact>
          )}
          {r.rule_name && (
            <Fact label="Rule">
              <Link to={`/rules?id=${r.rule_id}`} className="link">
                {r.rule_name}
              </Link>
            </Fact>
          )}
          {r.commitment && (
            <Fact label="Bill">
              <div className="flex flex-wrap items-center gap-2">
                <RepeatTag commitment={r.commitment} description={r.description} />
                <Link to={`/rows?commitment=${encodeURIComponent(r.commitment)}`} className="link">
                  every payment
                </Link>
                <Link to="/bills" className="link">
                  Bills
                </Link>
              </div>
              <div className="mt-0.5 text-[12.5px] text-muted-foreground">{billBasis(r.commitment_basis)}</div>
            </Fact>
          )}
          <Fact label="Payee key">
            <Link to={`/payees?key=${encodeURIComponent(r.payee_key)}`} className="link font-mono text-[12.5px] break-words">
              {r.payee_key}
            </Link>
            <span className="text-[12.5px] text-muted-foreground"> · rail {r.rail}</span>
          </Fact>
        </Facts>
      </Layer>

      <Layer n={3} note="kept even if you re-import" className="pb-0">
        <YoursForm d={d} categories={categories} onSaved={refresh} />
        {d.suggestions.length > 0 && (
          <div className="space-y-1 pt-2">
            <div className="eyebrow">From your older apps</div>
            <div className="divide-y">
              {d.suggestions.map((s) => (
                <div key={s.id} className="space-y-1 py-2.5 text-[13px]">
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <Chip tone={s.status === "flagged" ? "warning" : "neutral"} className="text-[10.5px] tracking-wide uppercase">
                      {s.status}
                    </Chip>
                    <span>
                      {s.source === "ios" ? "iOS app" : "web app"} said <strong className="font-semibold">{s.value}</strong>
                    </span>
                  </div>
                  {s.detail && <div className="text-[12.5px] text-muted-foreground">{s.detail}</div>}
                  {(s.status === "open" || s.status === "flagged") && s.field === "category" && (
                    <div className="flex gap-1.5 pt-1">
                      <Button
                        size="xs"
                        className="px-2.5"
                        onClick={() => api.post(`/api/suggestions/${s.id}/accept`).then(refresh).catch((e) => alert(e.message))}
                      >
                        Use it
                      </Button>
                      <Button size="xs" variant="ghost" className="px-2.5" onClick={() => api.post(`/api/suggestions/${s.id}/reject`).then(refresh)}>
                        Dismiss
                      </Button>
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>
        )}
      </Layer>
    </div>
  );
}

/// One of the row's three layers: its tag, what kind of layer it is, and its contents.
function Layer({ n, note, children, className }: { n: 1 | 2 | 3; note: string; children: ReactNode; className?: string }) {
  return (
    <section className={cn("space-y-3.5 py-5", className)}>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
        <LayerTag n={n} words className="text-[12px] text-foreground" />
        <span className="text-[12px] text-faint">· {note}</span>
      </div>
      {children}
    </section>
  );
}

/// Label and value, side by side: a definition list.
function Facts({ children }: { children: ReactNode }) {
  return <dl className="grid grid-cols-[minmax(0,6.75rem)_minmax(0,1fr)] gap-x-4 gap-y-2.5">{children}</dl>;
}

function Fact({ label, children }: { label: ReactNode; children: ReactNode }) {
  return (
    <>
      <dt className="pt-px text-[12.5px] text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </>
  );
}

/// A form field: its label above the control.
function Field({ label, children }: { label: ReactNode; children: ReactNode }) {
  return (
    <label className="grid gap-1.5">
      <span className="text-[12.5px] font-medium text-muted-foreground">{label}</span>
      {children}
    </label>
  );
}

const inputClass = "h-9 text-[13px] md:text-[13px]";

function YoursForm({ d, categories, onSaved }: { d: RowDetail; categories: Category[]; onSaved: () => void }) {
  const r = d.row;
  const o = d.override;
  const [name, setName] = useState(o?.display_name ?? "");
  const [cat, setCat] = useState<number | null>(o?.category_id ?? null);
  const [flow, setFlow] = useState<string>(o?.flow_type ?? "");
  const [dest, setDest] = useState(o?.destination ?? "");
  const [note, setNote] = useState(o?.note ?? "");
  const [labels, setLabels] = useState(d.row_labels.join(" "));
  const [payeeName, setPayeeName] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [deciding, setDeciding] = useState(!!o);

  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      await api.put("/api/row", {
        key: r.key,
        display_name: name,
        category_id: cat ?? 0,
        flow_type: flow,
        destination: dest,
        note,
      });
      await api.put("/api/row/labels", { keys: [r.key], labels: labels.split(/[\s,]+/).filter(Boolean), mode: "set" });
      onSaved();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const clear = async () => {
    await api.del(`/api/row?key=${encodeURIComponent(r.key)}`);
    onSaved();
  };
  const namePayee = async () => {
    if (!payeeName.trim()) return;
    await api.put("/api/payee", { keys: [r.payee_key], display_name: payeeName });
    setPayeeName("");
    onSaved();
  };
  const effectiveFlow = (flow || r.flow_type) as Flow;

  return (
    <div className="space-y-4">
      <Facts>
        <Fact label="Shown as">
          <span className="inline-flex flex-wrap items-center gap-1.5">
            {r.display_name ? <span className="font-medium">{r.display_name}</span> : <span className="text-faint">no name yet</span>}
            <Source source={r.name_source} />
          </span>
        </Fact>
        <Fact label="Category">
          <span className="inline-flex flex-wrap items-center gap-1.5">
            {r.category_path ?? <span className="text-faint">none</span>}
            <Source source={r.category_source} />
          </span>
          {r.category_conflict && (
            <div className="mt-1 text-[12.5px] text-warning-ink">This category doesn't fit what the money did.</div>
          )}
        </Fact>
        <Fact label="Labels">
          <Labels labels={r.labels} />
          {!r.labels.length && <span className="text-faint">none</span>}
        </Fact>
      </Facts>

      {!r.display_name || r.name_source !== "payee" ? (
        <div className="space-y-1.5 rounded-lg bg-muted p-3">
          <label htmlFor="payee-name" className="block text-[12.5px] font-medium">
            Name every row from{" "}
            {r.payee_key === "?" ? "this payee" : <code className="rounded bg-card px-1 py-px font-mono text-[12px] break-words">{r.payee_key}</code>}
          </label>
          <div className="flex gap-2">
            <Input
              id="payee-name"
              className={cn(inputClass, "flex-1")}
              value={payeeName}
              onChange={(e) => setPayeeName(e.target.value)}
              placeholder="e.g. Spotify"
              disabled={r.payee_key === "?"}
            />
            <Button size="sm" className="h-9" onClick={namePayee} disabled={!payeeName.trim() || r.payee_key === "?"}>
              Name payee
            </Button>
          </div>
          {r.payee_key === "?" && <div className="text-[12px] text-muted-foreground">The bank didn't print a payee. Name this row below instead.</div>}
        </div>
      ) : null}

      <Collapsible open={deciding} onOpenChange={setDeciding} className="rounded-lg border">
        <CollapsibleTrigger className="flex w-full items-center justify-between gap-2 rounded-lg px-3 py-2.5 text-left text-[13px] font-medium hover:bg-muted/50">
          Decide this row only
          <ChevronDown className={cn("size-4 text-muted-foreground transition-transform", deciding && "rotate-180")} />
        </CollapsibleTrigger>
        <CollapsibleContent>
          <div className="grid gap-3 border-t px-3 pt-3 pb-3.5">
            <Field label="Name on this row">
              <Input className={inputClass} value={name} onChange={(e) => setName(e.target.value)} placeholder="Leave empty to use the payee's name" />
            </Field>
            <Field label="What the money did">
              <select className={cn(selectClass, "w-full")} value={flow} onChange={(e) => setFlow(e.target.value)}>
                <option value="">Keep as worked out ({flowWords[r.flow_type]})</option>
                <option value="expense">{r.nwe > 0 ? "A refund of spending" : "Spent"}</option>
                {r.nwe > 0 && <option value="income">Earned</option>}
                <option value="internal">Moved to something of mine</option>
                <option value="debt_service">Paid down a debt</option>
              </select>
            </Field>
            {(flow === "internal" || flow === "debt_service") && (
              <Field label="Where it went">
                <Input
                  className={cn(inputClass, "font-mono")}
                  value={dest}
                  onChange={(e) => setDest(e.target.value)}
                  placeholder="pocket:TRIP, loan:car, account:own-untracked"
                />
              </Field>
            )}
            <Field label="Category">
              <CategoryPicker className="w-full" categories={categories} value={cat} onChange={setCat} flow={effectiveFlow} placeholder="Use the payee's / rule's" />
            </Field>
            <Field
              label={
                <>
                  Labels <span className="font-normal text-faint">(don't change totals)</span>
                </>
              }
            >
              <Input className={inputClass} value={labels} onChange={(e) => setLabels(e.target.value)} placeholder="trip-bangkok reimbursable" />
            </Field>
            <Field label="Note">
              <Textarea className="min-h-9 text-[13px] md:text-[13px]" rows={1} value={note} onChange={(e) => setNote(e.target.value)} />
            </Field>
            {o?.stale && (
              <div className="rounded-lg tint-warning px-3 py-2 text-[12.5px]">The row has changed since you set this, so it isn't applied.</div>
            )}
            <ErrorNote error={err} />
            <div className="flex flex-wrap gap-2">
              <Button size="sm" onClick={save} disabled={busy}>
                {busy ? "Saving…" : "Save"}
              </Button>
              {o && (
                <Button size="sm" variant="outline" onClick={clear}>
                  Clear my decision
                </Button>
              )}
            </div>
            {flow && flow !== r.flow_type && (
              <div className="text-[12px] text-muted-foreground">
                Changing what the money did updates every total straight away.
              </div>
            )}
          </div>
        </CollapsibleContent>
      </Collapsible>

      <Link to={`/rules?new=1&from=${encodeURIComponent(r.key)}`} className="link inline-flex items-center gap-1 text-[13px]">
        Make a rule from this row <ArrowRight className="size-3.5" />
      </Link>
    </div>
  );
}

/// Why layer 2 calls a row a bill, in words: "cluster 50.00 ±5% 25mo run24 27rows" → "about RM 50.00 each time,
/// 27 payments over 25 months".
function billBasis(basis: string | null): string {
  if (!basis) return "";
  if (basis.startsWith("installment counter")) return "The bank numbers each payment of the plan.";
  if (basis === "rule") return "One of your rules says so.";
  const parts = [...basis.matchAll(/cluster ([\d.,]+) ±\d+% (\d+)mo run\d+ (\d+)rows/g)].map(
    (m) => `about RM ${m[1]} each time, ${m[3]} payments over ${m[2]} months`,
  );
  return parts.length ? parts.join("; then ") : basis;
}
