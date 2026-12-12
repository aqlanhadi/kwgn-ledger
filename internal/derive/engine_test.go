package derive

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/rules"
)

func row(key, acct, typ, date, kind string, amount int64, descs ...string) *Row {
	d, _ := time.Parse("2006-01-02", date)
	desc := ""
	for i, l := range descs {
		if i > 0 {
			desc += " "
		}
		desc += l
	}
	return &Row{Key: key, Account: acct, AccountType: kind, Type: typ, Date: date, Day: d, Amount: amount, Desc: desc, Descs: descs}
}

func claimOf(t *testing.T, res *Result, key string) *Claim {
	t.Helper()
	c := res.Claims[key]
	if c == nil {
		return &Claim{Flow: "unknown", Source: "unknown"}
	}
	return c
}

func TestCardDebitIsStructuralExpense(t *testing.T) {
	res := Run(Input{Rows: []*Row{row("c1", "CARD", "debit", "2026-01-05", "credit_card", 2790, "SPOTIFY STOCKHOLM SE")}})
	c := claimOf(t, res, "c1")
	if c.Flow != "expense" || c.Source != "structural" || c.Counterparty != "merchant:SPOTIFY STOCKHOLM SE" {
		t.Fatalf("got %+v", c)
	}
}

func TestTNGReloadIsNotAPurchase(t *testing.T) {
	res := Run(Input{Rows: []*Row{row("c1", "CARD", "debit", "2026-01-05", "credit_card", 5050, "T N G EWALLET RELOAD-FCR KUALA LUMPUR MY")}})
	c := claimOf(t, res, "c1")
	if c.Flow != "internal" || c.Counterparty != "wallet:tng" || c.Basis != "card reload of own wallet" {
		t.Fatalf("got %+v", c)
	}
}

func TestPairingNeedsMutualNearestAndRefusesTies(t *testing.T) {
	rows := []*Row{
		row("d1", "A", "debit", "2026-01-05", "cash", -10000, "TRANSFER TO A/C", "X*", "RENT"),
		row("c1", "B", "credit", "2026-01-05", "cash", 10000, "TRANSFER FR A/C", "Y*", "RENT"),
		// A tie the memo cannot break: two credits equally near one debit.
		row("d2", "A", "debit", "2026-02-05", "cash", -5000, "TRANSFER TO A/C"),
		row("c2", "B", "credit", "2026-02-06", "cash", 5000, "TRANSFER FR A/C"),
		row("c3", "C", "credit", "2026-02-04", "cash", 5000, "TRANSFER FR A/C"),
	}
	res := Run(Input{Rows: rows})
	if c := claimOf(t, res, "d1"); c.Source != "paired" || c.CounterpartKey != "c1" || c.Flow != "internal" {
		t.Fatalf("d1: %+v", c)
	}
	if c := claimOf(t, res, "c1"); c.CounterpartKey != "d1" {
		t.Fatalf("c1: %+v", c)
	}
	for _, k := range []string{"d2", "c2", "c3"} {
		if c := claimOf(t, res, k); c.Source == "paired" {
			t.Fatalf("%s was paired despite an unbreakable tie: %+v", k, c)
		}
	}
}

func TestMemoBreaksATie(t *testing.T) {
	rows := []*Row{
		row("d1", "A", "debit", "2026-03-01", "cash", -9600, "TRANSFER TO A/C", "ME*", "MAE CASA"),
		row("c1", "B", "credit", "2026-03-01", "cash", 9600, "TRANSFER FR A/C", "ME*", "MAE CASA"),
		row("c2", "C", "credit", "2026-03-01", "cash", 9600, "TRANSFER FR A/C", "ME*", "OTHER"),
	}
	res := Run(Input{Rows: rows})
	if c := claimOf(t, res, "d1"); c.CounterpartKey != "c1" {
		t.Fatalf("memo should pick c1: %+v", c)
	}
}

func TestCashToCardIsDebtService(t *testing.T) {
	rows := []*Row{
		row("d1", "CASA", "debit", "2026-03-01", "cash", -50000, "TRANSFER TO A/C"),
		row("c1", "CARD", "credit", "2026-03-02", "credit_card", -50000, "PAYMENT RECEIVED"),
	}
	res := Run(Input{Rows: rows})
	if c := claimOf(t, res, "d1"); c.Flow != "debt_service" || c.Source != "paired" {
		t.Fatalf("got %+v", c)
	}
}

