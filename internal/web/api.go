package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/cashflow"
	"github.com/aqlanhadi/kwgn-ledger/internal/checks"
	"github.com/aqlanhadi/kwgn-ledger/internal/derive"
	"github.com/aqlanhadi/kwgn-ledger/internal/ledger"
	"github.com/aqlanhadi/kwgn-ledger/internal/legacy"
	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
	"github.com/aqlanhadi/kwgn-ledger/internal/rules"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// ── overview ──────────────────────────────────────────────────────────────────

type monthRow struct {
	Month    string `json:"month"`
	Income   int64  `json:"income"`
	Spending int64  `json:"spending"`
	Internal int64  `json:"internal"`
	Debt     int64  `json:"debt"`
	Unknown  int64  `json:"unknown"`
	Net      int64  `json:"net"`
	// Complete: every account with a printed balance has a statement ending on or after the month's last day.
	Complete bool `json:"complete"`
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := map[string]any{}
	var counts struct {
		Rows, Statements, Accounts, Payees, Named, Rules, Open, Flagged int
	}
	s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM ledger_rows), (SELECT count(*) FROM statements),
	        (SELECT count(*) FROM accounts), (SELECT count(DISTINCT payee_key) FROM derived),
	        (SELECT count(*) FROM payees WHERE display_name IS NOT NULL), (SELECT count(*) FROM rules),
	        (SELECT count(*) FROM suggestions WHERE status = 'open'), (SELECT count(*) FROM suggestions WHERE status = 'flagged')`).
		Scan(&counts.Rows, &counts.Statements, &counts.Accounts, &counts.Payees, &counts.Named, &counts.Rules, &counts.Open, &counts.Flagged)
	out["counts"] = counts
	out["review"] = s.reviewBadge(ctx) // the Review button: the same number as the sidebar badge

	// Month by month over every account: what came in, went out, and was not established.
	rs, err := s.db.QueryContext(ctx, `SELECT substr(date, 1, 7) AS m,
	        coalesce(sum(CASE WHEN flow_type = 'income' THEN nwe END), 0),
	        coalesce(sum(CASE WHEN flow_type = 'expense' THEN -nwe END), 0),
	        coalesce(sum(CASE WHEN flow_type = 'internal' THEN -nwe END), 0),
	        coalesce(sum(CASE WHEN flow_type = 'debt_service' THEN -nwe END), 0),
	        coalesce(sum(CASE WHEN flow_type = 'unknown' THEN nwe END), 0),
	        coalesce(sum(nwe), 0)
	        FROM ledger_v GROUP BY m ORDER BY m`)
	if err != nil {
		return err
	}
	coveredTo, err := statementsCoveredTo(ctx, s.db)
	if err != nil {
		return err
	}
	out["statements_to"] = coveredTo
	months := []monthRow{}
	for rs.Next() {
		var m monthRow
		rs.Scan(&m.Month, &m.Income, &m.Spending, &m.Internal, &m.Debt, &m.Unknown, &m.Net)
		m.Complete = monthComplete(coveredTo, m.Month)
		months = append(months, m)
	}
	rs.Close()
	out["months"] = months
	// Cash flow: the bank accounts' money in and out each month, with the cash at each month's start and end.
	cf, err := cashflow.Load(ctx, s.db)
	if err != nil {
		return err
	}
	out["cashflow"] = cf

	res, err := s.checkResult(ctx)
	if err != nil {
		return err
	}
	// Only the figures the page still reads (Owed on cards); the proof is on /api/checks.
	out["checks"] = map[string]any{"figures": res.Figures}
	// The violet figures: the waiting rows by month and kind (the checks just read them, so this is the cached copy).
	if pv, err := provisional.Read(ctx, s.db); err == nil {
		out["provisional"] = map[string]any{"months": pv.Months, "rows": len(pv.Rows), "held": pv.Held, "held_sen": pv.HeldSen}
	}

	var run struct {
		At, Version string
		Summary     json.RawMessage
	}
	var summary string
	if err := s.db.QueryRowContext(ctx, `SELECT finished_at, engine_version, summary FROM derive_runs ORDER BY id DESC LIMIT 1`).
		Scan(&run.At, &run.Version, &summary); err == nil {
		run.Summary = json.RawMessage(summary)
		out["last_rebuild"] = run
	}
	writeJSON(w, out)
	return nil
}

func (s *Server) accounts(w http.ResponseWriter, r *http.Request) error {
	rs, err := s.db.QueryContext(r.Context(), `SELECT a.account_number, a.name, a.account_type, a.institution,
	        count(DISTINCT s.id), min(s.statement_date), max(s.statement_date),
	        (SELECT ending_balance FROM statements x WHERE x.account_number = a.account_number ORDER BY statement_date DESC LIMIT 1),
	        (SELECT count(*) FROM ledger_rows l WHERE l.account_number = a.account_number),
	        max(s.balance_basis = 'printed')
	        FROM accounts a JOIN statements s ON s.account_number = a.account_number GROUP BY a.account_number ORDER BY a.account_type, a.account_number`)
	if err != nil {
		return err
	}
	defer rs.Close()
	type acct struct {
		Number      string `json:"account_number"`
		Name        string `json:"name"`
		Type        string `json:"account_type"`
		Institution string `json:"institution"`
		Statements  int    `json:"statements"`
		First       string `json:"first"`
		Last        string `json:"last"`
		Closing     *int64 `json:"closing_balance"`
		Rows        int    `json:"rows"`
		Printed     bool   `json:"printed"`
	}
	out := []acct{}
	for rs.Next() {
		var a acct
		var closing sql.NullInt64
		rs.Scan(&a.Number, &a.Name, &a.Type, &a.Institution, &a.Statements, &a.First, &a.Last, &closing, &a.Rows, &a.Printed)
		if closing.Valid {
			a.Closing = &closing.Int64
		}
		out = append(out, a)
	}
	writeJSON(w, out)
	return rs.Err()
}

// ── payees ────────────────────────────────────────────────────────────────────

type payeeRow struct {
	Key          string   `json:"payee_key"`
	Name         *string  `json:"display_name"`
	CategoryID   *int64   `json:"category_id"`
	CategoryPath *string  `json:"category_path"`
	Note         *string  `json:"note"`
	Rows         int      `json:"rows"`
	Out          int64    `json:"out"`
	In           int64    `json:"in"`
	First        string   `json:"first"`
	Last         string   `json:"last"`
	Flows        string   `json:"flows"`
	Labels       []string `json:"labels"`
	Orphan       bool     `json:"orphan"`
}

func (s *Server) payees(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var where []string
	var args []any
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where = append(where, `(k.payee_key LIKE ? OR upper(coalesce(p.display_name, '')) LIKE ?)`)
		like := "%" + strings.ToUpper(v) + "%"
		args = append(args, like, like)
	}
	unnamed := q.Get("need") == "name"
	switch q.Get("need") {
	case "name":
		where = append(where, `u.sen IS NOT NULL`)
	case "category":
		where = append(where, `p.category_id IS NULL`)
	case "named":
		where = append(where, `p.display_name IS NOT NULL`)
	}
	if v := q.Get("flow"); v != "" {
		where = append(where, `k.flows LIKE ?`)
		args = append(args, "%"+v+"%")
	}
	if v := q.Get("name"); v != "" {
		where = append(where, `p.display_name = ?`)
		args = append(args, v)
	}
	w2 := ""
	if len(where) > 0 {
		w2 = " WHERE " + strings.Join(where, " AND ")
	}
	order := "k.out_sen + k.in_sen DESC"
	switch q.Get("sort") {
	case "rows":
		order = "k.n DESC"
	case "recent":
		order = "k.last DESC"
	case "name":
		order = "coalesce(p.display_name, k.payee_key)"
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 2000 {
		limit = 300
	}
	// "Without a name" is the Review queue's list, and its money is spent and earned only: the figures shown and
	// sorted by are those rows' too, so the list's total is the queue's.
	scope := ""
	if unnamed {
		scope = ` WHERE flow_type IN ('expense', 'income')`
	}
	query := `WITH k AS (SELECT payee_key, count(*) AS n, coalesce(sum(CASE WHEN nwe < 0 THEN -nwe END), 0) AS out_sen,
	          coalesce(sum(CASE WHEN nwe > 0 THEN nwe END), 0) AS in_sen, min(date) AS first, max(date) AS last,
	          group_concat(DISTINCT flow_type) AS flows FROM ledger_v` + scope + ` GROUP BY payee_key)
	        SELECT k.payee_key, p.display_name, p.category_id, c.path, p.note, k.n, k.out_sen, k.in_sen, k.first, k.last, k.flows,
	          (SELECT json_group_array(label) FROM payee_labels x WHERE x.payee_key = k.payee_key)
	        FROM k LEFT JOIN payees p ON p.payee_key = k.payee_key LEFT JOIN categories_v c ON c.id = p.category_id
	        LEFT JOIN (` + store.UnnamedPayees + `) u ON u.payee_key = k.payee_key` + w2
	rs, err := s.db.QueryContext(r.Context(), query+` ORDER BY `+order+` LIMIT ?`, append(args, limit)...)
	if err != nil {
		return err
	}
	defer rs.Close()
	out := []payeeRow{}
	for rs.Next() {
		var p payeeRow
		var labels string
		rs.Scan(&p.Key, &p.Name, &p.CategoryID, &p.CategoryPath, &p.Note, &p.Rows, &p.Out, &p.In, &p.First, &p.Last, &p.Flows, &labels)
		json.Unmarshal([]byte(labels), &p.Labels)
		if p.Labels == nil {
			p.Labels = []string{}
		}
		out = append(out, p)
	}
	var total int
	s.db.QueryRowContext(r.Context(), `SELECT count(DISTINCT payee_key) FROM derived`).Scan(&total)
	// How many the filter matches, so a list cut at the limit can say "showing N of M".
	var matching int
	s.db.QueryRowContext(r.Context(), `SELECT count(*) FROM (`+query+`)`, args...).Scan(&matching)
	writeJSON(w, map[string]any{"payees": out, "total": total, "matching": matching})
	return rs.Err()
}

func (s *Server) payee(w http.ResponseWriter, r *http.Request) error {
	key := r.URL.Query().Get("key")
	var p payeeRow
	var labels string
	err := s.db.QueryRowContext(r.Context(), `SELECT ?, p.display_name, p.category_id, c.path, p.note,
	        (SELECT json_group_array(label) FROM payee_labels x WHERE x.payee_key = ?)
	        FROM (SELECT 1) LEFT JOIN payees p ON p.payee_key = ? LEFT JOIN categories_v c ON c.id = p.category_id`, key, key, key).
		Scan(&p.Key, &p.Name, &p.CategoryID, &p.CategoryPath, &p.Note, &labels)
	if err != nil {
		return err
	}
	json.Unmarshal([]byte(labels), &p.Labels)
	if p.Labels == nil {
		p.Labels = []string{}
	}
	s.db.QueryRowContext(r.Context(), `SELECT count(*), coalesce(sum(CASE WHEN nwe < 0 THEN -nwe END), 0),
	        coalesce(sum(CASE WHEN nwe > 0 THEN nwe END), 0), coalesce(min(date), ''), coalesce(max(date), ''),
	        coalesce(group_concat(DISTINCT flow_type), '') FROM ledger_v WHERE payee_key = ?`, key).
		Scan(&p.Rows, &p.Out, &p.In, &p.First, &p.Last, &p.Flows)
	p.Orphan = p.Rows == 0
	// Other payee keys you gave the same name: one merchant, several spellings.
	var siblings []string
	if p.Name != nil {
		rs, _ := s.db.QueryContext(r.Context(), `SELECT payee_key FROM payees WHERE display_name = ? AND payee_key <> ? ORDER BY payee_key`, *p.Name, key)
		for rs != nil && rs.Next() {
			var k string
			rs.Scan(&k)
			siblings = append(siblings, k)
		}
		if rs != nil {
			rs.Close()
		}
	}
	writeJSON(w, map[string]any{"payee": p, "same_name": siblings})
	return nil
}

func (s *Server) putPayee(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Keys       []string  `json:"keys"`
		Name       *string   `json:"display_name"`
		CategoryID *int64    `json:"category_id"`
		Note       *string   `json:"note"`
		Labels     *[]string `json:"labels"`
	}
	if err := readJSON(r, &in); err != nil {
		return bad("bad request: %v", err)
	}
	if len(in.Keys) == 0 {
		return bad("no payee given")
	}
	if in.CategoryID != nil && *in.CategoryID != 0 {
		var n int
		s.db.QueryRow(`SELECT count(*) FROM categories WHERE id = ?`, *in.CategoryID).Scan(&n)
		if n == 0 {
			return bad("no such category")
		}
	}
	err := s.write(r.Context(), false, func() error {
		for _, k := range in.Keys {
			if _, err := s.db.Exec(`INSERT INTO payees (payee_key, updated_at) VALUES (?, ?) ON CONFLICT (payee_key) DO UPDATE SET updated_at = excluded.updated_at`, k, store.Now()); err != nil {
				return err
			}
			if in.Name != nil {
				var v any
				if t := strings.TrimSpace(*in.Name); t != "" {
					v = t
				}
				s.db.Exec(`UPDATE payees SET display_name = ? WHERE payee_key = ?`, v, k)
			}
			if in.CategoryID != nil {
				var v any
				if *in.CategoryID != 0 {
					v = *in.CategoryID
				}
				s.db.Exec(`UPDATE payees SET category_id = ? WHERE payee_key = ?`, v, k)
			}
			if in.Note != nil {
				var v any
				if t := strings.TrimSpace(*in.Note); t != "" {
					v = t
				}
				s.db.Exec(`UPDATE payees SET note = ? WHERE payee_key = ?`, v, k)
			}
			if in.Labels != nil {
				s.db.Exec(`DELETE FROM payee_labels WHERE payee_key = ?`, k)
				for _, l := range cleanLabels(*in.Labels) {
					s.db.Exec(`INSERT INTO payee_labels (payee_key, label) VALUES (?, ?)`, k, l)
				}
			}
			s.db.Exec(`DELETE FROM payees WHERE payee_key = ? AND display_name IS NULL AND category_id IS NULL AND note IS NULL
			        AND NOT EXISTS (SELECT 1 FROM payee_labels WHERE payee_key = ?)`, k, k)
		}
		b, _ := json.Marshal(in)
		return store.Audit(s.db, "set payee", strings.Join(in.Keys, ","), string(b))
	})
	if err != nil {
		return err
	}
	writeJSON(w, map[string]bool{"ok": true})
	return nil
}

// ── categories and labels ─────────────────────────────────────────────────────

type category struct {
	ID       int64  `json:"id"`
	ParentID *int64 `json:"parent_id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Flow     string `json:"flow_type"`
	Depth    int    `json:"depth"`
	Sort     int    `json:"sort"`
	Rows     int    `json:"rows"`
	Sen      int64  `json:"sen"`      // money in this category (net, signed to its flow)
	Subtotal int64  `json:"subtotal"` // including children
}

