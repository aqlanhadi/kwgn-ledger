package web

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/bills"
	"github.com/aqlanhadi/kwgn-ledger/internal/cycles"
)

// bills: every standing payment, with what it costs each month and what's left on plans and loans. The totals are
// sums of the bills shown, so they tie to the rows like the bills do (checks section 7).
func (s *Server) bills(w http.ResponseWriter, r *http.Request) error {
	bs, err := s.loadBills(r.Context())
	if err != nil {
		return err
	}
	var monthly, left int64
	late, running := 0, 0
	for _, b := range bs {
		if b.State == bills.OnTrack || b.State == bills.Late {
			monthly += b.Amount
			running++
		}
		if b.State == bills.Late {
			late++
		}
		if b.State != bills.Finished && b.State != bills.Stopped {
			left += b.Left
		}
	}
	if bs == nil {
		bs = []*bills.Bill{}
	}
	// The pay cycle as one line: the bills from the last salary to the next.
	cs, _, err := s.cycles(r.Context())
	if err != nil {
		return err
	}
	today := cycles.Today()
	ahead := bills.AheadOf(bs, paydays(cs), today)
	// The months to come, from next month: when each plan and loan ends.
	future := bills.FutureOf(bs, time.Date(atoi(today[:4]), time.Month(atoi(today[5:7]))+1, 1, 0, 0, 0, 0, time.UTC).Format("2006-01"))
	writeJSON(w, map[string]any{"bills": bs, "monthly": monthly, "running": running, "late": late, "left": left, "ahead": ahead,
		"future": future})
	return nil
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// loadBills: the bills, with the payments Maybank2u lists that no statement holds yet joining them (drawn in violet).
func (s *Server) loadBills(ctx context.Context) ([]*bills.Bill, error) { return bills.LoadAll(ctx, s.db) }

func paydays(cs []*cycles.Cycle) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Start)
	}
	return out
}
