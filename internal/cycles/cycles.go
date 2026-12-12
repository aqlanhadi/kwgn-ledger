// Package cycles cuts the ledger into pay cycles for "How fast each pay goes": a cycle runs from the day a salary
// lands to the day before the next one, so a salary that comes on the 23rd one month and the 29th the next still
// lines up at day 0.
//
// A salary is a row layer 2 read as earned from an employer (counterparty "payroll:…"). One starts a new cycle when
// it is at least half the last salary and comes 20 days or more after the cycle began; a smaller one (a claim, an
// allowance) or one soon after (a bonus a week later) is more pay in the cycle it lands in.
//
// What a cycle's line counts, from all accounts at once, by net-worth effect: earned (up), spent and paid down debt
// (down), not yet explained (either way). Moving money between your own accounts is left out, and paying a card
// bill cancels (the cash leg out, the card leg in), so card spending counts once, on the day of the charge. Spent
// and paid down debt are split into bills (rows with a standing commitment, as on the Bills page) and the rest.
//
// It reads, never writes. Checks section 7 ties the cycles to the rows dated from the first payday on.
package cycles

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Row is what a cycle needs of one transaction.
type Row struct {
	Key          string
	Date         string // YYYY-MM-DD
	Flow         string // flow_type
	NWE          int64  // net-worth effect, sen: + in, − out
	Commitment   string
	Counterparty string
	Provisional  bool // from Maybank2u, not on a statement yet
	// The top of the row's category (Food, Home …): its id and name, 0 and "" with no category, or with one that is for
	// another kind of money than the row did (Review's "category doesn't fit"). Used only by Spent.
	CategoryRoot int64
	CategoryName string
}

// Day is what moved on one day of a cycle. Bills and Spent are money out (positive); Earned is money in beyond the
// salary that began the cycle; Other is not yet explained, by net-worth effect.
type Day struct {
	Day    int   `json:"day"` // 0 = payday
	Bills  int64 `json:"bills"`
	Spent  int64 `json:"spent"`
	Earned int64 `json:"earned"`
	Other  int64 `json:"other"`
}

// Cycle is one pay.
type Cycle struct {
	Start  string `json:"start"`          // payday
	End    string `json:"end,omitempty"`  // the next payday (not in this cycle); "" while it runs
	Days   int    `json:"days"`           // its length; for the running one, days so far up to the last day seen
	Salary int64  `json:"salary"`         // the row that began it
	Payer  string `json:"payer"`          // the employer, as layer 2 named it
	Rows   int    `json:"rows"`           // rows counted (internal moves aside)
	Moves  []Day  `json:"moves"`          // by day, confirmed rows
	Wait   []Day  `json:"pending"`        // by day, rows not on a statement yet
	Open   bool   `json:"open,omitempty"` // the running cycle
	// The salary itself is from Maybank2u, not on a statement yet.
	SalaryPending bool `json:"salary_pending,omitempty"`
}

// Totals of a cycle's confirmed and pending moves (salary aside).
func (c *Cycle) Totals() (bills, spent, earned, other int64) {
	for _, ds := range [][]Day{c.Moves, c.Wait} {
		for _, d := range ds {
			bills += d.Bills
			spent += d.Spent
			earned += d.Earned
			other += d.Other
		}
	}
	return
}

const minGap = 20 // days before another salary can start a new cycle

func isSalary(r Row) bool {
	return r.Flow == "income" && r.NWE > 0 && strings.HasPrefix(r.Counterparty, "payroll:")
}