func (s *Server) categories(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	where, args := "", []any{}
	if f := q.Get("from"); f != "" {
		// A run of months, as Spending's period: from..to, both months (YYYY-MM).
		t := q.Get("to")
		if t == "" {
			t = f
		}
		where, args = " AND substr(l.date, 1, 7) >= ? AND substr(l.date, 1, 7) <= ?", append(args, f, t)
	} else if m := q.Get("month"); m != "" {
		where, args = " AND substr(l.date, 1, 7) = ?", append(args, m)
	} else if y := q.Get("year"); y != "" {
		where, args = " AND substr(l.date, 1, 4) = ?", append(args, y)
	}
	// One pass over the ledger, grouped, rather than two per category: a category counts the rows filed in it that
	// did what its tree is for.
	rs, err := s.db.QueryContext(r.Context(), `SELECT c.id, c.parent_id, c.name, c.path, c.flow_type, c.depth, k.sort,
	        coalesce(t.n, 0), coalesce(CASE WHEN c.flow_type = 'income' THEN t.nwe ELSE -t.nwe END, 0)
	        FROM categories_v c JOIN categories k ON k.id = c.id
	        LEFT JOIN (SELECT l.category_id, l.flow_type, count(*) AS n, sum(l.nwe) AS nwe FROM ledger_v l
	                   WHERE l.category_id IS NOT NULL`+where+` GROUP BY l.category_id, l.flow_type) t
	          ON t.category_id = c.id AND t.flow_type = c.flow_type
	        ORDER BY c.path`, args...)
	if err != nil {
		return err
	}
	defer rs.Close()
	out := []*category{}
	byID := map[int64]*category{}
	for rs.Next() {
		c := &category{}
		rs.Scan(&c.ID, &c.ParentID, &c.Name, &c.Path, &c.Flow, &c.Depth, &c.Sort, &c.Rows, &c.Sen)
		c.Subtotal = c.Sen
		out = append(out, c)
		byID[c.ID] = c
	}
	for _, c := range out {
		for p := c.ParentID; p != nil; {
			parent := byID[*p]
			if parent == nil {
				break
			}
			parent.Subtotal += c.Sen
			p = parent.ParentID
		}
	}
	// What is not in any category, per flow, so the breakdown always adds up.
	var unc struct {
		Expense, Income int64
		ExpenseRows     int
		IncomeRows      int
	}
	s.db.QueryRowContext(r.Context(), `SELECT coalesce(sum(CASE WHEN flow_type = 'expense' THEN -nwe END), 0),
	        coalesce(sum(CASE WHEN flow_type = 'income' THEN nwe END), 0),
	        coalesce(sum(flow_type = 'expense'), 0), coalesce(sum(flow_type = 'income'), 0)
	        FROM ledger_v l WHERE (category_id IS NULL OR category_id IN (SELECT id FROM categories_v c WHERE c.flow_type <> l.flow_type))`+where, args...).
		Scan(&unc.Expense, &unc.Income, &unc.ExpenseRows, &unc.IncomeRows)
	writeJSON(w, map[string]any{"categories": out, "uncategorised": map[string]any{
		"expense": unc.Expense, "income": unc.Income, "expense_rows": unc.ExpenseRows, "income_rows": unc.IncomeRows}})
	return rs.Err()
}

