package web

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Row is one ledger row with its three layers.
type Row struct {
	// layer 1
	Key          string   `json:"key"`
	Date         string   `json:"date"`
	Account      string   `json:"account"`
	AccountName  string   `json:"account_name"`
	AccountType  string   `json:"account_type"`
	Type         string   `json:"type"`
	Amount       int64    `json:"amount"`
	NWE          int64    `json:"nwe"`
	Balance      *int64   `json:"balance"`
	Description  string   `json:"description"`
	Descriptions []string `json:"descriptions"`
	Statement    string   `json:"statement_date"`
	Printed      bool     `json:"printed"`
	OpCode       string   `json:"op_code,omitempty"`
	// layer 2
	Flow            string  `json:"flow_type"`
	Source          string  `json:"flow_source"`
	Basis           *string `json:"flow_basis"`
	Counterparty    *string `json:"counterparty"`
	CounterpartKey  *string `json:"counterpart_key"`
	RuleID          *int64  `json:"rule_id"`
	RuleName        *string `json:"rule_name"`
	Commitment      *string `json:"commitment"`
	CommitmentBasis *string `json:"commitment_basis"`
	PayeeKey        string  `json:"payee_key"`
	Rail            string  `json:"rail"`
	Memo            string  `json:"memo"`
	// layer 3
	Name             *string  `json:"display_name"`
	NameSource       *string  `json:"name_source"`
	CategoryID       *int64   `json:"category_id"`
	CategoryPath     *string  `json:"category_path"`
	CategorySource   *string  `json:"category_source"`
	CategoryConflict bool     `json:"category_conflict"`
	Labels           []string `json:"labels"`
	Note             *string  `json:"note"`
	HasOverride      bool     `json:"has_override"`
}

const rowSelect = `SELECT l.key, l.date, l.account_number, l.account_name, l.account_type, l.type, l.amount, l.nwe, l.balance,
	l.description, l.descriptions, l.statement_date, l.balance_basis = 'printed', l.op_code,
	coalesce(l.flow_type, 'unknown'), coalesce(l.flow_source, 'unknown'), l.flow_basis, l.counterparty, l.counterpart_key,
	l.rule_id, ru.name, l.commitment, l.commitment_basis, coalesce(l.payee_key, ''), coalesce(l.rail, ''), coalesce(l.memo, ''),
	l.display_name, l.name_source, l.category_id, c.path, l.category_source, coalesce(c.flow_type <> l.flow_type, 0),
	(SELECT json_group_array(label) FROM (SELECT label FROM row_labels WHERE key = l.key
	        UNION SELECT label FROM auto_labels WHERE key = l.key
	        UNION SELECT pl.label FROM payee_labels pl WHERE pl.payee_key = l.payee_key)),
	l.note, l.has_override
	FROM ledger_v l LEFT JOIN categories_v c ON c.id = l.category_id LEFT JOIN rules ru ON ru.id = l.rule_id`

func scanRow(sc interface{ Scan(...any) error }) (*Row, error) {
	r := &Row{}
	var descs, labels string
	var bal sql.NullInt64
	err := sc.Scan(&r.Key, &r.Date, &r.Account, &r.AccountName, &r.AccountType, &r.Type, &r.Amount, &r.NWE, &bal,
		&r.Description, &descs, &r.Statement, &r.Printed, &r.OpCode,
		&r.Flow, &r.Source, &r.Basis, &r.Counterparty, &r.CounterpartKey,
		&r.RuleID, &r.RuleName, &r.Commitment, &r.CommitmentBasis, &r.PayeeKey, &r.Rail, &r.Memo,
		&r.Name, &r.NameSource, &r.CategoryID, &r.CategoryPath, &r.CategorySource, &r.CategoryConflict,
		&labels, &r.Note, &r.HasOverride)
	if err != nil {
		return nil, err
	}
	if bal.Valid {
		r.Balance = &bal.Int64
	}
	json.Unmarshal([]byte(descs), &r.Descriptions)
	json.Unmarshal([]byte(labels), &r.Labels)
	if r.Labels == nil {
		r.Labels = []string{}
	}
	return r, nil
}

