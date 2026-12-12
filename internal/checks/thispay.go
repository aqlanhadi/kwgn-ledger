package checks

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/bills"
	"github.com/aqlanhadi/kwgn-ledger/internal/cycles"
	"github.com/aqlanhadi/kwgn-ledger/internal/glance"
	"github.com/aqlanhadi/kwgn-ledger/internal/money"
	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
)

// The Overview's figures for the running pay (section 7): what it has spent so far, where that went, and the bills
// expected before the next payday. "Spent" is rows that did Spent (flow `expense`) by net-worth effect, as everywhere.
//
// Each figure is read two ways: the way the page gets it (internal/cycles over the loaded rows, glance.Now) and a
// second road that does not go through that code: straight SQL over ledger_v for the statement rows, and the waiting
// rows' own readings (provisional.Read) and the table they come from for the violet part.

// rootOf is the top of a category path: "Food › Coffee" → "Food", "" → "".
func rootOf(path string) string {
	root, _, _ := strings.Cut(path, " › ")
	return root
}

const rootSQL = `CASE WHEN instr(c.path, ' › ') > 0 THEN substr(c.path, 1, instr(c.path, ' › ') - 1) ELSE coalesce(c.path, '') END`

func (r *runner) thisPay() {
	rows, err := cycles.LoadAll(r.ctx, r.db)
	if err != nil {
		r.err = err
		return
	}
	seen := cycles.SeenUntil(r.ctx, r.db)
	cs := cycles.Build(rows, seen)
	p := cycles.PaySpendOf(rows, cs, seen)
	if p == nil {
		return
	}
	pv, err := provisional.Read(r.ctx, r.db)
	if err != nil {
		r.err = err
		return
	}
	r.paySpend(p, pv)
	r.payWindows(p, pv)
	g, err := glance.Now(r.ctx, r.db)
	if err != nil {
		r.err = err
		return
	}
	r.billsComing(g)
}

