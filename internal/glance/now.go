package glance

import (
	"context"

	"github.com/aqlanhadi/kwgn-ledger/internal/bills"
	"github.com/aqlanhadi/kwgn-ledger/internal/cycles"
	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Now is the running pay at a glance, read from the database: the pay cycles over the confirmed and waiting rows, the
// bills (waiting payments included) laid on the cycle, what you have day by day, and what the pay has spent. nil with
// no running pay. The Overview and the checks both start here, so they read one pay.
func Now(ctx context.Context, db *store.DB) (*Glance, error) {
	rows, err := cycles.LoadAll(ctx, db)
	if err != nil {
		return nil, err
	}
	seen := cycles.SeenUntil(ctx, db)
	cs := cycles.Build(rows, seen)
	bs, err := bills.LoadAll(ctx, db)
	if err != nil {
		return nil, err
	}
	today := cycles.Today()
	ahead := bills.AheadOf(bs, cycles.Paydays(cs), today)
	series, err := Load(ctx, db, seen)
	if err != nil {
		return nil, err
	}
	holds, err := Holds(ctx, db)
	if err != nil {
		return nil, err
	}
	g := Build(series, cs, ahead, holds, today, seen)
	if g == nil {
		return nil, nil
	}
	g.Ahead = ahead
	g.Spend = cycles.PaySpendOf(rows, cs, seen)
	if pv, err := provisional.Read(ctx, db); err == nil {
		g.WaitingN = len(pv.Rows)
	}
	return g, nil
}
