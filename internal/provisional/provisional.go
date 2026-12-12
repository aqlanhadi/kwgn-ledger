// Package provisional reads the rows Maybank2u listed since your last statements the way layer 2 reads statement
// rows, without saving anything. The screens draw what it finds in violet, beside the confirmed figures and never
// inside them: the identity, the checks' figures and every confirmed total stay statement-only.
//
// How: the engine (derive.Run) is a pure function of rows + rules + decisions, so it runs again over the ledger's own
// rows plus the waiting ones, with the same rules, decisions and owner names, and only the waiting rows' readings are
// kept. A waiting row is a posted row no statement holds yet (pending_matches.status = 'waiting'); a card charge not
// made yet ('held') is counted apart, because its amount can still change.
//
// What it must keep true (checks section 12): every waiting row gets exactly one reading, and the readings, flow by
// flow, add up to those rows' money; for each account, the last statement + the waiting rows = the balance Maybank2u
// showed (pending.Bridges).
package provisional

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/derive"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Row is one waiting row and what it did.
type Row struct {
	Key          string `json:"key"`
	Account      string `json:"account"`
	AccountType  string `json:"account_type"`
	AccountName  string `json:"account_name"`
	Date         string `json:"date"`
	Type         string `json:"type"`
	Amount       int64  `json:"amount"` // the issuer's sign, as layer 1
	NWE          int64  `json:"nwe"`    // net-worth effect: + in, − out
	Description  string `json:"description"`
	Flow         string `json:"flow_type"`
	Source       string `json:"flow_source"`
	Basis        string `json:"flow_basis"`
	Counterparty string `json:"counterparty"`
	// The other leg of a transfer between your own accounts (paired): "pending:<key>" when it is waiting too, else a
	// ledger row's key.
	CounterpartKey string  `json:"counterpart_key,omitempty"`
	Commitment     string  `json:"commitment"`
	PayeeKey       string  `json:"payee_key"`
	Name           string  `json:"display_name"`
	CategoryID     *int64  `json:"category_id"`
	CategoryPath   *string `json:"category_path"`
	// Foreign is the row in the currency it was spent in, where the bank's site said (pending_foreign).
	Foreign *Foreign `json:"foreign,omitempty"`
}

// Foreign is an amount in another currency: hundredths of it, in the row's own sign. Never a figure: Amount is what
// the bank charged in RM.
type Foreign struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// ForeignOf makes a Foreign from a nullable pending_foreign join.
func ForeignOf(amount sql.NullInt64, currency sql.NullString) *Foreign {
	if !amount.Valid || !currency.Valid {
		return nil
	}
	return &Foreign{Amount: amount.Int64, Currency: currency.String}
}

// Month is the waiting rows of one month, by what the money did (the overview's shape).
type Month struct {
	Month    string `json:"month"`
	Income   int64  `json:"income"`
	Spending int64  `json:"spending"`
	Internal int64  `json:"internal"`
	Debt     int64  `json:"debt"`
	Unknown  int64  `json:"unknown"`
	Net      int64  `json:"net"`
}

// Result of a read.
type Result struct {
	Rows   []Row   `json:"rows"`
	Months []Month `json:"months"`
	// Card charges not made yet: how many, and their money (net-worth effect).
	Held    int    `json:"held"`
	HeldSen int64  `json:"held_sen"`
	ReadAt  string `json:"read_at"`
}

var cache struct {
	sync.Mutex
	key string
	res *Result
}

// Read returns the waiting rows' readings. It is cached until anything it depends on changes (a rebuild, a capture,
// a match, a rule, a decision, a payee), since the engine takes a moment on the hub.
func Read(ctx context.Context, db *store.DB) (*Result, error) {
	var key string
	db.QueryRowContext(ctx, `SELECT coalesce((SELECT max(id) FROM derive_runs), 0) || ':' ||
	        coalesce((SELECT max(id) FROM feed_snapshots), 0) || ':' || (SELECT count(*) FROM pending_matches) || ':' ||
	        coalesce((SELECT max(rowid) FROM audit_log), 0)`).Scan(&key)
	cache.Lock()
	defer cache.Unlock()
	if key != "" && key == cache.key && cache.res != nil {
		return cache.res, nil
	}
	res, err := read(ctx, db)
	if err != nil {
		return nil, err
	}
	cache.key, cache.res = key, res
	return res, nil
}

