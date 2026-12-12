package pending

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
	"github.com/aqlanhadi/kwgn-cli/integrations/m2u"
)

func mustExec(t *testing.T, db *store.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

// A ledger with one savings account (statement of 31 Oct) and one card
// (statement of 28 Oct). Numbers invented.
func ledgerFixture(t *testing.T) *store.DB {
	db, err := store.Open(filepath.Join(t.TempDir(), "l.db"))
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO source_files (id, sha256, name, path, kind, imported_at) VALUES (1, 'x', 'x.pdf', 'x.pdf', 'pdf', '2026-11-01')`)
	mustExec(t, db, `INSERT INTO accounts VALUES ('111122-223333', 'SAVINGS ACCOUNT-I', 'cash', 'maybank'),
	                                           ('5239450000001111', 'MAYBANK 2 PLAT MASTERCARD', 'credit_card', 'maybank'),
	                                           ('999988887777', 'SOMEONE ELSE', 'cash', 'other')`)
	mustExec(t, db, `INSERT INTO statements (id, account_number, statement_date, balance_basis, starting_balance, ending_balance,
	        calculated_ending_balance, total_debit, total_credit, nett, period_start, period_end, source_file_id) VALUES
	        (1, '111122-223333', '2026-10-31', 'printed', 164920, 72920, 72920, -92000, 0, -92000, '2026-10-01', '2026-10-30', 1),
	        (2, '5239450000001111', '2026-10-28', 'printed', -42000, 0, 0, 42000, -84000, -42000, '2026-09-29', '2026-10-28', 1)`)
	mustExec(t, db, `INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount, balance, descriptions, description) VALUES
	        ('111122-223333|2026-10-31|1', 1, '111122-223333', 1, '2026-10-30', 'debit', -92000, 72920, '[]', 'FUND SUBSCRIPTIONS ALI * 00000001'),
	        ('5239450000001111|2026-10-28|1', 2, '5239450000001111', 1, '2026-10-25', 'debit', 42000, NULL, '[]', 'KEDAI GAJET KUALA LUMPUR MY'),
	        ('5239450000001111|2026-10-28|2', 2, '5239450000001111', 2, '2026-10-25', 'credit', -84000, NULL, '[]', 'PYMT@MAYBANK2U.COM')`)
	return db
}

func exch(at time.Time, endpoint string, params map[string]string, body string) m2u.Exchange {
	return m2u.Exchange{At: at, Endpoint: endpoint, Params: params, Body: json.RawMessage(body)}
}

func capture(t *testing.T, at time.Time, cardPosted, cardHeld, depositBalance string) string {
	t.Helper()
	dep := map[string]string{"displayNumber": "111122223333", "accountNumber": "1111222233330000000", "type": "S", "timeSpan": "30"}
	card := map[string]string{"displayNumber": "xxxx-xxxx-xxxx-1111", "accountNumber": "xxxx-xxxx-xxxx-1111", "type": "C", "accountType": "C", "timeSpan": "30"}
	held := map[string]string{"displayNumber": "xxxx-xxxx-xxxx-1111", "accountNumber": "xxxx-xxxx-xxxx-1111", "type": "C", "accountType": "C", "timeSpan": "30", "transactionType": "unsettledTransactions"}
	c := &m2u.Capture{Source: "m2u", Version: 1, StartedAt: at, EndedAt: at.Add(time.Minute), Exchanges: []m2u.Exchange{
		exch(at, m2u.EndpointAccounts, map[string]string{"dashboardType": "casa"}, `{"accSummary":[
			{"longName":"Savings Account-i","displayNumber":"111122223333","accIDNum":"1111222233330000000","type":"S",
			 "pageData":{"lastUpdated":"Wednesday, 25 November 2026. 21:29:46","primaryBalance":{"value":"`+depositBalance+`"}}},
			{"longName":"Joint Savings Account-i","displayNumber":"555566667777","type":"S","pageData":{"primaryBalance":{"value":"10.00"}}}]}`),
		exch(at, m2u.EndpointHistory, dep, `{"reqInfo":{"showMore":false,"retrievalReference":""},"transaction":[
			{"amount":"-26.5","transactionDate":"25 Nov 2026","postingDate":"25 Nov 2026","description":"DUITNOW PAYMENT EasyEat * 42"},
			{"amount":"920.06","transactionDate":"3 Nov 2026","postingDate":"3 Nov 2026","description":"WTDRW Subscriptions ALI * 00000001"},
			{"amount":"-439.88","transactionDate":"3 Nov 2026","postingDate":"3 Nov 2026","description":"00 MAYBANK MASTER CARD* XXXX"},
			{"amount":"-920.0","transactionDate":"30 Oct 2026","postingDate":"30 Oct 2026","description":"FUND Subscriptions ALI * 00000001"},
			{"amount":"-5.0","transactionDate":"29 Oct 2026","postingDate":"29 Oct 2026","description":"A ROW THE STATEMENT LACKS"}]}`),
		exch(at, m2u.EndpointAccounts, map[string]string{"dashboardType": "cards"}, `{"accSummary":[
			{"longName":"Maybankard 2 MasterCard Platinum","displayNumber":"xxxx-xxxx-xxxx-1111","type":"C",
			 "panelData":[{"label":"Statement date","value":"28 October 2026"}],
			 "pageData":{"lastUpdated":"Wednesday, 25 November 2026. 21:30:51","outstanding":{"value":110.12},"statementBalance":{"value":0.0}}}]}`),
		exch(at, m2u.EndpointHistory, card, `{"reqInfo":{"showMore":false,"retrievalReference":""},"transaction":[`+cardPosted+`]}`),
		exch(at, m2u.EndpointHistory, held, `{"reqInfo":{"showMore":false,"retrievalReference":""},"transaction":[`+cardHeld+`]}`),
	}}
	path, err := c.Save(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

const cardPosted1 = `
	{"amount":"-50.0","transactionDate":"23 Nov 2026","postingDate":"23 Nov 2026","description":"ECS* SETEL VENTURES Kuala Lumpur MY"},
	{"amount":"439.88","transactionDate":"3 Nov 2026","postingDate":"3 Nov 2026","description":"PYMT@MAYBANK2U.COM"},
	{"amount":"-500.0","transactionDate":"29 Oct 2026","postingDate":"29 Oct 2026","description":"NETCO BROADBAND SHAH ALAM MY"},
	{"amount":"-420.0","transactionDate":"24 Oct 2026","postingDate":"25 Oct 2026","description":"Kedai Gajet Kuala Lumpur MY"}`

const held1 = `{"amount":"-17.5","transactionDate":"25 Nov 2026","description":"KTL*KOPIKU WP KUALA LUMP MYS"}`

func statuses(t *testing.T, db *store.DB) map[string]string {
	rs, err := db.Query(`SELECT p.description, m.status FROM pending_matches m JOIN pending_rows p USING (key)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	out := map[string]string{}
	for rs.Next() {
		var d, s string
		rs.Scan(&d, &s)
		out[d] = s
	}
	return out
}