func (s *Server) createCategory(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ParentID *int64 `json:"parent_id"`
		Name     string `json:"name"`
		Flow     string `json:"flow_type"`
	}
	if err := readJSON(r, &in); err != nil {
		return bad("bad request: %v", err)
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || strings.Contains(in.Name, "›") {
		return bad("a category needs a name")
	}
	var flow any
	if in.ParentID == nil {
		switch in.Flow {
		case "expense", "income", "internal", "debt_service":
			flow = in.Flow
		default:
			return bad("a top-level category must say what its money does")
		}
	}
	var id int64
	err := s.write(r.Context(), false, func() error {
		res, err := s.db.Exec(`INSERT INTO categories (parent_id, name, flow_type, sort) VALUES (?, ?, ?,
		        coalesce((SELECT max(sort) + 1 FROM categories WHERE parent_id IS ?), 0))`, in.ParentID, in.Name, flow, in.ParentID)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return bad("there is already a category called %s there", in.Name)
			}
			return err
		}
		id, _ = res.LastInsertId()
		return store.Audit(s.db, "add category", in.Name, "")
	})
	if err != nil {
		return err
	}
	writeJSON(w, map[string]int64{"id": id})
	return nil
}

func (s *Server) updateCategory(w http.ResponseWriter, r *http.Request) error {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var in struct {
		Name     *string `json:"name"`
		ParentID *int64  `json:"parent_id"`
		Move     bool    `json:"move"`
	}
	if err := readJSON(r, &in); err != nil {
		return bad("bad request: %v", err)
	}
	return s.write(r.Context(), false, func() error {
		if in.Name != nil {
			n := strings.TrimSpace(*in.Name)
			if n == "" {
				return bad("a category needs a name")
			}
			if _, err := s.db.Exec(`UPDATE categories SET name = ? WHERE id = ?`, n, id); err != nil {
				if strings.Contains(err.Error(), "UNIQUE") {
					return bad("there is already a category called %s there", n)
				}
				return err
			}
		}
		if in.Move && in.ParentID != nil {
			// Only within the same root flow, and never under itself.
			var cyc int
			s.db.QueryRow(`SELECT count(*) FROM categories_v d, categories_v me WHERE me.id = ? AND d.id = ?
			        AND (d.id = me.id OR d.path LIKE me.path || ' › %')`, id, *in.ParentID).Scan(&cyc)
			if cyc > 0 {
				return bad("a category cannot move under itself")
			}
			var a, b string
			s.db.QueryRow(`SELECT flow_type FROM categories_v WHERE id = ?`, id).Scan(&a)
			s.db.QueryRow(`SELECT flow_type FROM categories_v WHERE id = ?`, *in.ParentID).Scan(&b)
			if a != b {
				return bad("a category can only move within the same kind of money")
			}
			if _, err := s.db.Exec(`UPDATE categories SET parent_id = ?, flow_type = NULL WHERE id = ?`, *in.ParentID, id); err != nil {
				return err
			}
		}
		writeJSON(w, map[string]bool{"ok": true})
		return store.Audit(s.db, "edit category", strconv.FormatInt(id, 10), "")
	})
}

