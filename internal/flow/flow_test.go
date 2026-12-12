package flow

import (
	"fmt"
	"testing"
)

func node(f *Flow, id string) *Node {
	for i := range f.Nodes {
		if f.Nodes[i].ID == id {
			return &f.Nodes[i]
		}
	}
	return nil
}

func linkAmt(f *Flow, from, to string) int64 {
	for _, l := range f.Links {
		if l.From == from && l.To == to {
			return l.Amount
		}
	}
	return 0
}

// A month with every kind of row. Card amounts are already nwe (a purchase lowers net worth).
func sample() []Row {
	sav := func(key, date string, nwe int64, flow, src, cp, cat, catName, oacct, odate string) Row {
		return Row{Key: key, Account: "SAV", AccountName: "Savings", AccountType: "cash", Date: date, NWE: nwe, Flow: flow,
			Source: src, Counterparty: cp, Category: cat, CategoryName: catName, CounterAccount: oacct, CounterDate: odate}
	}
	card := func(key, date string, nwe int64, flow, src, cat, catName, oacct, odate string) Row {
		return Row{Key: key, Account: "CARD", AccountName: "Card", AccountType: "credit_card", Date: date, NWE: nwe, Flow: flow,
			Source: src, Category: cat, CategoryName: catName, CounterAccount: oacct, CounterDate: odate}
	}
	return []Row{
		sav("s1", "2026-10-25", 850000, "income", "recurring", "", "55", "Salary", "", ""),
		sav("s2", "2026-10-02", -170000, "expense", "rule", "", "25", "Home", "", ""),
		sav("s3", "2026-10-05", -120000, "debt_service", "paired", "account:CARD", "", "", "CARD", "2026-10-05"), // pays the card
		sav("s4", "2026-10-07", -50000, "internal", "counterparty", "pocket:RAINY", "", "", "", ""),
		sav("s5", "2026-10-08", 20000, "internal", "counterparty", "instrument:egold", "", "", "", ""),
		sav("s6", "2026-10-09", -77700, "debt_service", "rule", "loan:car", "", "", "", ""),
		sav("s7", "2026-10-10", 3000, "expense", "rule", "", "32", "People", "", ""), // paid back, more than spent on People here
		sav("s8", "2026-10-11", -2500, "unknown", "unknown", "", "", "", "", ""),
		sav("s9", "2026-10-31", -10000, "internal", "paired", "account:MAE", "", "", "MAE", "2026-11-01"), // arrives next month
		card("c1", "2026-10-03", -40000, "expense", "structural", "14", "Food", "", ""),
		card("c2", "2026-10-04", -15000, "expense", "structural", "", "", "", ""), // no category
		card("c3", "2026-10-05", 120000, "debt_service", "paired", "", "", "SAV", "2026-10-05"),
		card("c4", "2026-10-06", 2000, "expense", "structural", "14", "Food", "", ""),                                            // a refund
		{Key: "x1", Account: "SAV", AccountName: "Savings", AccountType: "cash", Date: "2026-09-30", NWE: -999, Flow: "expense"}, // outside
	}
}

func TestBuildPartitionsThePeriod(t *testing.T) {
	f := Build(sample(), "2026-10", "2026-10")
	if p := f.Conservation(); len(p) > 0 {
		t.Fatalf("does not tie:\n%v", p)
	}
	if f.Figures.Income != 850000 || f.Figures.Spending != 170000-3000+40000+15000-2000 {
		t.Fatalf("figures %+v", f.Figures)
	}
	// The card payment is one link from the sender, not two.
	if linkAmt(f, "acct:SAV", "acct:CARD") != 120000 || linkAmt(f, "acct:CARD", "acct:SAV") != 0 {
		t.Errorf("payment link: %+v", f.Links)
	}
	// The card fell: 120,000 paid against 40,000 − 2,000 + 15,000 spent.
	if linkAmt(f, "acct:CARD", CardPaidDown) != 120000-53000 {
		t.Errorf("card paid down: %d", linkAmt(f, "acct:CARD", CardPaidDown))
	}
	if n := node(f, PaidBack); n == nil || n.Amount != 3000 || n.Members[0].Name != "People" {
		t.Errorf("paid back: %+v", n)
	}
	if n := node(f, ToOwn); n == nil || n.Amount != 50000 || n.Members[0].Key != "pocket:RAINY" {
		t.Errorf("to own: %+v", n)
	}
	if n := node(f, DebtPaid); n == nil || n.Amount != 77700 {
		t.Errorf("debt paid: %+v", n)
	}
	if node(f, TransitOut) == nil || node(f, TransitOut).Amount != 10000 {
		t.Errorf("a transfer that lands next month is drawn as arriving later")
	}
	if node(f, SpendNone).Amount != 15000 || node(f, UnknownOut).Amount != 2500 {
		t.Errorf("residuals")
	}
	if node(f, "out.cat:14").Amount != 38000 {
		t.Errorf("food is net of its refund: %d", node(f, "out.cat:14").Amount)
	}
	if c := f.Figures.Cards; len(c) != 1 || c[0] != (Card{Account: "CARD", Name: "Card", Spent: 53000, PaidIn: 120000, Change: 67000}) {
		t.Errorf("cards: %+v", c)
	}
}