// paySpend checks the figures in p (what the page shows) against the rows. Split out so a test can hand it a figure
// that is wrong.
func (r *runner) paySpend(p *cycles.PaySpend, pv *provisional.Result) {
	span := func(a, b string) string { return a + " to " + b }

	// 1. Spent so far, on statements: this pay, and the last pay by the same day of it.
	spentSQL := func(from, to string) (int64, int64) {
		return r.n(`SELECT coalesce(sum(-nwe), 0) FROM ledger_v WHERE flow_type = 'expense' AND date >= ? AND date <= ?`, from, to),
			r.n(`SELECT count(*) FROM ledger_v WHERE flow_type = 'expense' AND date >= ? AND date <= ?`, from, to)
	}
	d1, n1 := spentSQL(p.From, p.To)
	ok := p.Conf.Sen == d1 && int64(p.Conf.Rows) == n1
	detail := fmt.Sprintf("this pay %s: %s in %d rows = %s in %d", span(p.From, p.To), money.Format(p.Conf.Sen), p.Conf.Rows, money.Format(d1), n1)
	var d2 int64
	if p.LastFrom != "" {
		var n2 int64
		d2, n2 = spentSQL(p.LastFrom, p.LastTo)
		ok = ok && p.LastConf.Sen == d2 && int64(p.LastConf.Rows) == n2
		detail += fmt.Sprintf("; last pay %s: %s in %d rows = %s in %d", span(p.LastFrom, p.LastTo), money.Format(p.LastConf.Sen), p.LastConf.Rows, money.Format(d2), n2)
	}
	r.is("what this pay has spent so far, and the last pay's by the same day, are the statement rows dated in them", ok, detail)

	// 2. The violet part: the waiting rows. Every waiting row dated in the pay (or in the last pay's window) is read
	// once; read flow by flow they add up to those rows' money straight from the table, and the spent part is the
	// readings' own expense rows.
	windows := [][2]string{{p.From, p.To}}
	if p.LastFrom != "" {
		windows = append(windows, [2]string{p.LastFrom, p.LastTo})
	}
	bad := ""
	waitSpent := make([]int64, len(windows))
	for i, w := range windows {
		var byFlow, spent int64
		var n, spentRows int
		for _, x := range pv.Rows {
			if x.Date < w[0] || x.Date > w[1] {
				continue
			}
			byFlow += x.NWE
			n++
			if x.Flow == "expense" {
				spent -= x.NWE
				spentRows++
			}
		}
		direct := r.n(`SELECT coalesce(sum(CASE WHEN a.account_type = 'credit_card' THEN -p.amount ELSE p.amount END), 0)
		        FROM pending_rows p JOIN pending_matches m ON m.key = p.key JOIN accounts a ON a.account_number = p.account_number
		        WHERE m.status = 'waiting' AND p.state = 'posted' AND p.date >= ? AND p.date <= ?`, w[0], w[1])
		dn := r.n(`SELECT count(*) FROM pending_rows p JOIN pending_matches m ON m.key = p.key
		        WHERE m.status = 'waiting' AND p.state = 'posted' AND p.date >= ? AND p.date <= ?`, w[0], w[1])
		waitSpent[i] = spent
		fig, figRows := p.Wait, p.Wait.Rows
		if i == 1 {
			fig, figRows = p.LastWait, p.LastWait.Rows
		}
		if byFlow != direct || int64(n) != dn || fig.Sen != spent || figRows != spentRows {
			bad = fmt.Sprintf("%s: the waiting rows are %d = %s in the table, read as %d = %s, of which spent %s (the figure says %s)",
				span(w[0], w[1]), dn, money.Format(direct), n, money.Format(byFlow), money.Format(spent), money.Format(fig.Sen))
			break
		}
	}
	r.is("the part of this pay's spending not on a statement yet ties to the rows waiting for one", bad == "",
		ifs(bad != "", bad, fmt.Sprintf("%s waiting, in %d rows", money.Format(p.Wait.Sen), p.Wait.Rows)))

	// The comparison under "Spent so far" ("Counting rows not on a statement yet, RM X more than by day N of the last
	// pay"): both sides counting the waiting rows, from the statement rows (SQL above) and the waiting readings above,
	// not from the figure's own parts. With no last pay there is nothing to compare, so it is 0.
	var lastWait, vsWant int64
	if p.LastFrom != "" {
		lastWait = waitSpent[1]
		vsWant = (d1 + waitSpent[0]) - (d2 + lastWait)
	}
	r.is("this pay against the last by the same day, counting the rows not on a statement yet, is the two sides' difference",
		p.Vs == vsWant, fmt.Sprintf("%s = (%s + %s) − (%s + %s)", money.Format(p.Vs), money.Format(d1), money.Format(waitSpent[0]),
			money.Format(d2), money.Format(lastWait)))

	// 3. Where it went: the pay's spending by the top of each category, every category and none, is the figure above;
	// and each category is what the ledger says when grouped by the top of its path.
	var catSum, catWait int64
	var catRows, catWaitRows int
	got := map[string]int64{}
	for _, c := range p.Categories {
		catSum += c.Sen
		catRows += c.Rows
		catWait += c.WaitSen
		catWaitRows += c.WaitRows
		got[c.Name] = c.Sen
	}
	want := map[string]int64{}
	if rs, err := r.db.QueryContext(r.ctx, `SELECT `+rootSQL+`, sum(-l.nwe) FROM ledger_v l LEFT JOIN categories_v c ON c.id = l.category_id AND c.flow_type = l.flow_type
	        WHERE l.flow_type = 'expense' AND l.date >= ? AND l.date <= ? GROUP BY 1`, p.From, p.To); err != nil {
		r.err = err
		return
	} else {
		for rs.Next() {
			var name string
			var sen int64
			if err := rs.Scan(&name, &sen); err != nil {
				rs.Close()
				r.err = err
				return
			}
			want[name] = sen
		}
		rs.Close()
	}
	var diffs []string
	for name, sen := range want {
		if got[name] != sen {
			diffs = append(diffs, fmt.Sprintf("%q %s vs %s", name, money.Format(got[name]), money.Format(sen)))
		}
	}
	for name, sen := range got {
		if _, ok := want[name]; !ok && sen != 0 {
			diffs = append(diffs, fmt.Sprintf("%q %s vs none", name, money.Format(sen)))
		}
	}
	sort.Strings(diffs)
	r.is("where this pay's spending went, every category and none, adds up to what it has spent so far",
		catSum == p.Conf.Sen && catRows == p.Conf.Rows && len(diffs) == 0,
		ifs(catSum != p.Conf.Sen || catRows != p.Conf.Rows || len(diffs) > 0,
			fmt.Sprintf("%s in %d rows vs %s in %d; %s", money.Format(catSum), catRows, money.Format(p.Conf.Sen), p.Conf.Rows, strings.Join(diffs, "; ")),
			fmt.Sprintf("%d categories, %s", len(p.Categories), money.Format(catSum))))

	// 4. Their violet share: by category, the waiting readings' own expense rows.
	wantW := map[string]int64{}
	rootFlow := map[string]string{}
	if rs, err := r.db.QueryContext(r.ctx, `SELECT name, flow_type FROM categories_v WHERE depth = 0`); err == nil {
		for rs.Next() {
			var n, f string
			if rs.Scan(&n, &f) == nil {
				rootFlow[n] = f
			}
		}
		rs.Close()
	}
	for _, x := range pv.Rows {
		if x.Flow == "expense" && x.Date >= p.From && x.Date <= p.To {
			name := ""
			if x.CategoryPath != nil && rootFlow[rootOf(*x.CategoryPath)] == "expense" { // for another kind of money: none
				name = rootOf(*x.CategoryPath)
			}
			wantW[name] -= x.NWE
		}
	}
	gotW := map[string]int64{}
	for _, c := range p.Categories {
		gotW[c.Name] = c.WaitSen
	}
	var diffsW []string
	for name, sen := range wantW {
		if gotW[name] != sen {
			diffsW = append(diffsW, fmt.Sprintf("%q %s vs %s", name, money.Format(gotW[name]), money.Format(sen)))
		}
	}
	for name, sen := range gotW {
		if _, ok := wantW[name]; !ok && sen != 0 {
			diffsW = append(diffsW, fmt.Sprintf("%q %s vs none", name, money.Format(sen)))
		}
	}
	sort.Strings(diffsW)
	r.is("the violet part of where this pay's spending went adds up to what is waiting for a statement",
		catWait == p.Wait.Sen && catWaitRows == p.Wait.Rows && len(diffsW) == 0,
		ifs(catWait != p.Wait.Sen || catWaitRows != p.Wait.Rows || len(diffsW) > 0,
			fmt.Sprintf("%s in %d rows vs %s in %d; %s", money.Format(catWait), catWaitRows, money.Format(p.Wait.Sen), p.Wait.Rows, strings.Join(diffsW, "; ")),
			fmt.Sprintf("%s", money.Format(catWait))))

}