func (s *Server) deleteCategory(w http.ResponseWriter, r *http.Request) error {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return s.write(r.Context(), false, func() error {
		var kids, used int
		s.db.QueryRow(`SELECT count(*) FROM categories WHERE parent_id = ?`, id).Scan(&kids)
		s.db.QueryRow(`SELECT (SELECT count(*) FROM payees WHERE category_id = ?) + (SELECT count(*) FROM row_overrides WHERE category_id = ?)`, id, id).Scan(&used)
		if kids > 0 {
			return bad("move or delete its sub-categories first")
		}
		rls, _ := derive.LoadRules(r.Context(), s.db, true)
		for _, x := range rls {
			if x.Actions.CategoryID == id {
				return bad("the rule %q uses it", x.Name)
			}
		}
		if used > 0 {
			return bad("%d payees or rows use it; give them another category first", used)
		}
		if _, err := s.db.Exec(`DELETE FROM categories WHERE id = ?`, id); err != nil {
			return err
		}
		writeJSON(w, map[string]bool{"ok": true})
		return store.Audit(s.db, "delete category", strconv.FormatInt(id, 10), "")
	})
}

func (s *Server) labels(w http.ResponseWriter, r *http.Request) error {
	rs, err := s.db.QueryContext(r.Context(), `SELECT label, count(*) FROM (
	        SELECT label, key FROM row_labels UNION SELECT label, key FROM auto_labels
	        UNION SELECT pl.label, d.key FROM payee_labels pl JOIN derived d ON d.payee_key = pl.payee_key)
	        GROUP BY label ORDER BY label`)
	if err != nil {
		return err
	}
	defer rs.Close()
	type lab struct {
		Label string `json:"label"`
		Rows  int    `json:"rows"`
	}
	out := []lab{}
	for rs.Next() {
		var l lab
		rs.Scan(&l.Label, &l.Rows)
		out = append(out, l)
	}
	writeJSON(w, out)
	return rs.Err()
}

