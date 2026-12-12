package cycles

import "testing"

// A pay that began on the 26th, a pay before it, and rows of every kind: only flow `expense` is Spent (not paying
// down debt, not money moved to your own, not earned), a refund takes from it, and what is waiting for a statement is
// counted apart.
func spendRows() []Row {
	return []Row{
		{Date: "2026-10-28", Flow: "income", NWE: 500000, Counterparty: "payroll:ACME"}, // the last pay begins
		{Date: "2026-10-29", Flow: "expense", NWE: -1000, CategoryRoot: 1, CategoryName: "Food"},
		{Date: "2026-11-05", Flow: "expense", NWE: -2000, CategoryRoot: 2, CategoryName: "Home"},
		{Date: "2026-11-20", Flow: "expense", NWE: -9000, CategoryRoot: 2, CategoryName: "Home"},                      // after the same day of this pay
		{Date: "2026-11-26", Flow: "income", NWE: 500000, Counterparty: "payroll:ACME"},                               // this pay begins
		{Date: "2026-11-26", Flow: "expense", NWE: -30000, Commitment: "rent", CategoryRoot: 2, CategoryName: "Home"}, // a bill is spent
		{Date: "2026-11-27", Flow: "expense", NWE: -500},                                                              // no category
		{Date: "2026-11-27", Flow: "expense", NWE: 200, CategoryRoot: 1, CategoryName: "Food"},                        // a refund
		{Date: "2026-11-28", Flow: "debt_service", NWE: -70000},                                                       // a card bill: not Spent
		{Date: "2026-11-28", Flow: "internal", NWE: -80000},                                                           // to your own: not Spent
		{Date: "2026-11-29", Flow: "expense", NWE: -4000, CategoryRoot: 1, CategoryName: "Food", Provisional: true},
		{Date: "2026-11-29", Flow: "expense", NWE: -700, Provisional: true},
	}
}

func TestSpentCountsExpenseOnlyAndKeepsWaitingApart(t *testing.T) {
	conf, wait := Spent(spendRows(), "2026-11-26", "2026-11-30")
	if conf.Sen != 30000+500-200 || conf.Rows != 3 {
		t.Errorf("confirmed = %+v; want 30,300 in 3 rows (rent + a no-category buy − a refund; the card bill and the move are not Spent)", conf)
	}
	if wait.Sen != 4700 || wait.Rows != 2 {
		t.Errorf("waiting = %+v; want 4,700 in 2 rows", wait)
	}
}

func TestSpentByCategoryEveryCategoryAndNoneAddUp(t *testing.T) {
	rows := spendRows()
	cats := SpentByCategory(rows, "2026-11-26", "2026-11-30")
	conf, wait := Spent(rows, "2026-11-26", "2026-11-30")
	var s, w int64
	for _, c := range cats {
		s += c.Sen
		w += c.WaitSen
	}
	if s != conf.Sen || w != wait.Sen {
		t.Errorf("categories add to %d and %d; Spent says %d and %d", s, w, conf.Sen, wait.Sen)
	}
	if cats[0].Name != "Home" || cats[0].Sen != 30000 {
		t.Errorf("largest = %+v; want Home 30,000", cats[0])
	}
	var none *CategorySpend
	for i := range cats {
		if cats[i].ID == 0 {
			none = &cats[i]
		}
	}
	if none == nil || none.Sen != 500 || none.WaitSen != 700 {
		t.Errorf("no category = %+v; want 500 confirmed and 700 waiting", none)
	}
}

func TestPaySpendOfReadsTheLastPayToTheSameDay(t *testing.T) {
	rows := spendRows()
	cs := Build(rows, "2026-11-30")
	p := PaySpendOf(rows, cs, "2026-11-30")
	if p == nil || p.From != "2026-11-26" || p.To != "2026-11-30" {
		t.Fatalf("this pay = %+v", p)
	}
	// Day 4 of this pay: the last pay's 28 Oct to 1 Nov holds the Food 1,000 only, not the 5 Nov or 20 Nov rows.
	if p.LastFrom != "2026-10-28" || p.LastTo != "2026-11-01" || p.LastConf.Sen != 1000 || p.LastConf.Rows != 1 {
		t.Errorf("last pay by the same day = %s to %s, %+v; want 28 Oct to 1 Nov, 1,000 in 1 row", p.LastFrom, p.LastTo, p.LastConf)
	}
}

// Statements may cover only part of this pay's days. Counting only them, the pay looks cheaper than the last one; counting
// what Maybank2u shows too, it is dearer. The comparison must be made of the full figures.
func TestComparisonCountsWaitingRowsOnBothPays(t *testing.T) {
	rows := []Row{
		{Date: "2026-10-28", Flow: "income", NWE: 500000, Counterparty: "payroll:ACME"},
		{Date: "2026-10-30", Flow: "expense", NWE: -5000},
		{Date: "2026-11-26", Flow: "income", NWE: 500000, Counterparty: "payroll:ACME"},
		{Date: "2026-11-27", Flow: "expense", NWE: -2000},                    // on a statement
		{Date: "2026-11-29", Flow: "expense", NWE: -9000, Provisional: true}, // not yet
	}
	p := PaySpendOf(rows, Build(rows, "2026-11-30"), "2026-11-30")
	if p.Conf.Sen-p.LastConf.Sen >= 0 {
		t.Fatalf("setup: confirmed alone should be less than the last pay (%d vs %d)", p.Conf.Sen, p.LastConf.Sen)
	}
	if p.Vs != 2000+9000-5000 {
		t.Errorf("Vs = %d; want 6,000 more (2,000 + 9,000 − 5,000)", p.Vs)
	}
}
