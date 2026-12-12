package web

import "testing"

// The sidebar's badge is the number of to-do lists on the Review page that have anything in them. With every list
// empty and two old tags flagged, that is one; with nothing anywhere it is none.
func TestReviewBadgeEqualsListsThatNeedYou(t *testing.T) {
	s := reviewFixture(t)
	// Make every other list empty: the one expense becomes money moved to your own.
	if _, err := s.db.Exec(`UPDATE derived SET flow_type = 'internal' WHERE payee_key = 'SHOP'`); err != nil {
		t.Fatal(err)
	}
	var st struct {
		Review int `json:"review"`
	}
	get(t, s, "/api/status", &st)
	if st.Review != 0 {
		t.Errorf("badge with nothing waiting = %d; want 0", st.Review)
	}
	for i, k := range []string{"CASA|2026-01-31|1", "CASA|2026-01-31|3"} {
		if _, err := s.db.Exec(`INSERT INTO suggestions (key, source, field, value, status) VALUES (?, 'web-tag', 'name', 'x', 'flagged')`, k); err != nil {
			t.Fatal(i, err)
		}
	}
	get(t, s, "/api/status", &st)
	var rv struct {
		Queues []struct {
			ID   string `json:"id"`
			Rows int    `json:"rows"`
		} `json:"queues"`
	}
	get(t, s, "/api/review", &rv)
	lists := 0
	for _, q := range rv.Queues {
		if q.Rows > 0 {
			lists++
		}
	}
	if st.Review != 1 || lists != 1 {
		t.Errorf("badge = %d, lists with rows = %d; want both 1 (the older tags)", st.Review, lists)
	}
}

// "Without a name" is the Review queue's list: its money is spent and earned only, it is sorted by that money, and
// it says how many payees match so a list cut at its limit can say so.
func TestUnnamedPayeesListUsesSpentAndEarnedMoney(t *testing.T) {
	s := reviewFixture(t)
	// BIG moved a lot of your own money (not spent) and spent a little; MID spent more than BIG did.
	row := func(seq int, amount int, flow, payee string) {
		key := "CASA|2026-01-31|" + string(rune('0'+seq))
		s.db.Exec(`INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount, balance, descriptions, description)
		 VALUES (?, 1, 'CASA', ?, '2026-01-26', 'debit', ?, 0, '[]', 'x')`, key, seq, amount)
		s.db.Exec(`INSERT INTO derived (key, flow_type, flow_source, flow_basis, payee_key, rail, memo) VALUES (?, ?, 'structural', 't', ?, '', '')`, key, flow, payee)
	}
	row(4, -90000, "internal", "BIG")
	row(5, -200, "expense", "BIG")
	row(6, -3000, "expense", "MID")
	var py struct {
		Payees []struct {
			Key string `json:"payee_key"`
			Out int64  `json:"out"`
		} `json:"payees"`
		Matching int `json:"matching"`
	}
	get(t, s, "/api/payees?need=name", &py)
	if len(py.Payees) != 3 || py.Payees[0].Key != "MID" || py.Payees[1].Key != "SHOP" || py.Payees[2].Key != "BIG" {
		t.Fatalf("order = %+v; want MID, SHOP, BIG (by spent and earned money only)", py.Payees)
	}
	if py.Payees[2].Out != 200 {
		t.Errorf("BIG shows %d sen out; want 200 (its spent money, not the transfer)", py.Payees[2].Out)
	}
	get(t, s, "/api/payees?need=name&limit=1", &py)
	if len(py.Payees) != 1 || py.Matching != 3 {
		t.Errorf("limit 1: %d shown of %d matching; want 1 of 3", len(py.Payees), py.Matching)
	}
}

// The Overview's "What needs you" reads the same lists as the Review page.
func TestOverviewQueuesAreTheReviewPagesQueues(t *testing.T) {
	s := reviewFixture(t)
	var a, b struct {
		Queues []reviewQueue `json:"queues"`
	}
	get(t, s, "/api/review", &a)
	get(t, s, "/api/review/queues", &b)
	if len(a.Queues) == 0 || len(a.Queues) != len(b.Queues) {
		t.Fatalf("queues: review %d, overview %d", len(a.Queues), len(b.Queues))
	}
	for i := range a.Queues {
		if a.Queues[i] != b.Queues[i] {
			t.Errorf("queue %d differs: %+v vs %+v", i, a.Queues[i], b.Queues[i])
		}
	}
}