// ── rules ─────────────────────────────────────────────────────────────────────

type ruleOut struct {
	rules.Rule
	Hits int   `json:"hits"`
	Sen  int64 `json:"sen"`
}

func (s *Server) rulesList(w http.ResponseWriter, r *http.Request) error {
	rls, err := derive.LoadRules(r.Context(), s.db, true)
	if err != nil {
		return err
	}
	// What each rule holds, in two grouped passes rather than one per rule. A layer-2 rule holds the rows it read; a
	// layer-3 rule the rows it named, filed or labelled, each row once however many of those it did.
	type hit struct {
		n   int
		sen int64
	}
	hits := func(q string) (map[int64]hit, error) {
		rs, err := s.db.QueryContext(r.Context(), q)
		if err != nil {
			return nil, err
		}
		defer rs.Close()
		m := map[int64]hit{}
		for rs.Next() {
			var id int64
			var h hit
			if err := rs.Scan(&id, &h.n, &h.sen); err != nil {
				return nil, err
			}
			m[id] = h
		}
		return m, rs.Err()
	}
	l2, err := hits(`SELECT d.rule_id, count(*), coalesce(sum(abs(r.nwe)), 0) FROM derived d JOIN rows_v r ON r.key = d.key
	        WHERE d.rule_id IS NOT NULL GROUP BY d.rule_id`)
	if err != nil {
		return err
	}
	l3, err := hits(`SELECT rid, count(*), coalesce(sum(abs(nwe)), 0) FROM (
	          SELECT aa.category_rule_id AS rid, r.key, r.nwe FROM auto_assign aa JOIN rows_v r ON r.key = aa.key WHERE aa.category_rule_id IS NOT NULL
	          UNION SELECT aa.name_rule_id, r.key, r.nwe FROM auto_assign aa JOIN rows_v r ON r.key = aa.key WHERE aa.name_rule_id IS NOT NULL
	          UNION SELECT a.rule_id, r.key, r.nwe FROM auto_labels a JOIN rows_v r ON r.key = a.key)
	        GROUP BY rid`)
	if err != nil {
		return err
	}
	out := []ruleOut{}
	for _, x := range rls {
		h := l2[x.ID]
		if x.Layer == 3 {
			h = l3[x.ID]
		}
		out = append(out, ruleOut{Rule: x, Hits: h.n, Sen: h.sen})
	}
	writeJSON(w, out)
	return nil
}

func (s *Server) ruleFields(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, map[string]any{"fields": rules.Fields, "ops": rules.Ops})
	return nil
}

