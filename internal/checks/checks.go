// Package checks proves every figure the ledger reports. Port of
// kwgn-accounting-poc/accounting_check.py, extended to layer 3.
//
// A check is TWO INDEPENDENT ROADS TO THE SAME NUMBER, computed from different
// columns or tables and asserted equal to the sen. Never "does this look
// reasonable".
//
// The sections are ordered by how bad a failure is:
//
//	1-3   THE BOOKS     the issuer's own arithmetic. A failure means layer 1 is
//	                    broken: investigate the import; never edit a fact.
//	4-6   THE READING   layer 2's coherence and the identity tying it back to the
//	                    bank. A failure means layer 2 is wrong: fix the rule or
//	                    the engine and rebuild.
//	7-9   THE FIGURES   totals, off-ledger buckets, and the honest size of unknown.
//	10    HUMAN         layer 3 agrees with layers 1-2 and still points at real rows.
//	11    IMMUTABILITY  nothing but an import changed a fact; layer 2 is current.
//	12    NOT ON A STATEMENT YET  rows from the bank's site stay apart, match the
//	                    statement rows they become, and add up to the balance
//	                    the site showed.
//
// Read-only: it never writes and never "fixes" a discrepancy.
package checks

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/bills"
	"github.com/aqlanhadi/kwgn-ledger/internal/cashflow"
	"github.com/aqlanhadi/kwgn-ledger/internal/cycles"
	"github.com/aqlanhadi/kwgn-ledger/internal/derive"
	"github.com/aqlanhadi/kwgn-ledger/internal/flow"
	"github.com/aqlanhadi/kwgn-ledger/internal/glance"
	"github.com/aqlanhadi/kwgn-ledger/internal/ledger"
	"github.com/aqlanhadi/kwgn-ledger/internal/money"
	"github.com/aqlanhadi/kwgn-ledger/internal/pending"
	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Check is one result.
type Check struct {
	Section int    `json:"section"`
	Title   string `json:"title"`
	Name    string `json:"name"`
	Status  string `json:"status"` // PASS | FAIL | WARN
	Detail  string `json:"detail"`
}

// Line is one row of a reported breakdown (amounts in sen).
type Line struct {
	Label string `json:"label"`
	Rows  int    `json:"rows"`
	Sen   int64  `json:"sen"`
}

// Result of a run.
type Result struct {
	RanAt    string           `json:"ran_at"`
	Took     string           `json:"took"`
	Ledger   map[string]int   `json:"ledger"`
	Checks   []Check          `json:"checks"`
	Passed   int              `json:"passed"`
	Failed   int              `json:"failed"`
	Warned   int              `json:"warned"`
	Identity []Line           `json:"identity"`
	Bank     int64            `json:"bank_movement"`
	Coverage []Line           `json:"coverage"`
	Buckets  []Line           `json:"buckets"`
	Figures  map[string]int64 `json:"figures"`
	Sections map[int]string   `json:"sections"`
	Notes    []string         `json:"notes"`
}

type runner struct {
	ctx     context.Context
	db      *store.DB
	res     *Result
	section int
	title   string
	err     error
}

func (r *runner) sec(n int, title string) {
	r.section, r.title = n, title
	r.res.Sections[n] = title
}

func (r *runner) emit(status, name, detail string) {
	r.res.Checks = append(r.res.Checks, Check{r.section, r.title, name, status, detail})
	switch status {
	case "PASS":
		r.res.Passed++
	case "FAIL":
		r.res.Failed++
	case "WARN":
		r.res.Warned++
	}
}

func (r *runner) is(name string, ok bool, detail string) {
	if ok {
		r.emit("PASS", name, detail)
	} else {
		r.emit("FAIL", name, detail)
	}
}

func (r *runner) warn(name string, ok bool, detail string) {
	if ok {
		r.emit("PASS", name, detail)
	} else {
		r.emit("WARN", name, detail)
	}
}

func (r *runner) eq(name, ll string, left int64, rl string, right int64) {
	if left == right {
		r.emit("PASS", name, fmt.Sprintf("%s = %s = %s", ll, rl, money.Format(left)))
	} else {
		r.emit("FAIL", name, fmt.Sprintf("%s %s vs %s %s (off by %s)", ll, money.Format(left), rl, money.Format(right), money.Format(left-right)))
	}
}

// n runs a query returning one integer (NULL = 0).
func (r *runner) n(q string, args ...any) int64 {
	var v sql.NullInt64
	if err := r.db.QueryRowContext(r.ctx, q, args...).Scan(&v); err != nil && r.err == nil {
		r.err = fmt.Errorf("%w\n%s", err, q)
	}
	return v.Int64
}

// zero asserts a count query returns 0.
func (r *runner) zero(name, q string, args ...any) {
	c := r.n(q, args...)
	r.is(name, c == 0, plural(c, "offending row"))
}

