package bills

import (
	"sort"
	"strconv"
)

// The pay cycle as one line, from the last salary to the next: what the bills already took since payday, and what
// they're expected to take on each day until the next one. Expected payments are a forecast from each bill's usual
// day and latest amount, never a figure from a statement; they're drawn apart from the payments seen.

// Due is one bill on one day of the cycle.
type Due struct {
	Date   string `json:"date"`
	Bill   string `json:"bill"` // Bill.ID
	Name   string `json:"name"`
	Amount int64  `json:"amount"` // sen, money out positive
	Card   bool   `json:"card,omitempty"`
	// "paid" (on a statement), "pending" (only Maybank2u has it so far), "expected" (from today on), "not_seen" (its
	// day passed this cycle and no payment is seen yet: a statement may still bring it).
	State string `json:"state"`
	Late  bool   `json:"late,omitempty"` // the bill is behind (Bill.State Late)
}

// Ahead is the line from the last payday (From) to the next one (To, a guess: the earliest day of the month the
// last six salaries came on). Due holds the bills in date order; Expected is what's due from Today up to, not
// including, To, and ExpectedCard the part that goes on a card (cash leaves with the card bill, later).
type Ahead struct {
	Today        string `json:"today"`
	From         string `json:"from"`
	To           string `json:"to"`
	PayDay       int    `json:"pay_day"`               // the day of the month To was read from
	SalaryLate   bool   `json:"salary_late,omitempty"` // To has come and gone with no salary seen
	Due          []Due  `json:"due"`
	Expected     int64  `json:"expected"`
	ExpectedCard int64  `json:"expected_card"`
}

// settled: a payment seen within this many days of a bill's usual day is that day's payment (paid early or late).
const settled = 10

// AheadOf lays the bills on the cycle. paydays are the salary dates, oldest first; the last one starts the cycle.
// It returns nil with no payday, or when today is before it.
func AheadOf(bs []*Bill, paydays []string, today string) *Ahead {
	if len(paydays) == 0 || today < paydays[len(paydays)-1] {
		return nil
	}
	from := paydays[len(paydays)-1]
	pd := 31
	for _, p := range paydays[max(0, len(paydays)-6):] {
		d, _ := strconv.Atoi(p[8:10])
		pd = min(pd, d)
	}
	to := addMonth(from, pd)
	a := &Ahead{Today: today, From: from, To: to, PayDay: pd, Due: []Due{}}
	if to <= today {
		a.SalaryLate, a.To = true, today
	}
	for _, b := range bs {
		card := b.AccountType == "credit_card"
		// Payments seen this cycle, one per day (a plan's slice and its interest line together).
		type pay struct {
			amt     int64
			pending bool
		}
		pays := map[string]*pay{}
		var seen []string // every payment date, for settling the usual days
		for _, rs := range [][]Row{b.Rows, b.waiting} {
			for _, r := range rs {
				seen = append(seen, r.Date)
				if r.Date < from || r.Date >= a.To {
					continue
				}
				p := pays[r.Date]
				if p == nil {
					p = &pay{}
					pays[r.Date] = p
				}
				p.amt += r.Paid
				p.pending = p.pending || r.Provisional
			}
		}
		for d, p := range pays {
			st := "paid"
			if p.pending {
				st = "pending"
			}
			a.Due = append(a.Due, Due{Date: d, Bill: b.ID, Name: b.Name, Amount: p.amt, Card: card, State: st})
		}
		if b.State != OnTrack && b.State != Late {
			continue
		}
		// The usual day in each month the cycle touches, unless a payment near it is seen.
		for m := from[:7]; m <= a.To[:7]; m = monthBack(m, -1) {
			d := dayIn(m, b.Day)
			if d < from || d >= a.To || near(seen, d) {
				continue
			}
			st := "expected"
			if d < today {
				st = "not_seen"
			}
			a.Due = append(a.Due, Due{Date: d, Bill: b.ID, Name: b.Name, Amount: b.Amount, Card: card, State: st, Late: b.State == Late})
			if st == "expected" {
				a.Expected += b.Amount
				if card {
					a.ExpectedCard += b.Amount
				}
			}
		}
	}
	sort.SliceStable(a.Due, func(i, j int) bool {
		if a.Due[i].Date != a.Due[j].Date {
			return a.Due[i].Date < a.Due[j].Date
		}
		if a.Due[i].Amount != a.Due[j].Amount {
			return a.Due[i].Amount > a.Due[j].Amount
		}
		return a.Due[i].Bill < a.Due[j].Bill
	})
	return a
}

func near(dates []string, d string) bool {
	lo, hi := addDays(d, -settled), addDays(d, settled)
	for _, x := range dates {
		if x >= lo && x <= hi {
			return true
		}
	}
	return false
}
