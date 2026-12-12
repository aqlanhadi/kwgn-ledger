package web

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aqlanhadi/kwgn-ledger/internal/checks"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// A ledger with three payees: one you spend with (unnamed), one only ever moved your own money (unnamed, must not
// count), one earned from (named).
func reviewFixture(t *testing.T) *Server {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`INSERT INTO source_files (id, sha256, name, path, kind, imported_at) VALUES (1, 'x', 'f', 'f', 'pdf', 'now')`,
		`INSERT INTO accounts VALUES ('CASA', 'SAVINGS', 'cash', 'maybank')`,
		`INSERT INTO statements (id, account_number, statement_date, balance_basis, starting_balance, ending_balance,
		 calculated_ending_balance, total_debit, total_credit, nett, source_file_id)
		 VALUES (1, 'CASA', '2026-01-31', 'printed', 0, 0, 0, 0, 0, 0, 1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	row := func(seq int, typ string, amount int, flow, payee string) {
		key := "CASA|2026-01-31|" + string(rune('0'+seq))
		if _, err := db.Exec(`INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount, balance, descriptions, description)
		 VALUES (?, 1, 'CASA', ?, '2026-01-25', ?, ?, 0, '[]', 'x')`, key, seq, typ, amount); err != nil {
			t.Fatal(err)
		}
		src, basis := "structural", "test"
		if _, err := db.Exec(`INSERT INTO derived (key, flow_type, flow_source, flow_basis, payee_key, rail, memo) VALUES (?, ?, ?, ?, ?, '', '')`,
			key, flow, src, basis, payee); err != nil {
			t.Fatal(err)
		}
	}
	row(1, "debit", -1000, "expense", "SHOP")
	row(2, "debit", -5000, "internal", "ME")
	row(3, "credit", 7000, "income", "EMPLOYER")
	if _, err := db.Exec(`INSERT INTO payees (payee_key, display_name, updated_at) VALUES ('EMPLOYER', 'Employer', 'now')`); err != nil {
		t.Fatal(err)
	}
	return New(db, Options{})
}

func get(t *testing.T, s *Server, path string, into any) {
	t.Helper()
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
		t.Fatal(err)
	}
}

// Payees without a name are the ones you spend with or earn from; money moved between your own accounts has nothing
// to name. The queue, the Payees filter and the funnel's step 4 say the same thing.
func TestUnnamedPayeesAreSpentOrEarnedOnly(t *testing.T) {
	s := reviewFixture(t)
	var rv struct {
		Queues []struct {
			ID   string `json:"id"`
			Rows int    `json:"rows"`
			Sen  int64  `json:"sen"`
		} `json:"queues"`
	}
	get(t, s, "/api/review", &rv)
	found := false
	for _, q := range rv.Queues {
		if q.ID == "unnamed" {
			found = true
			if q.Rows != 1 || q.Sen != 1000 {
				t.Errorf("unnamed queue = %d payees, %d sen; want 1, 1000 (ME only moved your own money)", q.Rows, q.Sen)
			}
		}
	}
	if !found {
		t.Fatal("no unnamed queue")
	}
	var py struct {
		Payees []struct {
			Key string `json:"payee_key"`
		} `json:"payees"`
	}
	get(t, s, "/api/payees?need=name", &py)
	if len(py.Payees) != 1 || py.Payees[0].Key != "SHOP" {
		t.Errorf("Without a name filter shows %+v; want only SHOP", py.Payees)
	}
	f := buildFunnel(context.Background(), s.db, &checks.Result{})
	if f.Payees != 2 || f.Named != 1 {
		t.Errorf("funnel step 4 = %d of %d named; want 1 of 2", f.Named, f.Payees)
	}
}

// "Spending without a category" is spent rows with no category and spent rows filed under a category of another kind.
// Review's count and the rows its link opens (need=category) are the same rows.
func TestNeedCategoryIsWhatReviewCounts(t *testing.T) {
	s := reviewFixture(t)
	for _, q := range []string{
		`INSERT INTO categories (id, parent_id, name, flow_type) VALUES (1, NULL, 'Food', 'expense'), (2, NULL, 'Pay', 'income')`,
		// row 1 (SHOP, spent 1000) gets no category; add a second spent row under an income category (the wrong kind)
		// and a third under a fitting one; an earned row with no category must not count.
		`INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount, balance, descriptions, description)
		 VALUES ('CASA|2026-01-31|4', 1, 'CASA', 4, '2026-01-26', 'debit', -300, 0, '[]', 'x'), ('CASA|2026-01-31|5', 1, 'CASA', 5, '2026-01-26', 'debit', -200, 0, '[]', 'x')`,
		`INSERT INTO derived (key, flow_type, flow_source, flow_basis, payee_key, rail, memo)
		 VALUES ('CASA|2026-01-31|4', 'expense', 'structural', 'test', 'A', '', ''), ('CASA|2026-01-31|5', 'expense', 'structural', 'test', 'B', '', '')`,
		`INSERT INTO row_overrides (key, category_id, made_against_amount, made_against_description, updated_at)
		 VALUES ('CASA|2026-01-31|4', 2, -300, 'x', 'now'), ('CASA|2026-01-31|5', 1, -200, 'x', 'now')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	var rv struct {
		Queues []struct {
			ID   string `json:"id"`
			Rows int    `json:"rows"`
			Sen  int64  `json:"sen"`
		} `json:"queues"`
	}
	get(t, s, "/api/review", &rv)
	var rows int
	var sen int64
	for _, q := range rv.Queues {
		if q.ID == "uncategorised" {
			rows, sen = q.Rows, q.Sen
		}
	}
	var lg struct {
		Total struct {
			Rows int   `json:"rows"`
			NWE  int64 `json:"nwe"`
		} `json:"total"`
	}
	get(t, s, "/api/ledger?need=category", &lg)
	// SHOP (no category, 1000) and the one filed under an income category (300): two rows, 1300.
	if rows != 2 || sen != 1300 {
		t.Errorf("Review counts %d rows, %d sen; want 2, 1300", rows, sen)
	}
	if lg.Total.Rows != rows || -lg.Total.NWE != sen {
		t.Errorf("need=category returns %d rows, %d sen; Review counts %d, %d", lg.Total.Rows, -lg.Total.NWE, rows, sen)
	}
}
