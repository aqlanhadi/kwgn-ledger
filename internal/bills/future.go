package bills

import "sort"

// The months to come: what the running bills will take each month, by kind, until the last plan or loan ends. A plan
// or loan stops after its last slice (Term, Number and Next); everything else is assumed to go on at its latest
// amount. A forecast, never a figure from a statement.

// FutureMonth is one month to come, in sen by kind.
type FutureMonth struct {
	Month         string `json:"month"` // YYYY-MM
	Loan          int64  `json:"loan"`
	Instalment    int64  `json:"instalment"`
	Rent          int64  `json:"rent"`
	Subscriptions int64  `json:"subscriptions"` // subscriptions and other bills
}

// Total is the month's bills.
func (m FutureMonth) Total() int64 { return m.Loan + m.Instalment + m.Rent + m.Subscriptions }

// Ending is a plan or loan's last month.
type Ending struct {
	Bill   string `json:"bill"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Amount int64  `json:"amount"`
	Last   string `json:"last"` // YYYY-MM of the last payment
}

// Future holds the months from From on, at least 12 and three past the last ending (at most 120).
type Future struct {
	Months []FutureMonth `json:"months"`
	Ends   []Ending      `json:"ends"`
}

// FutureOf projects the running bills from month from (YYYY-MM).
func FutureOf(bs []*Bill, from string) *Future {
	f := &Future{Months: []FutureMonth{}, Ends: []Ending{}}
	last := map[string]string{} // bill → its last month, for plans and loans that end
	upTo := monthBack(from, -11)
	for _, b := range bs {
		if (b.State != OnTrack && b.State != Late) || b.Term == 0 || b.Number >= b.Term || b.Next == "" {
			continue
		}
		l := monthBack(b.Next[:7], -(b.Term - b.Number - 1))
		if l < from {
			continue // its last slice was due before the months shown
		}
		last[b.ID] = l
		f.Ends = append(f.Ends, Ending{Bill: b.ID, Name: b.Name, Kind: b.Kind, Amount: b.Amount, Last: l})
		upTo = max(upTo, monthBack(l, -3))
	}
	upTo = min(upTo, monthBack(from, -119))
	for m := from; m <= upTo; m = monthBack(m, -1) {
		fm := FutureMonth{Month: m}
		for _, b := range bs {
			if b.State != OnTrack && b.State != Late {
				continue
			}
			if l, ok := last[b.ID]; ok && m > l {
				continue
			}
			if b.Term > 0 && b.Number >= b.Term {
				continue
			}
			switch b.Kind {
			case Loan:
				fm.Loan += b.Amount
			case Instalment:
				fm.Instalment += b.Amount
			case Rent:
				fm.Rent += b.Amount
			default:
				fm.Subscriptions += b.Amount
			}
		}
		f.Months = append(f.Months, fm)
	}
	sort.SliceStable(f.Ends, func(i, j int) bool {
		if f.Ends[i].Last != f.Ends[j].Last {
			return f.Ends[i].Last < f.Ends[j].Last
		}
		return f.Ends[i].Name < f.Ends[j].Name
	})
	return f
}
