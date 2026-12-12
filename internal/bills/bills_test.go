package bills

import "testing"

func row(date, commitment, desc, name string, paid int64) Row {
	return Row{Key: date + commitment, Date: date, Account: "A", AccountType: "credit_card", AccountName: "CARD", Paid: paid,
		Description: desc, Name: name, Commitment: commitment}
}

func TestGroupMergesNamesAndPlans(t *testing.T) {
	rows := []Row{
		// One subscription, two amount clusters (the detector keeps them apart), one name.
		row("2026-01-02", "recurring:merchant:SPOTIFY M4", "SPOTIFY M4", "Spotify", 2490),
		row("2026-02-02", "recurring:merchant:SPOTIFY M4", "SPOTIFY M4", "Spotify", 2490),
		row("2026-03-02", "recurring:merchant:SPOTIFY", "SPOTIFY", "Spotify", 2790),
		row("2026-04-02", "recurring:merchant:SPOTIFY", "SPOTIFY", "Spotify", 2790),
		// A card plan and its interest line: one bill, slice 2 of 12.
		row("2026-03-29", "card-installment:EZYPAY PLUS-E12", "EZYPAY PLUS-E12 :001/012", "", 7833),
		row("2026-03-29", "card-installment:EZYPAY PLUS-E12 INTEREST", "EZYPAY PLUS-E12 INTEREST :001/012", "", 705),
		row("2026-04-29", "card-installment:EZYPAY PLUS-E12", "EZYPAY PLUS-E12 :002/012", "", 7833),
		row("2026-04-29", "card-installment:EZYPAY PLUS-E12 INTEREST", "EZYPAY PLUS-E12 INTEREST :002/012", "", 705),
	}
	bs := Group(rows, map[string]string{"A": "2026-04-30"})
	if len(bs) != 2 {
		t.Fatalf("want 2 bills, got %d", len(bs))
	}
	var sp, plan *Bill
	for _, b := range bs {
		switch b.Kind {
		case Subscription:
			sp = b
		case Instalment:
			plan = b
		}
	}
	if sp == nil || plan == nil {
		t.Fatalf("kinds: %+v", bs)
	}
	if sp.Name != "Spotify" || sp.Payments != 4 || sp.Total != 2*2490+2*2790 || sp.Amount != 2790 || len(sp.Commitments) != 2 {
		t.Errorf("spotify: %+v", sp)
	}
	if len(sp.Steps) != 2 || sp.Steps[1].Amount != 2790 || sp.Steps[1].From != "2026-03-02" {
		t.Errorf("spotify steps: %+v", sp.Steps)
	}
	if plan.Name != "Ezypay Plus" || plan.Amount != 7833+705 || plan.Term != 12 || plan.Number != 2 || plan.Left != 10*(7833+705) || plan.Payments != 2 {
		t.Errorf("plan: %+v", plan)
	}
	// Bill totals partition the rows.
	var all, sum int64
	for _, r := range rows {
		all += r.Paid
	}
	for _, b := range bs {
		sum += b.Total
	}
	if all != sum {
		t.Errorf("bills %d != rows %d", sum, all)
	}
}

func TestStates(t *testing.T) {
	mk := func(dates ...string) []Row {
		var out []Row
		for _, d := range dates {
			out = append(out, row(d, "recurring:merchant:GYM", "GYM", "Gym", 16900))
		}
		return out
	}
	cases := []struct {
		name    string
		dates   []string
		covered string
		want    string
	}{
		{"next not on a statement yet", []string{"2026-08-01", "2026-09-01", "2026-10-01"}, "2026-10-31", OnTrack},
		{"next due and covered, not seen", []string{"2026-07-01", "2026-08-01", "2026-09-01"}, "2026-10-31", Late},
		{"two missed", []string{"2026-06-01", "2026-07-01", "2026-08-01"}, "2026-10-31", Stopped},
	}
	for _, c := range cases {
		b := Group(mk(c.dates...), map[string]string{"A": c.covered})[0]
		if b.State != c.want {
			t.Errorf("%s: state %s, want %s (next %s)", c.name, b.State, c.want, b.Next)
		}
	}
	// A finished plan.
	done := Group([]Row{
		row("2026-09-29", "card-installment:SHOP*E2", "SHOP*E2 :001/002", "", 1000),
		row("2026-10-29", "card-installment:SHOP*E2", "SHOP*E2 :002/002", "", 1000),
	}, map[string]string{"A": "2026-12-28"})[0]
	if done.State != Finished || done.Left != 0 || done.Next != "" {
		t.Errorf("finished plan: %+v", done)
	}
}

func TestMonthSlipIsNotMissed(t *testing.T) {
	// Paid on the 28th, then on the 1st: September has two, October none, but nothing was skipped.
	rows := []Row{
		row("2026-08-28", "rent:landlord", "RENT", "", 170000),
		row("2026-09-01", "rent:landlord", "RENT", "", 170000),
		row("2026-09-28", "rent:landlord", "RENT", "", 170000),
		row("2026-11-01", "rent:landlord", "RENT", "", 170000),
	}
	b := Group(rows, map[string]string{"A": "2026-11-30"})[0]
	for _, m := range b.Months {
		if m.Month == "2026-10" && m.State != "paid" {
			t.Errorf("October drawn as %q", m.State)
		}
	}
}

func TestLoanSlicesFromYourNote(t *testing.T) {
	rows := []Row{
		row("2026-08-27", "car-hp:ABC123", "TFR ABC123 SEPT 26", "", 77700),
		row("2026-09-28", "car-hp:ABC123", "TFR ABC123 49/84 MBB CT", "", 77700),
		row("2026-10-28", "car-hp:ABC123", "TFR NOV 26 MBB CT", "", 77700),
	}
	b := Group(rows, map[string]string{"A": "2026-10-31"})[0]
	if b.Kind != Loan || b.Number != 50 || b.Term != 84 || b.TermFrom != "your transfer note" || b.Left != 34*77700 {
		t.Errorf("loan: %+v", b)
	}
}
