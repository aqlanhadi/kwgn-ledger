package web

import (
	"net/http"
	"regexp"
	"sort"

	"github.com/aqlanhadi/kwgn-ledger/internal/flow"
	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
)

var monthRE = regexp.MustCompile(`^\d{4}-\d{2}$`)

// flowPicture: "Where it went" for the months [from, to] (default: the latest
// month with rows). The picture is checked before it is served; a picture that
// does not tie is refused, never drawn.
//
// The rows Maybank2u lists that no statement holds yet get a picture of their
// own, checked the same way, and "chart" draws the two together for the page's
// Sankey (the waiting share violet). "flow", its figures and books stay the
// statements' alone.
func (s *Server) flowPicture(w http.ResponseWriter, r *http.Request) error {
	rows, err := flow.Load(r.Context(), s.db)
	if err != nil {
		return err
	}
	var waiting []flow.Row
	if pv, err := provisional.Read(r.Context(), s.db); err == nil {
		if waiting, err = flow.FromWaiting(r.Context(), s.db, pv.Rows); err != nil {
			return err
		}
	}
	months := []string{}
	seen := map[string]bool{}
	for _, x := range append(append([]flow.Row{}, rows...), waiting...) {
		if m := x.Date[:7]; !seen[m] {
			seen[m] = true
			months = append(months, m)
		}
	}
	sort.Strings(months)
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" {
		// The latest month the statements cover (a month only the TnG feed has
		// reached so far would be a partial picture).
		var last string
		s.db.QueryRowContext(r.Context(), `SELECT coalesce(substr(max(statement_date), 1, 7), '') FROM statements WHERE balance_basis = 'printed'`).Scan(&last)
		if last == "" && len(months) > 0 {
			last = months[len(months)-1]
		}
		from = last
	}
	if to == "" {
		to = from
	}
	if !monthRE.MatchString(from) || !monthRE.MatchString(to) || from > to {
		return bad("from and to are months (YYYY-MM), from ≤ to")
	}
	f := flow.Build(rows, from, to)
	if p := f.Conservation(); len(p) > 0 {
		return bad("the picture for %s to %s does not tie to its rows (%s); run kwgn-ledger check", from, to, p[0])
	}
	stmts, err := flow.LoadStatements(r.Context(), s.db)
	if err != nil {
		return err
	}
	f.Owed = flow.OwedAt(rows, stmts, to)
	f.Books = flow.Books(rows, stmts, from, to)
	wait := flow.BuildLike(waiting, from, to, f)
	if p := wait.Conservation(); len(p) > 0 {
		return bad("the not-yet-confirmed picture for %s to %s does not tie to its rows (%s); run kwgn-ledger check", from, to, p[0])
	}
	chart := flow.Merge(f, wait)
	if p := chart.Ties(); len(p) > 0 {
		return bad("the picture for %s to %s does not tie (%s); run kwgn-ledger check", from, to, p[0])
	}
	writeJSON(w, map[string]any{"flow": f, "chart": chart, "waiting": wait.Figures, "months": months})
	return nil
}
