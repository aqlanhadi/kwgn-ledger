package pending

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/aqlanhadi/kwgn-ledger/internal/money"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
	"github.com/aqlanhadi/kwgn-cli/integrations/m2u"
)

// Bridge is one account's reconciliation at its latest capture: the last
// statement's closing balance plus the rows since must equal the balance the
// site showed.
type Bridge struct {
	Account    string `json:"account"`
	Name       string `json:"name"`
	Type       string `json:"account_type"`
	Snapshot   int64  `json:"snapshot"`
	CapturedAt string `json:"captured_at"`
	AsOf       string `json:"as_of,omitempty"`
	// The last statement in the ledger.
	Statement string `json:"statement,omitempty"`
	Closing   int64  `json:"closing"`
	// Posted rows since (seen in this capture, not on any statement).
	Rows     int    `json:"rows"`
	Since    int64  `json:"since"`
	Expected int64  `json:"expected"`
	Shown    *int64 `json:"shown,omitempty"`
	// Held card charges, outside the balance.
	Held    int   `json:"held"`
	HeldSen int64 `json:"held_sen"`
	// adds_up · off · not_far_enough · unclear · newer_statement ·
	// statement_differs · not_opened · no_statement · no_balance
	State  string `json:"state"`
	Detail string `json:"detail"`
}

// Bridges computes the bridge for every account at its latest capture.
func Bridges(ctx context.Context, db *store.DB) ([]Bridge, error) {
	rs, err := db.QueryContext(ctx, `
		SELECT f.snapshot_id, f.account_number, a.name, a.account_type, s.captured_at, f.balance, COALESCE(f.balance_as_of, ''),
		       COALESCE(f.statement_date, ''), f.statement_balance, f.posted_seen, COALESCE(f.posted_from, ''), f.posted_complete
		FROM feed_accounts f
		JOIN accounts a ON a.account_number = f.account_number
		JOIN feed_snapshots s ON s.id = f.snapshot_id
		WHERE f.snapshot_id = (SELECT max(snapshot_id) FROM feed_accounts g WHERE g.account_number = f.account_number)
		ORDER BY a.account_type DESC, a.name`)
	if err != nil {
		return nil, err
	}
	var out []Bridge
	type extra struct {
		siteStmt    string
		siteStmtBal sql.NullInt64
		seen        bool
		from        string
		complete    bool
	}
	var ex []extra
	for rs.Next() {
		var b Bridge
		var e extra
		var bal sql.NullInt64
		var seen, complete int
		if err := rs.Scan(&b.Snapshot, &b.Account, &b.Name, &b.Type, &b.CapturedAt, &bal, &b.AsOf,
			&e.siteStmt, &e.siteStmtBal, &seen, &e.from, &complete); err != nil {
			rs.Close()
			return nil, err
		}
		if bal.Valid {
			v := bal.Int64
			b.Shown = &v
		}
		e.seen, e.complete = seen == 1, complete == 1
		out = append(out, b)
		ex = append(ex, e)
	}
	rs.Close()

	for i := range out {
		b, e := &out[i], ex[i]
		var closing sql.NullInt64
		err := db.QueryRowContext(ctx, `SELECT statement_date, ending_balance FROM statements
		        WHERE account_number = ? AND balance_basis = 'printed' ORDER BY statement_date DESC LIMIT 1`, b.Account).Scan(&b.Statement, &closing)
		if err == sql.ErrNoRows {
			b.State, b.Detail = "no_statement", "the ledger has no statement for this account yet"
			continue
		} else if err != nil {
			return nil, err
		}
		b.Closing = closing.Int64
		var unclear int
		if err := db.QueryRowContext(ctx, `
			SELECT count(*), COALESCE(sum(p.amount), 0), COALESCE(sum(m.status = 'unclear'), 0)
			FROM pending_sightings s JOIN pending_rows p ON p.key = s.key JOIN pending_matches m ON m.key = p.key
			WHERE s.snapshot_id = ? AND p.account_number = ? AND p.state = 'posted' AND m.status <> 'matched'`,
			b.Snapshot, b.Account).Scan(&b.Rows, &b.Since, &unclear); err != nil {
			return nil, err
		}
		if err := db.QueryRowContext(ctx, `
			SELECT count(*), COALESCE(sum(p.amount), 0)
			FROM pending_sightings s JOIN pending_rows p ON p.key = s.key
			WHERE s.snapshot_id = ? AND p.account_number = ? AND p.state = 'held'`,
			b.Snapshot, b.Account).Scan(&b.Held, &b.HeldSen); err != nil {
			return nil, err
		}
		b.Expected = b.Closing + b.Since
		need := day(b.Statement).AddDate(0, 0, 1).Format("2006-01-02")
		switch {
		case e.siteStmt != "" && e.siteStmt > b.Statement:
			b.State = "newer_statement"
			b.Detail = fmt.Sprintf("Maybank has a statement of %s that the ledger doesn't: import it first", e.siteStmt)
		case e.siteStmt == b.Statement && e.siteStmtBal.Valid && e.siteStmtBal.Int64 != b.Closing:
			b.State = "statement_differs"
			b.Detail = fmt.Sprintf("the site says the %s statement closed at %s; the ledger's says %s",
				b.Statement, money.Format(e.siteStmtBal.Int64), money.Format(b.Closing))
		case !e.seen:
			b.State, b.Detail = "not_opened", "its history was not opened in this sync"
		case e.from != "" && e.from > need:
			b.State = "not_far_enough"
			b.Detail = fmt.Sprintf("rows were seen in full from %s; the statement ends %s, so open older rows", e.from, b.Statement)
		case unclear > 0:
			b.State = "unclear"
			b.Detail = fmt.Sprintf("%d row(s) fit more than one statement row", unclear)
		case b.Shown == nil:
			b.State, b.Detail = "no_balance", "the site showed no balance for it"
		case *b.Shown == b.Expected:
			b.State = "adds_up"
			b.Detail = fmt.Sprintf("%s statement %s + %d row(s) since %s = %s shown",
				b.Statement, money.Format(b.Closing), b.Rows, money.Format(b.Since), money.Format(*b.Shown))
		default:
			b.State = "off"
			b.Detail = fmt.Sprintf("%s statement %s + %d row(s) since %s = %s, but the site showed %s (off by %s)",
				b.Statement, money.Format(b.Closing), b.Rows, money.Format(b.Since), money.Format(b.Expected),
				money.Format(*b.Shown), money.Format(*b.Shown-b.Expected))
		}
	}
	return out, nil
}