func TestTerminalRefundIsAnExpenseCreditAndNeverPairs(t *testing.T) {
	rows := []*Row{
		row("hold", "A", "debit", "2026-03-01", "cash", -6200, "PRE-AUTH DEBIT SHELL"),
		row("rel", "A", "credit", "2026-03-02", "cash", 6200, "PRE-AUTH REFUND SHELL * SALE DEBIT"),
		row("other", "B", "debit", "2026-03-02", "cash", -6200, "IBK FUND TFR FR A/C SOMEONE * QR123 DUITNOW QR"),
	}
	res := Run(Input{Rows: rows})
	if c := claimOf(t, res, "rel"); c.Flow != "expense" || c.Source == "paired" {
		t.Fatalf("refund: %+v", c)
	}
	if c := claimOf(t, res, "other"); c.Source == "paired" {
		t.Fatalf("a refund must not pair with an unrelated transfer: %+v", c)
	}
}

func TestEwalletPairsOnlyWhereItNamesYou(t *testing.T) {
	own := []string{"ALI BIN ABU"}
	rows := []*Row{
		row("bank", "CASA", "debit", "2026-04-01", "cash", -10000, "IBK FUND TFR FR A/C", "ALI BIN ABU BIN AHMAD *", "TNG MBB CT"),
		row("tng", "TNG", "credit", "2026-04-01", "ewallet", 10000, "DuitNow Received", "Receive from ALI BIN ABU BIN AHMAD SALLEH"),
		// Same amount and day, but a shop's QR payment against a card-funded reload: not a pair.
		row("qr", "CASA", "debit", "2026-04-02", "cash", -5000, "TRANSFER FR A/C", "SHOP*", "QR123 DUITNOW QR"),
		row("reload", "TNG", "credit", "2026-04-02", "ewallet", 5000, "via Credit Card(5512)", "Reload"),
	}
	rows[1].OpCode = "DUITNOW_RECEIVEFROM"
	rows[3].OpCode = "PREPAID_TOPUP"
	res := Run(Input{Rows: rows, OwnerNames: own})
	if c := claimOf(t, res, "bank"); c.Source != "paired" || c.CounterpartKey != "tng" || c.Flow != "internal" {
		t.Fatalf("own DuitNow should pair: %+v", c)
	}
	if c := claimOf(t, res, "qr"); c.Source == "paired" {
		t.Fatalf("QR payment paired with a reload: %+v", c)
	}
	if c := claimOf(t, res, "reload"); c.Flow != "internal" || c.Counterparty != "wallet:tng" {
		t.Fatalf("reload: %+v", c)
	}
}

func jsonStr(s string) json.RawMessage { b, _ := json.Marshal(s); return b }

func TestRuleClaimsOnlyUnknownRows(t *testing.T) {
	rows := []*Row{
		row("card", "CARD", "debit", "2026-05-01", "credit_card", 1000, "ZAKAT SELANGOR"),
		row("cash", "CASA", "debit", "2026-05-01", "cash", -1000, "FPX PAYMENT", "ZAKAT SELANGOR"),
	}
	r := rules.Rule{ID: 7, Name: "Zakat", Rationale: "r", Layer: 2, Enabled: true,
		Conditions: []rules.Condition{{Field: "description", Op: "contains", Value: jsonStr("zakat")}},
		Actions:    rules.Actions{FlowType: "expense"}}
	res := Run(Input{Rows: rows, Rules: []rules.Rule{r}})
	if c := claimOf(t, res, "card"); c.Source != "structural" {
		t.Fatalf("a rule overrode a fact: %+v", c)
	}
	if c := claimOf(t, res, "cash"); c.Source != "rule" || c.RuleID != 7 || c.Counterparty != "merchant:Zakat" {
		t.Fatalf("got %+v", c)
	}
}

func TestManualOverrideWinsAndNeedsDestination(t *testing.T) {
	rows := []*Row{row("x", "CASA", "debit", "2026-05-01", "cash", -1000, "TRANSFER TO A/C", "FRIEND*")}
	res := Run(Input{Rows: rows, Overrides: map[string]Override{"x": {Flow: "internal", Destination: "pocket:TRIP"}}})
	if c := claimOf(t, res, "x"); c.Source != "manual" || c.Counterparty != "pocket:TRIP" {
		t.Fatalf("got %+v", c)
	}
}

