package legacy

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/derive"
	"github.com/aqlanhadi/kwgn-ledger/internal/money"
	"github.com/aqlanhadi/kwgn-ledger/internal/rules"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// THE RULE FOR OLD TAGS: a tag may name a category; it may never decide what
// the money did. Reading tags as flow is what overstated spending by 89% in
// the web build, so:
//
//   - tag's category agrees with layer 2          -> applied (payee-level when the
//                                                    payee was tagged consistently)
//   - tag contradicts a flow layer 2 established -> flagged, not applied
//   - layer 2 has not established the flow       -> a suggestion for review
//   - the iOS app and the web app both tagged it  -> iOS (newer) wins; a clash is flagged
//
// Small inconsistencies inside one payee (the same shop tagged Dining once and
// Coffee four times) are corrected to the payee's usual category and listed.

type suggestion struct{ Key, Source, Field, Value, Status, Detail string }

type taggedRow struct {
	key, flow, source, payee, desc, account string
	amount                                  int64
	web                                     *tagMeaning
	webTag                                  string
	ios                                     string // category path from the iOS app
	cat                                     string // the category this import settles on
	catFrom                                 string
}

type catIndex struct {
	byPath map[string]int64
	flow   map[string]string // path -> root flow
	byName map[string]string // unique leaf name -> path
}

