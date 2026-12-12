package cycles

import "testing"

func TestBuild(t *testing.T) {
	rows := []Row{
		{Date: "2026-01-20", Flow: "expense", NWE: -500},                                                   // before the first payday
		{Date: "2026-01-23", Flow: "income", NWE: 500000, Counterparty: "payroll:ACME"},                    // payday
		{Date: "2026-01-23", Flow: "expense", NWE: -10000, Commitment: "sub:x"},                            // a bill, day 0
		{Date: "2026-01-25", Flow: "expense", NWE: -2500},                                                  // everyday
		{Date: "2026-01-25", Flow: "internal", NWE: -90000},                                                // to your own: left out
		{Date: "2026-01-26", Flow: "debt_service", NWE: -30000},                                            // card bill, cash leg
		{Date: "2026-01-26", Flow: "debt_service", NWE: 30000},                                             // card bill, card leg
		{Date: "2026-01-30", Flow: "income", NWE: 1000000, Counterparty: "payroll:ACME"},                   // bonus a week on: more pay
		{Date: "2026-02-10", Flow: "income", NWE: 20000, Counterparty: "payroll:ACME"},                     // a claim
		{Date: "2026-02-12", Flow: "unknown", NWE: -700},                                                   // not yet explained
		{Date: "2026-02-26", Flow: "income", NWE: 510000, Counterparty: "payroll:ACME"},                    // next payday
		{Date: "2026-02-27", Flow: "expense", NWE: -4000, Provisional: true},                               // waiting
		{Date: "2026-03-27", Flow: "income", NWE: 510000, Counterparty: "payroll:ACME", Provisional: true}, // payday, waiting
	}
	cs := Build(rows, "2026-03-28")
	if len(cs) != 3 {
		t.Fatalf("cycles = %d, want 3", len(cs))
	}
	a := cs[0]
	if a.Start != "2026-01-23" || a.End != "2026-02-26" || a.Days != 34 || a.Salary != 500000 || a.Payer != "ACME" {
		t.Fatalf("first cycle = %+v", a)
	}
	bills, spent, earned, other := a.Totals()
	if bills != 10000 || spent != 2500 || earned != 1020000 || other != -700 || a.Rows != 7 {
		t.Fatalf("first totals = %d %d %d %d rows %d", bills, spent, earned, other, a.Rows)
	}
	b := cs[1]
	if b.Open || len(b.Wait) != 1 || b.Wait[0].Day != 1 || b.Wait[0].Spent != 4000 {
		t.Fatalf("second = %+v", b)
	}
	c := cs[2]
	if !c.Open || !c.SalaryPending || c.Days != 2 {
		t.Fatalf("running = %+v", c)
	}
}