// billsComing: what's coming.
func (r *runner) billsComing(g *glance.Glance) {
	// 5. What's coming: the bills this pay's working takes off ("Less bills due before the next payday") are the Due
	// lines the page lists as expected, each dated from today up to the day before the next payday.
	if g != nil && g.Ahead != nil {
		var sum int64
		n := 0
		var outside []string
		for _, d := range g.Ahead.Due {
			if d.State != "expected" {
				continue
			}
			sum += d.Amount
			n++
			if d.Date < g.Ahead.Today || d.Date >= g.Ahead.To {
				outside = append(outside, d.Name+" "+d.Date)
			}
		}
		// The dates: nothing from today on is "not seen", nothing before today is "expected".
		for _, d := range g.Ahead.Due {
			if (d.State == "not_seen" && d.Date >= g.Ahead.Today) || (d.State == "expected" && d.Date < g.Ahead.Today) {
				outside = append(outside, d.Name+" "+d.Date+" is "+d.State)
			}
		}
		r.is("the bills expected before the next payday add up to what this pay's working takes off for them",
			sum == g.Bills && n == g.BillsN && len(outside) == 0,
			ifs(sum == g.Bills && n == g.BillsN && len(outside) == 0,
				fmt.Sprintf("%d bills, %s, to %s", n, money.Format(sum), g.Ahead.To),
				fmt.Sprintf("Due lines %d = %s, the working %d = %s %s", n, money.Format(sum), g.BillsN, money.Format(g.Bills), strings.Join(outside, ", "))))
	}
	// What the bills already took this pay, as the Due lines say (paid, and the ones only Maybank2u has), are the
	// standing-payment rows dated in the pay, signed as the ledger signs them (a card's charge is money out).
	if r.db != nil && g != nil && g.Ahead != nil {
		pv, err := provisional.Read(r.ctx, r.db)
		if err != nil {
			r.err = err
			return
		}
		var due int64
		for _, d := range g.Ahead.Due {
			if d.State == "paid" || d.State == "pending" {
				due += d.Amount
			}
		}
		rows := r.n(`SELECT coalesce(sum(-nwe), 0) FROM ledger_v WHERE commitment IS NOT NULL AND date >= ? AND date < ?`, g.Ahead.From, g.Ahead.To)
		for _, x := range pv.Rows {
			if x.Commitment != "" && x.Date >= g.Ahead.From && x.Date < g.Ahead.To {
				rows -= x.NWE
			}
		}
		// The day itself counts as still to come: stand on each day a bill is due, and that bill is expected, not missed.
		bs, err := bills.LoadAll(r.ctx, r.db)
		if err != nil {
			r.err = err
			return
		}
		rows2, err := cycles.LoadAll(r.ctx, r.db)
		if err != nil {
			r.err = err
			return
		}
		paydays := cycles.Paydays(cycles.Build(rows2, cycles.SeenUntil(r.ctx, r.db)))
		var missed []string
		seenDay := map[string]bool{}
		for _, d := range g.Ahead.Due {
			if (d.State != "expected" && d.State != "not_seen") || seenDay[d.Date] || d.Date < g.Ahead.From || d.Date >= g.Ahead.To {
				continue
			}
			seenDay[d.Date] = true
			a := bills.AheadOf(bs, paydays, d.Date)
			if a == nil {
				continue
			}
			for _, e := range a.Due {
				if e.Date == d.Date && (e.State == "not_seen") {
					missed = append(missed, e.Name+" on "+e.Date)
				}
			}
		}
		r.is("a bill due today is still expected today, not missed", len(missed) == 0, ifs(len(missed) == 0, fmt.Sprintf("%d days tried", len(seenDay)), strings.Join(missed, ", ")))
		r.is("the bills already paid this pay are the standing-payment rows dated in it, signed as the ledger signs them", due == rows,
			fmt.Sprintf("Due lines %s = rows %s", money.Format(due), money.Format(rows)))
	}
}

