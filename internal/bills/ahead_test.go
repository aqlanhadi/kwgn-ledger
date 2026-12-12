package bills

import "testing"

func TestAheadLaysTheBillsOnTheCycle(t *testing.T) {
	cash := func(date, c, name string, paid int64) Row {
		r := row(date, c, c, name, paid)
		r.AccountType, r.Account = "savings", "S"
		return r
	}
	rows := []Row{
		// Rent on the 28th, this month's paid early and only Maybank2u has it.
		cash("2026-09-28", "recurring:transfer:RENT", "Rent", 170000),
		cash("2026-10-28", "recurring:transfer:RENT", "Rent", 170000),
		// A card subscription on the 1st and one on the 26th that hasn't shown up yet.
		row("2026-09-01", "recurring:merchant:GYM", "GYM", "Gym", 16900),
		row("2026-10-01", "recurring:merchant:GYM", "GYM", "Gym", 16900),
		row("2026-11-01", "recurring:merchant:GYM", "GYM", "Gym", 16900),
		row("2026-09-26", "recurring:merchant:TAKAFUL", "TAKAFUL", "Takaful", 27710),
		row("2026-10-26", "recurring:merchant:TAKAFUL", "TAKAFUL", "Takaful", 27710),
	}
	pend := cash("2026-11-27", "recurring:transfer:RENT", "Rent", 170000)
	pend.Provisional = true
	rows = append(rows, pend)
	bs := Group(rows, map[string]string{"A": "2026-11-20", "S": "2026-10-31"})
	a := AheadOf(bs, []string{"2026-08-26", "2026-09-28", "2026-10-28", "2026-11-26"}, "2026-11-28")
	if a == nil || a.From != "2026-11-26" || a.To != "2026-12-26" || a.PayDay != 26 || a.SalaryLate {
		t.Fatalf("cycle: %+v", a)
	}
	want := []Due{
		{Date: "2026-11-26", Name: "Takaful", Amount: 27710, Card: true, State: "not_seen"},
		{Date: "2026-11-27", Name: "Rent", Amount: 170000, State: "pending"},
		{Date: "2026-12-01", Name: "Gym", Amount: 16900, Card: true, State: "expected"},
	}
	if len(a.Due) != len(want) {
		t.Fatalf("due: %+v", a.Due)
	}
	for i, w := range want {
		g := a.Due[i]
		if g.Date != w.Date || g.Name != w.Name || g.Amount != w.Amount || g.Card != w.Card || g.State != w.State {
			t.Errorf("due %d: got %+v, want %+v", i, g, w)
		}
	}
	// Rent's 28 Dec and Takaful's 26 Dec fall on or after the next payday.
	if a.Expected != 16900 || a.ExpectedCard != 16900 {
		t.Errorf("expected %d (card %d)", a.Expected, a.ExpectedCard)
	}
	// A salary that should have come by now: the line ends today.
	if l := AheadOf(bs, []string{"2026-10-28"}, "2026-11-28"); !l.SalaryLate || l.To != "2026-11-28" {
		t.Errorf("late salary: %+v", l)
	}
	if AheadOf(bs, nil, "2026-11-28") != nil {
		t.Error("no payday should give no line")
	}
}
