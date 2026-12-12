import { useEffect, useState, type ReactNode } from "react";
import { Pencil, Plus, Trash2, X } from "lucide-react";
import { api, type Category, type Condition, type FieldSpec, type Flow, type Row, type RowDetail, type Rule } from "../api";
import { flowWords, rm, shortDate } from "../format";
import { useQuery } from "../router";
import {
  CategoryPicker,
  Chip,
  Drawer,
  Empty,
  ErrorNote,
  FlowPill,
  LayerTag,
  Labels,
  Money,
  Page,
  PageHeader,
  Section,
  Spinner,
  selectClass,
  useCategories,
} from "../components/kit";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { cn } from "@/lib/utils";

// Rules: the owner's rules, as data. Flat AND-ed conditions, a required reason, the layer they write (2: what the money
// did, only for rows still unknown; 3: name, category, labels), and a preview of the rows they'd change before saving.

interface Preview {
  valid: boolean;
  error: string;
  matched: number;
  changes: number;
  change_sen: number;
  blocked: number;
  sample: Row[];
}

type Fields = { fields: Record<string, FieldSpec>; ops: Record<string, string[]> };

const blank: Rule = { id: 0, name: "", rationale: "", layer: 3, conditions: [{ field: "payee", op: "is", value: "" }], actions: {}, priority: 100, enabled: true, origin: "you" };

const opWords = (op: string) => op.replace("_", " ");
const deleteRule = async (r: Rule) => {
  if (!confirm(`Delete the rule “${r.name}”? The ledger is rebuilt without it.`)) return false;
  await api.del(`/api/rules/${r.id}`);
  return true;
};

