import { useEffect, useState } from "react";
import { api, type CheckResult } from "../api";
import { rm } from "../format";
import { Link } from "../router";

// The line under Rows' net when no filter is on: what the net counts, and how it differs from the change your statements
// say. Every row is counted; Touch 'n Go prints no balance, so its rows are counted but not proven, and that is exactly
// the difference. A check on How we know holds the two roads to it (all rows less the identity, against those rows alone).
export function NetScope({ show }: { show: boolean }) {
  const [f, setF] = useState<Record<string, number> | null>(null);
  useEffect(() => {
    if (show && !f) api.get<CheckResult>("/api/checks").then((r) => setF(r.figures)).catch(() => {});
  }, [show, f]);
  if (!show || !f || f.unproven_net === undefined) return null;
  const d = f.unproven_net;
  return (
    <p className="px-4 pb-2 text-[12.5px] text-muted-foreground md:px-5">
      {d === 0 ? (
        "This counts every row, and it is the same as the change your statements say."
      ) : (
        <>
          This counts every row: {rm(Math.abs(d))} {d > 0 ? "more" : "less"} than your statements say changed. Touch 'n Go prints no balance, so its rows are counted but not proven.{" "}
          <Link to="/checks" className="link">
            How we know →
          </Link>
        </>
      )}
    </p>
  );
}
