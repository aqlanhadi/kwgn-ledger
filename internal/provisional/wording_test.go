package provisional

import (
	"context"
	"os"
	"testing"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

func TestStatementWording(t *testing.T) {
	cases := []struct{ typ, in, want string }{
		{"credit", "INTERBANK GIRO ACME DIGITAL SDN BHD 991234X0ABC", "SVG GIRO CR ACME DIGITAL SDN BHD 991234X0ABC INTERBANK GIRO"},
		{"debit", "KTL*KOPIKU *WP KUALA LUMP,", "SALE DEBIT KTL*KOPIKU * WP KUALA LUMP,"},
		{"debit", "PASARAYA MAJU JAYA *IPOH, MY", "SALE DEBIT PASARAYA MAJU JAYA * IPOH, MY"},
		{"debit", "MEGA MART D*KUANTAN, MY", "SALE DEBIT MEGA MART D* KUANTAN, MY"},
		{"debit", "SALE DEBIT KEDAI 24 JAM * IPOH, MY", "SALE DEBIT KEDAI 24 JAM * IPOH, MY"},
		{"debit", "MBB CT ALI BIN ABU BIN AHMAD * NOV 26", "IBK FUND TFR FR A/C ALI BIN ABU BIN AHMAD * NOV 26 MBB CT"},
		{"debit", "QR PAY SALES KEDAI MAJU VENTURES*12345Q", "PAYMENT FR A/C KEDAI MAJU VENTURES*12345Q QR PAY SALES"},
		{"debit", "AUTODEBIT 00777 INSR * INSRA001", "DEBIT ADVICE INSR * INSRA001 AUTODEBIT 00777"},
		{"credit", "ALI BIN ABU BIN AHMAD *GRAB", "TRANSFER TO A/C ALI BIN ABU BIN AHMAD * GRAB"},
	}
	for _, c := range cases {
		if got := statementWording("cash", c.typ, c.in); got != c.want {
			t.Errorf("%q → %q, want %q", c.in, got, c.want)
		}
	}
	if got := statementWording("credit_card", "debit", "NETFLIX.COM SINGAPORE SG"); got != "NETFLIX.COM SINGAPORE SG" {
		t.Errorf("a card row changed: %q", got)
	}
}

// TestAgreesWithStatements (with KWGN_EVAL_DB pointing at a copy of a real database): hide the statement rows that
// Maybank2u rows were matched to, read the Maybank2u rows instead, and count how often the reading is the one the
// statement row got. It never writes.
func TestAgreesWithStatements(t *testing.T) {
	path := os.Getenv("KWGN_EVAL_DB")
	if path == "" {
		t.Skip("set KWGN_EVAL_DB to a copy of a database")
	}
	ctx := context.Background()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := db.QueryContext(ctx, `SELECT p.key, p.account_number, a.account_type, a.name, p.date, p.type, p.amount, p.description,
	        m.ledger_key, d.flow_type, d.flow_source
	        FROM pending_matches m JOIN pending_rows p ON p.key = m.key JOIN accounts a ON a.account_number = p.account_number
	        JOIN derived d ON d.key = m.ledger_key WHERE m.status = 'matched'`)
	if err != nil {
		t.Fatal(err)
	}
	var rows []Row
	want := map[string][2]string{}
	hide := map[string]bool{}
	for rs.Next() {
		var r Row
		var lk, flow, src string
		if err := rs.Scan(&r.Key, &r.Account, &r.AccountType, &r.AccountName, &r.Date, &r.Type, &r.Amount, &r.Description, &lk, &flow, &src); err != nil {
			t.Fatal(err)
		}
		r.NWE = r.Amount
		if r.AccountType == "credit_card" {
			r.NWE = -r.Amount
		}
		rows = append(rows, r)
		want[r.Key] = [2]string{flow, src}
		hide[lk] = true
	}
	rs.Close()
	if err := classify(ctx, db, rows, hide); err != nil {
		t.Fatal(err)
	}
	agree := 0
	for _, r := range rows {
		if r.Flow == want[r.Key][0] {
			agree++
		} else {
			t.Logf("differs: %-6s %-50.50q read %s (%s), statement %s (%s)", r.Type, r.Description, r.Flow, r.Source, want[r.Key][0], want[r.Key][1])
		}
	}
	t.Logf("agree on %d of %d matched rows", agree, len(rows))
	if len(rows) > 0 && agree*10 < len(rows)*9 {
		t.Errorf("only %d of %d agree", agree, len(rows))
	}
}
