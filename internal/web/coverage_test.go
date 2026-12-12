package web

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// A month is complete when every account with a printed balance has a statement ending on or after its last day.
// Touch 'n Go (no printed balance) is aside, and so is an account that closed long ago.
func TestMonthCompleteness(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.Exec(`INSERT INTO source_files (id, sha256, name, path, kind, imported_at) VALUES (1, 'x', 'f', 'f', 'pdf', 'now')`)
	db.Exec(`INSERT INTO accounts VALUES ('CASA', 'Savings', 'cash', 'maybank'), ('CARD', 'Card', 'credit_card', 'maybank'),
	        ('OLD', 'Closed card', 'credit_card', 'maybank'), ('TNG', 'Wallet', 'ewallet', 'tng')`)
	st := func(id int, acct, date, basis string) {
		q := `INSERT INTO statements (id, account_number, statement_date, balance_basis, starting_balance, ending_balance,
		      calculated_ending_balance, total_debit, total_credit, nett, source_file_id) VALUES (?, ?, ?, 'printed', 0, 0, 0, 0, 0, 0, 1)`
		if basis != "printed" {
			q = `INSERT INTO statements (id, account_number, statement_date, balance_basis, source_file_id) VALUES (?, ?, ?, 'not_printed', 1)`
		}
		if _, err := db.Exec(q, id, acct, date); err != nil {
			t.Fatal(err)
		}
	}
	st(1, "CASA", "2026-10-31", "printed")
	st(2, "CARD", "2026-10-28", "printed")
	st(3, "OLD", "2024-07-28", "printed")
	st(4, "TNG", "2026-11-30", "not_printed")

	to, err := statementsCoveredTo(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if to != "2026-10-28" {
		t.Fatalf("statements go to %q; want 2026-10-28 (the card is the shortest; the closed card and Touch 'n Go don't count)", to)
	}
	for m, want := range map[string]bool{"2026-09": true, "2026-10": false, "2026-11": false} {
		if got := monthComplete(to, m); got != want {
			t.Errorf("monthComplete(%s) = %v; want %v", m, got, want)
		}
	}
	if monthComplete("", "2026-09") {
		t.Error("no statements at all can't make a month complete")
	}
}

// The accounts set aside as closed are named, so the checks can warn about them.
func TestStatementCoverageNamesClosedAccounts(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.Exec(`INSERT INTO source_files (id, sha256, name, path, kind, imported_at) VALUES (1, 'x', 'f', 'f', 'pdf', 'now')`)
	db.Exec(`INSERT INTO accounts VALUES ('CASA', 'Savings', 'cash', 'maybank'), ('OLD', 'Old card', 'credit_card', 'maybank')`)
	for i, x := range [][2]string{{"CASA", "2026-10-31"}, {"OLD", "2026-07-30"}, {"OLD", "2024-07-28"}} {
		if _, err := db.Exec(`INSERT INTO statements (id, account_number, statement_date, balance_basis, starting_balance, ending_balance,
		      calculated_ending_balance, total_debit, total_credit, nett, source_file_id) VALUES (?, ?, ?, 'printed', 0, 0, 0, 0, 0, 0, 1)`, i+1, x[0], x[1]); err != nil {
			t.Fatal(err)
		}
	}
	// OLD's newest statement is 93 days before CASA's: closed.
	to, closed, err := store.StatementCoverage(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if to != "2026-10-31" || len(closed) != 1 || closed[0].Number != "OLD" || closed[0].Last != "2026-07-30" {
		t.Errorf("coverage = %q, closed %+v; want 2026-10-31 and OLD (last 2026-07-30)", to, closed)
	}
}
