// Package glance answers three questions about the running pay at a glance:
//
//  1. How much can I spend a day until the next payday?
//  2. When does the money run out?
//  3. Around this day of past pays, how much did I have, and how am I doing now?
//
// "What you have" is the money in your cash accounts less what you owe on your cards, at the end of each day: the
// balances the banks print, carried day by day by the rows, and past the last statement by the rows Maybank2u lists
// (the same rows the bridge adds to each statement's closing balance). Card spending counts on the day of the charge.
// Accounts with no printed balance (the TnG eWallet) are left out, and so is money moved to accounts kwgn has no
// statements for.
//
// The daily allowance is a rule, not a forecast: arrive at the next payday no lower than you were the day before this
// one, after the card charges still on hold and the bills expected before it. The usual pace and the run-out day
// are read from the last twelve finished pays at the same day of the pay; anything ahead of today is drawn as an
// estimate, never as a figure.
//
// It reads, never writes. Checks section 12 ties what you have now to the bridge (last statement + rows since).
package glance

import (
	"context"
	"database/sql"
	"sort"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/bills"
	"github.com/aqlanhadi/kwgn-ledger/internal/cycles"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Past is how many finished pays "usual" is read from.
const Past = 12

// Series is what you have (cash − owed on cards, sen) at the end of each day from First on, one value per day.
type Series struct {
	First string
	Sen   []int64
	Cash  int64 // the parts of the last value
	Owed  int64
	// Every day up to here is on statements; after it, some account's day rests on rows only Maybank2u has (drawn
	// violet). "" when no account has any.
	Confirmed string
}

// At is the value at the end of day d (false outside the series).
func (s Series) At(d string) (int64, bool) {
	i := daysBetween(s.First, d)
	if s.First == "" || i < 0 || i >= len(s.Sen) {
		return 0, false
	}
	return s.Sen[i], true
}

// Hold is a card charge the bank still lists as on hold: spent, not yet on the card's balance.
type Hold struct {
	Date string `json:"date"`
	Sen  int64  `json:"sen"` // money out, positive
	Name string `json:"name"`
}

// Line is one pay, as PayLines draws it: Sen[0] is payday morning (the day before's end), Sen[d+1] the end of day d.
type Line struct {
	Start string  `json:"start"`
	Sen   []int64 `json:"sen"`
}

// Glance is the running pay at a glance. Every amount is sen.
type Glance struct {
	Today     string `json:"today"`
	Confirmed string `json:"confirmed"` // Series.Confirmed
	Seen      string `json:"seen"`      // the last day the rows speak for
	WaitingN  int    `json:"waiting_n"` // rows only Maybank2u has so far (provisional.Read), which "what you have now" counts
	Payday    string `json:"payday"`    // the running pay began
	NextPay   string `json:"next_pay"`  // a guess (bills.Ahead): the earliest day of the month the last six salaries came on
	Day       int    `json:"day"`       // Seen as a day of the pay (0 = payday)

	// 1. A day's allowance.
	Now        int64 `json:"now"` // what you have at the end of Seen
	Cash       int64 `json:"cash"`
	Owed       int64 `json:"owed"`
	Holds      int64 `json:"holds"` // card charges on hold, not yet in Owed (one that is an expected bill counts there)
	HoldsN     int   `json:"holds_n"`
	Bills      int64 `json:"bills"` // bills expected from today until the next payday
	BillsN     int   `json:"bills_n"`
	Floor      int64 `json:"floor"`     // what you had the morning of this payday: the lowest the next one should find
	DaysLeft   int   `json:"days_left"` // today up to the day before the next payday
	Room       int64 `json:"room"`      // Now − Holds − Bills − Floor
	PerDay     int64 `json:"per_day"`   // Room / DaysLeft, never below zero
	UsualSpent int64 `json:"usual_spent"`

	// What the pay has spent so far, and where it went (internal/cycles).
	Spend *cycles.PaySpend `json:"spend,omitempty"`
	// The bills laid on the pay, from the last payday to the next: the Due lines "What's coming" lists.
	Ahead *bills.Ahead `json:"ahead,omitempty"`

	// 2. When it runs out.
	RanOut        string `json:"ran_out,omitempty"` // the first day of this pay that ended below zero
	RanOutDay     int    `json:"ran_out_day"`
	UsualRanOut   int    `json:"usual_ran_out"`          // middle of the past pays (a pay that never went below counts its length)
	WillRunOut    string `json:"will_run_out,omitempty"` // not yet below zero: the day it would be, at the usual pace (estimate)
	UsualPace     int64  `json:"usual_pace"`             // what you have falls by this much a day from here, usually (all in)
	AtUsual       int64  `json:"at_usual"`               // the morning of the next payday at that pace (estimate)
	AtAllowance   int64  `json:"at_allowance"`           // and spending PerDay (estimate; = Floor when Room ≥ 0)
	DaysToNextPay int    `json:"days_to_next_pay"`       // the next payday as a day of this pay

	// 3. Then and now.
	Past       []Line  `json:"past"` // the last finished pays, oldest first
	Middle     []int64 `json:"middle"`
	This       Line    `json:"this"`
	MiddleNow  int64   `json:"middle_now"`
	LastYear   *Line   `json:"last_year,omitempty"` // the pay that began about a year before this one
	LastYearAt *int64  `json:"last_year_at,omitempty"`
}

func day(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func daysBetween(a, b string) int { return int(day(b).Sub(day(a)).Hours() / 24) }

func addDays(s string, n int) string { return day(s).AddDate(0, 0, n).Format("2006-01-02") }

// mid is the lower middle of xs (no averaging, so figures stay whole sen).
func mid(xs []int64) int64 {
	s := append([]int64(nil), xs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[(len(s)-1)/2]
}

func midInt(xs []int) int {
	s := append([]int(nil), xs...)
	sort.Ints(s)
	return s[(len(s)-1)/2]
}

// line cuts one pay out of the series: from payday morning to the end of `last` (inclusive).
func line(s Series, start, last string) (Line, bool) {
	pre, ok := s.At(addDays(start, -1))
	if !ok {
		return Line{}, false
	}
	l := Line{Start: start, Sen: []int64{pre}}
	for d := start; d <= last; d = addDays(d, 1) {
		v, ok := s.At(d)
		if !ok {
			break
		}
		l.Sen = append(l.Sen, v)
	}
	return l, true
}

// ranOut is the first day of a pay that ended below zero, or -1.
func ranOut(l Line) int {
	for i := 1; i < len(l.Sen); i++ {
		if l.Sen[i] < 0 {
			return i - 1
		}
	}
	return -1
}

// Build lays the series on the pays. cs are the pay cycles (the running one last); ahead the bills until the next
// payday; holds the card charges on hold. It returns nil with no running pay or no series under it.
func Build(s Series, cs []*cycles.Cycle, ahead *bills.Ahead, holds []Hold, today, seen string) *Glance {
	if len(cs) == 0 || !cs[len(cs)-1].Open || ahead == nil {
		return nil
	}
	run := cs[len(cs)-1]
	this, ok := line(s, run.Start, seen)
	if !ok || len(this.Sen) < 2 {
		return nil
	}
	g := &Glance{Today: today, Confirmed: s.Confirmed, Seen: seen, Payday: run.Start, NextPay: ahead.To, Day: len(this.Sen) - 2, This: this,
		Past: []Line{}, Middle: []int64{}}
	k := g.Day + 1 // index of "now" in a line
	g.Now, g.Cash, g.Owed = this.Sen[k], s.Cash, s.Owed
	g.Floor = this.Sen[0]
	g.DaysToNextPay = daysBetween(run.Start, ahead.To)

	// 1. The allowance. A hold that is an expected card bill (same amount, within three days) is counted once, as the bill.
	expected := map[int]bool{}
	for _, d := range ahead.Due {
		if d.State == "expected" {
			g.BillsN++
		}
	}
	g.Bills = ahead.Expected
	for _, h := range holds {
		dup := false
		for i, d := range ahead.Due {
			if d.State == "expected" && d.Card && d.Amount == h.Sen && !expected[i] && abs(daysBetween(h.Date, d.Date)) <= 3 {
				expected[i], dup = true, true
				break
			}
		}
		if !dup {
			g.Holds += h.Sen
			g.HoldsN++
		}
	}
	g.DaysLeft = max(1, daysBetween(today, ahead.To))
	g.Room = g.Now - g.Holds - g.Bills - g.Floor
	if g.Room > 0 {
		g.PerDay = g.Room / int64(g.DaysLeft)
	}

	// The past pays, cut the same way.
	var done []*cycles.Cycle
	for _, c := range cs[:len(cs)-1] {
		if c.End != "" {
			done = append(done, c)
		}
	}
	if len(done) > Past {
		done = done[len(done)-Past:]
	}
	var paces, spent, nows []int64
	var runs []int
	for _, c := range done {
		l, ok := line(s, c.Start, addDays(c.End, -1))
		if !ok || len(l.Sen) != c.Days+1 {
			continue
		}
		g.Past = append(g.Past, l)
		if k < len(l.Sen) {
			nows = append(nows, l.Sen[k])
		}
		if n := len(l.Sen) - 1; n > k {
			paces = append(paces, (l.Sen[k]-l.Sen[n])/int64(n-k))
			// Day-to-day spending from this day of the pay on: what the cycle counts as spent, bills aside.
			var sp int64
			for _, ds := range [][]cycles.Day{c.Moves, c.Wait} {
				for _, d := range ds {
					if d.Day > g.Day {
						sp += d.Spent
					}
				}
			}
			spent = append(spent, sp/int64(n-k))
		}
		if d := ranOut(l); d >= 0 {
			runs = append(runs, d)
		} else {
			runs = append(runs, c.Days)
		}
	}
	if len(paces) > 0 {
		g.UsualPace, g.UsualSpent = mid(paces), mid(spent)
	}
	if len(runs) > 0 {
		g.UsualRanOut = midInt(runs)
	}
	if len(nows) > 0 {
		g.MiddleNow = mid(nows)
	}
	for x := 0; ; x++ {
		var vs []int64
		for _, l := range g.Past {
			if x < len(l.Sen) {
				vs = append(vs, l.Sen[x])
			}
		}
		if len(vs) < max(3, len(g.Past)/2) {
			break
		}
		g.Middle = append(g.Middle, mid(vs))
	}

	// 2. When it runs out.
	if d := ranOut(this); d >= 0 {
		g.RanOutDay, g.RanOut = d, addDays(run.Start, d)
	} else if g.UsualPace > 0 {
		n := int((g.Now + g.UsualPace - 1) / g.UsualPace) // whole days until below zero
		if d := addDays(seen, n); d < ahead.To {
			g.WillRunOut = d
		}
	}
	ahead2 := int64(g.DaysToNextPay - k) // days from the end of Seen to the morning of the next payday
	if ahead2 < 0 {
		ahead2 = 0
	}
	g.AtUsual = g.Now - g.UsualPace*ahead2
	g.AtAllowance = g.Now - g.Holds - g.Bills - g.PerDay*int64(g.DaysLeft)

	// 3. The pay about a year before this one (its start within 20 days of a year back).
	back := day(run.Start).AddDate(-1, 0, 0).Format("2006-01-02")
	best := 21
	for i := range cs {
		c := cs[i]
		if c.Open {
			continue
		}
		if d := abs(daysBetween(back, c.Start)); d < best {
			if l, ok := line(s, c.Start, addDays(c.End, -1)); ok {
				best, g.LastYear = d, &l
			}
		}
	}
	if g.LastYear != nil && k < len(g.LastYear.Sen) {
		v := g.LastYear.Sen[k]
		g.LastYearAt = &v
	}
	return g
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Load reads the series up to `last`: each cash account and card with printed statements, from its first
// statement's opening balance, moved by its statement rows and then by the rows Maybank2u listed at its latest visit
// that no statement holds yet (as the bridge does).
func Load(ctx context.Context, db *store.DB, last string) (Series, error) {
	type acct struct {
		card    bool
		opening int64
		first   string
	}
	accts := map[string]*acct{}
	rs, err := db.QueryContext(ctx, `
		SELECT a.account_number, a.account_type, s.starting_balance, coalesce(s.period_start, s.statement_date)
		FROM accounts a JOIN statements s ON s.account_number = a.account_number
		WHERE a.account_type IN ('cash', 'credit_card') AND s.balance_basis = 'printed'
		  AND s.statement_date = (SELECT min(statement_date) FROM statements t WHERE t.account_number = a.account_number AND t.balance_basis = 'printed')`)
	if err != nil {
		return Series{}, err
	}
	for rs.Next() {
		var n, t, first string
		var open int64
		if err := rs.Scan(&n, &t, &open, &first); err != nil {
			rs.Close()
			return Series{}, err
		}
		accts[n] = &acct{card: t == "credit_card", opening: open, first: first}
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return Series{}, err
	}
	if len(accts) == 0 {
		return Series{}, nil
	}

	// Each move by its day, in net-worth terms (a card's charge lowers what you have).
	type move struct {
		acct string
		date string
		sen  int64
	}
	var moves []move
	add := func(q string, args ...any) error {
		rs, err := db.QueryContext(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rs.Close()
		for rs.Next() {
			var n, d string
			var amt int64
			if err := rs.Scan(&n, &d, &amt); err != nil {
				return err
			}
			a, ok := accts[n]
			if !ok {
				continue
			}
			if a.card {
				amt = -amt
			}
			moves = append(moves, move{n, d, amt})
			if d < a.first {
				a.first = d
			}
		}
		return rs.Err()
	}
	if err := add(`SELECT r.account_number, r.date, r.amount FROM ledger_rows r JOIN statements s ON s.id = r.statement_id
	        WHERE s.balance_basis = 'printed'`); err != nil {
		return Series{}, err
	}
	if err := add(`
		SELECT p.account_number, p.date, p.amount
		FROM pending_sightings g JOIN pending_rows p ON p.key = g.key JOIN pending_matches m ON m.key = p.key
		WHERE p.state = 'posted' AND m.status <> 'matched'
		  AND g.snapshot_id = (SELECT max(snapshot_id) FROM feed_accounts f WHERE f.account_number = p.account_number)`); err != nil {
		return Series{}, err
	}
	// Each account's opening balance stands at the end of the day before its first row or statement.
	for n, a := range accts {
		v := a.opening
		if a.card {
			v = -v
		}
		moves = append(moves, move{n, addDays(a.first, -1), v})
	}

	s := Series{}
	if err := db.QueryRowContext(ctx, `SELECT coalesce(min(last), '') FROM (
		SELECT max(statement_date) AS last FROM statements
		WHERE balance_basis = 'printed' AND account_number IN (SELECT account_number FROM feed_accounts) GROUP BY account_number)`).Scan(&s.Confirmed); err != nil {
		return Series{}, err
	}
	for _, m := range moves {
		if s.First == "" || m.date < s.First {
			s.First = m.date
		}
	}
	n := daysBetween(s.First, last) + 1
	if n <= 0 {
		return Series{}, nil
	}
	by := make([]int64, n)
	for _, m := range moves {
		i := daysBetween(s.First, m.date)
		if i >= n {
			continue
		}
		by[i] += m.sen
		if accts[m.acct].card {
			s.Owed -= m.sen
		} else {
			s.Cash += m.sen
		}
	}
	s.Sen = make([]int64, n)
	var v int64
	for i := range by {
		v += by[i]
		s.Sen[i] = v
	}
	return s, nil
}

// Holds are the card charges Maybank2u still lists as on hold.
func Holds(ctx context.Context, db *store.DB) ([]Hold, error) {
	rs, err := db.QueryContext(ctx, `
		SELECT p.date, p.amount, p.description FROM pending_rows p JOIN pending_matches m ON m.key = p.key
		JOIN accounts a ON a.account_number = p.account_number
		WHERE p.state = 'held' AND m.status = 'held' AND a.account_type = 'credit_card' ORDER BY p.date`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []Hold
	for rs.Next() {
		var h Hold
		var desc sql.NullString
		if err := rs.Scan(&h.Date, &h.Sen, &desc); err != nil {
			return nil, err
		}
		h.Name = desc.String
		out = append(out, h)
	}
	return out, rs.Err()
}