// LastStatements maps each account to its newest statement date.
func LastStatements(ctx context.Context, db *store.DB) (map[string]string, error) {
	rs, err := db.QueryContext(ctx, `SELECT account_number, max(statement_date) FROM statements GROUP BY account_number`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := map[string]string{}
	for rs.Next() {
		var a, d string
		if err := rs.Scan(&a, &d); err != nil {
			return nil, err
		}
		out[a] = d
	}
	return out, rs.Err()
}

// Hint says, while a sync is running, what is still needed from one account:
// how far back its history must be opened, and for a card its pending list.
// done is true when nothing more is needed.
func Hint(a *m2u.Account, lastStatement string) (hint string, done bool) {
	if lastStatement == "" {
		return "not in the ledger's statements; read for reference only", true
	}
	need := day(lastStatement).AddDate(0, 0, 1)
	var parts []string
	ok := true
	switch {
	case !a.Posted.Seen:
		parts, ok = append(parts, "open its transaction history"), false
	case a.Posted.From == "" && !a.Posted.Complete:
		parts, ok = append(parts, "open its transaction history from the top"), false
	case a.Posted.From != "" && day(a.Posted.From).After(need):
		if a.Posted.Complete {
			parts = append(parts, fmt.Sprintf("choose a longer period (60 or 90 days) to reach back to %s", need.Format("2 Jan")))
		} else {
			parts = append(parts, fmt.Sprintf("press › for older rows (seen back to %s, need %s)",
				day(a.Posted.From).Format("2 Jan"), need.Format("2 Jan")))
		}
		ok = false
	default:
		parts = append(parts, fmt.Sprintf("✓ back to the %s statement", day(lastStatement).Format("2 Jan")))
	}
	if a.Kind == "card" {
		if a.Held.Seen {
			parts = append(parts, fmt.Sprintf("✓ %d pending", len(a.Held.Rows)))
		} else {
			parts, ok = append(parts, "open Pending Transactions"), false
		}
	}
	h := ""
	for i, p := range parts {
		if i > 0 {
			h += " · "
		}
		h += p
	}
	return h, ok
}