func loadCategories(ctx context.Context, db *store.DB) (*catIndex, error) {
	rs, err := db.QueryContext(ctx, `SELECT id, path, flow_type, name FROM categories_v`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	ci := &catIndex{byPath: map[string]int64{}, flow: map[string]string{}, byName: map[string]string{}}
	dup := map[string]bool{}
	for rs.Next() {
		var id int64
		var path, flow, name string
		rs.Scan(&id, &path, &flow, &name)
		path = strings.ReplaceAll(path, " › ", " > ")
		ci.byPath[path] = id
		ci.flow[path] = flow
		if _, seen := ci.byName[name]; seen {
			dup[name] = true
		}
		ci.byName[name] = path
	}
	for n := range dup {
		delete(ci.byName, n)
	}
	return ci, rs.Err()
}

// ImportTags imports legacy_tags.csv and ios.sqlite from dir. Layer 2 must be
// built first, because every tag is checked against it.
func ImportTags(ctx context.Context, db *store.DB, dir string, rep *Report) error {
	var done int
	db.QueryRow(`SELECT count(*) FROM suggestions WHERE source IN ('web-tag', 'ios')`).Scan(&done)
	if done > 0 {
		rep.add("old tags: already imported (%d suggestions on file); nothing done", done)
		return nil
	}
	var nRows, nDerived int
	db.QueryRow(`SELECT count(*) FROM ledger_rows`).Scan(&nRows)
	db.QueryRow(`SELECT count(*) FROM derived`).Scan(&nDerived)
	if nRows == 0 || nRows != nDerived {
		return fmt.Errorf("old tags are checked against layer 2: import and rebuild first")
	}
	ci, err := loadCategories(ctx, db)
	if err != nil {
		return err
	}

	rows := map[string]*taggedRow{}
	rs, err := db.QueryContext(ctx, `SELECT key, flow_type, flow_source, payee_key, description, account_number, amount FROM ledger_v`)
	if err != nil {
		return err
	}
	for rs.Next() {
		r := &taggedRow{}
		rs.Scan(&r.key, &r.flow, &r.source, &r.payee, &r.desc, &r.account, &r.amount)
		rows[r.key] = r
	}
	rs.Close()

	var changed []string
	if err := readWebTags(filepath.Join(dir, "legacy_tags.csv"), rows, &changed); err != nil {
		return err
	}
	iosRules, iosObs, err := readIOS(ctx, filepath.Join(dir, "ios.sqlite"), rows, ci, &changed)
	if err != nil {
		return err
	}

	sug := []suggestion{}
	add := func(r *taggedRow, source, field, value, status, detail string) {
		sug = append(sug, suggestion{Key: r.key, Source: source, Field: field, Value: value, Status: status, Detail: detail})
	}

	// 1 · settle each row's human category against layer 2.
	agree := []*taggedRow{}
	flowClash := map[string][2]int64{} // "tag flow -> ledger flow" -> rows, sen
	for _, r := range sortedRows(rows) {
		if r.web == nil && r.ios == "" {
			continue
		}
		if r.ios != "" && r.web != nil && r.web.Category != "" && r.web.Category != r.ios {
			add(r, "web-tag", "category", r.web.Category, "flagged",
				fmt.Sprintf("the iOS app says %s; kept the iOS decision (newer)", r.ios))
		}
		cat, from := r.ios, "ios"
		if cat == "" && r.web != nil {
			cat, from = r.web.Category, "web-tag"
		}
		if cat == "" {
			// The tag names no purpose; it can only be compared on flow.
			if r.web != nil && r.web.Flow != "" && r.flow != "unknown" && r.web.Flow != r.flow {
				k := r.web.Flow + " → " + r.flow
				v := flowClash[k]
				flowClash[k] = [2]int64{v[0] + 1, v[1] + money.Abs(r.amount)}
				add(r, "web-tag", "flow_type", r.web.Flow, "flagged",
					fmt.Sprintf("tag %q says %s; the ledger shows %s (%s)", r.webTag, r.web.Flow, r.flow, r.source))
			}
			continue
		}
		cflow := ci.flow[cat]
		switch {
		case r.flow == cflow:
			r.cat, r.catFrom = cat, from
			agree = append(agree, r)
		case r.flow == "unknown":
			add(r, from, "category", cat, "open",
				fmt.Sprintf("says this was %s (%s); the ledger has not established that, so it is not counted until you accept it", cflow, cat))
		default:
			k := cflow + " → " + r.flow
			v := flowClash[k]
			flowClash[k] = [2]int64{v[0] + 1, v[1] + money.Abs(r.amount)}
			add(r, from, "category", cat, "flagged",
				fmt.Sprintf("%s is %s, but the ledger shows this row was %s (%s); not applied", cat, cflow, r.flow, r.source))
		}
	}

	// 2 · payee defaults where a payee was tagged consistently.
	byPayee := map[string][]*taggedRow{}
	for _, r := range agree {
		byPayee[r.payee] = append(byPayee[r.payee], r)
	}
	payeeCat := map[string]string{}
	payeeName := map[string]string{}
	var corrections []string
	for payee, rs := range byPayee {
		counts := map[string]int{}
		brandCounts := map[string]int{}
		webRows := 0
		for _, r := range rs {
			counts[r.cat]++
			if r.web != nil {
				webRows++
				if r.web.Brand != "" {
					brandCounts[r.web.Brand]++
				}
			}
		}
		if brand, bn := topOf(brandCounts); brand != "" && !genericPayee(payee) && bn*5 >= webRows*3 {
			payeeName[payee] = brand
		}
		if genericPayee(payee) {
			continue
		}
		// The usual category: first the root most of its rows agree on (60%),
		// then the most common category inside that root, preferring the more
		// specific one on a tie.
		roots := map[string]int{}
		for c, k := range counts {
			roots[rootOf(c)] += k
		}
		topRoot, rn := topOf(roots)
		if rn*5 < len(rs)*3 {
			continue // no clear usual category: every row keeps its own
		}
		top, tn := "", 0
		for c, k := range counts {
			if rootOf(c) != topRoot {
				continue
			}
			deeper := strings.Contains(c, " > ") && !strings.Contains(top, " > ")
			if k > tn || (k == tn && (deeper || (strings.Contains(c, " > ") == strings.Contains(top, " > ") && c < top))) {
				top, tn = c, k
			}
		}
		if fix, ok := semanticFix(payee, top); ok {
			corrections = append(corrections, fmt.Sprintf("%s: usual %s → %s (%s)", payee, top, fix.to, fix.why))
			top = fix.to
		}
		payeeCat[payee] = top
	}

	// 3 · what each row ends up with.
	overrides := map[string]string{}
	for _, r := range agree {
		usual, hasUsual := payeeCat[r.payee]
		src := r.catFrom
		switch {
		case hasUsual && usual == r.cat:
			add(r, src, "category", r.cat, "applied", "through the payee's usual category")
		case hasUsual && rootOf(usual) == rootOf(r.cat) && src == "web-tag":
			add(r, src, "category", r.cat, "corrected", fmt.Sprintf("small slip: corrected to the payee's usual %s", usual))
		case hasUsual:
			overrides[r.key] = r.cat
			status := "applied"
			detail := "kept on this row: differs from the payee's usual " + usual
			if src == "web-tag" {
				status = "flagged"
			}
			add(r, src, "category", r.cat, status, detail)
		default:
			overrides[r.key] = r.cat
			detail := "kept on this row"
			status := "applied"
			if genericPayee(r.payee) {
				detail = "kept on this row (the narration names no payee to hang it on)"
			} else if n := distinctCats(byPayee[r.payee]); n >= 3 {
				detail = "kept on this row: this payee is used for many purposes"
			} else if n == 2 {
				detail = "kept on this row: this payee was tagged two different ways"
				status = "flagged"
			}
			add(r, src, "category", r.cat, status, detail)
		}
	}

	// 4 · write.
	err = db.Tx(ctx, func(tx *sql.Tx) error {
		now := store.Now()
		for payee, cat := range payeeCat {
			if _, err := tx.Exec(`INSERT INTO payees (payee_key, category_id, updated_at) VALUES (?, ?, ?)
			        ON CONFLICT (payee_key) DO UPDATE SET category_id = excluded.category_id, updated_at = excluded.updated_at`,
				payee, ci.byPath[cat], now); err != nil {
				return err
			}
		}
		for payee, name := range payeeName {
			if _, err := tx.Exec(`INSERT INTO payees (payee_key, display_name, updated_at) VALUES (?, ?, ?)
			        ON CONFLICT (payee_key) DO UPDATE SET display_name = excluded.display_name, updated_at = excluded.updated_at`,
				payee, name, now); err != nil {
				return err
			}
		}
		for key, cat := range overrides {
			r := rows[key]
			if _, err := tx.Exec(`INSERT INTO row_overrides (key, category_id, note, made_against_amount, made_against_description, updated_at)
			        VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (key) DO UPDATE SET category_id = excluded.category_id, updated_at = excluded.updated_at`,
				key, ci.byPath[cat], "from your "+map[string]string{"ios": "iOS app", "web-tag": "web app"}[r.catFrom]+" tags", r.amount, r.desc, now); err != nil {
				return err
			}
		}
		for _, s := range sug {
			if _, err := tx.Exec(`INSERT INTO suggestions (key, source, field, value, status, detail) VALUES (?, ?, ?, ?, ?, ?)
			        ON CONFLICT (key, source, field) DO UPDATE SET value = excluded.value, status = excluded.status, detail = excluded.detail`,
				s.Key, s.Source, s.Field, s.Value, s.Status, s.Detail); err != nil {
				return err
			}
		}
		for i := range iosRules {
			if err := InsertRule(tx, &iosRules[i]); err != nil {
				return err
			}
		}
		return store.Audit(tx, "import old tags", "legacy", fmt.Sprintf("%d payee categories, %d names, %d row decisions, %d suggestions",
			len(payeeCat), len(payeeName), len(overrides), len(sug)))
	})
	if err != nil {
		return err
	}

	status := map[string]int{}
	for _, s := range sug {
		status[s.Source+" "+s.Status]++
	}
	rep.add("old tags: %d rows carried a web tag or an iOS category", countTagged(rows))
	rep.add("  payee categories set: %d   payee names set: %d   row decisions: %d   iOS rules: %d", len(payeeCat), len(payeeName), len(overrides), len(iosRules))
	keys := make([]string, 0, len(status))
	for k := range status {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		rep.add("  %-22s %5d", k, status[k])
	}
	if len(flowClash) > 0 {
		rep.add("  tags that contradict what the ledger proves (flagged, not applied):")
		ks := make([]string, 0, len(flowClash))
		for k := range flowClash {
			ks = append(ks, k)
		}
		sort.Slice(ks, func(i, j int) bool { return flowClash[ks[i]][1] > flowClash[ks[j]][1] })
		for _, k := range ks {
			rep.add("    tag says %-28s %5d rows  RM %s", k, flowClash[k][0], money.Format(flowClash[k][1]))
		}
	}
	if len(corrections) > 0 {
		sort.Strings(corrections)
		rep.add("  payee categories corrected by hand-written knowledge:")
		for _, c := range corrections {
			rep.add("    %s", c)
		}
	}
	if iosObs > 0 {
		rep.add("  iOS decisions on live notifications (no statement row): %d, not imported", iosObs)
	}
	if len(changed) > 0 {
		rep.add("  tags whose row no longer reads the same (skipped): %d", len(changed))
	}
	return nil
}

func countTagged(rows map[string]*taggedRow) int {
	n := 0
	for _, r := range rows {
		if r.web != nil || r.ios != "" {
			n++
		}
	}
	return n
}

func sortedRows(m map[string]*taggedRow) []*taggedRow {
	out := make([]*taggedRow, 0, len(m))
	for _, r := range m {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out
}

func topOf(m map[string]int) (string, int) {
	best, n := "", 0
	for k, v := range m {
		if v > n || (v == n && k < best) {
			best, n = k, v
		}
	}
	return best, n
}

func rootOf(path string) string {
	if i := strings.Index(path, " > "); i >= 0 {
		return path[:i]
	}
	return path
}

// genericPayee: keys that name no payee (nothing printed, or only the rail).
func genericPayee(k string) bool {
	// "AP KUALA LUMPUR MY": the card printed only a city after truncating the
	// merchant, so the key names a place, not a payee.
	if strings.HasPrefix(k, "AP ") {
		return true
	}
	switch k {
	case "?", "", "TRANSFER", "PAYMENT", "SALE DEBIT", "DUITNOW QR", "MAE QR":
		return true
	}
	return false
}

func readWebTags(path string, rows map[string]*taggedRow, changed *[]string) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	rd := csv.NewReader(f)
	head, err := rd.Read()
	if err != nil {
		return err
	}
	idx := map[string]int{}
	for i, h := range head {
		idx[h] = i
	}
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		key := rec[idx["account_number"]] + "|" + rec[idx["statement_date"]] + "|" + rec[idx["sequence"]]
		r, ok := rows[key]
		if !ok {
			*changed = append(*changed, key)
			continue
		}
		amt, err := money.Parse(rec[idx["amount"]])
		if err != nil || money.Abs(amt) != money.Abs(r.amount) {
			*changed = append(*changed, key)
			continue
		}
		m := meaningOf(rec[idx["tag"]])
		r.web, r.webTag = &m, rec[idx["tag"]]
	}
	return nil
}