// rulePreview runs a rule against the ledger without saving it: which rows it
// would match, which it would actually change, and which something stronger
// already holds.
func (s *Server) rulePreview(w http.ResponseWriter, r *http.Request) error {
	var in rules.Rule
	if err := readJSON(r, &in); err != nil {
		return bad("bad request: %v", err)
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = "(preview)"
	}
	if strings.TrimSpace(in.Rationale) == "" {
		in.Rationale = "(preview)"
	}
	validErr := ""
	if err := in.Validate(); err != nil {
		validErr = err.Error()
	}
	rows, err := derive.LoadRows(r.Context(), s.db)
	if err != nil {
		return err
	}
	derive.Prepare(rows)
	cur := map[string]struct {
		flow, src     string
		cat, catSrc   sql.NullString
		name, nameSrc sql.NullString
		nwe           int64
	}{}
	rs, err := s.db.QueryContext(r.Context(), `SELECT key, flow_type, flow_source, category_id, category_source, display_name, name_source, nwe FROM ledger_v`)
	if err != nil {
		return err
	}
	for rs.Next() {
		var k string
		var v struct {
			flow, src     string
			cat, catSrc   sql.NullString
			name, nameSrc sql.NullString
			nwe           int64
		}
		rs.Scan(&k, &v.flow, &v.src, &v.cat, &v.catSrc, &v.name, &v.nameSrc, &v.nwe)
		cur[k] = v
	}
	rs.Close()
	var matched, changes, blocked []string
	var changeSen int64
	for _, row := range rows {
		c := cur[row.Key]
		flow := ""
		if in.Layer == 3 {
			flow = c.flow
		}
		if !in.Matches(row.Facts(flow)) {
			continue
		}
		matched = append(matched, row.Key)
		would := false
		if in.Layer == 2 {
			// It may only claim rows still unknown, or rows it already holds.
			if c.src == "unknown" || (c.src == "rule" && in.ID != 0) {
				would = true
			} else {
				blocked = append(blocked, row.Key)
			}
		} else {
			if in.Actions.CategoryID != 0 && (c.catSrc.String == "" || c.catSrc.String == "rule") {
				would = true
			}
			if in.Actions.Name != "" && (c.nameSrc.String == "" || c.nameSrc.String == "rule") {
				would = true
			}
			if len(in.Actions.Labels) > 0 {
				would = true
			}
			if !would {
				blocked = append(blocked, row.Key)
			}
		}
		if would {
			changes = append(changes, row.Key)
			if c.nwe < 0 {
				changeSen -= c.nwe
			} else {
				changeSen += c.nwe
			}
		}
	}
	sample := changes
	if len(sample) > 100 {
		sample = sample[:100]
	}
	sampleRows := []*Row{}
	for _, k := range sample {
		if row, err := s.getRow(r, k); err == nil {
			sampleRows = append(sampleRows, row)
		}
	}
	writeJSON(w, map[string]any{"valid": validErr == "", "error": validErr, "matched": len(matched), "changes": len(changes),
		"change_sen": changeSen, "blocked": len(blocked), "sample": sampleRows})
	return nil
}

func (s *Server) createRule(w http.ResponseWriter, r *http.Request) error {
	var in rules.Rule
	if err := readJSON(r, &in); err != nil {
		return bad("bad request: %v", err)
	}
	if err := in.Validate(); err != nil {
		return bad("%v", err)
	}
	if in.Priority == 0 {
		in.Priority = 100
	}
	in.Origin = "you"
	err := s.write(r.Context(), true, func() error {
		return s.db.Tx(r.Context(), func(tx *sql.Tx) error { return legacy.InsertRule(tx, &in) })
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return bad("a rule called %q already exists", in.Name)
		}
		return err
	}
	writeJSON(w, in)
	return nil
}

func (s *Server) updateRule(w http.ResponseWriter, r *http.Request) error {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var in rules.Rule
	if err := readJSON(r, &in); err != nil {
		return bad("bad request: %v", err)
	}
	if err := in.Validate(); err != nil {
		return bad("%v", err)
	}
	conds, _ := json.Marshal(in.Conditions)
	acts, _ := json.Marshal(in.Actions)
	err := s.write(r.Context(), true, func() error {
		res, err := s.db.Exec(`UPDATE rules SET name = ?, rationale = ?, layer = ?, conditions = ?, actions = ?, priority = ?,
		        enabled = ?, updated_at = ? WHERE id = ?`, strings.TrimSpace(in.Name), strings.TrimSpace(in.Rationale), in.Layer,
			string(conds), string(acts), in.Priority, in.Enabled, store.Now(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound("rule")
		}
		return store.Audit(s.db, "edit rule", in.Name, string(acts))
	})
	if err != nil {
		return err
	}
	in.ID = id
	writeJSON(w, in)
	return nil
}

func (s *Server) deleteRule(w http.ResponseWriter, r *http.Request) error {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	err := s.write(r.Context(), true, func() error {
		var name string
		s.db.QueryRow(`SELECT name FROM rules WHERE id = ?`, id).Scan(&name)
		if _, err := s.db.Exec(`DELETE FROM rules WHERE id = ?`, id); err != nil {
			return err
		}
		return store.Audit(s.db, "delete rule", name, "")
	})
	if err != nil {
		return err
	}
	writeJSON(w, map[string]bool{"ok": true})
	return nil
}

// ── review ────────────────────────────────────────────────────────────────────

// reviewQueue is one to-do list on the Review page: how much waits in it, the money in it, and where to work on it.
type reviewQueue struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Why   string `json:"why"`
	Rows  int    `json:"rows"`
	Sen   int64  `json:"sen"`
	Link  string `json:"link"`
}