// filter builds the WHERE clause shared by the ledger list and its totals.
func filter(q map[string][]string) (string, []any) {
	get := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return strings.TrimSpace(v[0])
		}
		return ""
	}
	var where []string
	var args []any
	if v := get("q"); v != "" {
		where = append(where, `(l.description LIKE ? OR upper(coalesce(l.display_name, '')) LIKE ? OR l.payee_key LIKE ? OR l.key = ?)`)
		like := "%" + strings.ToUpper(v) + "%"
		args = append(args, like, like, like, v)
	}
	if v := get("account"); v != "" {
		where = append(where, `l.account_number = ?`)
		args = append(args, v)
	}
	if v := get("month"); v != "" {
		where = append(where, `substr(l.date, 1, 7) = ?`)
		args = append(args, v)
	}
	if v := get("from"); v != "" {
		where = append(where, `l.date >= ?`)
		args = append(args, v)
	}
	if v := get("to"); v != "" {
		where = append(where, `l.date <= ?`)
		args = append(args, v)
	}
	if v := get("type"); v != "" {
		where = append(where, `l.type = ?`)
		args = append(args, v)
	}
	for _, f := range []struct{ param, col string }{{"flow", "l.flow_type"}, {"source", "l.flow_source"}} {
		if v := get(f.param); v != "" {
			parts := strings.Split(v, ",")
			where = append(where, f.col+` IN (`+strings.TrimSuffix(strings.Repeat("?,", len(parts)), ",")+`)`)
			for _, p := range parts {
				args = append(args, p)
			}
		}
	}
	if v := get("payee"); v != "" {
		where = append(where, `l.payee_key = ?`)
		args = append(args, v)
	}
	if v := get("name"); v != "" {
		where = append(where, `l.display_name = ?`)
		args = append(args, v)
	}
	if v := get("counterparty"); v != "" {
		where = append(where, `l.counterparty = ?`)
		args = append(args, v)
	}
	// One standing payment, several (a bill made of two amount clusters), or "any" for every bill.
	if v := get("commitment"); v == "any" {
		where = append(where, `l.commitment IS NOT NULL`)
	} else if v != "" {
		parts := strings.Split(v, "|")
		where = append(where, `l.commitment IN (`+strings.TrimSuffix(strings.Repeat("?,", len(parts)), ",")+`)`)
		for _, p := range parts {
			args = append(args, p)
		}
	}
	if v := get("rule"); v != "" {
		where = append(where, `(l.rule_id = ? OR l.category_rule_id = ? OR l.name_rule_id = ?)`)
		args = append(args, v, v, v)
	}
	if v := get("category"); v != "" {
		if v == "none" {
			where = append(where, `l.category_id IS NULL`)
		} else {
			where = append(where, `l.category_id IN (SELECT d.id FROM categories_v d, categories_v p WHERE p.id = ?
			        AND (d.id = p.id OR d.path LIKE p.path || ' › %'))`)
			args = append(args, v)
		}
	}
	if v := get("label"); v != "" {
		where = append(where, `(EXISTS (SELECT 1 FROM row_labels x WHERE x.key = l.key AND x.label = ?)
		        OR EXISTS (SELECT 1 FROM auto_labels x WHERE x.key = l.key AND x.label = ?)
		        OR EXISTS (SELECT 1 FROM payee_labels x WHERE x.payee_key = l.payee_key AND x.label = ?))`)
		args = append(args, v, v, v)
	}
	switch get("need") {
	case "name":
		where = append(where, `l.display_name IS NULL`)
	case "category":
		where = append(where, store.SpendingWithoutCategory) // the same rows Review counts
	case "conflict":
		where = append(where, `l.category_id IN (SELECT id FROM categories_v c WHERE c.flow_type <> l.flow_type)`)
	case "override":
		where = append(where, `l.has_override`)
	}
	if len(where) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(where, " AND "), args
}