func TestImportMatchAndBridge(t *testing.T) {
	ctx := context.Background()
	db := ledgerFixture(t)
	at := time.Date(2026, 11, 25, 13, 30, 0, 0, time.UTC)
	// shown 1182.88 = 729.20 − 26.50 + 920.06 − 439.88: the bank's balance does
	// not include the 5.00 row the statement lacks.
	path := capture(t, at, cardPosted1, held1, "1182.88")
	rep, err := Import(ctx, db, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Accounts) != 2 || len(rep.Skipped) != 1 || rep.Skipped[0] != "Joint Savings Account-i ·7777" {
		t.Fatalf("report: %+v", rep)
	}
	if again, err := Import(ctx, db, path); err != nil || !again.Already {
		t.Fatalf("a capture imported twice must be skipped: %+v %v", again, err)
	}

	st := statuses(t, db)
	want := map[string]string{
		"FUND SUBSCRIPTIONS ALI * 00000001": "matched",          // on the October statement
		"A ROW THE STATEMENT LACKS":           "not_on_statement", // dated inside it, not on it
		"DUITNOW PAYMENT EASYEAT * 42":        "waiting",
		"KEDAI GAJET KUALA LUMPUR MY":           "matched", // posting date 25 Oct = the statement's date
		"NETCO BROADBAND SHAH ALAM MY":             "waiting", // posted after the 28 Oct statement
		"KTL*KOPIKU WP KUALA LUMP MYS":        "held",
	}
	for d, s := range want {
		if st[d] != s {
			t.Errorf("%s: %s, want %s", d, st[d], s)
		}
	}

	br, err := Bridges(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(br) != 2 {
		t.Fatalf("bridges: %+v", br)
	}
	for _, b := range br {
		switch b.Type {
		case "cash":
			// The 5.00 row counts as since (it is on no statement), so the sum is
			// off by exactly it: the bridge exposes the row the statement lacks.
			if b.State != "off" || b.Expected != 117788 || *b.Shown != 118288 {
				t.Errorf("deposit bridge: %+v", b)
			}
		case "credit_card":
			if b.State != "adds_up" || b.Expected != 11012 || b.Rows != 3 || b.Held != 1 || b.HeldSen != 1750 {
				t.Errorf("card bridge: %+v", b)
			}
		}
	}

	// A day later the hold has been charged.
	at2 := at.Add(24 * time.Hour)
	cardPosted2 := `{"amount":"-17.5","transactionDate":"25 Nov 2026","postingDate":"26 Nov 2026","description":"KTL*KOPIKU WP KUALA LUMPUR MY"},` + cardPosted1
	if _, err := Import(ctx, db, capture(t, at2, cardPosted2, "", "1182.88")); err != nil {
		t.Fatal(err)
	}
	st = statuses(t, db)
	if st["KTL*KOPIKU WP KUALA LUMP MYS"] != "posted" || st["KTL*KOPIKU WP KUALA LUMPUR MY"] != "waiting" {
		t.Errorf("the hold should have become the posted row: %v", st)
	}
	var n int
	db.QueryRow(`SELECT count(*) FROM pending_rows`).Scan(&n)
	if n != 11 {
		t.Errorf("rows seen again are the same rows: %d rows, want 11 (one new: the charge)", n)
	}
}

func TestMatchRefusesAGuess(t *testing.T) {
	ctx := context.Background()
	db := ledgerFixture(t)
	// Two statement rows of the same amount on the same day, read differently.
	mustExec(t, db, `INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount, balance, descriptions, description) VALUES
	        ('111122-223333|2026-10-31|2', 1, '111122-223333', 2, '2026-10-20', 'debit', -1000, NULL, '[]', 'PYMT FROM A/C SHOP ONE'),
	        ('111122-223333|2026-10-31|3', 1, '111122-223333', 3, '2026-10-20', 'debit', -1000, NULL, '[]', 'PYMT FROM A/C SHOP TWO')`)
	mustExec(t, db, `INSERT INTO feed_snapshots (id, source, sha256, path, captured_at, imported_at) VALUES (1, 'm2u', 'h', 'p', '2026-11-25', '2026-11-25')`)
	mustExec(t, db, `INSERT INTO pending_rows (key, account_number, state, date, posting_date, type, amount, description, first_snapshot) VALUES
	        ('k1', '111122-223333', 'posted', '2026-10-20', '2026-10-20', 'debit', -1000, 'DUITNOW QR SOMEWHERE', 1)`)
	if _, err := Match(ctx, db); err != nil {
		t.Fatal(err)
	}
	if st := statuses(t, db)["DUITNOW QR SOMEWHERE"]; st != "unclear" {
		t.Errorf("status %s, want unclear", st)
	}
	// The narration settles it when it names one of them.
	mustExec(t, db, `INSERT INTO pending_rows (key, account_number, state, date, posting_date, type, amount, description, first_snapshot) VALUES
	        ('k2', '111122-223333', 'posted', '2026-10-20', '2026-10-20', 'debit', -1000, 'DUITNOW QR SHOP TWO', 1)`)
	if _, err := Match(ctx, db); err != nil {
		t.Fatal(err)
	}
	st := statuses(t, db)
	if st["DUITNOW QR SHOP TWO"] != "matched" {
		t.Errorf("named row: %v", st)
	}
}

// A hold abroad is converted at one rate and charged at another; it is the same charge in its own currency.
// Shapes as served on 2026-12-10; merchants and numbers invented.
func TestForeignHoldAndBackfill(t *testing.T) {
	ctx := context.Background()
	db := ledgerFixture(t)
	at := time.Date(2026, 11, 25, 13, 30, 0, 0, time.UTC)
	heldFx := `{"foreignAmount":"-250.40","foreignAmountCurrency":"SGD","amount":"-820.15","transactionDate":"24 Nov 2026","description":"HOTEL BOOKING AMSTERDAM 1017 CE 000"},
		{"foreignAmount":"-10.0","foreignAmountCurrency":"SGD","amount":"-33.10","transactionDate":"24 Nov 2026","description":"TWO OF A KIND SINGAPORE 000"},
		{"foreignAmount":"-50.0","foreignAmountCurrency":"SGD","amount":"-165.40","transactionDate":"24 Nov 2026","description":"CHARGED LESS SINGAPORE 000"}`
	first := capture(t, at, cardPosted1, heldFx, "1182.88")
	rep, err := Import(ctx, db, first)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Foreign != 3 {
		t.Errorf("foreign amounts kept: %d, want 3", rep.Foreign)
	}

	// The next day: all three charged, none at the RM amount held.
	posted := `{"foreignAmount":"-250.40","foreignAmountCurrency":"S&#36;","amount":"-841.60","transactionDate":"24 Nov 2026","postingDate":"25 Nov 2026","description":"HOTEL ON BOOKING AMSTERDAM NL"},
		{"foreignAmount":"-10.0","foreignAmountCurrency":"S&#36;","amount":"-33.20","transactionDate":"24 Nov 2026","postingDate":"25 Nov 2026","description":"TWO OF A KIND ONE SG"},
		{"foreignAmount":"-10.0","foreignAmountCurrency":"S&#36;","amount":"-33.25","transactionDate":"24 Nov 2026","postingDate":"25 Nov 2026","description":"TWO OF A KIND TWO SG"},
		{"foreignAmount":"-45.0","foreignAmountCurrency":"S&#36;","amount":"-149.10","transactionDate":"24 Nov 2026","postingDate":"25 Nov 2026","description":"CHARGED LESS SG"},` + cardPosted1
	if _, err := Import(ctx, db, capture(t, at.Add(24*time.Hour), posted, "", "1182.88")); err != nil {
		t.Fatal(err)
	}
	st := statuses(t, db)
	for d, want := range map[string]string{
		"HOTEL BOOKING AMSTERDAM 1017 CE 000": "posted", // same SGD 250.40, RM 820.15 → 841.60
		"TWO OF A KIND SINGAPORE 000":         "gone",   // two charges of SGD 10.00 fit: a guess, refused
		"CHARGED LESS SINGAPORE 000":          "gone",   // charged SGD 45.00, not the 50.00 held
	} {
		if st[d] != want {
			t.Errorf("%s: %s, want %s", d, st[d], want)
		}
	}
	var basis, postedKey string
	db.QueryRow(`SELECT m.basis, m.posted_key FROM pending_matches m JOIN pending_rows p USING (key)
	        WHERE p.description = 'HOTEL BOOKING AMSTERDAM 1017 CE 000'`).Scan(&basis, &postedKey)
	if basis != "charged 2026-11-24 for the same S$\u00a0250.40: first shown as RM 820.15, charged RM 841.60" || !strings.Contains(postedKey, "HOTEL ON BOOKING") {
		t.Errorf("basis %q, posted %q", basis, postedKey)
	}

	// A ledger whose captures were imported before pending_foreign existed: importing them again fills it in, and
	// the match follows.
	mustExec(t, db, `DROP TRIGGER pending_foreign_no_delete`)
	mustExec(t, db, `DELETE FROM pending_foreign`)
	if _, err := Match(ctx, db); err != nil {
		t.Fatal(err)
	}
	if st := statuses(t, db)["HOTEL BOOKING AMSTERDAM 1017 CE 000"]; st != "gone" {
		t.Fatalf("without its amount in SGD the hold can't find its charge: %s", st)
	}
	var rows int
	db.QueryRow(`SELECT count(*) FROM pending_rows`).Scan(&rows)
	for i, path := range []string{first, first} {
		rep, err := Import(ctx, db, path)
		if err != nil {
			t.Fatal(err)
		}
		if want := []int{3, 0}[i]; !rep.Already || rep.Foreign != want {
			t.Errorf("import %d again: already %v, foreign %d, want %d", i+1, rep.Already, rep.Foreign, want)
		}
	}
	var after int
	db.QueryRow(`SELECT count(*) FROM pending_rows`).Scan(&after)
	if after != rows {
		t.Errorf("importing again added rows: %d → %d", rows, after)
	}
	// The posted rows came from the second capture: not imported again, so still without theirs.
	if st := statuses(t, db)["HOTEL BOOKING AMSTERDAM 1017 CE 000"]; st != "gone" {
		t.Errorf("only the first capture was imported again: %s", st)
	}
}

// A link in another currency never takes a charge another hold matches exactly in RM, whichever hold comes first.
func TestForeignLinkYieldsToAnExactOne(t *testing.T) {
	ctx := context.Background()
	db := ledgerFixture(t)
	mustExec(t, db, `INSERT INTO feed_snapshots (id, source, sha256, path, captured_at, imported_at) VALUES (1, 'm2u', 'h', 'p', '2026-11-26', '2026-11-26')`)
	mustExec(t, db, `INSERT INTO pending_rows (key, account_number, state, date, posting_date, type, amount, description, first_snapshot) VALUES
	        ('a', '5239450000001111', 'held', '2026-11-24', '', 'debit', 3310, 'SHOP A SINGAPORE', 1),
	        ('b', '5239450000001111', 'held', '2026-11-24', '', 'debit', 3320, 'SHOP B SINGAPORE', 1),
	        ('p', '5239450000001111', 'posted', '2026-11-25', '2026-11-25', 'debit', 3320, 'SHOP SG', 1)`)
	mustExec(t, db, `INSERT INTO pending_foreign (key, amount, currency) VALUES ('a', 1000, 'SGD'), ('b', 1000, 'SGD'), ('p', 1000, 'SGD')`)
	if _, err := Match(ctx, db); err != nil {
		t.Fatal(err)
	}
	st := statuses(t, db)
	if st["SHOP B SINGAPORE"] != "posted" || st["SHOP A SINGAPORE"] != "gone" {
		t.Errorf("the exact RM link should win: %v", st)
	}
}