// reviewQueues is every to-do list, with or without anything in it. The Review page draws them all, and the
// sidebar's badge is how many of them have something in them (status), so the two can't disagree.
func (s *Server) reviewQueues(ctx context.Context) []reviewQueue {
	count := func(q string, args ...any) (n int, sen int64) {
		s.db.QueryRowContext(ctx, q, args...).Scan(&n, &sen)
		return
	}
	var qs []reviewQueue
	add := func(id, title, why, link string, n int, sen int64) {
		qs = append(qs, reviewQueue{id, title, why, n, sen, link})
	}
	n, sen := count(`SELECT count(*), coalesce(sum(abs(nwe)), 0) FROM ledger_v WHERE flow_type = 'unknown'`)
	add("unknown", "Money not yet explained", "kwgn can't tell what these were. Explain them once, with a rule or on the row, and they count in your totals.", "/rows?flow=unknown&sort=amount", n, sen)
	n, sen = count(`SELECT count(*), coalesce(sum(-l.nwe), 0) FROM ledger_v l WHERE ` + store.SpendingWithoutCategory)
	add("uncategorised", "Spending without a category", "Counted as spending, but not in any category yet.", "/rows?flow=expense&need=category&sort=amount", n, sen)
	n, sen = count(`SELECT count(*), coalesce(sum(abs(nwe)), 0) FROM ledger_v l WHERE category_id IN (SELECT id FROM categories_v c WHERE c.flow_type <> l.flow_type)`)
	add("conflict", "Category doesn't fit what the money did", "They're left out of category totals until you fix the category or what the money did.", "/rows?need=conflict", n, sen)
	n, sen = count(`SELECT count(*), coalesce(sum(sen), 0) FROM (` + store.UnnamedPayees + `)`)
	add("unnamed", "Payees without a name", "Name a payee once and all its rows use that name.", "/payees?need=name", n, sen)
	n, _ = count(`SELECT count(*), 0 FROM payees p WHERE NOT EXISTS (SELECT 1 FROM derived d WHERE d.payee_key = p.payee_key)`)
	add("orphans", "Payees no longer in your rows", "Their names and categories have nothing left to apply to.", "/payees?orphans=1", n, 0)
	n, _ = count(`SELECT count(*), 0 FROM row_overrides o JOIN ledger_rows l ON l.key = o.key WHERE l.amount <> o.made_against_amount OR l.description <> o.made_against_description`)
	add("stale", "Decisions on rows that changed", "The row changed after you decided, so your choice isn't applied.", "/rows?need=override", n, 0)
	// The tags carried over from the old apps that wait on you or were flagged: one more list, counted in tags.
	n, _ = count(`SELECT count(*), 0 FROM suggestions WHERE status IN ('open', 'flagged')`)
	link := "/review?status=open"
	if f, _ := count(`SELECT count(*), 0 FROM suggestions WHERE status = 'flagged'`); f > 0 {
		link = "/review?status=flagged"
	}
	add("tags", "Your older tags", "Tags from the old apps that wait on you, or disagree with what kwgn found.", link, n, 0)
	return qs
}