// A card spent on and paid less than that: what you owe rises, and the rest of its rows show as other.
func TestCardOwedMore(t *testing.T) {
	card := func(key string, nwe int64, flow, src, oacct string) Row {
		return Row{Key: key, Account: "CARD", AccountName: "Card", AccountType: "credit_card", Date: "2026-10-05", NWE: nwe,
			Flow: flow, Source: src, Category: "14", CategoryName: "Food", CounterAccount: oacct, CounterDate: "2026-10-05"}
	}
	rows := []Row{
		{Key: "s", Account: "SAV", AccountName: "Savings", AccountType: "cash", Date: "2026-10-05", NWE: -30000,
			Flow: "debt_service", Source: "paired", CounterAccount: "CARD", CounterDate: "2026-10-05"},
		card("c1", -80000, "expense", "structural", ""),
		card("c2", 30000, "debt_service", "paired", "SAV"),
		card("c3", 500, "income", "rule", ""),
		card("c4", -1000, "unknown", "unknown", ""),
		{Key: "c5", Account: "CARD", AccountName: "Card", AccountType: "credit_card", Date: "2026-10-06", NWE: -5000,
			Flow: "internal", Source: "counterparty", Counterparty: "wallet:tng"},
	}
	f := Build(rows, "2026-10", "2026-10")
	if p := f.Conservation(); len(p) > 0 {
		t.Fatal(p)
	}
	want := Card{Account: "CARD", Name: "Card", Spent: 80000, PaidIn: 30000, MovedOut: 5000, Other: -500, Change: -55500}
	if c := f.Figures.Cards; len(c) != 1 || c[0] != want {
		t.Errorf("cards: %+v", c)
	}
	if linkAmt(f, OwedOnCards, "acct:CARD") != 55500 {
		t.Errorf("owed on cards: %d", linkAmt(f, OwedOnCards, "acct:CARD"))
	}
}

func TestEverythingElseMergesTheSmallest(t *testing.T) {
	var rows []Row
	for i := 1; i <= 9; i++ {
		rows = append(rows, Row{Key: fmt.Sprint(i), Account: "A", AccountName: "A", AccountType: "cash", Date: "2026-10-01",
			NWE: -int64(i * 100), Flow: "expense", Category: fmt.Sprint(i), CategoryName: fmt.Sprint("cat", i)})
	}
	f := Build(rows, "2026-10", "2026-10")
	if p := f.Conservation(); len(p) > 0 {
		t.Fatal(p)
	}
	cats := 0
	for _, n := range f.Nodes {
		if n.Kind == KindSpending {
			cats++
		}
	}
	if cats != MaxCategoryNodes || len(node(f, SpendElse).Members) != 3 || node(f, SpendElse).Amount != 600 {
		t.Errorf("%d category nodes, else %+v", cats, node(f, SpendElse))
	}
}

