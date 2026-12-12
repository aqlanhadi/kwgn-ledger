package web

import (
	"context"
	"net/http"

	"github.com/aqlanhadi/kwgn-ledger/internal/checks"
	"github.com/aqlanhadi/kwgn-ledger/internal/glance"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// The funnel at the top of Overview: the data's road from statement to clean figure, as five stages, each with how
// far it has got and its own share of the checks. Every number here is already published elsewhere (the overview
// counts, the coverage, the review queues, the figures), so it needs no check of its own; stageOf only regroups the
// check sections, and every section must belong to exactly one stage (funnel_test.go).

// stageOf maps a check section to the funnel stage it proves.
var stageOf = map[int]string{
	11: "extracted", 12: "extracted", // nothing but an import touched a fact; the bank's site rows stay apart
	1: "adds_up", 2: "adds_up", 3: "adds_up", // the issuer's own arithmetic
	4: "explained", 5: "explained", 6: "explained", 8: "explained", 9: "explained", // the reading
	10: "yours",   // your decisions still point at real rows, never contradict a fact
	7:  "figures", // what the screens draw ties back to the rows
}

type stageChecks struct {
	Passed int `json:"passed"`
	Failed int `json:"failed"`
	Warned int `json:"warned"`
}

type funnel struct {
	Rows       int `json:"rows"`
	Statements int `json:"statements"`
	Accounts   int `json:"accounts"`
	Waiting    int `json:"waiting"` // rows from the bank's site no statement covers yet
	Printed    int `json:"printed"` // statements with a printed balance
	Unprinted  int `json:"unprinted"`
	Unknown    int `json:"unknown"` // rows not yet explained
	Payees     int `json:"payees"`  // payees you spend with or earn from (store.SpentOrEarnedPayees)
	Named      int `json:"named"`
	SpendRows  int `json:"spend_rows"`
	SpendUncat int `json:"spend_uncat_rows"`
	// Spending in sen, net of refunds: all of it, and the part with no category.
	SpendSen      int64                  `json:"spend_sen"`
	SpendUncatSen int64                  `json:"spend_uncat_sen"`
	Checks        map[string]stageChecks `json:"checks"`
}

func buildFunnel(ctx context.Context, db *store.DB, res *checks.Result) funnel {
	var f funnel
	db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM ledger_rows), (SELECT count(*) FROM statements),
	        (SELECT count(*) FROM accounts),
	        (SELECT count(*) FROM pending_matches WHERE status IN ('waiting', 'held')),
	        (SELECT count(*) FROM statements WHERE balance_basis = 'printed'),
	        (SELECT count(*) FROM statements WHERE balance_basis <> 'printed'),
	        (SELECT count(*) FROM ledger_v WHERE flow_type = 'unknown'),
	        (SELECT count(*) FROM (`+store.SpentOrEarnedPayees+`)),
	        (SELECT count(*) FROM (`+store.SpentOrEarnedPayees+`) WHERE named = 1),
	        (SELECT count(*) FROM ledger_v WHERE flow_type = 'expense'),
	        (SELECT coalesce(sum(-nwe), 0) FROM ledger_v WHERE flow_type = 'expense')`).
		Scan(&f.Rows, &f.Statements, &f.Accounts, &f.Waiting, &f.Printed, &f.Unprinted, &f.Unknown,
			&f.Payees, &f.Named, &f.SpendRows, &f.SpendSen)
	// The same query as the review queue "Spending without a category", so the two always agree.
	db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(-nwe), 0) FROM ledger_v WHERE flow_type = 'expense'
	        AND (category_id IS NULL OR category_id IN (SELECT id FROM categories_v c WHERE c.flow_type <> 'expense'))`).
		Scan(&f.SpendUncat, &f.SpendUncatSen)
	f.Checks = map[string]stageChecks{}
	for _, c := range res.Checks {
		k := stageOf[c.Section]
		s := f.Checks[k]
		switch c.Status {
		case "PASS":
			s.Passed++
		case "FAIL":
			s.Failed++
		default:
			s.Warned++
		}
		f.Checks[k] = s
	}
	return f
}

// reviewCount is the number of to-do lists with anything in them: what the Review page calls "N need you".
func (s *Server) reviewCount(ctx context.Context) int {
	n := 0
	for _, q := range s.reviewQueues(ctx) {
		if q.Rows > 0 {
			n++
		}
	}
	return n
}

// status is what the app's frame shows on every page: whether the checks pass, how much waits for review, and when
// layer 2 was last rebuilt. The checks come from the shared run (checkcache.go).
func (s *Server) status(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	res, err := s.checkResult(ctx)
	if err != nil {
		return err
	}
	out := map[string]any{"passed": res.Passed, "failed": res.Failed, "warned": res.Warned}
	var waiting int
	var rebuilt string
	s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM pending_matches WHERE status IN ('waiting', 'held')),
	        coalesce((SELECT finished_at FROM derive_runs ORDER BY id DESC LIMIT 1), '')`).Scan(&waiting, &rebuilt)
	// The badge is the number of to-do lists with anything in them: what the Review page calls "N need you".
	out["review"] = s.reviewBadge(ctx)
	out["waiting"] = waiting
	out["rebuilt_at"] = rebuilt
	// The sidebar's "You have" and "You owe": the balances the bank last showed.
	if o, err := glance.ObservedNow(ctx, s.db); err == nil {
		out["balances"] = o
	}
	writeJSON(w, out)
	return nil
}
