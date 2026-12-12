package bills

import (
	"context"

	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// LoadAll: the bills, with the payments Maybank2u lists that no statement holds yet joining them (drawn in violet).
// The Bills page, the Overview and the checks all start from this.
func LoadAll(ctx context.Context, db *store.DB) ([]*Bill, error) {
	var waiting []Row
	if pv, err := provisional.Read(ctx, db); err == nil {
		for _, x := range pv.Rows {
			if x.Commitment != "" {
				waiting = append(waiting, Row{Key: "pending:" + x.Key, Date: x.Date, Account: x.Account, AccountType: x.AccountType,
					AccountName: x.AccountName, Paid: -x.NWE, Description: x.Description, Name: x.Name, Commitment: x.Commitment,
					Provisional: true})
			}
		}
	}
	return LoadWith(ctx, db, waiting)
}