// payWindows: the dates the figures above cover are the pay's own. The page gets them from the pay cycles; here they come
// from the rows. A salary starts a pay when it is at least half the last one and comes 20 days or more after it
// (the rule on the Pay cycles page), read again from the salary rows themselves, those on statements and those waiting.
// The last pay's window is the same number of days as this pay's, or all of that pay if it was shorter.
func (r *runner) payWindows(p *cycles.PaySpend, pv *provisional.Result) {
	type sal struct {
		date string
		sen  int64
	}
	var sals []sal
	if rs, err := r.db.QueryContext(r.ctx, `SELECT date, nwe FROM ledger_v WHERE flow_type = 'income' AND nwe > 0 AND counterparty LIKE 'payroll:%'`); err != nil {
		r.err = err
		return
	} else {
		for rs.Next() {
			var x sal
			if err := rs.Scan(&x.date, &x.sen); err != nil {
				rs.Close()
				r.err = err
				return
			}
			sals = append(sals, x)
		}
		rs.Close()
	}
	for _, x := range pv.Rows {
		if x.Flow == "income" && x.NWE > 0 && strings.HasPrefix(x.Counterparty, "payroll:") {
			sals = append(sals, sal{x.Date, x.NWE})
		}
	}
	sort.SliceStable(sals, func(i, j int) bool { return sals[i].date < sals[j].date })
	var starts []sal
	for _, x := range sals {
		if len(starts) == 0 {
			starts = append(starts, x)
			continue
		}
		last := starts[len(starts)-1]
		if dayCount(last.date, x.date) >= 20 && 2*x.sen >= last.sen {
			starts = append(starts, x)
		}
	}
	seen := ""
	r.db.QueryRowContext(r.ctx, `SELECT max(coalesce((SELECT max(date) FROM ledger_v), ''), coalesce((SELECT max(date(captured_at, '+8 hours')) FROM feed_snapshots), ''))`).Scan(&seen)
	if today := cycles.Today(); seen == "" || seen > today {
		seen = today
	}
	var bad []string
	if n := len(starts); n == 0 || starts[n-1].date != p.From {
		bad = append(bad, "this pay begins "+p.From+" but the salary rows say it began "+func() string {
			if n == 0 {
				return "never"
			}
			return starts[n-1].date
		}())
	}
	if p.To != seen {
		bad = append(bad, "this pay is read to "+p.To+", the last day seen is "+seen)
	}
	if p.LastFrom != "" {
		if n := len(starts); n < 2 || starts[n-2].date != p.LastFrom {
			bad = append(bad, "the last pay begins "+p.LastFrom+" in the figures but not in the salary rows")
		}
		n := dayCount(p.From, p.To)
		want := dayAdd(p.LastFrom, n)
		if end := dayAdd(p.From, -1); want > end {
			want = end
		}
		if p.LastTo != want {
			bad = append(bad, fmt.Sprintf("the last pay is read to %s; the same day of it is %s", p.LastTo, want))
		}
	}
	r.is("the days this pay's spending covers are the pay's own: from its payday to the last day seen, and the last pay's the same number of days",
		len(bad) == 0, ifs(len(bad) == 0, fmt.Sprintf("%s to %s; last pay %s to %s", p.From, p.To, p.LastFrom, p.LastTo), strings.Join(bad, "; ")))
}

func dayCount(a, b string) int {
	x, _ := time.Parse("2006-01-02", a)
	y, _ := time.Parse("2006-01-02", b)
	return int(y.Sub(x).Hours() / 24)
}

func dayAdd(d string, n int) string {
	x, _ := time.Parse("2006-01-02", d)
	return x.AddDate(0, 0, n).Format("2006-01-02")
}
