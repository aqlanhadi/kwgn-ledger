// Package parity compares this ledger, row by row, with an export of the
// Postgres ledger that kwgn-cli imported and classify.py classified. It is how
// the port is proven, and it is a development tool: nothing at runtime reads
// Postgres.
package parity

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/money"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Report of one comparison.
type Report struct {
	Reference, Ours int
	OnlyReference   []string
	OnlyOurs        []string
	Layer1Diffs     []string
	Layer2Diffs     map[string][]string // by field
	Equal           int
}

type ref struct {
	date, typ, amount, balance, desc                     string
	flow, source, basis, cp, cpk, commit, cbasis, policy string
}

// Compare reads layer12.csv (see README) and compares it with db.
func Compare(ctx context.Context, db *store.DB, csvPath string, onlyAccounts map[string]bool) (*Report, error) {
	f, err := os.Open(csvPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rd := csv.NewReader(f)
	if _, err := rd.Read(); err != nil {
		return nil, err
	}
	refs := map[string]ref{}
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		refs[rec[0]] = ref{date: rec[1], typ: rec[2], amount: rec[3], balance: rec[4], desc: rec[5],
			flow: rec[6], source: rec[7], basis: rec[8], cp: rec[9], cpk: rec[10], commit: rec[11], cbasis: rec[12], policy: rec[13]}
	}

	rs, err := db.QueryContext(ctx, `SELECT l.key, l.account_number, l.date, l.type, l.amount, l.balance, l.description,
	        coalesce(d.flow_type,''), coalesce(d.flow_source,''), coalesce(d.flow_basis,''), coalesce(d.counterparty,''),
	        coalesce(d.counterpart_key,''), coalesce(d.commitment,''), coalesce(d.commitment_basis,'')
	        FROM ledger_rows l LEFT JOIN derived d ON d.key = l.key`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	rep := &Report{Reference: len(refs), Layer2Diffs: map[string][]string{}}
	seen := map[string]bool{}
	for rs.Next() {
		var key, acct, date, typ, desc, flow, src, basis, cp, cpk, commit, cbasis string
		var amt int64
		var bal sql.NullInt64
		if err := rs.Scan(&key, &acct, &date, &typ, &amt, &bal, &desc, &flow, &src, &basis, &cp, &cpk, &commit, &cbasis); err != nil {
			return nil, err
		}
		if onlyAccounts != nil && !onlyAccounts[acct] {
			continue
		}
		rep.Ours++
		r, ok := refs[key]
		if !ok {
			rep.OnlyOurs = append(rep.OnlyOurs, key)
			continue
		}
		seen[key] = true
		ourBal := ""
		if bal.Valid {
			ourBal = money.Plain(bal.Int64)
		}
		var l1 []string
		if r.date != date {
			l1 = append(l1, "date "+r.date+"≠"+date)
		}
		if r.typ != typ {
			l1 = append(l1, "type")
		}
		if r.amount != money.Plain(amt) {
			l1 = append(l1, "amount "+r.amount+"≠"+money.Plain(amt))
		}
		if r.balance != ourBal {
			l1 = append(l1, "balance "+r.balance+"≠"+ourBal)
		}
		if r.desc != desc {
			l1 = append(l1, fmt.Sprintf("description %q≠%q", r.desc, desc))
		}
		if len(l1) > 0 {
			rep.Layer1Diffs = append(rep.Layer1Diffs, key+": "+strings.Join(l1, ", "))
		}
		// The reference names policies "policy: X" and its commitment basis
		// "policy"; here they are rules.
		refBasis := strings.Replace(r.basis, "policy: ", "rule: ", 1)
		refCbasis := r.cbasis
		if refCbasis == "policy" {
			refCbasis = "rule"
		}
		diff := func(field, want, got string) {
			if want != got {
				rep.Layer2Diffs[field] = append(rep.Layer2Diffs[field], fmt.Sprintf("%s  ref=%q ours=%q  [%s]", key, want, got, desc))
			}
		}
		n := 0
		for _, v := range rep.Layer2Diffs {
			n += len(v)
		}
		diff("flow_type", r.flow, flow)
		diff("flow_source", r.source, src)
		diff("flow_basis", refBasis, basis)
		diff("counterparty", r.cp, cp)
		diff("counterpart", r.cpk, cpk)
		diff("commitment", r.commit, commit)
		diff("commitment_basis", refCbasis, cbasis)
		m := 0
		for _, v := range rep.Layer2Diffs {
			m += len(v)
		}
		if m == n && len(l1) == 0 {
			rep.Equal++
		}
	}
	for k := range refs {
		if !seen[k] {
			rep.OnlyReference = append(rep.OnlyReference, k)
		}
	}
	sort.Strings(rep.OnlyReference)
	sort.Strings(rep.OnlyOurs)
	sort.Strings(rep.Layer1Diffs)
	for k := range rep.Layer2Diffs {
		sort.Strings(rep.Layer2Diffs[k])
	}
	return rep, rs.Err()
}

// Print writes a human summary, with at most max examples per difference.
func (r *Report) Print(w io.Writer, max int) bool {
	fmt.Fprintf(w, "reference rows %d, ours %d, identical on every layer-1 and layer-2 field: %d\n", r.Reference, r.Ours, r.Equal)
	ok := true
	show := func(title string, xs []string) {
		if len(xs) == 0 {
			return
		}
		ok = false
		fmt.Fprintf(w, "\n%s: %d\n", title, len(xs))
		for i, x := range xs {
			if i >= max {
				fmt.Fprintf(w, "  ... %d more\n", len(xs)-max)
				break
			}
			fmt.Fprintf(w, "  %s\n", x)
		}
	}
	show("only in the reference", r.OnlyReference)
	show("only here", r.OnlyOurs)
	show("layer-1 differences", r.Layer1Diffs)
	fields := make([]string, 0, len(r.Layer2Diffs))
	for k := range r.Layer2Diffs {
		fields = append(fields, k)
	}
	sort.Strings(fields)
	for _, k := range fields {
		show("layer-2 "+k+" differences", r.Layer2Diffs[k])
	}
	if ok {
		fmt.Fprintln(w, "PARITY: every row equal")
	}
	return ok
}