// A card with statements on the 28th: what you owed at a month end is cut by date, not by statement.
func TestOwedAtMonthEnd(t *testing.T) {
	row := func(date, stmt string, amount int64) Row { // amount in the issuer's sign: a purchase is positive
		return Row{Key: date + stmt, Account: "CARD", AccountName: "Card", AccountType: "credit_card", Date: date,
			StatementDate: stmt, NWE: -amount, Flow: "expense"}
	}
	rows := []Row{
		row("2026-08-10", "2026-08-28", 1000),
		row("2026-08-20", "2026-09-28", 100), // printed a statement late
		row("2026-08-30", "2026-09-28", 300),
		row("2026-09-15", "2026-09-28", -800), // a payment
		row("2026-09-30", "2026-10-28", 200),
	}
	stmts := []Statement{
		{Account: "CARD", Name: "Card", Type: "credit_card", Date: "2026-08-28", Ending: 1000},
		{Account: "CARD", Name: "Card", Type: "credit_card", Date: "2026-09-28", Ending: 600},
		{Account: "CARD", Name: "Card", Type: "credit_card", Date: "2026-10-28", Ending: 800},
	}
	for _, c := range []struct {
		m    string
		want Balance
	}{
		{"2026-08", Balance{Account: "CARD", Name: "Card", Type: "credit_card", Amount: 1400, AsOf: "2026-08-31", Complete: true}},
		{"2026-09", Balance{Account: "CARD", Name: "Card", Type: "credit_card", Amount: 800, AsOf: "2026-09-30", Complete: true}},
		{"2026-10", Balance{Account: "CARD", Name: "Card", Type: "credit_card", Amount: 800, AsOf: "2026-10-28"}},
	} {
		if o := OwedAt(rows, stmts, c.m); len(o) != 1 || o[0] != c.want {
			t.Errorf("%s: %+v, want %+v", c.m, o, c.want)
		}
	}
	closed := append([]Statement{{Account: "OLD", Name: "Old card", Type: "credit_card", Date: "2024-07-28"}}, stmts...)
	if o := OwedAt(rows, closed, "2026-09"); len(o) != 1 || o[0].Account != "CARD" {
		t.Errorf("a closed card is left out: %+v", o)
	}
	if o := OwedAt(rows, stmts, "2026-07"); len(o) != 0 {
		t.Errorf("before the card's first statement: %+v", o)
	}
	if n, p := BalanceTies(rows, stmts); n != 1 || len(p) > 0 {
		t.Errorf("ties: %d months, %v", n, p)
	}
	// A statement balance that doesn't follow from its rows breaks the tie.
	stmts[2].Ending = 900
	if _, p := BalanceTies(rows, stmts); len(p) != 1 {
		t.Errorf("a wrong balance was not caught: %v", p)
	}
}

// The books of a period: opening and closing from the statements, in and out from the rows, and they meet.
func TestBooks(t *testing.T) {
	cash := func(date, stmt string, nwe int64) Row {
		return Row{Key: date + stmt, Account: "SAV", AccountName: "Savings", AccountType: "cash", Date: date, StatementDate: stmt, NWE: nwe, Flow: "expense"}
	}
	rows := []Row{
		cash("2026-09-05", "2026-09-30", -100), cash("2026-09-20", "2026-09-30", 500),
		cash("2026-10-03", "2026-10-31", -50), cash("2026-10-30", "2026-10-31", 1000),
		{Key: "w", Account: "TNG", AccountName: "Wallet", AccountType: "ewallet", Date: "2026-10-04", NWE: -20, Flow: "expense"},
	}
	stmts := []Statement{
		{Account: "SAV", Name: "Savings", Type: "cash", Date: "2026-09-30", Ending: 1400}, // opened with 1,000
		{Account: "SAV", Name: "Savings", Type: "cash", Date: "2026-10-31", Ending: 2350},
	}
	bs := Books(rows, stmts, "2026-10", "2026-10")
	want := []Book{
		{Account: "SAV", Name: "Savings", Type: "cash", Printed: true, Opening: 1400, OpeningAt: "2026-09-30", In: 1000, Out: 50, Rows: 2,
			Closing: 2350, ClosingAt: "2026-10-31", Complete: true},
		{Account: "TNG", Name: "Wallet", Type: "ewallet", Out: 20, Rows: 1},
	}
	if len(bs) != 2 || bs[0] != want[0] || bs[1] != want[1] {
		t.Fatalf("books:\n%+v\nwant\n%+v", bs, want)
	}
	// Both months, from before the first statement: the opening is the first statement's own.
	if b := Books(rows, stmts, "2026-09", "2026-10")[0]; b.Opening != 1000 || b.Opening+b.In-b.Out != b.Closing {
		t.Errorf("two months: %+v", b)
	}
	if n, p := BalanceTies(rows, stmts); n != 1 || len(p) > 0 {
		t.Errorf("ties: %d, %v", n, p) // October against September
	}
}
