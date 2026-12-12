import { ThisPay, type Glance } from "../components/thispay";
import { WhereItWent } from "../components/whereitwent";
import { NeedsYou } from "../components/needsyou";
import { Coming } from "../components/coming";
import type { Future } from "../components/futurebills";
import { Standing } from "../components/standing";
import { useEffect, useState } from "react";
import { api } from "../api";
import { Link } from "../router";
import { dayMonth } from "../format";
import { ErrorNote, Page, PageHeader, Spinner } from "../components/kit";
import { Button } from "@/components/ui/button";

// Today (the Overview): one story on one clock, this pay (the last payday to the next expected one, named in the header). Five
// blocks, top to bottom: where you stand (now, as the bank last showed it: the one block outside the clock), this pay so
// far (the goal, the allowance, what it has spent), where it went (that spending by category), what's coming (the bills
// expected before payday) and what needs you (the Review lists with something in them). Whole months are on History
// (History.tsx); the proof that the numbers are right is on How we know (Checks.tsx).

interface Head {
  review: number;
  last_rebuild?: { At: string; Version: string };
}

const dm = (d: string) => dayMonth(d);

export function OverviewPage() {
  const [o, setO] = useState<Head | null>(null);
  const [g, setG] = useState<Glance | null>(null);
  const [future, setFuture] = useState<Future | null>(null);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    api.get<{ future: Future }>("/api/bills").then((b) => setFuture(b.future)).catch(() => setFuture(null));
    api.get<Head>("/api/overview").then(setO).catch((e) => setErr(e.message));
    api.get<Glance | null>("/api/glance").then(setG).catch(() => setG(null));
  }, []);
  if (err) return <Page><ErrorNote error={err} /></Page>;
  if (!o) return <Spinner className="py-40" />;
  const rebuilt = o.last_rebuild?.At ? new Date(o.last_rebuild.At.replace(" ", "T")) : null;
  return (
    <Page>
      <PageHeader
        eyebrow={rebuilt && !isNaN(rebuilt.getTime()) ? `Rebuilt ${rebuilt.toLocaleString("en-MY", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })}` : "Today"}
        title="Today"
        description={g ? `This pay: ${dm(g.payday)} to ${dm(g.next_pay)}. Where you stand now, how this pay is going, where it went, what is coming.` : "Your statements, checked and sorted."}
        actions={
          <>
            <Button variant="outline" size="sm" asChild>
              <Link to="/import">Import statements</Link>
            </Button>
            <Button size="sm" asChild>
              <Link to="/review">Review{o.review > 0 && ` ${o.review.toLocaleString()}`}</Link>
            </Button>
          </>
        }
      />
      <Standing g={g} />
      <ThisPay g={g} />
      {g?.spend && <WhereItWent s={g.spend} />}
      {g?.ahead && <Coming a={g.ahead} future={future} />}
      <NeedsYou />
    </Page>
  );
}
