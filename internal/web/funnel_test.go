package web

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/aqlanhadi/kwgn-ledger/internal/checks"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Every check section belongs to one funnel stage, so a new section can't drop out of the funnel's check counts.
func TestEverySectionHasAStage(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	// One statement with one row: enough for every section to run (whether its checks pass doesn't matter here).
	for _, q := range []string{
		`INSERT INTO source_files (id, sha256, name, path, kind, imported_at) VALUES (1, 'x', 'f', 'f', 'pdf', 'now')`,
		`INSERT INTO accounts VALUES ('CASA', 'SAVINGS', 'cash', 'maybank')`,
		`INSERT INTO statements (id, account_number, statement_date, balance_basis, starting_balance, ending_balance,
		 calculated_ending_balance, total_debit, total_credit, nett, source_file_id)
		 VALUES (1, 'CASA', '2026-01-31', 'printed', 0, 500000, 500000, 0, 500000, 500000, 1)`,
		`INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount, balance, descriptions, description)
		 VALUES ('CASA|2026-01-31|1', 1, 'CASA', 1, '2026-01-25', 'credit', 500000, 500000, '["SALARY"]', 'SALARY')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	res, err := checks.Run(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sections) == 0 {
		t.Fatal("the run reported no sections")
	}
	for n, title := range res.Sections {
		if stageOf[n] == "" {
			t.Errorf("section %d (%s) has no funnel stage", n, title)
		}
	}
	f := buildFunnel(context.Background(), db, res)
	total := 0
	for _, s := range f.Checks {
		total += s.Passed + s.Failed + s.Warned
	}
	if total != len(res.Checks) {
		t.Errorf("the stages hold %d checks, the run %d", total, len(res.Checks))
	}
}
