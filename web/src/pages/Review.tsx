import { useEffect, useState } from "react";
import { Check, ChevronRight } from "lucide-react";
import { api, type Suggestion } from "../api";
import { rm, shortDate } from "../format";
import { Link, useQuery } from "../router";
import { Chip, Empty, ErrorNote, FlowPill, Money, Page, PageHeader, Section, Spinner } from "../components/kit";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { cn } from "@/lib/utils";

// Review: what still needs a person. The work queues first (each a line with its count, its money and why it
// matters), then the tags carried over from the old apps, waiting to be used or dismissed.

interface Queue {
  id: string;
  title: string;
  why: string;
  rows: number;
  sen: number;
  link: string;
}

interface ReviewData {
  queues: Queue[];
  suggestions: Suggestion[];
  suggestion_counts: Record<string, number>;
  /// The list shown: what was asked for, or the server's pick when nothing was.
  status: string;
}

const statusWords: Record<string, string> = {
  open: "Waiting on you",
  flagged: "Flagged",
  corrected: "Corrected for you",
  applied: "Applied",
  rejected: "Dismissed",
};

export function Review() {
  const [q, setQ] = useQuery();
  const asked = q.get("status") ?? "";
  const [d, setD] = useState<ReviewData | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [n, setN] = useState(0);
  useEffect(() => {
    api.get<ReviewData>(`/api/review${asked ? `?status=${asked}` : ""}`).then(setD).catch((e) => setErr(e.message));
  }, [asked, n]);
  if (!d) return err ? <Page><ErrorNote error={err} /></Page> : <Spinner className="py-40" />;
  const status = d.status;
  const act = async (s: Suggestion, action: string) => {
    setErr(null);
    try {
      await api.post(`/api/suggestions/${s.id}/${action}`);
      setN((x) => x + 1);
    } catch (e) {
      setErr((e as Error).message);
    }
  };

  // The queues with work come first, in the server's order (biggest money first); the done ones follow, quiet.
  const queues = [...d.queues.filter((x) => x.rows > 0), ...d.queues.filter((x) => x.rows === 0)];
  const open = d.queues.filter((x) => x.rows > 0).length;

  return (
    <Page>
      <PageHeader eyebrow="Make it yours" title="Review" description="What still needs you, biggest amounts first." />

      <Section
        title="To do"
        action={
          open > 0 ? (
            <Chip tone="warning">{open} of {d.queues.length} need you</Chip>
          ) : (
            <Chip tone="positive">
              <Check className="size-3" strokeWidth={2.5} /> All done
            </Chip>
          )
        }
        flush
      >
        <div className="divide-y border-t">
          {queues.map((x) => (
            <QueueRow key={x.id} q={x} />
          ))}
        </div>
      </Section>

      <Section
        id="older-tags"
        className="mt-4 scroll-mt-4"
        title="Your older tags"
        description={
          <>
            Tags from the old web app and categories from the iOS app, checked against your statements. A tag can set a category, but not what the
            money did. Matching tags were applied. <strong className="font-medium text-foreground">Waiting on you</strong>: kwgn isn't sure what these rows
            were, so the tag waits for you. <strong className="font-medium text-foreground">Flagged</strong>: the tag disagrees with what kwgn found, or a
            payee was tagged two ways.
          </>
        }
        flush
      >
        <div className="px-5 pb-3">
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            spacing={1}
            className="flex-wrap"
            value={status}
            onValueChange={(v) => v && setQ({ status: v })}
          >
            {["open", "flagged", "corrected", "applied", "rejected"].map((s) => (
              <ToggleGroupItem key={s} value={s} className="rounded-full px-3 text-[12px]">
                {statusWords[s]}
                <span className="num text-muted-foreground">{(d.suggestion_counts[s] ?? 0).toLocaleString()}</span>
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </div>
        {err && (
          <div className="px-5 pb-3">
            <ErrorNote error={err} />
          </div>
        )}
        {d.suggestions.length === 0 ? (
          <div className="border-t">
            <Empty>Nothing here.</Empty>
          </div>
        ) : (
          <Table className="border-t">
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead className="pl-5 max-md:hidden">Date</TableHead>
                <TableHead className="max-md:pl-5">Row</TableHead>
                <TableHead className="text-right">Amount</TableHead>
                <TableHead className="max-md:hidden">Ledger says</TableHead>
                <TableHead className="max-md:hidden">Old tag said</TableHead>
                <TableHead className="max-lg:hidden">Why it's here</TableHead>
                <TableHead className="pr-5" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {d.suggestions.map((s) => {
                const actionable = s.status === "open" || s.status === "flagged";
                return (
                  <TableRow key={s.id}>
                    <TableCell className="pl-5 text-[12.5px] text-muted-foreground max-md:hidden">
                      <span className="num">{s.date && shortDate(s.date)}</span>
                    </TableCell>
                    <TableCell className="min-w-[150px] text-[13px] whitespace-normal max-md:pl-5">
                      <Link to={`/rows?row=${encodeURIComponent(s.key)}&q=${encodeURIComponent(s.key)}`} className="link">
                        {s.display_name ?? <span className="font-mono text-[12px]">{s.description?.slice(0, 48)}</span>}
                      </Link>
                      {/* On a phone the hidden columns fold in under the row: when, and what the old tag said. */}
                      <div className="mt-0.5 space-y-0.5 text-[12px] text-muted-foreground md:hidden">
                        <div>
                          {s.date && <span className="num">{shortDate(s.date)}</span>}
                          {s.date && " · "}
                          <span className="text-foreground">{s.value}</span> ({s.source === "ios" ? "iOS" : "web"})
                        </div>
                        {s.flow_type && <FlowPill flow={s.flow_type} />}
                      </div>
                    </TableCell>
                    <TableCell className="text-right">
                      <Money sen={s.nwe ?? 0} sign />
                    </TableCell>
                    <TableCell className="max-md:hidden">{s.flow_type && <FlowPill flow={s.flow_type} />}</TableCell>
                    <TableCell className="text-[13px] max-md:hidden">
                      <span className="font-medium">{s.value}</span>{" "}
                      <span className="text-muted-foreground">({s.source === "ios" ? "iOS" : "web"})</span>
                    </TableCell>
                    <TableCell className="text-[12.5px] whitespace-normal text-muted-foreground max-lg:hidden">
                      <div className="w-[260px] xl:w-[340px]">{s.detail}</div>
                    </TableCell>
                    <TableCell className="pr-5 text-right">
                      {actionable && (
                        <div className="flex justify-end gap-1 max-sm:flex-col max-sm:items-end">
                          {s.field === "category" && (
                            <Button variant="outline" size="xs" onClick={() => act(s, "accept")}>
                              Use it
                            </Button>
                          )}
                          <Button variant="ghost" size="xs" className="text-muted-foreground" onClick={() => act(s, "reject")}>
                            Dismiss
                          </Button>
                        </div>
                      )}
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </Section>
    </Page>
  );
}

/// One work queue: its count (orange while there is work, a muted tick once done), what it is, why it matters, the
/// money in it, and a way in.
function QueueRow({ q }: { q: Queue }) {
  const done = q.rows === 0;
  return (
    <Link
      to={q.link}
      // The older tags list is further down this page: take them to it.
      onClick={() => q.id === "tags" && setTimeout(() => document.getElementById("older-tags")?.scrollIntoView({ behavior: "smooth" }), 60)}
      className={cn("group flex items-start gap-4 px-5 py-3.5 transition-colors hover:bg-muted/40", done && "text-muted-foreground")}>
      <div className="w-14 shrink-0 pt-px text-right md:w-16">
        {done ? (
          <Check className="ml-auto size-4 text-faint" strokeWidth={2.5} aria-label="Done" />
        ) : (
          <span className="num text-[20px] leading-none text-warning-ink">{q.rows.toLocaleString()}</span>
        )}
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5">
          <span className={cn("text-[14px] font-medium", done ? "text-muted-foreground" : "text-foreground")}>{q.title}</span>
          {q.sen > 0 && <span className="num text-[13px] text-foreground md:hidden">{rm(q.sen)}</span>}
        </div>
        <p className={cn("mt-0.5 text-[12.5px] leading-snug", done ? "text-faint" : "text-muted-foreground")}>{q.why}</p>
      </div>
      {q.sen > 0 && <span className="num shrink-0 pt-px text-[14px] text-foreground max-md:hidden">{rm(q.sen)}</span>}
      <ChevronRight
        className={cn("mt-0.5 size-4 shrink-0 transition-transform group-hover:translate-x-0.5", done ? "text-faint" : "text-muted-foreground")}
      />
    </Link>
  );
}
