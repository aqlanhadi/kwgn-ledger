// Package pending keeps what a bank's site lists between statements, apart
// from the statements, and reconciles the two.
//
// Three steps, each checkable:
//
//  1. Import a Maybank2u capture (kwgn-cli's integrations/m2u): the balance the
//     site showed per account, and its rows, posted and (cards) still held.
//     Rows are append-only and keyed on their own content, so the same row in
//     the next capture is the same row.
//  2. Match: each posted row to the statement row that later holds it (same
//     account, type and amount, within a few days; refused when more than one
//     fits), each held row to the posted row it became. Rebuilt from scratch
//     with layer 2, never patched.
//  3. Bridge: the last statement's closing balance plus the rows since must
//     equal the balance the site showed. This is how a month is reconciled
//     before its statement exists.
//
// Nothing here writes layer 1, and no published figure counts a pending row.
package pending

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
	"github.com/aqlanhadi/kwgn-cli/integrations/m2u"
)

// LedgerAccount is an account the ledger knows.
type LedgerAccount struct {
	Number, Name, Type string
}

// LoadAccounts reads the Maybank accounts.
func LoadAccounts(ctx context.Context, db *store.DB) ([]LedgerAccount, error) {
	rs, err := db.QueryContext(ctx, `SELECT account_number, name, account_type FROM accounts WHERE institution = 'maybank'`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []LedgerAccount
	for rs.Next() {
		var a LedgerAccount
		if err := rs.Scan(&a.Number, &a.Name, &a.Type); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rs.Err()
}

var nonDigit = regexp.MustCompile(`[^0-9]`)

// MapAccount finds the ledger account a site account is: a deposit by its
// digits, a card by its last four among the cards. "" when the ledger has no
// statements for it (the site lists accounts the ledger never imported).
func MapAccount(accts []LedgerAccount, a *m2u.Account) string {
	digits := nonDigit.ReplaceAllString(a.Number, "")
	var hit []string
	for _, l := range accts {
		ld := nonDigit.ReplaceAllString(l.Number, "")
		switch {
		case a.Kind == "deposit" && l.Type == "cash" && ld == digits:
			hit = append(hit, l.Number)
		case a.Kind == "card" && l.Type == "credit_card" && strings.HasSuffix(ld, a.Last4) && a.Last4 != "":
			hit = append(hit, l.Number)
		}
	}
	if len(hit) != 1 {
		return ""
	}
	return hit[0]
}

// ImportReport says what an import did.
type ImportReport struct {
	Snapshot int64           `json:"snapshot"`
	Already  bool            `json:"already"`
	Accounts []ImportAccount `json:"accounts"`
	Skipped  []string        `json:"skipped"` // on the site, not in the ledger
	Warnings []string        `json:"warnings"`
	// Foreign counts the amounts in another currency recorded by this import, including, on a capture imported
	// again, the ones an earlier import couldn't keep.
	Foreign int `json:"foreign"`
}

// ImportAccount is one account's share of an import.
type ImportAccount struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	Posted  int    `json:"posted"`
	Held    int    `json:"held"`
	New     int    `json:"new"`
}

// Import reads a saved capture into the pending tables and re-matches.
func Import(ctx context.Context, db *store.DB, path string) (*ImportReport, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	rep := &ImportReport{}
	already := db.QueryRowContext(ctx, `SELECT id FROM feed_snapshots WHERE sha256 = ?`, digest).Scan(&rep.Snapshot) == nil
	c, err := m2u.Load(path)
	if err != nil {
		return nil, err
	}
	snap := m2u.Parse(c)
	rep.Warnings = snap.Warnings
	accts, err := LoadAccounts(ctx, db)
	if err != nil {
		return nil, err
	}
	if already {
		// Imported before: nothing new to keep, except the amounts in another currency an import before
		// pending_foreign existed couldn't record. Its rows are found by the same keys.
		rep.Already = true
		err := db.Tx(ctx, func(tx *sql.Tx) error {
			for _, a := range snap.Accounts {
				num := MapAccount(accts, a)
				if num == "" {
					continue
				}
				for _, l := range listings(a) {
					for i, key := range keysOf(num, l.state, l.rows) {
						n, err := keepForeign(tx, key, l.rows[i])
						if err != nil {
							return err
						}
						rep.Foreign += n
					}
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if rep.Foreign > 0 {
			if _, err := Match(ctx, db); err != nil {
				return rep, err
			}
		}
		return rep, nil
	}
	err = db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO feed_snapshots (source, sha256, path, captured_at, imported_at) VALUES ('m2u', ?, ?, ?, ?)`,
			digest, path, snap.CapturedAt.UTC().Format("2006-01-02T15:04:05Z"), store.Now())
		if err != nil {
			return err
		}
		sid, _ := res.LastInsertId()
		rep.Snapshot = sid
		for _, a := range snap.Accounts {
			num := MapAccount(accts, a)
			if num == "" {
				rep.Skipped = append(rep.Skipped, fmt.Sprintf("%s ·%s", a.Name, a.Last4))
				continue
			}
			if _, err := tx.Exec(`INSERT INTO feed_accounts (snapshot_id, account_number, balance, balance_as_of, statement_date,
			        statement_balance, posted_seen, posted_from, posted_complete, held_seen) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				sid, num, a.Balance, nullStr(a.BalanceAsOf), nullStr(a.StatementDate), a.StatementBalance,
				b2i(a.Posted.Seen), nullStr(a.Posted.From), b2i(a.Posted.Complete), b2i(a.Held.Seen)); err != nil {
				return err
			}
			ia := ImportAccount{Account: num, Name: a.Name}
			for _, l := range listings(a) {
				for i, key := range keysOf(num, l.state, l.rows) {
					r := l.rows[i]
					res, err := tx.Exec(`INSERT OR IGNORE INTO pending_rows (key, account_number, state, date, posting_date, type,
					        amount, description, first_snapshot) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
						key, num, l.state, r.Date, r.PostingDate, r.Type(a.Kind), r.Amount, r.Description, sid)
					if err != nil {
						return err
					}
					if k, _ := res.RowsAffected(); k == 1 {
						ia.New++
					}
					if _, err := tx.Exec(`INSERT OR IGNORE INTO pending_sightings (snapshot_id, key) VALUES (?, ?)`, sid, key); err != nil {
						return err
					}
					n, err := keepForeign(tx, key, r)
					if err != nil {
						return err
					}
					rep.Foreign += n
				}
				if l.state == "posted" {
					ia.Posted = len(l.rows)
				} else {
					ia.Held = len(l.rows)
				}
			}
			rep.Accounts = append(rep.Accounts, ia)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, err := Match(ctx, db); err != nil {
		return rep, err
	}
	return rep, nil
}

type listing struct {
	state string
	rows  []m2u.Row
}

func listings(a *m2u.Account) []listing {
	return []listing{{"posted", a.Posted.Rows}, {"held", a.Held.Rows}}
}

// keysOf keys a listing's rows: account|state|date|amount|description|n, n telling identical rows in one listing
// apart. The one place a pending row's key is made, so a capture imported again finds the same rows.
func keysOf(num, state string, rows []m2u.Row) []string {
	n := map[string]int{}
	keys := make([]string, len(rows))
	for i, r := range rows {
		base := fmt.Sprintf("%s|%s|%s|%d|%s", num, state, r.Date, r.Amount, r.Description)
		n[base]++
		keys[i] = fmt.Sprintf("%s|%d", base, n[base])
	}
	return keys
}

// keepForeign records a row's amount in another currency, once; 1 when it was new.
func keepForeign(tx *sql.Tx, key string, r m2u.Row) (int, error) {
	if r.Foreign == nil || r.Foreign.Amount == 0 || r.Foreign.Currency == "" {
		return 0, nil
	}
	res, err := tx.Exec(`INSERT OR IGNORE INTO pending_foreign (key, amount, currency)
	        SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM pending_rows WHERE key = ?)`,
		key, r.Foreign.Amount, r.Foreign.Currency, key)
	if err != nil {
		return 0, err
	}
	k, _ := res.RowsAffected()
	return int(k), nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
