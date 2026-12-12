package checks

import (
	"context"
	"strings"
	"testing"

	"github.com/aqlanhadi/kwgn-ledger/internal/bills"
	"github.com/aqlanhadi/kwgn-ledger/internal/cycles"
	"github.com/aqlanhadi/kwgn-ledger/internal/glance"
	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
)

// A pay that began with the January salary, some spending after it, and a category on part of it.
func payFixture(t *testing.T) *runner {
	t.Helper()
	db := fixture(t)
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(q, a...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`UPDATE derived SET flow_type = 'income', flow_source = 'structural', flow_basis = 't', counterparty = 'payroll:ACME' WHERE key = 'CASA|2026-01-31|1'`)
	exec(`INSERT INTO categories (id, parent_id, name, flow_type, sort) VALUES (90, NULL, 'Food', 'expense', 1)`)
	buy := func(seq int, date string, amount int64, cat any) {
		key := "CARD|2026-01-28|" + string(rune('0'+seq))
		exec(`INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount, balance, descriptions, description)
		      VALUES (?, 2, 'CARD', ?, ?, 'debit', ?, 0, '[]', 'x')`, key, seq, date, amount)
		exec(`INSERT INTO derived (key, flow_type, flow_source, flow_basis, payee_key, rail, memo) VALUES (?, 'expense', 'structural', 't', 'P'||?, '', '')`, key, seq)
		if cat != nil {
			exec(`INSERT INTO row_overrides (key, category_id, made_against_amount, made_against_description, updated_at) VALUES (?, ?, ?, 'x', 'now')`, key, cat, amount)
		}
	}
	buy(5, "2026-01-27", 1250, 90)
	buy(6, "2026-01-28", 800, nil)
	return &runner{ctx: context.Background(), db: db, res: &Result{Figures: map[string]int64{}, Sections: map[int]string{}}}
}

func payFigure(t *testing.T, r *runner) (*cycles.PaySpend, *provisional.Result) {
	t.Helper()
	rows, err := cycles.LoadAll(r.ctx, r.db)
	if err != nil {
		t.Fatal(err)
	}
	seen := cycles.SeenUntil(r.ctx, r.db)
	p := cycles.PaySpendOf(rows, cycles.Build(rows, seen), seen)
	if p == nil {
		t.Fatal("no running pay")
	}
	pv, err := provisional.Read(r.ctx, r.db)
	if err != nil {
		t.Fatal(err)
	}
	return p, pv
}

func status(r *runner, name string) string {
	for _, c := range r.res.Checks {
		if strings.Contains(c.Name, name) {
			return c.Status + ": " + c.Detail
		}
	}
	return "missing"
}

func TestThisPaysFiguresPassTheirChecks(t *testing.T) {
	r := payFixture(t)
	p, pv := payFigure(t, r)
	if p.Conf.Sen != 2050 || p.Conf.Rows != 2 {
		t.Fatalf("spent so far = %+v; want 20.50 in 2 rows", p.Conf)
	}
	r.paySpend(p, pv)
	for _, n := range []string{"what this pay has spent so far", "the part of this pay's spending not on a statement", "where this pay's spending went", "the violet part of where"} {
		if s := status(r, n); !strings.HasPrefix(s, "PASS") {
			t.Errorf("%s -> %s", n, s)
		}
	}
}

// Each check must fail when its figure is wrong, or it checks nothing.
func TestAWrongFigureFailsItsCheck(t *testing.T) {
	for name, tamper := range map[string]func(p *cycles.PaySpend){
		"what this pay has spent so far":                     func(p *cycles.PaySpend) { p.Conf.Sen += 1 },
		"the part of this pay's spending not on a statement": func(p *cycles.PaySpend) { p.Wait.Sen += 1 },
		"where this pay's spending went":                     func(p *cycles.PaySpend) { p.Categories[0].Sen += 1 },
		"the violet part of where":                           func(p *cycles.PaySpend) { p.Categories[0].WaitSen += 1 },
		"this pay against the last by the same day":          func(p *cycles.PaySpend) { p.Vs += 1 },
	} {
		r := payFixture(t)
		p, pv := payFigure(t, r)
		tamper(p)
		r.paySpend(p, pv)
		if s := status(r, name); !strings.HasPrefix(s, "FAIL") {
			t.Errorf("%s with a wrong figure -> %s; want FAIL", name, s)
		}
	}
}

