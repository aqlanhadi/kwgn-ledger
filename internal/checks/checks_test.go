package checks

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aqlanhadi/kwgn-ledger/internal/derive"
	"github.com/aqlanhadi/kwgn-ledger/internal/ledger"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// fixture writes a tiny, internally consistent ledger straight into layer 1:
// a cash account paying a card, a card purchase, and a salary.
func fixture(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(q, a...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO source_files (id, sha256, name, path, kind, imported_at) VALUES (1, 'x', 'f', 'f', 'pdf', 'now')`)
	exec(`INSERT INTO accounts VALUES ('CASA', 'SAVINGS', 'cash', 'maybank'), ('CARD', 'AMEX', 'credit_card', 'maybank')`)
	// CASA: 1000.00 + 5000.00 salary - 300.00 to the card = 5700.00
	exec(`INSERT INTO statements (id, account_number, statement_date, balance_basis, starting_balance, ending_balance,
	      calculated_ending_balance, total_debit, total_credit, nett, source_file_id)
	      VALUES (1, 'CASA', '2026-01-31', 'printed', 100000, 570000, 570000, -30000, 500000, 470000, 1)`)
	// CARD: owes 0, buys 300.00, pays 300.00 = 0
	exec(`INSERT INTO statements (id, account_number, statement_date, balance_basis, starting_balance, ending_balance,
	      calculated_ending_balance, total_debit, total_credit, nett, source_file_id)
	      VALUES (2, 'CARD', '2026-01-28', 'printed', 0, 0, 0, 30000, -30000, 0, 1)`)
	ins := `INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount, balance, descriptions, description)
	        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	exec(ins, "CASA|2026-01-31|1", 1, "CASA", 1, "2026-01-25", "credit", 500000, 600000, `["SVG GIRO CR ACME"]`, "SVG GIRO CR ACME")
	exec(ins, "CASA|2026-01-31|2", 1, "CASA", 2, "2026-01-26", "debit", -30000, 570000, `["TRANSFER TO A/C","AMEX*"]`, "TRANSFER TO A/C AMEX*")
	exec(ins, "CARD|2026-01-28|1", 2, "CARD", 1, "2026-01-10", "debit", 30000, 30000, `["SHOP KL MY"]`, "SHOP KL MY")
	exec(ins, "CARD|2026-01-28|2", 2, "CARD", 2, "2026-01-27", "credit", -30000, 0, `["PAYMENT RECEIVED"]`, "PAYMENT RECEIVED")
	if err := ledger.RecordFingerprint(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := derive.Rebuild(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func failures(res *Result) []string {
	var out []string
	for _, c := range res.Checks {
		if c.Status == "FAIL" {
			out = append(out, c.Name+": "+c.Detail)
		}
	}
	return out
}

func TestCleanLedgerPasses(t *testing.T) {
	db := fixture(t)
	res, err := Run(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if f := failures(res); len(f) > 0 {
		t.Fatalf("clean fixture failed:\n%s", strings.Join(f, "\n"))
	}
	var sum int64
	for _, l := range res.Identity {
		sum += l.Sen
	}
	if sum != res.Bank || res.Bank != 470000 {
		t.Fatalf("identity %d vs bank %d", sum, res.Bank)
	}
}

func TestLayerOneCannotBeEdited(t *testing.T) {
	db := fixture(t)
	if _, err := db.Exec(`UPDATE ledger_rows SET amount = amount + 1 WHERE key = 'CARD|2026-01-28|1'`); err == nil {
		t.Fatal("a ledger row was edited")
	}
	if _, err := db.Exec(`DELETE FROM statements WHERE id = 1`); err == nil {
		t.Fatal("a statement was deleted")
	}
}

func TestBrokenReadingIsCaught(t *testing.T) {
	db := fixture(t)
	// Simulate an engine bug: a paired leg whose partner disagrees.
	db.Exec(`UPDATE derived SET flow_type = 'internal' WHERE key = 'CARD|2026-01-28|2'`)
	res, _ := Run(context.Background(), db)
	if len(failures(res)) == 0 {
		t.Fatal("a broken pair passed")
	}
}

func TestStaleLayerTwoIsCaught(t *testing.T) {
	db := fixture(t)
	db.Exec(`UPDATE derive_runs SET ledger_digest = 'old'`)
	res, _ := Run(context.Background(), db)
	found := false
	for _, f := range failures(res) {
		found = found || strings.Contains(f, "built from the ledger as it is now")
	}
	if !found {
		t.Fatal("a stale layer 2 was not reported")
	}
}

func TestCategoryContradictionIsFlagged(t *testing.T) {
	db := fixture(t)
	db.Exec(`INSERT INTO categories (id, name, flow_type) VALUES (1, 'Salary', 'income')`)
	db.Exec(`INSERT INTO row_overrides (key, category_id, made_against_amount, made_against_description, updated_at)
	         VALUES ('CARD|2026-01-28|1', 1, 30000, 'SHOP KL MY', 'now')`)
	res, _ := Run(context.Background(), db)
	warned := false
	for _, c := range res.Checks {
		warned = warned || (c.Status == "WARN" && strings.Contains(c.Name, "contradicts"))
	}
	if !warned {
		t.Fatal("an income category on a purchase was not flagged")
	}
	if f := failures(res); len(f) > 0 {
		t.Fatalf("the partitions must still close: %v", f)
	}
}

// An account quiet for 3 months to a year is a warning (a forgotten import); one quiet for longer is a note, so the
// warning doesn't stay on for an account closed for good. Neither shows the full account number.
func TestQuietAccounts(t *testing.T) {
	closed := []store.ClosedAccount{
		{Number: "5123456789015678", Name: "Old AMEX", Last: "2024-07-28"},
		{Number: "5123456789011234", Name: "Card", Last: "2026-05-28"},
	}
	recent, old := quietAccounts("2026-10-28", closed)
	if len(recent) != 1 || recent[0] != "Card ··1234, last statement 28 May 2026" {
		t.Errorf("recent = %q; want the card quiet since May 2026", recent)
	}
	if len(old) != 1 || old[0] != "Old AMEX ··5678, last statement 28 Jul 2024" {
		t.Errorf("old = %q; want the AMEX closed in 2024", old)
	}
	for _, s := range append(recent, old...) {
		if strings.Contains(s, "51234567890") {
			t.Errorf("%q shows a full account number", s)
		}
	}
}
