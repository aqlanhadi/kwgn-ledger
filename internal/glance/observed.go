package glance

import (
	"context"
	"database/sql"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Balance is one account's balance as last seen: what Maybank2u showed at its latest visit, or, for an account it
// has never shown, its last printed statement's closing balance. Cards are what you owe (the issuer's sign).
type Balance struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	Type    string `json:"account_type"`
	Sen     int64  `json:"sen"`
	// When: Maybank2u's "as of", or the statement date.
	AsOf          string `json:"as_of"`
	FromStatement bool   `json:"from_statement,omitempty"`
}

// Observed: what you have (cash accounts) and what you owe (cards), each the sum of the balances the bank last
// showed. The Touch 'n Go eWallet is left out: it has no balance to read. Checks section 12 ties Have − Owe to
// "what you have now" (the last statements plus the rows since), which the bridge ties account by account.
type Observed struct {
	Have     int64     `json:"have"`
	Owe      int64     `json:"owe"`
	AsOf     string    `json:"as_of,omitempty"` // the earliest Maybank2u "as of" used
	Accounts []Balance `json:"accounts"`
}

// ObservedNow reads the balances. It reads and never writes.
func ObservedNow(ctx context.Context, db *store.DB) (*Observed, error) {
	rs, err := db.QueryContext(ctx, `
		SELECT a.account_number, a.name, a.account_type, f.balance, COALESCE(f.balance_as_of, fs.captured_at, ''),
		       s.ending_balance, COALESCE(s.statement_date, '')
		FROM accounts a
		LEFT JOIN feed_accounts f ON f.account_number = a.account_number
		     AND f.snapshot_id = (SELECT max(snapshot_id) FROM feed_accounts g WHERE g.account_number = a.account_number)
		LEFT JOIN feed_snapshots fs ON fs.id = f.snapshot_id
		LEFT JOIN statements s ON s.account_number = a.account_number AND s.balance_basis = 'printed'
		     AND s.statement_date = (SELECT max(statement_date) FROM statements t
		                             WHERE t.account_number = a.account_number AND t.balance_basis = 'printed')
		WHERE a.account_type IN ('cash', 'credit_card')
		ORDER BY a.account_type, a.name, a.account_number`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	o := &Observed{Accounts: []Balance{}}
	for rs.Next() {
		var b Balance
		var shown, closing sql.NullInt64
		var asOf, stmt string
		if err := rs.Scan(&b.Account, &b.Name, &b.Type, &shown, &asOf, &closing, &stmt); err != nil {
			return nil, err
		}
		switch {
		case shown.Valid:
			b.Sen, b.AsOf = shown.Int64, asOf
			if o.AsOf == "" || asOf < o.AsOf {
				o.AsOf = asOf
			}
		case closing.Valid:
			b.Sen, b.AsOf, b.FromStatement = closing.Int64, stmt, true
		default:
			continue
		}
		if b.Type == "credit_card" {
			o.Owe += b.Sen
		} else {
			o.Have += b.Sen
		}
		o.Accounts = append(o.Accounts, b)
	}
	return o, rs.Err()
}
