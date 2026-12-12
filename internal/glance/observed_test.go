package glance

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Two cash accounts and two cards, numbers invented: one of each shown by Maybank2u, one of each only on statements.
// The eWallet is never counted.
func TestObservedNow(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "l.db"))
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO source_files (id, sha256, name, path, kind, imported_at) VALUES (1, 'x', 'x.pdf', 'x.pdf', 'pdf', '2026-11-01')`)
	exec(`INSERT INTO accounts VALUES ('A1', 'SAVINGS', 'cash', 'maybank'), ('A2', 'MAE', 'cash', 'maybank'),
	        ('C1', 'AMEX', 'credit_card', 'maybank'), ('C2', 'OLD CARD', 'credit_card', 'maybank'), ('T1', 'TNG', 'ewallet', 'tng')`)
	exec(`INSERT INTO statements (id, account_number, statement_date, balance_basis, starting_balance, ending_balance,
	        calculated_ending_balance, total_debit, total_credit, nett, period_start, period_end, source_file_id) VALUES
	        (1, 'A1', '2026-09-30', 'printed', 0, 50000, 50000, 0, 0, 0, '2026-09-01', '2026-09-30', 1),
	        (2, 'A1', '2026-10-31', 'printed', 50000, 72920, 72920, 0, 0, 0, '2026-10-01', '2026-10-31', 1),
	        (3, 'A2', '2026-10-31', 'printed', 0, 1500, 1500, 0, 0, 0, '2026-10-01', '2026-10-31', 1),
	        (4, 'C1', '2026-10-28', 'printed', 0, 30000, 30000, 0, 0, 0, '2026-09-29', '2026-10-28', 1),
	        (5, 'C2', '2024-07-28', 'printed', 0, 200, 200, 0, 0, 0, '2024-06-29', '2024-07-28', 1)`)
	exec(`INSERT INTO feed_snapshots (id, source, sha256, path, captured_at, imported_at) VALUES
	        (1, 'm2u', 'h1', 'p1', '2026-11-20T02:00:00Z', '2026-11-20'), (2, 'm2u', 'h2', 'p2', '2026-11-30T02:47:20Z', '2026-11-30')`)
	exec(`INSERT INTO feed_accounts (snapshot_id, account_number, balance, balance_as_of, posted_seen, posted_complete, held_seen) VALUES
	        (1, 'A1', 99900, '2026-11-20T10:00:00+08:00', 1, 1, 0),
	        (2, 'A1', 47106, '2026-11-30T10:44:55+08:00', 1, 1, 0),
	        (2, 'C1', 74201, '2026-11-30T10:45:48+08:00', 1, 1, 1)`)
	o, err := ObservedNow(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	// Have: A1 as shown at the latest visit (471.06) + A2 from its statement (15.00). Owe: C1 shown (742.01) + C2's
	// last statement (2.00).
	if o.Have != 47106+1500 || o.Owe != 74201+200 || o.AsOf != "2026-11-30T10:44:55+08:00" || len(o.Accounts) != 4 {
		t.Errorf("%+v", o)
	}
	for _, b := range o.Accounts {
		if b.FromStatement != (b.Account == "A2" || b.Account == "C2") {
			t.Errorf("%s from statement: %v", b.Account, b.FromStatement)
		}
	}
}