func plural(n int64, what string) string {
	if n == 0 {
		return ""
	}
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// Run every check.
func Run(ctx context.Context, db *store.DB) (*Result, error) {
	t0 := time.Now()
	res := &Result{RanAt: store.Now(), Figures: map[string]int64{}, Sections: map[int]string{}, Ledger: map[string]int{}}
	r := &runner{ctx: ctx, db: db, res: res}
	res.Ledger["rows"] = int(r.n(`SELECT count(*) FROM ledger_rows`))
	res.Ledger["statements"] = int(r.n(`SELECT count(*) FROM statements`))
	res.Ledger["accounts"] = int(r.n(`SELECT count(*) FROM accounts`))
	res.Ledger["derived"] = int(r.n(`SELECT count(*) FROM derived`))
	if res.Ledger["rows"] == 0 {
		res.Notes = append(res.Notes, "the ledger is empty: import statements first")
		return res, nil
	}

	r.books()
	r.signs()
	r.balances()
	r.classification()
	r.pairing()
	r.identity()
	r.figures()
	r.offLedger()
	r.coverage()
	r.human()
	r.immutability()
	r.pendingRows()
	res.Took = time.Since(t0).Round(time.Millisecond).String()
	return res, r.err
}

// ═══ 1. STATEMENT ARITHMETIC: does the issuer's own paperwork close? ═══
func (r *runner) books() {
	r.sec(1, "Statement arithmetic · the issuer's own books")
	printed := r.n(`SELECT count(*) FROM statements WHERE balance_basis = 'printed'`)
	r.zero("every printed statement: starting + debits + credits = ending",
		`SELECT count(*) FROM statements WHERE balance_basis = 'printed'
		 AND starting_balance + total_debit + total_credit <> ending_balance`)
	r.zero("every printed statement: nett = debits + credits",
		`SELECT count(*) FROM statements WHERE balance_basis = 'printed' AND nett <> total_debit + total_credit`)
	r.zero("printed ending balance = balance recalculated from the rows",
		`SELECT count(*) FROM statements WHERE balance_basis = 'printed' AND ending_balance IS NOT calculated_ending_balance`)
	r.zero("each printed statement's rows sum to its header nett",
		`SELECT count(*) FROM statements s WHERE balance_basis = 'printed'
		 AND coalesce((SELECT sum(amount) FROM ledger_rows t WHERE t.statement_id = s.id), 0) <> s.nett`)
	r.zero("header total_debit = sum of the debit rows",
		`SELECT count(*) FROM statements s WHERE balance_basis = 'printed'
		 AND coalesce((SELECT sum(amount) FROM ledger_rows t WHERE t.statement_id = s.id AND t.type = 'debit'), 0) <> s.total_debit`)
	r.zero("header total_credit = sum of the credit rows",
		`SELECT count(*) FROM statements s WHERE balance_basis = 'printed'
		 AND coalesce((SELECT sum(amount) FROM ledger_rows t WHERE t.statement_id = s.id AND t.type = 'credit'), 0) <> s.total_credit`)
	r.zero("no statement is empty of rows",
		`SELECT count(*) FROM statements s WHERE NOT EXISTS (SELECT 1 FROM ledger_rows t WHERE t.statement_id = s.id)`)
	r.zero("statement chain is continuous (previous ending = next starting)",
		`SELECT count(*) FROM (SELECT starting_balance, lag(ending_balance) OVER (PARTITION BY account_number ORDER BY statement_date) AS prev
		 FROM statements WHERE balance_basis = 'printed') WHERE prev IS NOT NULL AND prev <> starting_balance`)
	r.zero("per-row running balance matches the balance column",
		`SELECT count(*) FROM (SELECT t.balance, s.starting_balance + sum(t.amount) OVER (PARTITION BY t.statement_id ORDER BY t.sequence
		 ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW) AS expected FROM ledger_rows t JOIN statements s ON s.id = t.statement_id
		 WHERE s.balance_basis = 'printed') WHERE balance IS NOT expected`)
	np := r.n(`SELECT count(*) FROM statements WHERE balance_basis = 'not_printed'`)
	if np > 0 {
		r.res.Notes = append(r.res.Notes, fmt.Sprintf("%d Touch 'n Go months have no printed balance, so their rows can't be proven complete (sections 1-3 skip them)", np))
	}
	r.is("statements counted", printed+np == int64(r.res.Ledger["statements"]), fmt.Sprintf("%d printed, %d not printed", printed, np))
}

// ═══ 2. SIGN CONVENTIONS ═══
func (r *runner) signs() {
	r.sec(2, "Sign conventions · the books")
	r.zero("cash and e-wallet debits are negative, credits positive",
		`SELECT count(*) FROM rows_v WHERE account_type IN ('cash', 'ewallet')
		 AND ((type = 'debit' AND amount > 0) OR (type = 'credit' AND amount < 0))`)
	r.zero("card debits are positive, card credits negative",
		`SELECT count(*) FROM rows_v WHERE account_type = 'credit_card'
		 AND ((type = 'debit' AND amount < 0) OR (type = 'credit' AND amount > 0))`)
	r.zero("no row has a zero amount", `SELECT count(*) FROM ledger_rows WHERE amount = 0`)
}

// bank movement per account, net-worth signed, over printed statements.
const bankMovementSQL = `SELECT coalesce(sum(CASE WHEN a.account_type = 'credit_card' THEN -(closed - opened) ELSE closed - opened END), 0)
	FROM (SELECT account_number,
	             (SELECT starting_balance FROM statements s2 WHERE s2.account_number = s.account_number AND balance_basis = 'printed' ORDER BY statement_date LIMIT 1) AS opened,
	             (SELECT ending_balance FROM statements s2 WHERE s2.account_number = s.account_number AND balance_basis = 'printed' ORDER BY statement_date DESC LIMIT 1) AS closed
	      FROM statements s WHERE balance_basis = 'printed' GROUP BY account_number) z
	JOIN accounts a ON a.account_number = z.account_number`

// ═══ 3. BALANCES AND NET WORTH ═══
func (r *runner) balances() {
	r.sec(3, "Balances and net worth · the books")
	r.zero("per account: sum of every row = closing − opening",
		`SELECT count(*) FROM (SELECT s.account_number,
		   (SELECT starting_balance FROM statements x WHERE x.account_number = s.account_number ORDER BY statement_date LIMIT 1) AS opened,
		   (SELECT ending_balance FROM statements x WHERE x.account_number = s.account_number ORDER BY statement_date DESC LIMIT 1) AS closed,
		   (SELECT sum(amount) FROM ledger_rows t WHERE t.account_number = s.account_number) AS moved
		 FROM statements s WHERE s.balance_basis = 'printed' GROUP BY s.account_number) WHERE closed - opened <> moved`)
	r.res.Figures["assets"] = r.n(`SELECT coalesce(sum(e), 0) FROM (SELECT (SELECT ending_balance FROM statements x WHERE x.account_number = a.account_number
		ORDER BY statement_date DESC LIMIT 1) AS e FROM accounts a WHERE a.account_type = 'cash')`)
	r.res.Figures["card_debt"] = r.n(`SELECT coalesce(sum(e), 0) FROM (SELECT (SELECT ending_balance FROM statements x WHERE x.account_number = a.account_number
		ORDER BY statement_date DESC LIMIT 1) AS e FROM accounts a WHERE a.account_type = 'credit_card')`)
	bank := r.n(bankMovementSQL)
	rows := r.n(`SELECT coalesce(sum(nwe), 0) FROM rows_v WHERE balance_basis = 'printed'`)
	r.eq("net-worth movement agrees between rows and statements", "from rows", rows, "from statements", bank)
}

// ═══ 4. CLASSIFICATION COHERENCE ═══
func (r *runner) classification() {
	r.sec(4, "Classification coherence · the reading")
	r.zero("every ledger row has a layer-2 reading (rebuild after import)",
		`SELECT count(*) FROM ledger_rows l WHERE NOT EXISTS (SELECT 1 FROM derived d WHERE d.key = l.key)`)
	r.zero("a row is classified WITH a basis, or unknown with none",
		`SELECT count(*) FROM derived WHERE (flow_type = 'unknown') <> (flow_source = 'unknown')
		 OR (flow_source <> 'unknown' AND flow_basis IS NULL)`)
	r.zero("every card debit is an expense, except a reload of your own TnG wallet",
		`SELECT count(*) FROM ledger_v WHERE account_type = 'credit_card' AND type = 'debit' AND flow_type <> 'expense'
		 AND flow_basis NOT IN ('card reload of own wallet', 'paired card<->wallet') AND flow_source <> 'manual'`)
	r.zero("income raises net worth; expense lowers it (a refund is an expense credit and says so)",
		`SELECT count(*) FROM ledger_v WHERE (flow_type = 'income' AND nwe < 0)
		 OR (flow_type = 'expense' AND nwe > 0 AND flow_basis NOT LIKE '%reversal%' AND flow_basis NOT LIKE '%refund%')`)
	r.zero("every paired row names its counterpart", `SELECT count(*) FROM derived WHERE flow_source = 'paired' AND counterpart_key IS NULL`)
	r.zero("every unpaired internal/debt movement names a destination",
		`SELECT count(*) FROM derived WHERE flow_type IN ('internal', 'debt_service') AND flow_source <> 'paired' AND counterparty IS NULL`)
	ruleRows := r.n(`SELECT count(*) FROM derived WHERE flow_source = 'rule'`)
	r.is("every rule verdict names its rule", r.n(`SELECT count(*) FROM derived d WHERE flow_source = 'rule'
		AND (rule_id IS NULL OR substr(coalesce(flow_basis, ''), 1, 6) <> 'rule: '
		     OR NOT EXISTS (SELECT 1 FROM rules x WHERE x.id = d.rule_id AND x.layer = 2))`) == 0, fmt.Sprintf("%d rule rows", ruleRows))
	r.zero("no rule overrides a fact", `SELECT count(*) FROM derived WHERE rule_id IS NOT NULL AND flow_source <> 'rule'`)
	r.zero("every rule-claimed neutral movement names a destination",
		`SELECT count(*) FROM derived WHERE rule_id IS NOT NULL AND flow_type IN ('internal', 'debt_service') AND counterparty IS NULL`)

	// 4b · the merchant key
	r.zero("every expense row carries a merchant: counterparty",
		`SELECT count(*) FROM derived WHERE flow_type = 'expense' AND (counterparty IS NULL OR substr(counterparty, 1, 9) <> 'merchant:')`)
	r.zero("no non-expense row carries a merchant: counterparty",
		`SELECT count(*) FROM derived WHERE flow_type <> 'expense' AND substr(counterparty, 1, 9) = 'merchant:'`)
	rs, err := r.db.QueryContext(r.ctx, `SELECT DISTINCT descriptions, description FROM ledger_v WHERE flow_type = 'expense'`)
	if err == nil {
		slots, unstable := 0, ""
		for rs.Next() {
			var descs, desc string
			rs.Scan(&descs, &desc)
			slot := derive.SlotOf(descs, desc)
			slots++
			if k := derive.MerchantKey(slot); derive.MerchantKey(k) != k && unstable == "" {
				unstable = slot
			}
		}
		rs.Close()
		r.is("the merchant key is idempotent over every live slot", unstable == "", fmt.Sprintf("%d slots%s", slots, ifs(unstable != "", ", first "+unstable)))
	}

	// 4c · commitments
	r.zero("a commitment sits only on an expense or debt_service row",
		`SELECT count(*) FROM derived WHERE commitment IS NOT NULL AND flow_type NOT IN ('expense', 'debt_service')`)
	r.zero("every commitment carries a basis", `SELECT count(*) FROM derived WHERE commitment IS NOT NULL AND commitment_basis IS NULL`)
	r.cadenceTolerance()
	r.zero("no cadence bill averages more than 1.5 rows a month",
		`SELECT count(*) FROM (SELECT commitment, count(*) AS n, count(DISTINCT substr(date, 1, 7)) AS m FROM ledger_v
		 WHERE substr(commitment, 1, 10) = 'recurring:' GROUP BY commitment) WHERE 2 * n > 3 * m`)
	r.installments()
}

var clusterRE = regexp.MustCompile(`cluster (\d+\.\d+) ±(\d+)%`)

func (r *runner) cadenceTolerance() {
	rs, err := r.db.QueryContext(r.ctx, `SELECT commitment, commitment_basis, abs(amount) FROM ledger_v WHERE substr(commitment, 1, 10) = 'recurring:'`)
	if err != nil {
		r.err = err
		return
	}
	defer rs.Close()
	n, off := 0, ""
	for rs.Next() {
		var c, basis string
		var amt int64
		rs.Scan(&c, &basis, &amt)
		n++
		inside := false
		for _, m := range clusterRE.FindAllStringSubmatch(basis, -1) {
			med, _ := money.Parse(m[1])
			tol, _ := strconv.Atoi(m[2])
			d := amt - med
			if d < 0 {
				d = -d
			}
			if med > 0 && d*100 <= int64(tol)*med {
				inside = true
			}
		}
		if !inside && off == "" {
			off = c + " " + money.Plain(amt)
		}
	}
	r.is("every cadence-claimed row sits inside a cluster its basis names", off == "", fmt.Sprintf("%d rows%s", n, ifs(off != "", ", first "+off)))
}

var sliceRE = regexp.MustCompile(`:(\d{1,3})/(\d{1,3})`)

func (r *runner) installments() {
	rs, err := r.db.QueryContext(r.ctx, `SELECT commitment, description FROM ledger_v WHERE substr(commitment, 1, 17) = 'card-installment:' ORDER BY date, key`)
	if err != nil {
		r.err = err
		return
	}
	defer rs.Close()
	type plan struct {
		slices []int
		terms  map[int]bool
	}
	plans := map[string]*plan{}
	for rs.Next() {
		var c, d string
		rs.Scan(&c, &d)
		m := sliceRE.FindStringSubmatch(d)
		if m == nil {
			continue
		}
		p := plans[c]
		if p == nil {
			p = &plan{terms: map[int]bool{}}
			plans[c] = p
		}
		s, _ := strconv.Atoi(m[1])
		t, _ := strconv.Atoi(m[2])
		p.slices = append(p.slices, s)
		p.terms[t] = true
	}
	bad := ""
	for c, p := range plans {
		seen := map[int]bool{}
		ok := len(p.terms) == 1 && sort.IntsAreSorted(p.slices)
		for t := range p.terms {
			for _, s := range p.slices {
				ok = ok && !seen[s] && s <= t
				seen[s] = true
			}
		}
		if !ok && bad == "" {
			bad = c
		}
	}
	r.is("instalment slices form a subsequence of 1..term, one term per plan", bad == "", fmt.Sprintf("%d plans%s", len(plans), ifs(bad != "", ", first "+bad)))
}

// ═══ 5. PAIRING ═══
func (r *runner) pairing() {
	r.sec(5, "Pairing integrity · the reading")
	n := r.n(`SELECT count(*) FROM derived WHERE flow_source = 'paired'`)
	r.zero("every counterpart exists",
		`SELECT count(*) FROM derived d WHERE counterpart_key IS NOT NULL AND NOT EXISTS (SELECT 1 FROM ledger_rows x WHERE x.key = d.counterpart_key)`)
	r.zero("pairing is symmetric (a↔b, never a→b→c)",
		`SELECT count(*) FROM derived a JOIN derived b ON b.key = a.counterpart_key WHERE a.flow_source = 'paired' AND b.counterpart_key IS NOT a.key`)
	r.zero("both legs of a pair agree on what it was",
		`SELECT count(*) FROM derived a JOIN derived b ON b.key = a.counterpart_key WHERE a.flow_type <> b.flow_type`)
	c := r.n(`SELECT count(*) FROM ledger_v a JOIN rows_v b ON b.key = a.counterpart_key WHERE a.nwe + b.nwe <> 0`)
	revs := r.n(`SELECT count(*) FROM derived WHERE flow_source <> 'paired' AND counterpart_key IS NOT NULL`)
	r.is("each matched pair, and each reversal with its payment, cancels to zero", c == 0,
		fmt.Sprintf("%d pairs, %d reversals%s", n/2, revs, ifs(c > 0, fmt.Sprintf(", %d do not", c))))
	// A reversal points one way, at the payment it returns. Read that payment
	// back from layer 1: same account, a debit, dated on or up to a week
	// before, and the reversal's own narration says REV.
	r.zero("every reversal returns a debit on its own account from the week before",
		`SELECT count(*) FROM derived d JOIN ledger_rows a ON a.key = d.key JOIN ledger_rows b ON b.key = d.counterpart_key
		 WHERE d.flow_source <> 'paired' AND (a.account_number <> b.account_number OR a.type <> 'credit' OR b.type <> 'debit'
		   OR julianday(a.date) - julianday(b.date) NOT BETWEEN 0 AND 7 OR a.description NOT LIKE '% A/C REV%')`)
	r.eq("all paired legs together net to zero", "paired legs", r.n(`SELECT coalesce(sum(nwe), 0) FROM ledger_v WHERE flow_source = 'paired'`), "zero", 0)
	r.is("paired leg count is even", n%2 == 0, fmt.Sprintf("%d legs", n))
}

// ═══ 6. THE IDENTITY ═══
func (r *runner) identity() {
	r.sec(6, "The identity · does the reading add back up to the bank?")
	labels := []struct{ key, label string }{
		{"income", "earned (income)"}, {"expense", "spent (expense)"}, {"internal", "moved to things you own"},
		{"debt_service", "paid down debt"}, {"unknown", "not yet established"},
	}
	var total int64
	for _, l := range labels {
		sen := r.n(`SELECT coalesce(sum(nwe), 0) FROM ledger_v WHERE balance_basis = 'printed' AND flow_type = ?`, l.key)
		rows := r.n(`SELECT count(*) FROM ledger_v WHERE balance_basis = 'printed' AND flow_type = ?`, l.key)
		r.res.Identity = append(r.res.Identity, Line{l.label, int(rows), sen})
		total += sen
	}
	bank := r.n(bankMovementSQL)
	r.res.Bank = bank
	r.eq("earned − spent − moved + debt paid ± unknown = the bank's own movement", "classified", total, "statements", bank)
	r.zero("every row's flow is one of the five (none fall outside the partition)",
		`SELECT count(*) FROM derived WHERE flow_type NOT IN ('income', 'expense', 'internal', 'debt_service', 'unknown')`)
	months := r.n(`SELECT count(DISTINCT substr(statement_date, 1, 7)) FROM statements WHERE balance_basis = 'printed'`)
	r.zero(fmt.Sprintf("Δ balances per statement month = that month's classified flows (%d months)", months),
		`WITH bal AS (SELECT substr(s.statement_date, 1, 7) AS mo, sum(CASE WHEN a.account_type = 'credit_card'
		     THEN -(s.ending_balance - s.starting_balance) ELSE s.ending_balance - s.starting_balance END) AS d
		   FROM statements s JOIN accounts a ON a.account_number = s.account_number WHERE s.balance_basis = 'printed' GROUP BY 1),
		 flows AS (SELECT substr(statement_date, 1, 7) AS mo, sum(nwe) AS f FROM ledger_v WHERE balance_basis = 'printed' GROUP BY 1)
		 SELECT count(*) FROM bal JOIN flows USING (mo) WHERE d <> f`)
	// Rows' own net, over every row with no filter, less the identity's net above is exactly what the rows with no
	// printed balance moved (Touch 'n Go): the first road is the whole ledger less the bank's movement, the second is
	// those rows added up on their own. Rows says so under its net.
	allNet := r.n(`SELECT coalesce(sum(nwe), 0) FROM ledger_v`)
	unprinted := r.n(`SELECT coalesce(sum(nwe), 0) FROM ledger_v WHERE balance_basis = 'not_printed'`)
	r.res.Figures["rows_net"], r.res.Figures["unproven_net"] = allNet, unprinted
	r.eq("Rows' net with no filter, less the identity's net, is what the rows with no printed balance moved", "all rows − identity", allNet-bank, "unproven rows", unprinted)
	// The not-printed holdings: rows are the only evidence of their movement.
	np := r.n(`SELECT count(*) FROM ledger_v WHERE balance_basis = 'not_printed'`)
	if np > 0 {
		var parts int64
		for _, l := range labels {
			parts += r.n(`SELECT coalesce(sum(nwe), 0) FROM ledger_v WHERE balance_basis = 'not_printed' AND flow_type = ?`, l.key)
		}
		moved := r.n(`SELECT coalesce(sum(nwe), 0) FROM rows_v WHERE balance_basis = 'not_printed'`)
		r.eq("e-wallet rows (no printed balance) partition into the five flows", "partitioned", parts, "rows", moved)
		r.res.Notes = append(r.res.Notes, fmt.Sprintf("Touch 'n Go: %d rows, net %s, counted but not proven (no balance from Touch 'n Go)",
			np, money.Format(moved)))
	}
}

// ═══ 7. PUBLISHED FIGURES, and the layer-3 partitions ═══
func (r *runner) figures() {
	r.sec(7, "Figures · what the screens draw")
	gross := r.n(`SELECT coalesce(sum(abs(amount)), 0) FROM ledger_v WHERE type = 'debit' AND flow_type = 'expense'`)
	refunds := r.n(`SELECT coalesce(sum(abs(amount)), 0) FROM ledger_v WHERE type = 'credit' AND flow_type = 'expense'`)
	income := r.n(`SELECT coalesce(sum(abs(amount)), 0) FROM ledger_v WHERE type = 'credit' AND flow_type = 'income'`)
	r.res.Figures["spending_gross"], r.res.Figures["refunds"], r.res.Figures["income"] = gross, refunds, income
	r.is("refunds do not exceed the spending they reverse", gross-refunds >= 0,
		fmt.Sprintf("gross %s − refunds %s = %s", money.Format(gross), money.Format(refunds), money.Format(gross-refunds)))
	totDebit := r.n(`SELECT coalesce(sum(abs(total_debit)), 0) FROM statements WHERE balance_basis = 'printed'`)
	totCredit := r.n(`SELECT coalesce(sum(abs(total_credit)), 0) FROM statements WHERE balance_basis = 'printed'`)
	grossPrinted := r.n(`SELECT coalesce(sum(abs(amount)), 0) FROM ledger_v WHERE type = 'debit' AND flow_type = 'expense' AND balance_basis = 'printed'`)
	incomePrinted := r.n(`SELECT coalesce(sum(abs(amount)), 0) FROM ledger_v WHERE type = 'credit' AND flow_type = 'income' AND balance_basis = 'printed'`)
	r.is("classified spending fits inside the bank's total debits", grossPrinted <= totDebit, money.Format(grossPrinted)+" of "+money.Format(totDebit))
	r.is("classified income fits inside the bank's total credits", incomePrinted <= totCredit, money.Format(incomePrinted)+" of "+money.Format(totCredit))
	r.eq("daily spending sums to total spending", "sum of days",
		r.n(`SELECT coalesce(sum(d), 0) FROM (SELECT sum(abs(amount)) AS d FROM ledger_v WHERE type = 'debit' AND flow_type = 'expense' GROUP BY date)`), "one-shot", gross)
	r.eq("monthly income sums to total income", "sum of months",
		r.n(`SELECT coalesce(sum(m), 0) FROM (SELECT sum(abs(amount)) AS m FROM ledger_v WHERE type = 'credit' AND flow_type = 'income' GROUP BY substr(date, 1, 7))`), "one-shot", income)

	// Layer 3: the category and payee breakdowns partition the same totals.
	// Spending by category counts expense rows only, so a category can never
	// pull a transfer into spending; the uncategorised remainder is drawn.
	net := r.n(`SELECT coalesce(sum(-nwe), 0) FROM ledger_v WHERE flow_type = 'expense'`)
	r.res.Figures["spending_net"] = net
	r.eq("spending by category (incl. uncategorised) sums to net spending", "categories",
		r.n(`SELECT coalesce(sum(t), 0) FROM (SELECT sum(-nwe) AS t FROM ledger_v WHERE flow_type = 'expense' GROUP BY coalesce(category_id, 0))`), "net spending", net)
	r.eq("spending by payee sums to net spending", "payees",
		r.n(`SELECT coalesce(sum(t), 0) FROM (SELECT sum(-nwe) AS t FROM ledger_v WHERE flow_type = 'expense' GROUP BY payee_key)`), "net spending", net)
	// "Payees without a name" counts payees you spend with or earn from. The second road is the tables themselves, with
	// no view and no name: every spent or earned row's amount, from `derived` and `ledger_rows`. Named plus unnamed
	// (the shared query, which reads `ledger_v`) plus the rows with no payee at all must come to it.
	r.eq("named plus unnamed payees sum to the spent and earned money of rows with a payee", "named + unnamed + no payee",
		r.n(`SELECT coalesce(sum(sen), 0) FROM (`+store.SpentOrEarnedPayees+`) WHERE named = 1`)+
			r.n(`SELECT coalesce(sum(sen), 0) FROM (`+store.UnnamedPayees+`)`)+
			r.n(`SELECT coalesce(sum(abs(l.amount)), 0) FROM derived d JOIN ledger_rows l ON l.key = d.key WHERE d.payee_key = '?' AND d.flow_type IN ('expense', 'income')`),
		"spent + earned", r.n(`SELECT coalesce(sum(abs(l.amount)), 0) FROM derived d JOIN ledger_rows l ON l.key = d.key WHERE d.flow_type IN ('expense', 'income')`))
	inc := r.n(`SELECT coalesce(sum(nwe), 0) FROM ledger_v WHERE flow_type = 'income'`)
	r.eq("income by category (incl. uncategorised) sums to income", "categories",
		r.n(`SELECT coalesce(sum(t), 0) FROM (SELECT sum(nwe) AS t FROM ledger_v WHERE flow_type = 'income' GROUP BY coalesce(category_id, 0))`), "income", inc)
	r.eq("every month's spending by category sums to that month's spending", "category×month",
		r.n(`SELECT coalesce(sum(t), 0) FROM (SELECT sum(-nwe) AS t FROM ledger_v WHERE flow_type = 'expense' GROUP BY substr(date, 1, 7), coalesce(category_id, 0))`), "net spending", net)
	// "Where it went": the flow picture of every month, and of all time, is a
	// partition of that period (internal/flow, ported from the app's S17).
	if rows, err := flow.Load(r.ctx, r.db); err != nil {
		r.err = err
	} else {
		months := map[string]bool{}
		for _, x := range rows {
			months[x.Date[:7]] = true
		}
		var bad []string
		for m := range months {
			if p := flow.Build(rows, m, m).Conservation(); len(p) > 0 {
				bad = append(bad, m+": "+p[0])
			}
		}
		if p := flow.Build(rows, "0000-00", "9999-99").Conservation(); len(p) > 0 {
			bad = append(bad, "all time: "+p[0])
		}
		sort.Strings(bad)
		r.is("every month's flow picture ties to that month's rows", len(bad) == 0,
			ifs(len(bad) == 0, fmt.Sprintf("%d months and all time", len(months)), strings.Join(bad, "; ")))
		// Each account's balance at a month end ("Where it went": the books, what you owe on cards), cut from the
		// statements by date: one month's balance less the month before's is that account's rows dated in the month.
		if stmts, err := flow.LoadStatements(r.ctx, r.db); err != nil {
			r.err = err
		} else {
			n, p := flow.BalanceTies(rows, stmts)
			r.is("each account's balance at a month end ties to its rows", len(p) == 0,
				ifs(len(p) == 0, fmt.Sprintf("%d account-months", n), strings.Join(p, "; ")))
		}
	}
	// The Bills page: every row layer 2 marked as a standing payment sits in exactly one bill, and the bills' totals
	// are those rows' money, summed straight from the ledger.
	if bs, err := bills.Load(r.ctx, r.db); err != nil {
		r.err = err
	} else {
		var sum int64
		n := 0
		for _, b := range bs {
			sum += b.Total
			n += len(b.Rows)
		}
		rows := r.n(`SELECT count(*) FROM ledger_v WHERE commitment IS NOT NULL`)
		direct := r.n(`SELECT coalesce(sum(-nwe), 0) FROM ledger_v WHERE commitment IS NOT NULL`)
		r.is("the bills add up to the rows marked as standing payments", sum == direct && int64(n) == rows,
			fmt.Sprintf("%d bills: %d rows, %s = rows %d, %s", len(bs), n, money.Format(sum), rows, money.Format(direct)))
	}
	// "How fast each pay goes": the pay cycles cover every row from the first payday on, each once, with internal
	// moves left out; their salaries + other earned, bills, the rest spent and the not yet explained are those rows'.
	if rows, err := cycles.Load(r.ctx, r.db); err != nil {
		r.err = err
	} else if cs := cycles.Build(rows, cycles.Today()); len(cs) > 0 {
		var in, bl, sp, ot int64
		n := 0
		for _, c := range cs {
			b, s, e, o := c.Totals()
			in, bl, sp, ot, n = in+c.Salary+e, bl+b, sp+s, ot+o, n+c.Rows+1
		}
		first := cs[0].Start
		dIn := r.n(`SELECT coalesce(sum(nwe), 0) FROM ledger_v WHERE date >= ? AND flow_type = 'income'`, first)
		dBl := r.n(`SELECT coalesce(sum(-nwe), 0) FROM ledger_v WHERE date >= ? AND flow_type IN ('expense', 'debt_service') AND commitment IS NOT NULL`, first)
		dSp := r.n(`SELECT coalesce(sum(-nwe), 0) FROM ledger_v WHERE date >= ? AND flow_type IN ('expense', 'debt_service') AND commitment IS NULL`, first)
		dOt := r.n(`SELECT coalesce(sum(nwe), 0) FROM ledger_v WHERE date >= ? AND coalesce(flow_type, 'unknown') NOT IN ('income', 'expense', 'debt_service', 'internal')`, first)
		dN := r.n(`SELECT count(*) FROM ledger_v WHERE date >= ? AND coalesce(flow_type, 'unknown') <> 'internal'`, first)
		r.is("the pay cycles add up to the rows from the first payday on", in == dIn && bl == dBl && sp == dSp && ot == dOt && int64(n) == dN,
			fmt.Sprintf("%d cycles from %s: %d rows = %d; earned %s = %s, bills %s = %s, the rest %s = %s",
				len(cs), first, n, dN, money.Format(in), money.Format(dIn), money.Format(bl), money.Format(dBl), money.Format(sp), money.Format(dSp)))
	}
	r.zero("one human value per row and field (the three sources never double-count)",
		`SELECT count(*) FROM (SELECT key FROM ledger_v GROUP BY key HAVING count(*) > 1)`)
	r.thisPay()
}

// ═══ 8. OFF-LEDGER RECONCILIATION ═══
func (r *runner) offLedger() {
	r.sec(8, "Off-ledger reconciliation · where unmatched money went")
	residual := r.n(`SELECT coalesce(sum(nwe), 0) FROM ledger_v WHERE flow_type IN ('internal', 'debt_service')`)
	buckets := r.n(`SELECT coalesce(sum(-nwe), 0) FROM ledger_v WHERE flow_type IN ('internal', 'debt_service') AND counterparty IS NOT NULL AND flow_source <> 'paired'`)
	r.eq("unmatched internal movement is fully accounted for by named buckets", "residual", -residual, "buckets", buckets)
	rs, err := r.db.QueryContext(r.ctx, `SELECT counterparty, count(*), sum(-nwe) FROM ledger_v WHERE flow_type IN ('internal', 'debt_service')
		AND flow_source <> 'paired' AND counterparty IS NOT NULL GROUP BY counterparty`)
	if err != nil {
		r.err = err
		return
	}
	var names []string
	for rs.Next() {
		var l Line
		rs.Scan(&l.Label, &l.Rows, &l.Sen)
		r.res.Buckets = append(r.res.Buckets, l)
		names = append(names, l.Label)
	}
	rs.Close()
	sort.Slice(r.res.Buckets, func(i, j int) bool { return abs(r.res.Buckets[i].Sen) > abs(r.res.Buckets[j].Sen) })
	sort.Slice(names, func(i, j int) bool { return len(names[i]) < len(names[j]) })
	folded := 0
	for i, n := range names {
		if !strings.HasPrefix(n, "pocket:") {
			continue
		}
		for _, c := range names[:i] {
			if c != n && strings.HasPrefix(c, "pocket:") && strings.HasPrefix(n, c) && len(n)-len(c) <= 3 {
				folded++
				break
			}
		}
	}
	r.is("no pocket name is a truncation of another (the engine folds them)", folded == 0, fmt.Sprintf("%d buckets", len(names)))
	var held int64
	for _, b := range r.res.Buckets {
		if b.Sen > 0 {
			held += b.Sen
		}
	}
	r.res.Figures["held_off_ledger"] = held
}

// ═══ 9. COVERAGE ═══
func (r *runner) coverage() {
	r.sec(9, "Coverage · how much is actually established")
	bands := []struct {
		label string
		srcs  string
	}{
		{"proven", "'manual','structural','paired'"}, {"inferred", "'counterparty','recurring'"},
		{"rule", "'rule'"}, {"unknown", "'unknown'"},
	}
	var rows int
	for _, b := range bands {
		var l Line
		l.Label = b.label
		r.db.QueryRowContext(r.ctx, `SELECT count(*), coalesce(sum(abs(amount)), 0) FROM ledger_v WHERE flow_source IN (`+b.srcs+`)`).Scan(&l.Rows, &l.Sen)
		r.res.Coverage = append(r.res.Coverage, l)
		rows += l.Rows
	}
	r.is("proven + inferred + rule + unknown accounts for every row", rows == r.res.Ledger["rows"], fmt.Sprintf("%d of %d", rows, r.res.Ledger["rows"]))
	// The Overview says a month is complete once every live account's statements reach it. An account with no
	// statement for 92+ days is set aside as closed (store.StatementCoverage); if that is a forgotten import, this says so.
	to, closed, err := store.StatementCoverage(r.ctx, r.db)
	if err != nil {
		r.err = err
		return
	}
	recent, old := quietAccounts(to, closed)
	r.warn("no account went quiet in the last year: every account has a statement within 92 days of the newest", len(recent) == 0,
		ifs(len(recent) > 0, "no statement for over 3 months, so months don't wait for them: "+strings.Join(recent, "; ")+
			". If you still use one, import its statements"))
	if len(old) > 0 {
		r.res.Notes = append(r.res.Notes, "closed more than a year ago, so months don't wait for them: "+strings.Join(old, "; "))
	}
}

// quietAccounts splits the accounts StatementCoverage set aside as closed: those whose last statement is within a
// year of the date every other account's statements reach (likely a forgotten import: a warning) and those older
// (closed for good: a note, so the warning doesn't stay on forever). Each reads "Name ··1234, last statement
// 28 Jul 2024": never a full account number on a screen.
func quietAccounts(to string, closed []store.ClosedAccount) (recent, old []string) {
	ref, err := time.Parse("2006-01-02", to)
	for _, c := range closed {
		last, lerr := time.Parse("2006-01-02", c.Last)
		when := c.Last
		if lerr == nil {
			when = last.Format("2 Jan 2006")
		}
		name := c.Name + " ··" + lastFour(c.Number) + ", last statement " + when
		if err == nil && lerr == nil && ref.Sub(last) > 365*24*time.Hour {
			old = append(old, name)
		} else {
			recent = append(recent, name)
		}
	}
	return recent, old
}

// lastFour is an account number's ending, the way the app shows it everywhere.
func lastFour(n string) string {
	if len(n) <= 4 {
		return n
	}
	return n[len(n)-4:]
}

// ═══ 10. LAYER 3 AGAINST LAYERS 1-2 ═══
func (r *runner) human() {
	r.sec(10, "Your decisions · still pointing at real rows, never contradicting a fact")
	r.zero("no row is dated outside its statement window",
		`SELECT count(*) FROM rows_v r JOIN statements s ON s.id = r.statement_id WHERE s.period_start IS NOT NULL
		 AND (r.date < s.period_start OR r.date > s.period_end)`)
	r.zero("no blank narration", `SELECT count(*) FROM ledger_rows WHERE trim(description) = '' OR descriptions = '[]'`)
	r.warn("every row decision still names a row", r.n(`SELECT count(*) FROM row_overrides o WHERE NOT EXISTS (SELECT 1 FROM ledger_rows l WHERE l.key = o.key)`) == 0, "")
	stale := r.n(`SELECT count(*) FROM row_overrides o JOIN ledger_rows l ON l.key = o.key
		WHERE l.amount <> o.made_against_amount OR l.description <> o.made_against_description`)
	r.warn("every row decision was made against the row as it reads now", stale == 0, plural(stale, "stale decision"))
	r.warn("every label names a row", r.n(`SELECT count(*) FROM row_labels x WHERE NOT EXISTS (SELECT 1 FROM ledger_rows l WHERE l.key = x.key)`) == 0, "")
	orph := r.n(`SELECT count(*) FROM payees p WHERE NOT EXISTS (SELECT 1 FROM derived d WHERE d.payee_key = p.payee_key)`)
	r.warn("every payee you named still appears in the ledger", orph == 0, plural(orph, "orphaned payee"))
	clash := r.n(`SELECT count(*) FROM ledger_v l JOIN categories_v c ON c.id = l.category_id WHERE c.flow_type <> l.flow_type`)
	r.warn("no category contradicts what layer 2 says the money did", clash == 0,
		plural(clash, "row")+ifs(clash > 0, " (left out of category totals until resolved)"))
	r.zero("every category in use exists", `SELECT count(*) FROM ledger_v l WHERE category_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM categories c WHERE c.id = l.category_id)`)
	badRules := 0
	if rls, err := derive.LoadRules(r.ctx, r.db, true); err == nil {
		for _, x := range rls {
			if err := x.Validate(); err != nil {
				badRules++
			}
			if x.Actions.CategoryID != 0 && r.n(`SELECT count(*) FROM categories WHERE id = ?`, x.Actions.CategoryID) == 0 {
				badRules++
			}
		}
		r.is("every rule is valid and names categories that exist", badRules == 0, fmt.Sprintf("%d rules", len(rls)))
	}
}

// ═══ 11. IMMUTABILITY AND FRESHNESS ═══
func (r *runner) immutability() {
	r.sec(11, "Immutability · has anything but an import touched a fact?")
	digest, n, err := ledger.Fingerprint(r.ctx, r.db)
	if err != nil {
		r.err = err
		return
	}
	var recorded string
	var rn int
	if err := r.db.QueryRowContext(r.ctx, `SELECT digest, rows FROM ledger_fingerprint WHERE id = 1`).Scan(&recorded, &rn); err != nil {
		r.emit("WARN", "the ledger has a recorded fingerprint", "none recorded yet")
	} else {
		r.is("the ledger is byte-for-byte what the last import left", recorded == digest,
			ifs(recorded == digest, digest[:16]+"…", fmt.Sprintf("recorded %s… (%d rows), now %s… (%d rows): layer 1 was edited", recorded[:16], rn, digest[:16], n)))
	}
	var runDigest, runRules string
	if err := r.db.QueryRowContext(r.ctx, `SELECT ledger_digest, rules_hash FROM derive_runs ORDER BY id DESC LIMIT 1`).Scan(&runDigest, &runRules); err != nil {
		r.emit("FAIL", "layer 2 has been built", "never rebuilt")
		return
	}
	r.is("layer 2 was built from the ledger as it is now", runDigest == digest, ifs(runDigest != digest, "imported since the last rebuild: rebuild"))
	cur, _ := derive.RulesHash(r.ctx, r.db)
	r.warn("layer 2 was built with the rules as they are now", cur == runRules, ifs(cur != runRules, "rules changed since the last rebuild"))
}

// ═══ 12. NOT ON A STATEMENT YET: apart, matched, adding up ═══
// These rows never reach a figure above; this section only proves they are
// read coherently and that the bank's own balance agrees with them.
func (r *runner) pendingRows() {
	r.sec(12, "Not on a statement yet · kept apart, matched, adding up")
	rows := r.n(`SELECT count(*) FROM pending_rows`)
	readings := r.n(`SELECT count(*) FROM pending_matches m JOIN pending_rows p ON p.key = m.key`)
	r.is("every row from the bank's site has exactly one reading", rows == readings,
		fmt.Sprintf("%d rows, %d readings", rows, readings))
	// A hold in another currency may be charged at a different RM amount: it then agrees in its own currency, both
	// rows carrying the same amount in it (pending_foreign), never on RM alone.
	r.zero("each matched row agrees with the row it became on account, type and amount (in its own currency, for a hold abroad)", `
		SELECT count(*) FROM pending_matches m JOIN pending_rows p ON p.key = m.key
		LEFT JOIN ledger_rows l ON l.key = m.ledger_key
		LEFT JOIN pending_rows q ON q.key = m.posted_key
		WHERE (m.ledger_key IS NOT NULL AND (l.key IS NULL OR l.account_number <> p.account_number
		                                     OR l.type <> p.type OR l.amount <> p.amount))
		   OR (m.posted_key IS NOT NULL AND (q.key IS NULL OR q.state <> 'posted' OR q.account_number <> p.account_number
		                                     OR q.type <> p.type
		                                     OR (q.amount <> p.amount AND NOT EXISTS (
		                                         SELECT 1 FROM pending_foreign fp JOIN pending_foreign fq ON fq.key = q.key
		                                         WHERE fp.key = p.key AND fq.currency = fp.currency AND fq.amount = fp.amount))))`)
	r.eq("the matched rows and the statement rows they became sum alike",
		"matched", r.n(`SELECT sum(p.amount) FROM pending_matches m JOIN pending_rows p ON p.key = m.key WHERE m.ledger_key IS NOT NULL`),
		"statement rows", r.n(`SELECT sum(l.amount) FROM pending_matches m JOIN ledger_rows l ON l.key = m.ledger_key`))
	missing := r.n(`SELECT count(*) FROM pending_matches WHERE status = 'not_on_statement'`)
	r.warn("no row the bank listed is missing from a statement that covers its day", missing == 0,
		ifs(missing > 0, fmt.Sprintf("%s, %s: see Not on a statement yet", plural(missing, "row"),
			money.Format(r.n(`SELECT sum(p.amount) FROM pending_matches m JOIN pending_rows p ON p.key = m.key WHERE m.status = 'not_on_statement'`)))))
	brs, err := pending.Bridges(r.ctx, r.db)
	if err != nil {
		r.err = err
		return
	}
	var ok, off, unchecked []string
	for _, b := range brs {
		switch b.State {
		case "adds_up":
			ok = append(ok, b.Name)
		case "off", "statement_differs":
			off = append(off, b.Name+": "+b.Detail)
		default:
			unchecked = append(unchecked, b.Name)
		}
	}
	detail := fmt.Sprintf("%d add up", len(ok))
	if len(unchecked) > 0 {
		detail += fmt.Sprintf(", %d not checkable this sync (%s)", len(unchecked), strings.Join(unchecked, ", "))
	}
	if len(off) > 0 {
		detail = strings.Join(off, "; ")
	}
	r.warn("last statement + rows since = the balance the bank showed, per account", len(off) == 0, ifs(len(brs) > 0, detail))

	// The Overview's "What you have" (internal/glance): every cash account and card from its first statement's opening
	// balance, moved by every row, equals the last statements plus the rows since (the bridge), cash less owed.
	if s, err := glance.Load(r.ctx, r.db, cycles.SeenUntil(r.ctx, r.db)); err != nil {
		r.err = err
		return
	} else if len(s.Sen) > 0 {
		bridged := map[string]int64{}
		for _, b := range brs {
			bridged[b.Account] = b.Expected
		}
		var want int64
		rs, err := r.db.QueryContext(r.ctx, `SELECT s.account_number, a.account_type, s.ending_balance FROM statements s
		        JOIN accounts a ON a.account_number = s.account_number
		        WHERE a.account_type IN ('cash', 'credit_card') AND s.balance_basis = 'printed'
		          AND s.statement_date = (SELECT max(statement_date) FROM statements t WHERE t.account_number = s.account_number AND t.balance_basis = 'printed')`)
		if err != nil {
			r.err = err
			return
		}
		for rs.Next() {
			var n, t string
			var end int64
			if err := rs.Scan(&n, &t, &end); err != nil {
				rs.Close()
				r.err = err
				return
			}
			if e, ok := bridged[n]; ok {
				end = e
			}
			if t == "credit_card" {
				end = -end
			}
			want += end
		}
		rs.Close()
		got := s.Sen[len(s.Sen)-1]
		r.is("what you have now (opening balances + every row) = last statements + rows since",
			got == want && s.Cash-s.Owed == got,
			fmt.Sprintf("%s = %s (cash %s, owed on cards %s)", money.Format(got), money.Format(want), money.Format(s.Cash), money.Format(s.Owed)))

		// The sidebar's "You have" and "You owe": the balances the bank last showed, summed. They meet what you have
		// now when every account's bridge adds up; a gap is a bridge that doesn't (warned above), so this warns too.
		if o, err := glance.ObservedNow(r.ctx, r.db); err != nil {
			r.err = err
			return
		} else {
			r.warn("the sidebar's balances (what the bank showed: have − owe) = what you have now",
				o.Have == s.Cash && o.Owe == s.Owed,
				fmt.Sprintf("have %s = %s, owe %s = %s", money.Format(o.Have), money.Format(s.Cash), money.Format(o.Owe), money.Format(s.Owed)))

			// The Overview's "Cash flow": each month's cash at the start, moved by what came in and went out, is its
			// statements' closing balances, and each month starts where the last ended. Its latest month, when it leans on
			// Maybank2u, ends at the balance Maybank2u shows (a gap is a bridge that doesn't add up, warned above).
			ms, err := cashflow.Load(r.ctx, r.db)
			if err != nil {
				r.err = err
				return
			}
			var bad []string
			for i, m := range ms {
				if m.Start+m.Net != m.End {
					bad = append(bad, fmt.Sprintf("%s: %s + %s ≠ %s", m.Month, money.Format(m.Start), money.Format(m.Net), money.Format(m.End)))
				}
				// An account opening this month brings its first statement's opening balance with it.
				opening := r.n(`SELECT coalesce(sum(s.starting_balance), 0) FROM statements s JOIN accounts a ON a.account_number = s.account_number
				        WHERE a.account_type = 'cash' AND s.balance_basis = 'printed' AND substr(s.statement_date, 1, 7) = ?
				          AND s.statement_date = (SELECT min(statement_date) FROM statements t WHERE t.account_number = s.account_number AND t.balance_basis = 'printed')`, m.Month)
				if i > 0 && m.Start != ms[i-1].End+opening {
					bad = append(bad, fmt.Sprintf("%s starts at %s, %s ended at %s", m.Month, money.Format(m.Start), ms[i-1].Month, money.Format(ms[i-1].End)))
				}
			}
			r.is("cash flow: cash at the start + in − out = cash at the end, and each month starts where the last ended",
				len(bad) == 0, ifs(len(bad) > 0, strings.Join(bad, "; "))+ifs(len(bad) == 0, fmt.Sprintf("%d months", len(ms))))
			if n := len(ms); n > 0 && (ms[n-1].Seen || ms[n-1].OwedSeen) {
				l := ms[n-1]
				r.warn("cash flow: the latest month ends at what Maybank2u shows (the sidebar's You have and You owe)",
					l.End == o.Have && l.Owed == o.Owe && l.Position == o.Have-o.Owe,
					fmt.Sprintf("%s: cash %s = %s, owed on cards %s = %s", l.Month, money.Format(l.End), money.Format(o.Have),
						money.Format(l.Owed), money.Format(o.Owe)))
			}
		}
	}

	// The violet figures: the waiting rows read like statement rows (provisional), never saved. Each waiting row gets
	// one reading, and the readings, kind by kind and month by month, add up to those rows' money read straight
	// from the table.
	if pv, err := provisional.Read(r.ctx, r.db); err != nil {
		r.err = err
	} else {
		n := r.n(`SELECT count(*) FROM pending_rows p JOIN pending_matches m ON m.key = p.key WHERE m.status = 'waiting' AND p.state = 'posted'`)
		direct := r.n(`SELECT coalesce(sum(CASE WHEN a.account_type = 'credit_card' THEN -p.amount ELSE p.amount END), 0)
		        FROM pending_rows p JOIN pending_matches m ON m.key = p.key JOIN accounts a ON a.account_number = p.account_number
		        WHERE m.status = 'waiting' AND p.state = 'posted'`)
		var byFlow, byMonth int64
		for _, x := range pv.Rows {
			byFlow += x.NWE
		}
		for _, m := range pv.Months {
			if m.Income-m.Spending-m.Internal-m.Debt+m.Unknown != m.Net {
				byMonth = 1 << 62 // a month whose kinds don't add up to its net can't tie
				break
			}
			byMonth += m.Net
		}
		r.is("the not-yet-confirmed figures add up to the rows waiting for a statement",
			int64(len(pv.Rows)) == n && byFlow == direct && byMonth == direct,
			fmt.Sprintf("%d rows read = %d waiting, %s = %s", len(pv.Rows), n, money.Format(byFlow), money.Format(direct)))

		// Their violet share of "Where it went", month by month: the waiting rows' own picture ties to them, its money in
		// and spending are the figures above (a second road from the same rows), and drawn with the statements' picture
		// every band still adds up.
		wr, err := flow.FromWaiting(r.ctx, r.db, pv.Rows)
		if err != nil {
			r.err = err
			return
		}
		conf, err := flow.Load(r.ctx, r.db)
		if err != nil {
			r.err = err
			return
		}
		off := ""
		for _, m := range pv.Months {
			cf := flow.Build(conf, m.Month, m.Month)
			wf := flow.BuildLike(wr, m.Month, m.Month, cf)
			p := wf.Conservation()
			if len(p) == 0 && (wf.Figures.Income != m.Income || wf.Figures.Spending != m.Spending) {
				p = []string{fmt.Sprintf("earned %s vs %s, spent %s vs %s", money.Format(wf.Figures.Income), money.Format(m.Income),
					money.Format(wf.Figures.Spending), money.Format(m.Spending))}
			}
			if len(p) == 0 {
				p = flow.Merge(cf, wf).Ties()
			}
			if len(p) > 0 {
				off = m.Month + ": " + p[0]
				break
			}
		}
		r.is("Where it went: the not-yet-confirmed share ties to the rows waiting for a statement", off == "",
			ifs(off != "", off, plural(int64(len(pv.Months)), "month")))
	}
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

func ifs(c bool, a string, b ...string) string {
	if c {
		return a
	}
	if len(b) > 0 {
		return b[0]
	}
	return ""
}

// Print writes the text report.
func (res *Result) Print(w io.Writer) {
	fmt.Fprintf(w, "\nkwgn-ledger check  %d rows / %d statements / %d accounts\n", res.Ledger["rows"], res.Ledger["statements"], res.Ledger["accounts"])
	sec := 0
	for _, c := range res.Checks {
		if c.Section != sec {
			sec = c.Section
			fmt.Fprintf(w, "\n%d. %s\n", c.Section, c.Title)
		}
		d := ""
		if c.Detail != "" {
			d = "  " + c.Detail
		}
		fmt.Fprintf(w, "  [%s] %s%s\n", c.Status, c.Name, d)
		if c.Section == 6 && strings.HasPrefix(c.Name, "earned") {
			for _, l := range res.Identity {
				fmt.Fprintf(w, "        %-30s %16s\n", l.Label, money.Format(l.Sen))
			}
			fmt.Fprintf(w, "        %-30s %16s\n", "change in what the bank shows", money.Format(res.Bank))
		}
	}
	fmt.Fprintln(w, "\n  coverage")
	for _, l := range res.Coverage {
		fmt.Fprintf(w, "        %-10s %6d rows %16s\n", l.Label, l.Rows, money.Format(l.Sen))
	}
	for _, n := range res.Notes {
		fmt.Fprintf(w, "\n  note: %s", n)
	}
	fmt.Fprintf(w, "\n\n%d checks: %d passed, %d warned, %d FAILED (%s)\n", res.Passed+res.Warned+res.Failed, res.Passed, res.Warned, res.Failed, res.Took)
	for _, c := range res.Checks {
		if c.Status == "FAIL" {
			fmt.Fprintf(w, "  FAIL %d. %s — %s\n", c.Section, c.Name, c.Detail)
		}
	}
}
