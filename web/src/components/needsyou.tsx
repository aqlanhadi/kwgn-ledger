import { useEffect, useState } from "react";
import { api } from "../api";
import { rm } from "../format";
import { Link } from "../router";
import { Section } from "./kit";

// Block 5 of the Overview, "What needs you": the Review page's to-do lists that have something in them, from the same
// function (internal/web reviewQueues), so the two can't disagree. In Review's own order; three at
// most, with the rest on Review. No figure of its own.

interface Queue {
  id: string;
  title: string;
  rows: number;
  sen: number;
  link: string;
}

export function NeedsYou() {
  const [qs, setQs] = useState<Queue[] | null>(null);
  useEffect(() => {
    api.get<{ queues: Queue[] }>("/api/review/queues").then((r) => setQs(r.queues)).catch(() => setQs(null));
  }, []);
  if (!qs) return null;
  // Review's own order (its first list first), the ones with something in them, three at most.
  const open = qs.filter((q) => q.rows > 0);
  return (
    <Section className="mb-4" title="What needs you" description="Things only you can settle. Each one is a to-do list on Review.">
      {open.length === 0 ? (
        <p className="text-[13.5px] text-muted-foreground">Nothing needs you.</p>
      ) : (
        <ul className="divide-y text-[13.5px]">
          {open.slice(0, 3).map((q) => (
            <li key={q.id} className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 py-2">
              <Link to={q.link} className="min-w-0 hover:underline">
                {q.title}
              </Link>
              <span className="shrink-0 text-muted-foreground">
                {q.rows.toLocaleString()} {q.rows === 1 ? "row" : "rows"}
                {q.sen > 0 && (
                  <>
                    {" · "}
                    <span className="num text-foreground">{rm(q.sen)}</span>
                  </>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
      <p className="mt-2 text-[12.5px]">
        <Link to="/review" className="link">
          Everything on Review →
        </Link>
      </p>
    </Section>
  );
}