func TestBillsByCadence(t *testing.T) {
	var rows []*Row
	// Four months at one price qualify; the two at the new price are judged
	// on their own cadence and do not (yet), exactly as classify.py does.
	for i, m := range []string{"01", "02", "03", "04", "05", "06"} {
		amt := int64(2490)
		if i >= 4 {
			amt = 2790
		}
		rows = append(rows, row("s"+m, "CARD", "debit", "2026-"+m+"-03", "credit_card", amt, "SPOTIFY STOCKHOLM SE"))
	}
	res := Run(Input{Rows: rows})
	if c := claimOf(t, res, "s01"); c.Commitment != "recurring:merchant:SPOTIFY STOCKHOLM SE" || c.CommitmentBasis != "cluster 24.90 ±5% 4mo run4 4rows" {
		t.Fatalf("got %+v", c)
	}
	if c := claimOf(t, res, "s06"); c.Commitment != "" {
		t.Fatalf("a two-month price cluster became a bill: %+v", c)
	}
}

func TestPayrollByCadence(t *testing.T) {
	var rows []*Row
	for _, m := range []string{"01", "02", "03", "05"} {
		rows = append(rows, row("p"+m, "CASA", "credit", "2026-"+m+"-25", "cash", 500000, "SVG GIRO CR ACME SDN BHD"))
	}
	res := Run(Input{Rows: rows})
	if c := claimOf(t, res, "p01"); c.Flow != "income" || c.Source != "recurring" || c.Counterparty != "payroll:ACME SDN BHD" {
		t.Fatalf("got %+v", c)
	}
}

func TestMerchantKeyIsIdempotent(t *testing.T) {
	for _, s := range []string{"AIRBNB * HMX3T3N4CR", "Ezypay*Anytime Fitn", "MBBQR1234567 SHOP", "", "   ", "7-ELEVEN 1234"} {
		k := MerchantKey(s)
		if MerchantKey(k) != k {
			t.Fatalf("%q -> %q -> %q", s, k, MerchantKey(k))
		}
	}
	if MerchantKey("AIRBNB * HMX3T3N4CR") != "AIRBNB" || MerchantKey("123 4567") != "?" {
		t.Fatal("normalisation changed")
	}
}

func TestPocketTruncationFolds(t *testing.T) {
	own := []string{"ALI BIN ABU"}
	rows := []*Row{
		row("a", "CASA", "debit", "2026-01-01", "cash", -1000, "TRANSFER TO A/C ALI BIN ABU * 00000001 FUND HOLIDAY SAVINGS"),
		row("b", "CASA", "credit", "2026-02-01", "cash", 1000, "TRANSFER FR A/C ALI BIN ABU * 00000001 WTDRW HOLIDAY SAVING"),
	}
	res := Run(Input{Rows: rows, OwnerNames: own})
	if a, b := claimOf(t, res, "a"), claimOf(t, res, "b"); a.Counterparty != b.Counterparty || a.Counterparty != "pocket:HOLIDAY SAVING" {
		t.Fatalf("a=%q b=%q", a.Counterparty, b.Counterparty)
	}
}