// reviewQueuesNow is the to-do lists alone (the Overview's "What needs you"), from the same function the Review page
// and the sidebar's badge use.
func (s *Server) reviewQueuesNow(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, map[string]any{"queues": s.reviewQueues(r.Context())})
	return nil
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := map[string]any{}
	out["queues"] = s.reviewQueues(ctx)
	type sug struct {
		ID       int64   `json:"id"`
		Key      string  `json:"key"`
		Source   string  `json:"source"`
		Field    string  `json:"field"`
		Value    string  `json:"value"`
		Status   string  `json:"status"`
		Detail   string  `json:"detail"`
		Date     string  `json:"date"`
		Desc     string  `json:"description"`
		Name     *string `json:"display_name"`
		NWE      int64   `json:"nwe"`
		Flow     string  `json:"flow_type"`
		Category *string `json:"category_path"`
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		// Opens on what waits on you; when that is empty and some are flagged, the flagged ones are the to-do.
		status = "open"
		var open, flagged int
		s.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE status = 'open'), count(*) FILTER (WHERE status = 'flagged') FROM suggestions`).Scan(&open, &flagged)
		if open == 0 && flagged > 0 {
			status = "flagged"
		}
	}
	out["status"] = status
	rs, err := s.db.QueryContext(ctx, `SELECT s.id, s.key, s.source, s.field, s.value, s.status, s.detail, l.date, l.description,
	        l.display_name, l.nwe, l.flow_type, c.path FROM suggestions s JOIN ledger_v l ON l.key = s.key
	        LEFT JOIN categories_v c ON c.id = l.category_id WHERE s.status = ? ORDER BY abs(l.nwe) DESC LIMIT 500`, status)
	if err != nil {
		return err
	}
	sugs := []sug{}
	for rs.Next() {
		var x sug
		rs.Scan(&x.ID, &x.Key, &x.Source, &x.Field, &x.Value, &x.Status, &x.Detail, &x.Date, &x.Desc, &x.Name, &x.NWE, &x.Flow, &x.Category)
		sugs = append(sugs, x)
	}
	rs.Close()
	out["suggestions"] = sugs
	counts := map[string]int{}
	cr, _ := s.db.QueryContext(ctx, `SELECT status, count(*) FROM suggestions GROUP BY status`)
	for cr != nil && cr.Next() {
		var st string
		var c int
		cr.Scan(&st, &c)
		counts[st] = c
	}
	if cr != nil {
		cr.Close()
	}
	out["suggestion_counts"] = counts
	writeJSON(w, out)
	return nil
}

// actOnSuggestion: accept (apply it as your decision), reject, or dismiss a flag.
func (s *Server) actOnSuggestion(w http.ResponseWriter, r *http.Request) error {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	action := r.PathValue("action")
	var key, field, value, src string
	if err := s.db.QueryRow(`SELECT key, field, value, source FROM suggestions WHERE id = ?`, id).Scan(&key, &field, &value, &src); err != nil {
		return notFound("suggestion")
	}
	switch action {
	case "reject", "dismiss":
		return s.write(r.Context(), false, func() error {
			s.db.Exec(`UPDATE suggestions SET status = 'rejected' WHERE id = ?`, id)
			writeJSON(w, map[string]bool{"ok": true})
			return store.Audit(s.db, "reject suggestion", key, value)
		})
	case "accept":
	default:
		return bad("unknown action")
	}
	if field != "category" {
		return bad("only category suggestions can be accepted directly; decide the row instead")
	}
	var catID int64
	var catFlow string
	if err := s.db.QueryRow(`SELECT id, flow_type FROM categories_v WHERE replace(path, ' › ', ' > ') = ?`, value).Scan(&catID, &catFlow); err != nil {
		return bad("the category %q no longer exists", value)
	}
	var amount, nwe int64
	var desc, flow string
	s.db.QueryRow(`SELECT amount, description, nwe, flow_type FROM ledger_v WHERE key = ?`, key).Scan(&amount, &desc, &nwe, &flow)
	// Accepting says what the money did as well, when the ledger had not.
	var setFlow any
	note := "accepted from your " + map[string]string{"ios": "iOS app", "web-tag": "web app"}[src] + " tags"
	if flow == "unknown" {
		if catFlow == "income" && nwe < 0 {
			return bad("%s is income, but this row lowered what you have", value)
		}
		if catFlow == "internal" || catFlow == "debt_service" {
			return bad("decide this row directly: money moved to something you own needs a destination")
		}
		if catFlow == "expense" && nwe > 0 {
			note = "refund " + note
		}
		setFlow = catFlow
	} else if flow != catFlow {
		return bad("the ledger shows this row was %s; %s is for %s", flow, value, catFlow)
	}
	err := s.write(r.Context(), setFlow != nil, func() error {
		_, err := s.db.Exec(`INSERT INTO row_overrides (key, category_id, flow_type, note, made_against_amount, made_against_description, updated_at)
		        VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (key) DO UPDATE SET category_id = excluded.category_id,
		        flow_type = coalesce(excluded.flow_type, row_overrides.flow_type), note = coalesce(row_overrides.note, excluded.note),
		        made_against_amount = excluded.made_against_amount, made_against_description = excluded.made_against_description,
		        updated_at = excluded.updated_at`, key, catID, setFlow, note, amount, desc, store.Now())
		if err != nil {
			return err
		}
		s.db.Exec(`UPDATE suggestions SET status = 'applied', detail = detail || ' · accepted' WHERE id = ?`, id)
		return store.Audit(s.db, "accept suggestion", key, value)
	})
	if err != nil {
		return err
	}
	writeJSON(w, map[string]bool{"ok": true})
	return nil
}

// ── checks, rebuild, import ───────────────────────────────────────────────────

func (s *Server) checks(w http.ResponseWriter, r *http.Request) error {
	res, err := s.checkResult(r.Context())
	if err != nil {
		return err
	}
	// The "How we know" page also draws the funnel (the road from statement to clean figure), built from this same run.
	writeJSON(w, struct {
		*checks.Result
		Funnel any `json:"funnel"`
	}{res, buildFunnel(r.Context(), s.db, res)})
	return nil
}

func (s *Server) rebuildNow(w http.ResponseWriter, r *http.Request) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum, err := derive.Rebuild(r.Context(), s.db)
	if err != nil {
		return err
	}
	writeJSON(w, sum)
	return nil
}

func (s *Server) importFiles(w http.ResponseWriter, r *http.Request) error {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		return bad("upload: %v", err)
	}
	dir, err := os.MkdirTemp("", "kwgn-ledger-upload-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	var paths []string
	for _, fh := range r.MultipartForm.File["files"] {
		name := filepath.Base(fh.Filename)
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".pdf" && ext != ".csv" {
			return bad("%s: only PDF and CSV statements", name)
		}
		src, err := fh.Open()
		if err != nil {
			return err
		}
		p := filepath.Join(dir, name)
		dst, err := os.Create(p)
		if err != nil {
			src.Close()
			return err
		}
		_, err = io.Copy(dst, src)
		src.Close()
		dst.Close()
		if err != nil {
			return err
		}
		paths = append(paths, p)
	}
	if len(paths) == 0 {
		return bad("no files")
	}
	sort.Strings(paths)
	var rep *ledger.Report
	err = s.write(r.Context(), true, func() error {
		var err error
		rep, err = ledger.ImportPaths(r.Context(), s.db, paths)
		return err
	})
	if err != nil {
		return err
	}
	writeJSON(w, rep)
	return nil
}

func (s *Server) importTNG(w http.ResponseWriter, r *http.Request) error {
	var rep *ledger.Report
	err := s.write(r.Context(), true, func() error {
		var err error
		rep, err = ledger.ImportTNG(r.Context(), s.db, s.opt.TNGDir, s.db.Setting("tng_wallet_id", ""))
		return err
	})
	if err != nil {
		return bad("%v", err)
	}
	writeJSON(w, rep)
	return nil
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) error {
	type entry struct {
		At     string `json:"at"`
		Kind   string `json:"kind"`
		Action string `json:"action"`
		Target string `json:"target"`
		Detail string `json:"detail"`
	}
	rs, err := s.db.QueryContext(r.Context(), `SELECT at, 'you', action, target, detail FROM audit_log
	        UNION ALL SELECT at, 'ledger', action, '', detail FROM ledger_log
	        UNION ALL SELECT finished_at, 'rebuild', 'rebuild ' || engine_version, '', summary FROM derive_runs
	        ORDER BY 1 DESC LIMIT 300`)
	if err != nil {
		return err
	}
	defer rs.Close()
	out := []entry{}
	for rs.Next() {
		var e entry
		rs.Scan(&e.At, &e.Kind, &e.Action, &e.Target, &e.Detail)
		out = append(out, e)
	}
	writeJSON(w, out)
	return nil
}
