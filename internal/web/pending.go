package web

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/pending"
	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
	"github.com/aqlanhadi/kwgn-cli/integrations/m2u"
)

// pendingList: rows from the bank's site that no statement holds yet, what
// became of each, and whether each account adds up.
func (s *Server) pendingList(w http.ResponseWriter, r *http.Request) error {
	type row struct {
		Key         string  `json:"key"`
		Account     string  `json:"account"`
		AccountName string  `json:"account_name"`
		AccountType string  `json:"account_type"`
		State       string  `json:"state"`
		Date        string  `json:"date"`
		PostingDate string  `json:"posting_date"`
		Type        string  `json:"type"`
		Amount      int64   `json:"amount"`
		NWE         int64   `json:"nwe"`
		Description string  `json:"description"`
		Status      string  `json:"status"`
		Basis       string  `json:"basis"`
		LedgerKey   *string `json:"ledger_key"`
		LastSeen    string  `json:"last_seen"`
		// The row in the currency it was spent in, where the site said.
		Foreign *provisional.Foreign `json:"foreign,omitempty"`
	}
	all := r.URL.Query().Get("all") == "1"
	q := `
		SELECT p.key, p.account_number, a.name, a.account_type, p.state, p.date, p.posting_date, p.type, p.amount,
		       CASE WHEN a.account_type = 'credit_card' THEN -p.amount ELSE p.amount END,
		       p.description, COALESCE(m.status, ''), COALESCE(m.basis, ''), m.ledger_key,
		       (SELECT max(f.captured_at) FROM pending_sightings s JOIN feed_snapshots f ON f.id = s.snapshot_id WHERE s.key = p.key),
		       fx.amount, fx.currency
		FROM pending_rows p
		JOIN accounts a ON a.account_number = p.account_number
		LEFT JOIN pending_matches m ON m.key = p.key
		LEFT JOIN pending_foreign fx ON fx.key = p.key`
	if !all {
		q += ` WHERE COALESCE(m.status, '') NOT IN ('matched', 'posted', 'gone')`
	}
	q += ` ORDER BY p.date DESC, p.account_number, p.key`
	rs, err := s.db.QueryContext(r.Context(), q)
	if err != nil {
		return err
	}
	defer rs.Close()
	rows := []row{}
	for rs.Next() {
		var x row
		var fa sql.NullInt64
		var fc sql.NullString
		if err := rs.Scan(&x.Key, &x.Account, &x.AccountName, &x.AccountType, &x.State, &x.Date, &x.PostingDate, &x.Type,
			&x.Amount, &x.NWE, &x.Description, &x.Status, &x.Basis, &x.LedgerKey, &x.LastSeen, &fa, &fc); err != nil {
			return err
		}
		x.Foreign = provisional.ForeignOf(fa, fc)
		rows = append(rows, x)
	}
	if err := rs.Err(); err != nil {
		return err
	}
	counts := map[string]int{}
	cs, err := s.db.QueryContext(r.Context(), `SELECT status, count(*) FROM pending_matches GROUP BY status`)
	if err != nil {
		return err
	}
	for cs.Next() {
		var k string
		var n int
		cs.Scan(&k, &n)
		counts[k] = n
	}
	cs.Close()
	brs, err := pending.Bridges(r.Context(), s.db)
	if err != nil {
		return err
	}
	if brs == nil {
		brs = []pending.Bridge{}
	}
	var last string
	s.db.QueryRowContext(r.Context(), `SELECT COALESCE(max(captured_at), '') FROM feed_snapshots`).Scan(&last)
	writeJSON(w, map[string]any{"bridges": brs, "rows": rows, "counts": counts, "last_sync": last})
	return nil
}

// importPending takes saved Maybank2u captures (files another kwgn-ledger
// kept), keeps each in the captures folder and imports it.
func (s *Server) importPending(w http.ResponseWriter, r *http.Request) error {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return bad("upload: %v", err)
	}
	if err := os.MkdirAll(s.opt.M2UDir, 0o700); err != nil {
		return err
	}
	var paths []string
	for _, fh := range r.MultipartForm.File["files"] {
		name := filepath.Base(fh.Filename)
		if !strings.HasPrefix(name, "m2u-") || strings.ToLower(filepath.Ext(name)) != ".json" {
			return bad("%s: not a Maybank2u capture (m2u-….json)", name)
		}
		src, err := fh.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(src)
		src.Close()
		if err != nil {
			return err
		}
		p := filepath.Join(s.opt.M2UDir, name)
		if old, err := os.ReadFile(p); err == nil && string(old) != string(b) {
			return bad("%s: a different capture with this name is already kept", name)
		} else if err != nil {
			if err := os.WriteFile(p, b, 0o600); err != nil {
				return err
			}
		}
		paths = append(paths, p)
	}
	if len(paths) == 0 {
		return bad("no files")
	}
	var reps []*pending.ImportReport
	err := s.write(r.Context(), false, func() error {
		for _, p := range paths {
			rep, err := pending.Import(r.Context(), s.db, p)
			if err != nil {
				return bad("%s: %v", filepath.Base(p), err)
			}
			reps = append(reps, rep)
		}
		return nil
	})
	if err != nil {
		return err
	}
	writeJSON(w, reps)
	return nil
}

