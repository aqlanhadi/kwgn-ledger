package cashflow

import (
	"testing"

	"github.com/aqlanhadi/kwgn-ledger/internal/flow"
)

// Two bank accounts and a card, numbers invented. October and November are on statements; account B opens in
// November; December is only on Maybank2u.
func TestBuild(t *testing.T) {
	cash := map[string]bool{"A": true, "B": true}
	cards := map[string]bool{"C": true}
	stmts := []Statement{
		{Account: "A", Month: "2026-10", Start: 10000, End: 12000},
		{Account: "A", Month: "2026-11", Start: 12000, End: 6000},
		{Account: "B", Month: "2026-11", Start: 0, End: 1500},
	}
	rows := []Row{
		{Account: "A", Month: "2026-10", Amount: 5000, Flow: "income", Counterparty: "payroll:x"},
		{Account: "A", Month: "2026-10", Amount: -3000, Flow: "expense", Counterparty: "merchant:x"},
		{Account: "A", Month: "2026-11", Amount: 200, Flow: "expense", Counterparty: "merchant:x"},       // a refund
		{Account: "A", Month: "2026-11", Amount: -1000, Flow: "debt_service", Counterparty: "account:C"}, // card bill
		{Account: "A", Month: "2026-11", Amount: -700, Flow: "debt_service", Counterparty: "loan:car"},
		{Account: "A", Month: "2026-11", Amount: -1500, Flow: "internal", Counterparty: "account:B"}, // between yours
		{Account: "B", Month: "2026-11", Amount: 1500, Flow: "internal", Counterparty: "account:A"},
		{Account: "A", Month: "2026-11", Amount: -400, Flow: "internal", Counterparty: "pocket:x"},
		{Account: "A", Month: "2026-11", Amount: 400, Flow: "internal", Counterparty: "account:own-untracked"},
		{Account: "A", Month: "2026-11", Amount: -3000, Flow: "unknown"},
		{Account: "A", Month: "2026-11", Amount: 3000, Flow: "income", Counterparty: "payroll:x"},
		{Account: "A", Month: "2026-11", Amount: -3000, Flow: "expense", Counterparty: "merchant:x"},
	}
	waiting := []Row{
		{Account: "A", Month: "2026-12", Amount: -250, Flow: "expense", Counterparty: "merchant:x"},
		{Account: "B", Month: "2026-12", Amount: -100, Flow: "debt_service", Counterparty: "card:unmatched"},
	}
	ms := Build(stmts, rows, waiting, cash, cards)
	if len(ms) != 3 {
		t.Fatalf("%d months", len(ms))
	}
	oct, nov, dec := ms[0], ms[1], ms[2]
	if oct.Start != 10000 || oct.End != 12000 || oct.In != 5000 || oct.Out != 3000 || oct.Seen {
		t.Errorf("oct %+v", oct)
	}
	p := nov.Parts
	if p.Earned != 3000 || p.OtherIn != 200 || p.FromOwn != 400 || p.CardBills != 1000 || p.Loans != 700 ||
		p.ToOwn != 400 || p.Unknown != 3000 || p.Spent != 3000 || p.Between != 0 {
		t.Errorf("nov parts %+v", p)
	}
	// Start 12000 (B not open yet) + net −4500 = 7500, the statements' 6000 + 1500: the move to B is neither in nor out.
	if nov.Start != 12000 || nov.End != 7500 || nov.In != 3600 || nov.Out != 8100 || nov.Start+nov.Net != nov.End {
		t.Errorf("nov %+v", nov)
	}
	// December carries each account's November close, moved by its waiting rows.
	if !dec.Seen || dec.Start != 7500 || dec.End != 7150 || dec.Waiting.Spent != 250 || dec.Waiting.CardBills != 100 ||
		dec.Start+dec.Net != dec.End {
		t.Errorf("dec %+v", dec)
	}
}

// A card with statements on the 28th, numbers invented. October's end takes November's statement back to the 31st;
// November's end has no statement after it, so it adds the rows Maybank2u lists.
func TestOwe(t *testing.T) {
	stmts := []flow.Statement{
		{Account: "C", Type: "credit_card", Date: "2026-10-28", Ending: 1000},
		{Account: "C", Type: "credit_card", Date: "2026-11-28", Ending: 3000},
	}
	// nwe: a charge is −, a payment +.
	rows := []flow.Row{
		{Account: "C", Date: "2026-10-30", StatementDate: "2026-11-28", NWE: -500}, // before October's end
		{Account: "C", Date: "2026-11-10", StatementDate: "2026-11-28", NWE: -1500},
	}
	waiting := []Card{
		{Account: "C", Date: "2026-11-28", Amount: 200}, // on the statement's day but not on it
		{Account: "C", Date: "2026-11-30", Amount: 100},
		{Account: "C", Date: "2026-12-02", Amount: 50},
	}
	ms := []Month{{Month: "2026-10", End: 5000}, {Month: "2026-11", End: 4000}, {Month: "2026-12", End: 3900}}
	Owe(ms, stmts, rows, waiting)
	if ms[0].Owed != 1500 || ms[0].Position != 3500 || ms[0].OwedSeen {
		t.Errorf("oct %+v", ms[0])
	}
	if ms[1].Owed != 3300 || ms[1].Position != 700 || !ms[1].OwedSeen {
		t.Errorf("nov %+v", ms[1])
	}
	if ms[2].Owed != 3350 || ms[2].Position != 550 || !ms[2].OwedSeen {
		t.Errorf("dec %+v", ms[2])
	}
}
