import { useEffect, useState, type ReactNode } from "react";
import { MoreHorizontal, Pencil, Plus, X } from "lucide-react";
import { api, type Category } from "../api";
import { flowWords } from "../format";
import { Link } from "../router";
import { Line } from "../components/catline";
import { ErrorNote, Page, PageHeader, Section, Spinner, flowVar } from "../components/kit";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";

// Categories: where you make the tree yours: add, rename and delete, spending and income side by side, each category
// with how many rows are filed in it, over all time. What each one took in a period is on Spending.

interface Data {
  categories: Category[];
  uncategorised: { expense: number; income: number; expense_rows: number; income_rows: number };
}

const rootWords: Record<string, string> = { ...flowWords };

export function Categories() {
  const [d, setD] = useState<Data | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [n, setN] = useState(0);
  const [adding, setAdding] = useState<{ parent: number | null; flow: string } | null>(null);
  const [name, setName] = useState("");
  const [showEmpty, setShowEmpty] = useState(false);

  useEffect(() => {
    api
      .get<Data>("/api/categories")
      .then(setD)
      .catch((e) => setErr(e.message));
  }, [n]);
  if (!d) return err ? <Page><ErrorNote error={err} /></Page> : <Spinner className="py-40" />;

  const roots = d.categories.filter((c) => c.parent_id === null);
  // A category with no rows in the chosen period isn't listed; a parent shows when any child has rows. The totals
  // are the server's and don't change: an empty category adds nothing to them.
  const kidsAll = (id: number) => d.categories.filter((c) => c.parent_id === id);
  const hasData = (c: Category): boolean => c.rows > 0 || kidsAll(c.id).some(hasData);
  const hasRows = (c: Category): boolean => showEmpty || hasData(c);
  const nothing = d.categories.filter((c) => !hasData(c)).length;
  const byFlow = (f: string) => roots.filter((c) => c.flow_type === f && hasRows(c));
  const kids = (id: number) => kidsAll(id).filter(hasRows);

  const add = async () => {
    if (!adding || !name.trim()) return;
    setErr(null);
    try {
      await api.post("/api/categories", { parent_id: adding.parent, name, flow_type: adding.parent ? undefined : adding.flow });
      setAdding(null);
      setName("");
      setShowEmpty(true); // the one just added has nothing in it yet: keep it in view
      setN((x) => x + 1);
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  const rename = async (c: Category) => {
    const v = prompt("Rename category", c.name);
    if (!v || v === c.name) return;
    try {
      await api.put(`/api/categories/${c.id}`, { name: v });
      setN((x) => x + 1);
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  const remove = async (c: Category) => {
    if (!confirm(`Delete “${c.path}”?`)) return;
    try {
      await api.del(`/api/categories/${c.id}`);
      setN((x) => x + 1);
    } catch (e) {
      setErr((e as Error).message);
    }
  };

  const renderCat = (c: Category): ReactNode => {
    const children = kids(c.id);
    return (
      <div key={c.id}>
        <Line
          name={
            <Link
              to={`/rows?category=${c.id}&flow=${c.flow_type}`}
              className={cn("truncate hover:underline", c.depth === 0 ? "text-[14px] font-medium" : "text-[13.5px]")}
            >
              {c.name}
            </Link>
          }
          rows={c.rows}
          sen={c.subtotal}
          whole={0}
          color={flowVar[c.flow_type]}
          bare
          actions={
            <CatActions
              onAdd={() => setAdding({ parent: c.id, flow: c.flow_type })}
              onRename={() => rename(c)}
              onDelete={() => remove(c)}
            />
          }
        />
        {adding?.parent === c.id && (
          <div className="ml-2 border-l pl-3">
            <AddRow name={name} setName={setName} onAdd={add} onCancel={() => setAdding(null)} />
          </div>
        )}
        {children.length > 0 && <div className="ml-2 border-l pl-3">{children.map((k) => renderCat(k))}</div>}
      </div>
    );
  };

  return (
    <Page>
      <PageHeader
        eyebrow="Needs you"
        title="Categories"
        description="Make the tree yours: add, rename and delete categories. The number beside each is how many rows are filed in it, over all time."
      >
        <p className="text-[13px]">
          <Link to="/spending" className="link">
            What you spent in each, by period: Spending →
          </Link>
        </p>
      </PageHeader>
      {err && (
        <div className="mb-4">
          <ErrorNote error={err} />
        </div>
      )}
      {(nothing > 0 || showEmpty) && (
        <p className="mb-3 text-[12.5px] text-muted-foreground">
          {showEmpty ? "Showing every category. " : `${nothing} ${nothing === 1 ? "category has" : "categories have"} no rows in them. `}
          <button type="button" className="link" onClick={() => setShowEmpty((v) => !v)}>
            {showEmpty ? "Hide the empty ones" : "Show them"}
          </button>
        </p>
      )}
      <div className="grid items-start gap-4 lg:grid-cols-2">
        {(["expense", "income"] as const).map((f) => {
          const uncatRows = f === "expense" ? d.uncategorised.expense_rows : d.uncategorised.income_rows;
          return (
            <Section key={f} title={rootWords[f]}>
              <div className="divide-y">
                {byFlow(f).map((c) => renderCat(c))}
                <Line
                  name={
                    <Link
                      to={`/rows?flow=${f}&category=none`}
                      className={cn("truncate text-[14px] font-medium hover:underline", uncatRows > 0 ? "text-warning-ink" : "text-muted-foreground")}
                    >
                      Not in a category
                    </Link>
                  }
                  rows={uncatRows}
                  showZeroRows
                  sen={0}
                  whole={0}
                  color="var(--warning)"
                  actions={null}
                  bare
                />
              </div>
              <div className="mt-2 border-t pt-3">
                {adding && adding.parent === null && adding.flow === f ? (
                  <AddRow name={name} setName={setName} onAdd={add} onCancel={() => setAdding(null)} />
                ) : (
                  <Button variant="ghost" size="sm" className="-ml-2 text-muted-foreground" onClick={() => setAdding({ parent: null, flow: f })}>
                    <Plus /> Top-level category
                  </Button>
                )}
              </div>
            </Section>
          );
        })}
      </div>
    </Page>
  );
}

/// Add a sub-category, rename, delete: icon buttons that show on hover on a wide screen, a menu on a phone.
function CatActions({ onAdd, onRename, onDelete }: { onAdd: () => void; onRename: () => void; onDelete: () => void }) {
  return (
    <>
      <div className="flex justify-end gap-0.5 transition-opacity max-md:hidden md:opacity-0 md:group-hover:opacity-100 md:focus-within:opacity-100">
        <Button variant="ghost" size="icon-xs" title="Add a sub-category" aria-label="Add a sub-category" onClick={onAdd}>
          <Plus />
        </Button>
        <Button variant="ghost" size="icon-xs" title="Rename" aria-label="Rename" onClick={onRename}>
          <Pencil />
        </Button>
        <Button variant="ghost" size="icon-xs" title="Delete" aria-label="Delete" onClick={onDelete}>
          <X />
        </Button>
      </div>
      <div className="md:hidden">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon-xs" aria-label="More">
              <MoreHorizontal />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={onAdd}>
              <Plus /> Add a sub-category
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={onRename}>
              <Pencil /> Rename
            </DropdownMenuItem>
            <DropdownMenuItem variant="destructive" onSelect={onDelete}>
              <X /> Delete
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </>
  );
}

function AddRow({ name, setName, onAdd, onCancel }: { name: string; setName: (s: string) => void; onAdd: () => void; onCancel: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-2 py-2">
      <Input
        autoFocus
        className="h-8 min-w-0 flex-1 basis-40"
        value={name}
        onChange={(e) => setName(e.target.value)}
        onKeyDown={(e) => e.key === "Enter" && onAdd()}
        placeholder="Name"
      />
      <Button size="sm" onClick={onAdd}>
        Add
      </Button>
      <Button variant="ghost" size="sm" onClick={onCancel}>
        Cancel
      </Button>
    </div>
  );
}