export function Rules() {
  const [q, setQ] = useQuery();
  const [rules, setRules] = useState<Rule[] | null>(null);
  const [fields, setFields] = useState<Fields | null>(null);
  const [categories] = useCategories();
  const [n, setN] = useState(0);
  const [editing, setEditing] = useState<Rule | null>(null);
  const tab = q.get("layer") ?? "3";

  useEffect(() => {
    api.get<Rule[]>("/api/rules").then(setRules);
  }, [n]);
  useEffect(() => {
    api.get<Fields>("/api/rules/fields").then(setFields);
  }, []);
  useEffect(() => {
    if (!rules) return;
    const id = q.get("id");
    if (id) {
      const r = rules.find((x) => x.id === Number(id));
      if (r) setEditing(r);
    } else if (q.get("new")) {
      const from = q.get("from");
      if (from) {
        api.get<RowDetail>(`/api/row?key=${encodeURIComponent(from)}`).then((d) => {
          const r = d.row;
          const conds: Condition[] =
            r.payee_key && r.payee_key !== "?"
              ? [{ field: "payee", op: "is", value: r.payee_key }]
              : [{ field: "description", op: "contains", value: r.description.slice(0, 30) }];
          conds.push({ field: "type", op: "is", value: r.type });
          setEditing({ ...blank, layer: r.flow_type === "unknown" ? 2 : 3, conditions: conds, name: r.display_name ?? r.payee_key });
        });
      } else setEditing({ ...blank });
    }
  }, [rules, q.get("id"), q.get("new")]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!rules || !fields) return <Spinner className="py-40" />;
  const shown = rules.filter((r) => String(r.layer) === tab);
  const catName = (id?: number) => categories.find((c) => c.id === id)?.path;
  const close = () => {
    setEditing(null);
    setQ({ id: null, new: null, from: null });
  };

  return (
    <Page>
      <PageHeader
        title="Rules"
        description="A rule applies when all its conditions match. Each one says why, and you see what it changes before saving."
        actions={
          <Button size="sm" onClick={() => setEditing({ ...blank, layer: Number(tab) as 2 | 3 })}>
            <Plus /> New rule
          </Button>
        }
      />

      <Tabs value={tab} onValueChange={(v) => setQ({ layer: v })} className="mb-4">
        <TabsList className="max-w-full">
          <TabsTrigger value="3" className="px-3 max-sm:text-[13px]">
            Names & categories <LayerTag n={3} />
          </TabsTrigger>
          <TabsTrigger value="2" className="px-3 max-sm:text-[13px]">
            What money did <LayerTag n={2} />
          </TabsTrigger>
        </TabsList>
      </Tabs>

      {tab === "2" && (
        <p className="mb-4 max-w-[80ch] rounded-lg bg-muted px-4 py-3 text-[13px] leading-relaxed text-muted-foreground">
          These rules only touch rows that are <em className="text-foreground">not yet explained</em>, and never override what the statements prove (a
          card purchase, a matched transfer). If a rule says money was moved or paid down debt, it must say where to.
        </p>
      )}

      <Section title={`${shown.length.toLocaleString()} ${shown.length === 1 ? "rule" : "rules"}`} flush>
        {shown.length === 0 ? (
          <Empty>No rules here yet.</Empty>
        ) : (
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead className="pl-5">Rule</TableHead>
                <TableHead className="max-lg:hidden">When</TableHead>
                <TableHead className="max-md:hidden">Then</TableHead>
                <TableHead className="text-right">Rows</TableHead>
                <TableHead className="text-right max-md:hidden">Money</TableHead>
                <TableHead className="pr-5">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {shown.map((r) => {
                const when = <Conditions conditions={r.conditions} fields={fields} />;
                const then = <Effect r={r} catName={catName} />;
                return (
                  <TableRow key={r.id} onClick={() => setEditing(r)} className={cn("cursor-pointer align-top", !r.enabled && "opacity-55")}>
                    <TableCell className="min-w-[10rem] pl-5 align-top whitespace-normal md:min-w-[13rem] lg:max-w-[22rem]">
                      <RuleName r={r} />
                      {r.rationale && <div className="mt-0.5 line-clamp-2 text-[12.5px] text-muted-foreground">{r.rationale}</div>}
                      <div className="mt-2 lg:hidden">{when}</div>
                      <div className="mt-2 md:hidden">{then}</div>
                    </TableCell>
                    <TableCell className="min-w-[15rem] align-top whitespace-normal max-lg:hidden">{when}</TableCell>
                    <TableCell className="min-w-[9rem] align-top whitespace-normal max-md:hidden">{then}</TableCell>
                    <TableCell className="num text-right align-top">{r.hits}</TableCell>
                    <TableCell className="num text-right align-top max-md:hidden">{r.sen ? rm(r.sen) : ""}</TableCell>
                    <TableCell className="pr-5 align-top">
                      <div className="-my-1 flex justify-end gap-0.5">
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          aria-label={`Edit “${r.name}”`}
                          onClick={(e) => {
                            e.stopPropagation();
                            setEditing(r);
                          }}
                        >
                          <Pencil />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="text-muted-foreground hover:text-negative-ink"
                          aria-label={`Delete “${r.name}”`}
                          onClick={async (e) => {
                            e.stopPropagation();
                            if (await deleteRule(r)) setN((x) => x + 1);
                          }}
                        >
                          <Trash2 />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </Section>

      <Drawer wide srDescription="A rule's conditions, what it sets, and which rows it changes" open={!!editing} onClose={close} title={editing?.id ? "Edit rule" : "New rule"}>
        {editing && (
          <RuleEditor
            key={editing.id + ":" + editing.name}
            initial={editing}
            fields={fields}
            categories={categories}
            onSaved={() => {
              close();
              setN((x) => x + 1);
            }}
          />
        )}
      </Drawer>
    </Page>
  );
}

/// The rule's name; an "Assumed: …" rule (the owner's documented assumption) gets the word as a chip.
function RuleName({ r }: { r: Rule }) {
  const assumed = r.name.startsWith("Assumed:");
  return (
    <div className="flex flex-wrap items-center gap-x-1.5 gap-y-1">
      {assumed && <Chip className="px-1.5 py-px text-[11px]">Assumed</Chip>}
      <span className="font-medium">{assumed ? r.name.slice("Assumed:".length).trim() : r.name}</span>
      {r.origin !== "you" && <Chip className="px-1.5 py-px text-[11px]">{r.origin}</Chip>}
      {!r.enabled && <Chip className="px-1.5 py-px text-[11px]">off</Chip>}
    </div>
  );
}

/// A condition's value as text: a range, a list, or one value (a flow in its plain words).
function valueText(c: Condition, spec?: FieldSpec): string {
  if (Array.isArray(c.value)) return c.value.map(String).join(c.op === "between" ? " – " : ", ");
  const v = String(c.value ?? "");
  if (c.field === "flow_type" && v in flowWords) return flowWords[v as Flow];
  return spec?.kind === "text" ? `“${v}”` : v;
}

function Conditions({ conditions, fields }: { conditions: Condition[]; fields: Fields }) {
  return (
    <div className="flex flex-wrap gap-1">
      {conditions.map((c, i) => {
        const spec = fields.fields[c.field];
        return (
          <span key={i} className="inline-flex max-w-full flex-wrap items-baseline gap-x-1 rounded-md bg-muted px-1.5 py-0.5 text-[12px] leading-snug">
            <span className="font-mono text-[11px] text-muted-foreground">{spec?.label ?? c.field}</span>
            <span className="text-muted-foreground italic">{opWords(c.op)}</span>
            <span className="font-medium break-all">{valueText(c, spec)}</span>
          </span>
        );
      })}
    </div>
  );
}

/// What a rule sets: the flow and where it went (layer 2), or the name, category and labels (layer 3).
function Effect({ r, catName }: { r: Rule; catName: (id?: number) => string | undefined }) {
  const a = r.actions;
  return (
    <div className="flex flex-col items-start gap-1 text-[12.5px]">
      {(a.flow_type || a.counterparty) && (
        <div className="flex flex-wrap items-center gap-1.5">
          {a.flow_type && <FlowPill flow={a.flow_type as Flow} />}
          {a.counterparty && <span className="font-mono text-[11.5px] break-all text-muted-foreground">{a.counterparty}</span>}
        </div>
      )}
      {a.name && <div>name “{a.name}”</div>}
      {a.category_id && <Chip>{catName(a.category_id)}</Chip>}
      {a.labels?.length ? <Labels labels={a.labels} /> : null}
      {a.commitment && <div className="text-muted-foreground">bill {a.commitment}</div>}
    </div>
  );
}

/// A label over its control, with an optional quiet hint after the label.
function Field({ label, hint, children, className }: { label: ReactNode; hint?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <Label className={cn("grid gap-1.5 text-[13px] leading-snug", className)}>
      <span>
        {label} {hint && <span className="text-[12px] font-normal text-muted-foreground">{hint}</span>}
      </span>
      {children}
    </Label>
  );
}

function RuleEditor({
  initial,
  fields,
  categories,
  onSaved,
}: {
  initial: Rule;
  fields: Fields;
  categories: Category[];
  onSaved: () => void;
}) {
  const [r, setR] = useState<Rule>(initial);
  const [preview, setPreview] = useState<Preview | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const t = setTimeout(() => {
      api
        .post<Preview>("/api/rules/preview", strip(r))
        .then(setPreview)
        .catch((e) => setErr(e.message));
    }, 350);
    return () => clearTimeout(t);
  }, [JSON.stringify(r)]); // eslint-disable-line react-hooks/exhaustive-deps

  const setCond = (i: number, c: Partial<Condition>) => {
    const conds = r.conditions.map((x, j) => (j === i ? { ...x, ...c } : x));
    setR({ ...r, conditions: conds });
  };
  const fieldNames = Object.keys(fields.fields).filter((f) => r.layer === 3 || !fields.fields[f].layer3_only);
  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      if (r.id) await api.put(`/api/rules/${r.id}`, strip(r));
      else await api.post("/api/rules", strip(r));
      onSaved();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const del = async () => {
    if (await deleteRule(r)) onSaved();
  };

  return (
    <>
      <div className="grid gap-6 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <div className="min-w-0 space-y-5">
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            className="max-w-full flex-wrap"
            value={String(r.layer)}
            onValueChange={(v) => {
              if (v === "3") setR({ ...r, layer: 3, actions: {} });
              else if (v === "2") setR({ ...r, layer: 2, actions: { flow_type: "expense" } });
            }}
          >
            <ToggleGroupItem value="3" className="gap-1.5 px-3 text-[12.5px]">
              Name / category / labels
            </ToggleGroupItem>
            <ToggleGroupItem value="2" className="gap-1.5 px-3 text-[12.5px]">
              What the money did
            </ToggleGroupItem>
          </ToggleGroup>

          <Field label="Name">
            <Input value={r.name} onChange={(e) => setR({ ...r, name: e.target.value })} />
          </Field>
          <Field label="Why" hint="(required, so you know later)">
            <Textarea rows={2} value={r.rationale} onChange={(e) => setR({ ...r, rationale: e.target.value })} />
          </Field>

          <fieldset className="min-w-0 space-y-2">
            <legend className="eyebrow mb-2">When all of these match</legend>
            {r.conditions.map((c, i) => {
              const spec = fields.fields[c.field];
              const ops = fields.ops[spec?.kind ?? "text"];
              return (
                <div key={i} className="grid grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_auto] items-center gap-2 rounded-lg bg-muted p-2">
                  <select
                    aria-label="Field"
                    className={cn(selectClass, "w-full font-mono text-[12px]")}
                    value={c.field}
                    onChange={(e) => setCond(i, { field: e.target.value, op: fields.ops[fields.fields[e.target.value].kind][0], value: "" })}
                  >
                    {fieldNames.map((f) => (
                      <option key={f} value={f}>
                        {fields.fields[f].label}
                      </option>
                    ))}
                  </select>
                  <select
                    aria-label="How it compares"
                    className={cn(selectClass, "w-full")}
                    value={c.op}
                    onChange={(e) => setCond(i, { op: e.target.value, value: e.target.value === "between" ? ["", ""] : e.target.value === "one_of" ? [] : "" })}
                  >
                    {ops.map((o) => (
                      <option key={o} value={o}>
                        {opWords(o)}
                      </option>
                    ))}
                  </select>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-muted-foreground"
                    onClick={() => setR({ ...r, conditions: r.conditions.filter((_, j) => j !== i) })}
                    aria-label="Remove condition"
                  >
                    <X />
                  </Button>
                  <div className="col-span-3 min-w-0">
                    <ValueInput c={c} spec={spec} onChange={(v) => setCond(i, { value: v })} />
                  </div>
                </div>
              );
            })}
            <Button
              variant="ghost"
              size="sm"
              className="text-muted-foreground"
              onClick={() => setR({ ...r, conditions: [...r.conditions, { field: "description", op: "contains", value: "" }] })}
            >
              <Plus /> condition
            </Button>
          </fieldset>

          <fieldset className="min-w-0 space-y-4">
            <legend className="eyebrow mb-2">Then</legend>
            {r.layer === 2 ? (
              <>
                <Field label="The money was">
                  <select
                    className={cn(selectClass, "w-full")}
                    value={r.actions.flow_type ?? "expense"}
                    onChange={(e) => setR({ ...r, actions: { ...r.actions, flow_type: e.target.value } })}
                  >
                    {(["expense", "income", "internal", "debt_service"] as const).map((f) => (
                      <option key={f} value={f}>
                        {flowWords[f]}
                      </option>
                    ))}
                  </select>
                </Field>
                {(r.actions.flow_type === "internal" || r.actions.flow_type === "debt_service") && (
                  <Field label="Where it went">
                    <Input
                      className="font-mono"
                      value={r.actions.counterparty ?? ""}
                      onChange={(e) => setR({ ...r, actions: { ...r.actions, counterparty: e.target.value } })}
                      placeholder="loan:car, pocket:TRIP, instrument:prs"
                    />
                  </Field>
                )}
                <Field label="Standing bill" hint="(optional)">
                  <Input
                    className="font-mono"
                    value={r.actions.commitment ?? ""}
                    onChange={(e) => setR({ ...r, actions: { ...r.actions, commitment: e.target.value || undefined } })}
                    placeholder="rent:landlord"
                  />
                </Field>
              </>
            ) : (
              <>
                <Field label="Name it">
                  <Input value={r.actions.name ?? ""} onChange={(e) => setR({ ...r, actions: { ...r.actions, name: e.target.value || undefined } })} />
                </Field>
                <Field label="Category">
                  <CategoryPicker
                    className="w-full"
                    categories={categories}
                    value={r.actions.category_id ?? null}
                    onChange={(id) => setR({ ...r, actions: { ...r.actions, category_id: id ?? undefined } })}
                  />
                </Field>
                <Field label="Labels">
                  <Input
                    value={(r.actions.labels ?? []).join(" ")}
                    onChange={(e) => setR({ ...r, actions: { ...r.actions, labels: e.target.value.split(/[\s,]+/).filter(Boolean) } })}
                  />
                </Field>
              </>
            )}
          </fieldset>

          <div className="flex flex-wrap items-center gap-x-5 gap-y-2 border-t pt-4">
            <Label className="text-[13px]">
              <Switch checked={r.enabled} onCheckedChange={(on) => setR({ ...r, enabled: on })} /> On
            </Label>
            <Label className="text-[13px]">
              Priority
              <Input type="number" className="num h-8 w-20" value={r.priority} onChange={(e) => setR({ ...r, priority: Number(e.target.value) })} />
            </Label>
            <span className="text-[12px] text-muted-foreground">lower goes first; the first match wins</span>
          </div>
        </div>

        <PreviewPanel preview={preview} />
      </div>

      <div className="sticky bottom-0 -mx-5 mt-6 space-y-3 border-t bg-background px-5 py-3">
        <ErrorNote error={err} />
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" onClick={save} disabled={busy || (preview !== null && !preview.valid)}>
            {busy ? "Saving and rebuilding…" : r.id ? "Save rule" : "Create rule"}
          </Button>
          {r.id ? (
            <Button variant="ghost" size="sm" className="text-negative-ink hover:text-negative-ink" onClick={del}>
              <Trash2 /> Delete
            </Button>
          ) : null}
        </div>
      </div>
    </>
  );
}

/// "Before you save": how many rows the rule matches and would change, and the first 25 of them.
function PreviewPanel({ preview }: { preview: Preview | null }) {
  return (
    <div className="min-w-0 rounded-xl border bg-card md:sticky md:top-0">
      <div className="px-4 pt-3.5 pb-3">
        <h3 className="text-[16px] leading-snug">Before you save</h3>
      </div>
      {!preview ? (
        <Spinner className="py-10" />
      ) : (
        <div className="space-y-3 px-4 pb-4">
          {!preview.valid && <div className="rounded-lg tint-warning px-3 py-2 text-[13px]">{preview.error}</div>}
          <p className="text-[13.5px] leading-relaxed">
            Matches <strong className="num font-semibold">{preview.matched.toLocaleString()}</strong> rows. Would change{" "}
            <strong className="num font-semibold">{preview.changes.toLocaleString()}</strong> (<span className="num">{rm(preview.change_sen)}</span>)
            {preview.blocked > 0 && (
              <>
                ; <strong className="num font-semibold">{preview.blocked.toLocaleString()}</strong> are already decided by something stronger and
                stay as they are
              </>
            )}
            .
          </p>
          {preview.sample.length > 0 && (
            <div className="-mx-4 divide-y border-t">
              {preview.sample.slice(0, 25).map((x) => (
                <div key={x.key} className="flex items-start gap-3 px-4 py-2">
                  <span className="num w-[62px] shrink-0 pt-px text-[12px] whitespace-nowrap text-muted-foreground">{shortDate(x.date)}</span>
                  <span className="min-w-0 flex-1 font-mono text-[11.5px] leading-snug break-words">{x.description}</span>
                  <span className="flex shrink-0 flex-col items-end gap-1">
                    <Money sen={x.nwe} sign className="text-[13.5px]" />
                    <FlowPill flow={x.flow_type} source={x.flow_source} />
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

function strip(r: Rule) {
  const { hits: _h, sen: _s, ...rest } = r;
  void _h;
  void _s;
  return rest;
}

function ValueInput({ c, spec, onChange }: { c: Condition; spec?: FieldSpec; onChange: (v: unknown) => void }) {
  if (c.op === "between") {
    const v = (Array.isArray(c.value) ? c.value : ["", ""]) as string[];
    return (
      <div className="grid grid-cols-2 gap-2">
        <Input className="num" value={v[0]} onChange={(e) => onChange([e.target.value, v[1]])} placeholder="from" />
        <Input className="num" value={v[1]} onChange={(e) => onChange([v[0], e.target.value])} placeholder="to" />
      </div>
    );
  }
  if (c.op === "one_of") {
    const v = (Array.isArray(c.value) ? c.value : []) as string[];
    return <Input value={v.join(", ")} onChange={(e) => onChange(e.target.value.split(",").map((s) => s.trim()).filter(Boolean))} placeholder="a, b, c" />;
  }
  if (spec?.kind === "enum") {
    return (
      <select aria-label="Value" className={cn(selectClass, "w-full")} value={String(c.value ?? "")} onChange={(e) => onChange(e.target.value)}>
        <option value="" />
        {spec.values?.map((v) => (
          <option key={v} value={v}>
            {v}
          </option>
        ))}
      </select>
    );
  }
  return (
    <Input
      className={cn(spec?.kind === "amount" && "num")}
      value={String(c.value ?? "")}
      onChange={(e) => onChange(e.target.value)}
      placeholder={spec?.kind === "amount" ? "RM" : "text"}
    />
  );
}