func (s *Server) ledger(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	where, args := filter(q)
	limit, _ := strconv.Atoi(q.Get("limit"))
	switch {
	case q.Get("all") == "1":
		// The spreadsheet holds every row in the browser (6,000 rows is about 5 MB of JSON, 400 KB gzipped).
		limit = 1_000_000
	case limit <= 0 || limit > 1000:
		limit = 200
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	order := "l.date DESC, l.account_number, l.sequence DESC"
	switch q.Get("sort") {
	case "date":
		order = "l.date, l.account_number, l.sequence"
	case "amount":
		order = "abs(l.amount) DESC, l.date DESC"
	}
	var total struct {
		Rows    int   `json:"rows"`
		NWE     int64 `json:"nwe"`
		Out     int64 `json:"out"`
		In      int64 `json:"in"`
		Unknown int   `json:"unknown"`
	}
	err := s.db.QueryRowContext(r.Context(), `SELECT count(*), coalesce(sum(l.nwe), 0),
	        coalesce(sum(CASE WHEN l.nwe < 0 THEN -l.nwe END), 0), coalesce(sum(CASE WHEN l.nwe > 0 THEN l.nwe END), 0),
	        coalesce(sum(l.flow_type = 'unknown'), 0) FROM ledger_v l`+where, args...).
		Scan(&total.Rows, &total.NWE, &total.Out, &total.In, &total.Unknown)
	if err != nil {
		return err
	}
	rs, err := s.db.QueryContext(r.Context(), rowSelect+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return err
	}
	defer rs.Close()
	rows := []*Row{}
	for rs.Next() {
		row, err := scanRow(rs)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	writeJSON(w, map[string]any{"rows": rows, "total": total, "limit": limit, "offset": offset})
	return rs.Err()
}

func (s *Server) getRow(r *http.Request, key string) (*Row, error) {
	row, err := scanRow(s.db.QueryRowContext(r.Context(), rowSelect+` WHERE l.key = ?`, key))
	if err == sql.ErrNoRows {
		return nil, notFound("row")
	}
	return row, err
}

func (s *Server) row(w http.ResponseWriter, r *http.Request) error {
	key := r.URL.Query().Get("key")
	row, err := s.getRow(r, key)
	if err != nil {
		return err
	}
	out := map[string]any{"row": row}
	if row.CounterpartKey != nil {
		if cp, err := s.getRow(r, *row.CounterpartKey); err == nil {
			out["counterpart"] = cp
		}
	}
	type sug struct {
		ID     int64  `json:"id"`
		Source string `json:"source"`
		Field  string `json:"field"`
		Value  string `json:"value"`
		Status string `json:"status"`
		Detail string `json:"detail"`
	}
	sugs := []sug{}
	rs, err := s.db.QueryContext(r.Context(), `SELECT id, source, field, value, status, detail FROM suggestions WHERE key = ? ORDER BY id`, key)
	if err != nil {
		return err
	}
	for rs.Next() {
		var x sug
		rs.Scan(&x.ID, &x.Source, &x.Field, &x.Value, &x.Status, &x.Detail)
		sugs = append(sugs, x)
	}
	rs.Close()
	out["suggestions"] = sugs
	var ov struct {
		Name, Flow, Destination, Note *string
		CategoryID                    *int64
		Stale                         bool
	}
	err = s.db.QueryRowContext(r.Context(), `SELECT o.display_name, o.flow_type, o.destination, o.note, o.category_id,
	        (o.made_against_amount <> l.amount OR o.made_against_description <> l.description)
	        FROM row_overrides o JOIN ledger_rows l ON l.key = o.key WHERE o.key = ?`, key).
		Scan(&ov.Name, &ov.Flow, &ov.Destination, &ov.Note, &ov.CategoryID, &ov.Stale)
	if err == nil {
		out["override"] = map[string]any{"display_name": ov.Name, "flow_type": ov.Flow, "destination": ov.Destination,
			"note": ov.Note, "category_id": ov.CategoryID, "stale": ov.Stale}
	}
	var rowLabels []string
	lr, _ := s.db.QueryContext(r.Context(), `SELECT label FROM row_labels WHERE key = ? ORDER BY label`, key)
	for lr != nil && lr.Next() {
		var l string
		lr.Scan(&l)
		rowLabels = append(rowLabels, l)
	}
	if lr != nil {
		lr.Close()
	}
	if rowLabels == nil {
		rowLabels = []string{}
	}
	out["row_labels"] = rowLabels
	writeJSON(w, out)
	return nil
}

// putRow records your decision on one row. Only the fields sent change; an
// empty string clears a field.
func (s *Server) putRow(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Key         string  `json:"key"`
		Name        *string `json:"display_name"`
		CategoryID  *int64  `json:"category_id"`
		Flow        *string `json:"flow_type"`
		Destination *string `json:"destination"`
		Note        *string `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		return bad("bad request: %v", err)
	}
	var amount int64
	var desc string
	if err := s.db.QueryRow(`SELECT amount, description FROM ledger_rows WHERE key = ?`, in.Key).Scan(&amount, &desc); err != nil {
		return notFound("row")
	}
	if in.Flow != nil && *in.Flow != "" {
		nwe := amount
		var acctType string
		s.db.QueryRow(`SELECT account_type FROM rows_v WHERE key = ?`, in.Key).Scan(&acctType)
		if acctType == "credit_card" {
			nwe = -amount
		}
		if *in.Flow == "income" && nwe < 0 {
			return bad("income raises what you have; this row lowers it")
		}
		if *in.Flow == "expense" && nwe > 0 {
			// Money coming back that reverses spending: a refund, and the basis says so.
			note := ""
			if in.Note != nil {
				note = *in.Note
			}
			if !strings.Contains(strings.ToLower(note), "refund") {
				note = strings.TrimSpace("refund " + note)
				in.Note = &note
			}
		}
		switch *in.Flow {
		case "expense", "income":
		case "internal", "debt_service":
			if in.Destination == nil || strings.TrimSpace(*in.Destination) == "" {
				return bad("say where the money went (e.g. pocket:TRIP, account:own-untracked, loan:car)")
			}
		default:
			return bad("unknown flow %q", *in.Flow)
		}
	}
	if in.CategoryID != nil && *in.CategoryID != 0 {
		var n int
		s.db.QueryRow(`SELECT count(*) FROM categories WHERE id = ?`, *in.CategoryID).Scan(&n)
		if n == 0 {
			return bad("no such category")
		}
	}
	rebuild := in.Flow != nil || in.Destination != nil
	err := s.write(r.Context(), rebuild, func() error {
		_, err := s.db.Exec(`INSERT INTO row_overrides (key, made_against_amount, made_against_description, updated_at)
		        VALUES (?, ?, ?, ?) ON CONFLICT (key) DO UPDATE SET made_against_amount = excluded.made_against_amount,
		        made_against_description = excluded.made_against_description, updated_at = excluded.updated_at`,
			in.Key, amount, desc, store.Now())
		if err != nil {
			return err
		}
		set := func(col string, v any) error {
			_, err := s.db.Exec(`UPDATE row_overrides SET `+col+` = ? WHERE key = ?`, v, in.Key)
			return err
		}
		nullable := func(p *string) any {
			if p == nil || strings.TrimSpace(*p) == "" {
				return nil
			}
			return strings.TrimSpace(*p)
		}
		if in.Name != nil {
			if err := set("display_name", nullable(in.Name)); err != nil {
				return err
			}
		}
		if in.CategoryID != nil {
			var v any
			if *in.CategoryID != 0 {
				v = *in.CategoryID
			}
			if err := set("category_id", v); err != nil {
				return err
			}
		}
		if in.Destination != nil {
			if err := set("destination", nullable(in.Destination)); err != nil {
				return err
			}
		}
		if in.Flow != nil {
			if err := set("flow_type", nullable(in.Flow)); err != nil {
				return err
			}
		}
		if in.Note != nil {
			if err := set("note", nullable(in.Note)); err != nil {
				return err
			}
		}
		// An override with nothing left in it is no override.
		s.db.Exec(`DELETE FROM row_overrides WHERE key = ? AND display_name IS NULL AND category_id IS NULL
		        AND flow_type IS NULL AND note IS NULL`, in.Key)
		b, _ := json.Marshal(in)
		return store.Audit(s.db, "decide row", in.Key, string(b))
	})
	if err != nil {
		if strings.Contains(err.Error(), "CHECK constraint") {
			return bad("money that moved to something you own, or paid a debt, must say where it went")
		}
		return err
	}
	row, err := s.getRow(r, in.Key)
	if err != nil {
		return err
	}
	writeJSON(w, row)
	return nil
}

func (s *Server) deleteRowOverride(w http.ResponseWriter, r *http.Request) error {
	key := r.URL.Query().Get("key")
	var hadFlow int
	s.db.QueryRow(`SELECT count(*) FROM row_overrides WHERE key = ? AND flow_type IS NOT NULL`, key).Scan(&hadFlow)
	err := s.write(r.Context(), hadFlow > 0, func() error {
		if _, err := s.db.Exec(`DELETE FROM row_overrides WHERE key = ?`, key); err != nil {
			return err
		}
		return store.Audit(s.db, "clear row decision", key, "")
	})
	if err != nil {
		return err
	}
	row, err := s.getRow(r, key)
	if err != nil {
		return err
	}
	writeJSON(w, row)
	return nil
}

func cleanLabels(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, l := range in {
		l = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "#")))
		l = strings.Join(strings.Fields(l), "-")
		if l != "" && !seen[l] && len(l) <= 40 {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

func (s *Server) putRowLabels(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Keys   []string `json:"keys"`
		Labels []string `json:"labels"`
		Mode   string   `json:"mode"` // set | add | remove
	}
	if err := readJSON(r, &in); err != nil {
		return bad("bad request: %v", err)
	}
	labels := cleanLabels(in.Labels)
	err := s.write(r.Context(), false, func() error {
		for _, k := range in.Keys {
			if in.Mode == "set" || in.Mode == "" {
				if _, err := s.db.Exec(`DELETE FROM row_labels WHERE key = ?`, k); err != nil {
					return err
				}
			}
			for _, l := range labels {
				q := `INSERT OR IGNORE INTO row_labels (key, label) VALUES (?, ?)`
				if in.Mode == "remove" {
					q = `DELETE FROM row_labels WHERE key = ? AND label = ?`
				}
				if _, err := s.db.Exec(q, k, l); err != nil {
					return err
				}
			}
		}
		return store.Audit(s.db, "label rows ("+in.Mode+")", strings.Join(in.Keys, ","), strings.Join(labels, ","))
	})
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"ok": true, "labels": labels})
	return nil
}