// What's coming: the Due lines the page lists, summed, are what This pay's working takes off for bills; a bill on a
// card counts like any other (the card bill later is not a second one).
func TestBillsComingTieToTheWorkingAndFailWhenTheyDont(t *testing.T) {
	g := func() *glance.Glance {
		return &glance.Glance{Bills: 8000 + 2500, BillsN: 2, Ahead: &bills.Ahead{Today: "2026-12-12", To: "2026-12-26",
			Due: []bills.Due{
				{Date: "2026-12-10", Name: "paid", Amount: 999, State: "paid"},
				{Date: "2026-12-15", Name: "rent", Amount: 8000, State: "expected"},
				{Date: "2026-12-20", Name: "streaming", Amount: 2500, State: "expected", Card: true},
			}}}
	}
	run := func(g *glance.Glance) string {
		r := &runner{res: &Result{}}
		r.billsComing(g)
		return status(r, "the bills expected before the next payday")
	}
	if s := run(g()); !strings.HasPrefix(s, "PASS") {
		t.Fatalf("good figures -> %s", s)
	}
	bad := g()
	bad.Bills += 1
	if s := run(bad); !strings.HasPrefix(s, "FAIL") {
		t.Errorf("the working off by a sen -> %s; want FAIL", s)
	}
	late := g()
	late.Ahead.Due[2].Date = "2026-12-26" // the payday itself is not before it
	if s := run(late); !strings.HasPrefix(s, "FAIL") {
		t.Errorf("a bill dated on payday -> %s; want FAIL", s)
	}
	short := g()
	short.BillsN = 1
	if s := run(short); !strings.HasPrefix(s, "FAIL") {
		t.Errorf("the working counting one bill fewer -> %s; want FAIL", s)
	}
}

// The dates the figures cover are checked against the salary rows and the last day seen.
func TestAWrongWindowFailsItsCheck(t *testing.T) {
	name := "the days this pay's spending covers are the pay's own"
	r := payFixture(t)
	p, pv := payFigure(t, r)
	r.payWindows(p, pv)
	if s := status(r, name); !strings.HasPrefix(s, "PASS") {
		t.Fatalf("right window -> %s", s)
	}
	for what, tamper := range map[string]func(p *cycles.PaySpend){
		"starts a day late":      func(p *cycles.PaySpend) { p.From = "2026-01-26" },
		"reads a day past today": func(p *cycles.PaySpend) { p.To = "2999-01-01" },
		"stops a day short":      func(p *cycles.PaySpend) { p.To = "2026-01-01" },
	} {
		r := payFixture(t)
		p, pv := payFigure(t, r)
		tamper(p)
		r.payWindows(p, pv)
		if s := status(r, name); !strings.HasPrefix(s, "FAIL") {
			t.Errorf("a pay that %s -> %s; want FAIL", what, s)
		}
	}
}

// A spent row filed under a category for another kind of money is "without a category", as Review says, in the bars and
// in their check.
func TestSpendFiledUnderAnotherKindsCategoryCountsAsNone(t *testing.T) {
	r := payFixture(t)
	for _, q := range []string{
		`INSERT INTO categories (id, parent_id, name, flow_type, sort) VALUES (91, NULL, 'Wages', 'income', 2)`,
		`INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount, balance, descriptions, description)
		 VALUES ('CARD|2026-01-28|7', 2, 'CARD', 7, '2026-01-28', 'debit', 600, 0, '[]', 'x')`,
		`INSERT INTO derived (key, flow_type, flow_source, flow_basis, payee_key, rail, memo) VALUES ('CARD|2026-01-28|7', 'expense', 'structural', 't', 'P7', '', '')`,
		`INSERT INTO row_overrides (key, category_id, made_against_amount, made_against_description, updated_at) VALUES ('CARD|2026-01-28|7', 91, 600, 'x', 'now')`,
	} {
		if _, err := r.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	p, pv := payFigure(t, r)
	var none int64
	for _, c := range p.Categories {
		if c.ID == 0 {
			none = c.Sen
		}
		if c.Name == "Wages" {
			t.Errorf("the income category Wages got spending: %+v", c)
		}
	}
	if none != 800+600 {
		t.Errorf("no category = %d; want 1,400 (the plain 800 and the 600 filed under Wages)", none)
	}
	r.paySpend(p, pv)
	if s := status(r, "where this pay's spending went"); !strings.HasPrefix(s, "PASS") {
		t.Errorf("check -> %s", s)
	}
}
