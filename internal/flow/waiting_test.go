package flow

import (
	"fmt"
	"testing"
)

func chartNode(c *Chart, id string) *ChartNode {
	for i := range c.Nodes {
		if c.Nodes[i].ID == id {
			return &c.Nodes[i]
		}
	}
	return nil
}

// The waiting rows draw beside the statements' picture: every band is one or the other, each node's waiting share is
// its waiting bands, and the confirmed picture is untouched.
func TestMergeKeepsTheWaitingShareApart(t *testing.T) {
	conf := Build(sample(), "2026-10", "2026-10")
	before := fmt.Sprint(conf.Nodes, conf.Links, conf.Figures.Income, conf.Figures.Spending)
	wait := []Row{
		{Key: "pending:w1", Account: "SAV", AccountName: "Savings", AccountType: "cash", Date: "2026-10-30", NWE: -6000,
			Flow: "expense", Source: "rule", Category: "14", CategoryName: "Food"},
		{Key: "pending:w2", Account: "CARD", AccountName: "Card", AccountType: "credit_card", Date: "2026-10-29", NWE: -2500,
			Flow: "expense", Source: "structural", Category: "77", CategoryName: "Fuel"}, // a category the month never saw
		// A transfer whose other leg is on a statement: moved to your own, here.
		{Key: "pending:w3", Account: "SAV", AccountName: "Savings", AccountType: "cash", Date: "2026-10-30", NWE: -1000,
			Flow: "internal", Source: "paired", Counterparty: "account:MAE"},
		{Key: "pending:w4", Account: "MAE", AccountName: "MAE", AccountType: "cash", Date: "2026-10-30", NWE: 500,
			Flow: "income", Source: "rule", Category: "55", CategoryName: "Salary"},
	}
	wf := BuildLike(wait, "2026-10", "2026-10", conf)
	if p := wf.Conservation(); len(p) > 0 {
		t.Fatalf("waiting picture does not tie: %v", p)
	}
	if wf.Figures.Spending != 8500 || wf.Figures.Income != 500 {
		t.Fatalf("waiting figures %+v", wf.Figures)
	}
	c := Merge(conf, wf)
	if p := c.Ties(); len(p) > 0 {
		t.Fatalf("chart does not tie: %v", p)
	}
	if after := fmt.Sprint(conf.Nodes, conf.Links, conf.Figures.Income, conf.Figures.Spending); after != before {
		t.Fatalf("merging changed the confirmed picture")
	}
	food := chartNode(c, "out.cat:14")
	if food == nil || food.Amount != 38000+6000 || food.Pending != 6000 {
		t.Errorf("food: %+v", food)
	}
	// The month has fewer than seven categories, so a new one keeps its own node.
	if fuel := chartNode(c, "out.cat:77"); fuel == nil || fuel.Pending != fuel.Amount || fuel.Amount != 2500 {
		t.Errorf("fuel: %+v", fuel)
	}
	if own := chartNode(c, ToOwn); own == nil || own.Pending != 1000 {
		t.Errorf("to own: %+v", own)
	}
	// An account only the waiting rows touch is drawn, all of it waiting.
	if mae := chartNode(c, "acct:MAE"); mae == nil || mae.Amount != 500 || mae.Pending != 500 {
		t.Errorf("MAE: %+v", mae)
	}
	waiting := 0
	for _, l := range c.Links {
		if l.Pending {
			waiting++
		}
	}
	if waiting != len(wf.Links) || len(c.Links) != len(conf.Links)+len(wf.Links) {
		t.Errorf("links: %d waiting of %d", waiting, len(c.Links))
	}
	// Columns keep Build's order: categories first, "Not yet explained" after them.
	var sinks []string
	for _, n := range c.Nodes {
		if n.Column == Sinks {
			sinks = append(sinks, n.ID)
		}
	}
	if sinks[0][:8] != "out.cat:" || rank(sinks[len(sinks)-1]) < rank(SpendNone) {
		t.Errorf("sink order: %v", sinks)
	}
}

// When the statements' month already folds its smallest categories into "Everything else", a waiting row in a
// category the month never saw joins it too, so one category is never in two places.
func TestBuildLikeFoldsAsTheMonthDoes(t *testing.T) {
	var rows []Row
	for i := 1; i <= 9; i++ {
		rows = append(rows, Row{Key: fmt.Sprint(i), Account: "A", AccountName: "A", AccountType: "cash", Date: "2026-10-01",
			NWE: -int64(i * 100), Flow: "expense", Category: fmt.Sprint(i), CategoryName: fmt.Sprint("cat", i)})
	}
	conf := Build(rows, "2026-10", "2026-10")
	wait := []Row{
		{Key: "w1", Account: "A", AccountName: "A", AccountType: "cash", Date: "2026-10-02", NWE: -50000, Flow: "expense", Category: "1", CategoryName: "cat1"},
		{Key: "w2", Account: "A", AccountName: "A", AccountType: "cash", Date: "2026-10-02", NWE: -700, Flow: "expense", Category: "9", CategoryName: "cat9"},
		{Key: "w3", Account: "A", AccountName: "A", AccountType: "cash", Date: "2026-10-02", NWE: -300, Flow: "expense", Category: "42", CategoryName: "new"},
	}
	wf := BuildLike(wait, "2026-10", "2026-10", conf)
	if p := wf.Conservation(); len(p) > 0 {
		t.Fatal(p)
	}
	// cat1 was folded in the month: its 500.00 waiting stays folded, even though alone it would be the largest.
	if node(wf, "out.cat:1") != nil || node(wf, "out.cat:42") != nil || node(wf, SpendElse).Amount != 50300 {
		t.Errorf("waiting nodes: %+v", wf.Nodes)
	}
	if node(wf, "out.cat:9") == nil || node(wf, "out.cat:9").Amount != 700 {
		t.Errorf("cat9 keeps its node")
	}
	if p := Merge(conf, wf).Ties(); len(p) > 0 {
		t.Fatal(p)
	}
}