func TestReversalTakesThePaymentsReading(t *testing.T) {
	rows := []*Row{
		// A card repayment the bank could not complete, and the money back the same day.
		row("p1", "A", "debit", "2026-01-02", "cash", -11010, "PYMT FROM A/C", "MAYBANK MASTER CARD*", "XXXX-XXXX-XXXX-4821 00"),
		row("v1", "A", "credit", "2026-01-02", "cash", 11010, "PYMT FROM A/C REV"),
		// A QR payment taken twice, one returned: either reads the same.
		row("q1", "A", "debit", "2026-02-09", "cash", -1500, "TRANSFER FR A/C", "SHOP*", "QR12345678 DUITNOW QR"),
		row("q2", "A", "debit", "2026-02-09", "cash", -1500, "TRANSFER FR A/C", "SHOP*", "QR12345678 DUITNOW QR"),
		row("v2", "A", "credit", "2026-02-09", "cash", 1500, "TRANSFER FR A/C REV 0123456 QR12345678 REV 2026001"),
		// Nothing established to inherit: stays unknown.
		row("u1", "A", "debit", "2026-03-01", "cash", -7000, "IBK FUND TFR FR A/C", "SOMEONE*"),
		row("v3", "A", "credit", "2026-03-02", "cash", 7000, "TRNSFR FROM A/C REV"),
		// Too far back: stays unknown.
		row("q3", "A", "debit", "2026-04-01", "cash", -2000, "TRANSFER FR A/C", "SHOP*", "QR1 DUITNOW QR"),
		row("v4", "A", "credit", "2026-04-09", "cash", 2000, "PYMT FROM A/C REV"),
		// Another account's payment is not this account's to return.
		row("q4", "B", "debit", "2026-05-01", "cash", -3000, "TRANSFER FR A/C", "SHOP*", "QR2 DUITNOW QR"),
		row("v5", "A", "credit", "2026-05-01", "cash", 3000, "PYMT FROM A/C REV"),
	}
	res := Run(Input{Rows: rows})
	p, v := claimOf(t, res, "p1"), claimOf(t, res, "v1")
	if p.Flow != "debt_service" {
		t.Fatalf("p1 should be a card repayment: %+v", p)
	}
	if v.Flow != p.Flow || v.Counterparty != p.Counterparty || v.CounterpartKey != "p1" || v.Source != "counterparty" {
		t.Fatalf("v1 should take p1's reading: %+v vs %+v", v, p)
	}
	if v := claimOf(t, res, "v2"); v.Flow != "expense" || v.CounterpartKey != "q2" || v.Basis != "reversal of one of 2 identical payments on 2026-02-09, same account and amount" {
		t.Fatalf("v2: %+v", v)
	}
	for _, k := range []string{"v3", "v4", "v5"} {
		if c := claimOf(t, res, k); c.Flow != "unknown" {
			t.Fatalf("%s should stay unknown: %+v", k, c)
		}
	}
}

func TestReversalRefusesCandidatesThatReadDifferently(t *testing.T) {
	rows := []*Row{
		row("q1", "A", "debit", "2026-02-09", "cash", -1500, "TRANSFER FR A/C", "SHOP*", "QR1 DUITNOW QR"),
		row("w1", "A", "debit", "2026-02-09", "cash", -1500, "ATM WITHDRAWAL"),
		row("v1", "A", "credit", "2026-02-10", "cash", 1500, "PYMT FROM A/C REV"),
	}
	res := Run(Input{Rows: rows})
	// w1 is not established, so it is a real alternative to q1.
	if claimOf(t, res, "w1").Flow != "unknown" || claimOf(t, res, "q1").Flow != "expense" {
		t.Fatalf("fixture: w1 %+v, q1 %+v", claimOf(t, res, "w1"), claimOf(t, res, "q1"))
	}
	if c := claimOf(t, res, "v1"); c.Flow != "unknown" {
		t.Fatalf("v1 must not choose between readings: %+v", c)
	}
}

// A slow climb in amounts must not carry a cluster's median away from its first rows: the basis names a ±5% band
// around the median, and every row the cluster holds has to sit inside it (the check over cadence bills says so).
func TestClusterAmountsStayWithinTheirBand(t *testing.T) {
	var rows []*Row
	for i, sen := range []int64{10000, 10400, 10800, 10900, 11300, 2990, 3050, 3120, 3160, 3210, 3273} {
		rows = append(rows, &Row{Key: string(rune('a' + i)), Amount: -sen})
	}
	clusters := clusterAmounts(rows)
	n := 0
	for _, cl := range clusters {
		med := median(cl)
		for _, r := range cl {
			n++
			d := -r.Amount - med
			if d < 0 {
				d = -d
			}
			if d*100 > int64(billTolerancePct)*med {
				t.Errorf("%d sits outside ±%d%% of its cluster's median %d", -r.Amount, billTolerancePct, med)
			}
		}
	}
	if n != len(rows) {
		t.Errorf("clusters hold %d rows, want %d", n, len(rows))
	}
	// 100.00, 104.00 and 108.00 stay together (median 104.00); 109.00 would move the median to 108.00 and leave
	// 100.00 outside, so it starts the next cluster.
	if got := len(clusters); got < 3 {
		t.Errorf("%d clusters, want the climb split", got)
	}
}