func read(ctx context.Context, db *store.DB) (*Result, error) {
	res := &Result{Rows: []Row{}, Months: []Month{}, ReadAt: store.Now()}
	waiting, err := loadWaiting(ctx, db)
	if err != nil {
		return nil, err
	}
	db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(CASE WHEN a.account_type = 'credit_card' THEN -p.amount ELSE p.amount END), 0)
	        FROM pending_rows p JOIN pending_matches m ON m.key = p.key JOIN accounts a ON a.account_number = p.account_number
	        WHERE m.status = 'held'`).Scan(&res.Held, &res.HeldSen)
	if len(waiting) == 0 {
		return res, nil
	}

	if err := classify(ctx, db, waiting, nil); err != nil {
		return nil, err
	}
	months := map[string]*Month{}
	for _, w := range waiting {
		res.Rows = append(res.Rows, w)
		m := months[w.Date[:7]]
		if m == nil {
			m = &Month{Month: w.Date[:7]}
			months[w.Date[:7]] = m
		}
		switch w.Flow {
		case "income":
			m.Income += w.NWE
		case "expense":
			m.Spending -= w.NWE
		case "internal":
			m.Internal -= w.NWE
		case "debt_service":
			m.Debt -= w.NWE
		default:
			m.Unknown += w.NWE
		}
		m.Net += w.NWE
	}
	sort.SliceStable(res.Rows, func(i, j int) bool { return res.Rows[i].Date > res.Rows[j].Date })
	for _, m := range months {
		res.Months = append(res.Months, *m)
	}
	sort.Slice(res.Months, func(i, j int) bool { return res.Months[i].Month < res.Months[j].Month })
	return res, nil
}

// classify reads the waiting rows in place: the engine over the ledger's rows (less any in hide) plus these.
func classify(ctx context.Context, db *store.DB, waiting []Row, hide map[string]bool) error {
	loaded, err := derive.LoadRows(ctx, db)
	if err != nil {
		return err
	}
	var confirmed []*derive.Row
	for _, r := range loaded {
		if !hide[r.Key] {
			confirmed = append(confirmed, r)
		}
	}
	rls, err := derive.LoadRules(ctx, db, false)
	if err != nil {
		return err
	}
	over, err := derive.LoadOverrides(ctx, db)
	if err != nil {
		return err
	}
	var extra []*derive.Row
	for i := range waiting {
		w := &waiting[i]
		day, err := time.Parse("2006-01-02", w.Date)
		if err != nil {
			continue
		}
		desc := statementWording(w.AccountType, w.Type, w.Description)
		extra = append(extra, &derive.Row{Key: "pending:" + w.Key, Account: w.Account, AccountType: w.AccountType,
			Date: w.Date, Day: day, Type: w.Type, Amount: w.Amount, Desc: desc, Descs: []string{desc}})
	}
	all := append(append([]*derive.Row{}, confirmed...), extra...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].Date < all[j].Date })
	run := derive.Run(derive.Input{Rows: all, Rules: rls, Overrides: over, OwnerNames: derive.OwnerNames(db)})

	names, cats, paths, catFlow, err := layer3(ctx, db)
	if err != nil {
		return err
	}
	byKey := map[string]*derive.Row{}
	for _, r := range extra {
		byKey[r.Key] = r
	}
	for i := range waiting {
		w := &waiting[i]
		dr := byKey["pending:"+w.Key]
		w.Flow, w.Source = "unknown", "unknown"
		if dr == nil {
			continue
		}
		if c, ok := run.Claims[dr.Key]; ok {
			if c.Source != "unknown" {
				w.Flow, w.Source = c.Flow, c.Source
			}
			w.Basis, w.Counterparty, w.Commitment, w.CounterpartKey = c.Basis, c.Counterparty, c.Commitment, c.CounterpartKey
		}
		w.PayeeKey = dr.PayeeKey()
		// Layer 3 as the ledger would show it: the payee's name, else a rule's; a rule's category, else the payee's
		// usual one, and only when it is for this kind of money.
		w.Name = names[w.PayeeKey]
		a := run.Auto[dr.Key]
		if w.Name == "" && a != nil {
			w.Name = a.Name
		}
		var cat int64
		if a != nil && a.CategoryID != 0 {
			cat = a.CategoryID
		} else if c, ok := cats[w.PayeeKey]; ok {
			cat = c
		}
		if cat != 0 && catFlow[cat] == w.Flow {
			c := cat
			w.CategoryID = &c
			p := paths[cat]
			w.CategoryPath = &p
		}
	}
	return nil
}

func loadWaiting(ctx context.Context, db *store.DB) ([]Row, error) {
	rs, err := db.QueryContext(ctx, `SELECT p.key, p.account_number, a.account_type, a.name, p.date, p.type, p.amount, p.description,
	        f.amount, f.currency
	        FROM pending_rows p JOIN pending_matches m ON m.key = p.key JOIN accounts a ON a.account_number = p.account_number
	        LEFT JOIN pending_foreign f ON f.key = p.key
	        WHERE m.status = 'waiting' AND p.state = 'posted' ORDER BY p.date, p.key`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []Row
	for rs.Next() {
		var r Row
		var fa sql.NullInt64
		var fc sql.NullString
		if err := rs.Scan(&r.Key, &r.Account, &r.AccountType, &r.AccountName, &r.Date, &r.Type, &r.Amount, &r.Description, &fa, &fc); err != nil {
			return nil, err
		}
		r.Foreign = ForeignOf(fa, fc)
		r.NWE = r.Amount
		if r.AccountType == "credit_card" {
			r.NWE = -r.Amount
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

// layer3: payees' names and usual categories, and every category's path and kind of money.
func layer3(ctx context.Context, db *store.DB) (names map[string]string, cats map[string]int64, paths map[int64]string, flow map[int64]string, err error) {
	names, cats, paths, flow = map[string]string{}, map[string]int64{}, map[int64]string{}, map[int64]string{}
	rs, err := db.QueryContext(ctx, `SELECT payee_key, coalesce(display_name, ''), category_id FROM payees`)
	if err != nil {
		return
	}
	for rs.Next() {
		var k, n string
		var c sql.NullInt64
		if err = rs.Scan(&k, &n, &c); err != nil {
			rs.Close()
			return
		}
		if n != "" {
			names[k] = n
		}
		if c.Valid {
			cats[k] = c.Int64
		}
	}
	rs.Close()
	rs, err = db.QueryContext(ctx, `SELECT id, path, flow_type FROM categories_v`)
	if err != nil {
		return
	}
	defer rs.Close()
	for rs.Next() {
		var id int64
		var p, f string
		if err = rs.Scan(&id, &p, &f); err != nil {
			return
		}
		paths[id], flow[id] = strings.TrimSpace(p), f
	}
	err = rs.Err()
	return
}