// readCapture decodes a capture the extension sent and keeps only what a
// capture may hold.
func readCapture(r *http.Request) (*m2u.Capture, error) {
	var c m2u.Capture
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 32<<20)).Decode(&c); err != nil {
		return nil, bad("capture: %v", err)
	}
	if c.Source != "m2u" {
		return nil, bad("not a Maybank2u capture")
	}
	c.Clean()
	return &c, nil
}

// m2uPreview tells the extension, while you browse, what each account still
// needs: how far back its history must be opened, and a card's pending list.
func (s *Server) m2uPreview(w http.ResponseWriter, r *http.Request) error {
	c, err := readCapture(r)
	if err != nil {
		return err
	}
	accts, err := pending.LoadAccounts(r.Context(), s.db)
	if err != nil {
		return err
	}
	stmts, err := pending.LastStatements(r.Context(), s.db)
	if err != nil {
		return err
	}
	// What the extension's popup shows of each account while you browse: what still needs opening (Hint, Done) and a
	// summary of what has been read so far. Never the account number beyond its last four.
	type acct struct {
		Name  string `json:"name"`
		Last4 string `json:"last4"`
		Kind  string `json:"kind"`
		Hint  string `json:"hint"`
		Done  bool   `json:"done"`
		// The balance the site showed (issuer's sign: a card's is what is owed), and when it was taken.
		Balance     *int64 `json:"balance,omitempty"`
		BalanceAsOf string `json:"balance_as_of,omitempty"`
		// The ledger's latest statement for this account ("" when the ledger doesn't hold it).
		LastStatement string `json:"last_statement,omitempty"`
		// Rows read: all of them, those dated after the last statement, and card authorisations not yet posted.
		Rows   int    `json:"rows"`
		Since  int    `json:"since"`
		Held   int    `json:"held"`
		From   string `json:"from,omitempty"`   // the oldest day read in full
		Newest string `json:"newest,omitempty"` // the newest row's day
	}
	snap := m2u.Parse(c)
	out := struct {
		Accounts []acct   `json:"accounts"`
		Warnings []string `json:"warnings"`
	}{Accounts: []acct{}, Warnings: snap.Warnings}
	for _, a := range snap.Accounts {
		num := pending.MapAccount(accts, a)
		h, done := pending.Hint(a, stmts[num])
		x := acct{Name: a.Name, Last4: a.Last4, Kind: a.Kind, Hint: h, Done: done, Balance: a.Balance, BalanceAsOf: a.BalanceAsOf,
			LastStatement: stmts[num], Rows: len(a.Posted.Rows), Held: len(a.Held.Rows), From: a.Posted.From, Newest: a.Posted.Newest}
		for _, r := range a.Posted.Rows {
			if stmts[num] != "" && r.Date > stmts[num] {
				x.Since++
			}
		}
		out.Accounts = append(out.Accounts, x)
	}
	writeJSON(w, out)
	return nil
}

// m2uCapture keeps what the extension read (as a capture file beside the
// database) and imports it.
func (s *Server) m2uCapture(w http.ResponseWriter, r *http.Request) error {
	c, err := readCapture(r)
	if err != nil {
		return err
	}
	if len(c.Exchanges) == 0 {
		return bad("nothing read yet")
	}
	c.EndedAt = time.Now()
	if c.StartedAt.IsZero() {
		c.StartedAt = c.EndedAt
	}
	var (
		path string
		rep  *pending.ImportReport
	)
	err = s.write(r.Context(), false, func() error {
		var err error
		if path, err = c.Save(s.opt.M2UDir); err != nil {
			return err
		}
		rep, err = pending.Import(r.Context(), s.db, path)
		return err
	})
	if err != nil {
		return err
	}
	brs, err := pending.Bridges(r.Context(), s.db)
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"file": filepath.Base(path), "report": rep, "bridges": brs})
	return nil
}