func readIOS(ctx context.Context, path string, rows map[string]*taggedRow, ci *catIndex, changed *[]string) ([]rules.Rule, int, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, 0, nil
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return nil, 0, err
	}
	defer db.Close()
	pathOf := func(name string) string {
		if p, ok := ci.byName[name]; ok {
			return p
		}
		return ""
	}
	rs, err := db.QueryContext(ctx, `SELECT d.account_number, d.statement_date, d.sequence, d.amount, c.name
	        FROM category_decisions d JOIN category_decision_lines l ON l.decision_id = d.id
	        JOIN categories c ON c.id = l.category_id WHERE d.account_number IS NOT NULL`)
	if err != nil {
		return nil, 0, err
	}
	for rs.Next() {
		var acct, date, amount, name string
		var seq int
		rs.Scan(&acct, &date, &seq, &amount, &name)
		key := fmt.Sprintf("%s|%s|%d", acct, date, seq)
		r, ok := rows[key]
		amt, perr := money.Parse(amount)
		if !ok || perr != nil || money.Abs(amt) != money.Abs(r.amount) {
			*changed = append(*changed, key)
			continue
		}
		if p := pathOf(name); p != "" {
			r.ios = p
		}
	}
	rs.Close()
	var obs int
	db.QueryRowContext(ctx, `SELECT count(*) FROM category_decisions WHERE observation_id IS NOT NULL`).Scan(&obs)

	// The iOS app's category rules: merchant -> category. They become layer-3
	// rules on the payee key when that key exists here, else on the narration.
	payees := map[string]bool{}
	for _, r := range rows {
		payees[r.payee] = true
	}
	var out []rules.Rule
	rr, err := db.QueryContext(ctx, `SELECT r.merchant_key, coalesce(r.direction, ''), c.name FROM category_rules r
	        JOIN categories c ON c.id = r.category_id WHERE r.enabled = 1 AND r.deleted_at IS NULL ORDER BY r.id`)
	if err != nil {
		return nil, obs, err
	}
	defer rr.Close()
	seen := map[string]bool{}
	for rr.Next() {
		var mk, dir, name string
		rr.Scan(&mk, &dir, &name)
		p := pathOf(name)
		if p == "" || seen[mk] {
			continue
		}
		seen[mk] = true
		cond := rules.Condition{Field: "description", Op: "contains", Value: jsonString(mk)}
		if k := derive.MerchantKey(mk); payees[k] {
			cond = rules.Condition{Field: "payee", Op: "is", Value: jsonString(k)}
		}
		conds := []rules.Condition{cond}
		if dir == "out" {
			conds = append(conds, rules.Condition{Field: "type", Op: "is", Value: jsonString("debit")})
		} else if dir == "in" {
			conds = append(conds, rules.Condition{Field: "type", Op: "is", Value: jsonString("credit")})
		}
		r := rules.Rule{Name: "iOS: " + strings.TrimSpace(mk), Layer: 3, Priority: 100, Enabled: true, Origin: "ios",
			Rationale:  "Carried over from the iOS app, where you made it from one of your decisions.",
			Conditions: conds, Actions: rules.Actions{CategoryID: ci.byPath[p]}}
		if r.Validate() == nil {
			out = append(out, r)
		}
	}
	return out, obs, nil
}

func jsonString(s string) []byte {
	b := []byte{'"'}
	for _, c := range s {
		switch c {
		case '"', '\\':
			b = append(b, '\\', byte(c))
		default:
			b = append(b, string(c)...)
		}
	}
	return append(b, '"')
}

func distinctCats(rs []*taggedRow) int {
	seen := map[string]bool{}
	for _, r := range rs {
		seen[r.cat] = true
	}
	return len(seen)
}
