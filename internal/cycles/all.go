package cycles

import (
	"context"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// LoadAll reads the confirmed rows and, apart (Provisional), the rows Maybank2u lists that no statement holds yet.
// Every page that draws a pay (How fast each pay goes, This pay, the checks) starts from this, so they read one set
// of rows.
func LoadAll(ctx context.Context, db *store.DB) ([]Row, error) {
	rows, err := Load(ctx, db)
	if err != nil {
		return nil, err
	}
	pv, err := provisional.Read(ctx, db)
	if err != nil {
		return rows, nil // the waiting rows are an addition; their absence leaves the confirmed ones
	}
	type root struct {
		id   int64
		flow string
	}
	roots := map[string]root{}
	if rs, err := db.QueryContext(ctx, `SELECT name, id, flow_type FROM categories_v WHERE depth = 0`); err == nil {
		for rs.Next() {
			var n, f string
			var id int64
			if rs.Scan(&n, &id, &f) == nil {
				roots[n] = root{id, f}
			}
		}
		rs.Close()
	}
	for _, x := range pv.Rows {
		r := Row{Key: "pending:" + x.Key, Date: x.Date, Flow: x.Flow, NWE: x.NWE, Commitment: x.Commitment,
			Counterparty: x.Counterparty, Provisional: true}
		if x.CategoryPath != nil && *x.CategoryPath != "" {
			name, _, _ := strings.Cut(*x.CategoryPath, " › ")
			if c, ok := roots[name]; ok && c.flow == x.Flow { // a category for another kind of money counts as none
				r.CategoryName, r.CategoryRoot = name, c.id
			}
		}
		rows = append(rows, r)
	}
	return rows, nil
}