func day(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func daysBetween(a, b string) int { return int(day(b).Sub(day(a)).Hours() / 24) }

// Build cuts rows into cycles. asOf (YYYY-MM-DD, see SeenUntil) bounds the running cycle. Rows before the first payday belong to
// no cycle.
func Build(rows []Row, asOf string) []*Cycle {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Date < rows[j].Date })
	// Paydays.
	var starts []int
	for i, r := range rows {
		if !isSalary(r) {
			continue
		}
		if len(starts) == 0 {
			starts = append(starts, i)
			continue
		}
		last := rows[starts[len(starts)-1]]
		if daysBetween(last.Date, r.Date) >= minGap && 2*r.NWE >= last.NWE {
			starts = append(starts, i)
		}
	}
	if len(starts) == 0 {
		return nil
	}
	// A cycle is the days from its payday up to the next one, whatever order a day's rows came in.
	var out []*Cycle
	isStart := map[int]bool{}
	for n, si := range starts {
		isStart[si] = true
		s := rows[si]
		c := &Cycle{Start: s.Date, Salary: s.NWE, Payer: strings.TrimPrefix(s.Counterparty, "payroll:"), SalaryPending: s.Provisional,
			Moves: []Day{}, Wait: []Day{}}
		if n+1 < len(starts) {
			c.End = rows[starts[n+1]].Date
			c.Days = daysBetween(c.Start, c.End)
		} else {
			c.Open = true
			c.Days = daysBetween(c.Start, asOf) + 1
		}
		out = append(out, c)
	}
	k := 0
	for i, r := range rows {
		if isStart[i] || r.Flow == "internal" || r.Date < out[0].Start {
			continue
		}
		for k+1 < len(out) && r.Date >= out[k+1].Start {
			k++
		}
		c := out[k]
		d := daysBetween(c.Start, r.Date)
		if c.Open && d+1 > c.Days {
			c.Days = d + 1 // a row dated after asOf: keep it inside
		}
		ds := &c.Moves
		if r.Provisional {
			ds = &c.Wait
		}
		j := len(*ds) - 1
		for j >= 0 && (*ds)[j].Day > d {
			j--
		}
		if j < 0 || (*ds)[j].Day != d {
			*ds = append(*ds, Day{})
			copy((*ds)[j+2:], (*ds)[j+1:])
			(*ds)[j+1] = Day{Day: d}
			j++
		}
		x := &(*ds)[j]
		switch r.Flow {
		case "income":
			x.Earned += r.NWE
		case "expense", "debt_service":
			if r.Commitment != "" {
				x.Bills -= r.NWE
			} else {
				x.Spent -= r.NWE
			}
		default:
			x.Other += r.NWE
		}
		c.Rows++
	}
	return out
}

// Load reads the confirmed rows (layer 1 + 2 + 3).
func Load(ctx context.Context, db *store.DB) ([]Row, error) {
	rs, err := db.QueryContext(ctx, `SELECT l.key, l.date, coalesce(l.flow_type, 'unknown'), l.nwe, coalesce(l.commitment, ''), coalesce(l.counterparty, ''),
	        coalesce(rc.id, 0), coalesce(rc.name, '')
	        FROM ledger_v l LEFT JOIN categories_v c ON c.id = l.category_id AND c.flow_type = l.flow_type -- a category for another kind of money counts as none, as on Review
	        LEFT JOIN categories_v rc ON rc.depth = 0 AND rc.path = CASE WHEN instr(c.path, ' › ') > 0 THEN substr(c.path, 1, instr(c.path, ' › ') - 1) ELSE c.path END
	        ORDER BY l.date, l.key`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []Row
	for rs.Next() {
		var r Row
		if err := rs.Scan(&r.Key, &r.Date, &r.Flow, &r.NWE, &r.Commitment, &r.Counterparty, &r.CategoryRoot, &r.CategoryName); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

// SeenUntil is the last day the ledger can speak for: the newest row, or the day of the latest Maybank2u visit,
// whichever is later, and never after today. The running cycle's line stops there, so a day nothing has been read
// for yet doesn't look like a day nothing was spent.
func SeenUntil(ctx context.Context, db *store.DB) string {
	var rows, visit string
	db.QueryRowContext(ctx, `SELECT coalesce(max(date), '') FROM ledger_v`).Scan(&rows)
	db.QueryRowContext(ctx, `SELECT coalesce(max(date(captured_at, '+8 hours')), '') FROM feed_snapshots`).Scan(&visit)
	d := rows
	if visit > d {
		d = visit
	}
	if t := Today(); d == "" || d > t {
		d = t
	}
	return d
}

// Today in Malaysia, where the money is.
func Today() string { return time.Now().UTC().Add(8 * time.Hour).Format("2006-01-02") }

// Paydays are the cycles' first days, oldest first.
func Paydays(cs []*Cycle) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Start)
	}
	return out
}
