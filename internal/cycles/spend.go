package cycles

import "sort"

// What a pay spent: the rows that did "Spent" (flow `expense`, bills among them; paying down debt is not in it), by
// net-worth effect, so a refund takes from it. The same rule as every other Spent figure.
//
// The confirmed rows are statement rows; the waiting rows (Provisional) are drawn apart and never added to them.

// Sum is money and the rows it is made of.
type Sum struct {
	Sen  int64 `json:"sen"`
	Rows int   `json:"rows"`
}

// Spent is what the rows dated from..to (both included) spent: confirmed, and waiting for a statement.
func Spent(rows []Row, from, to string) (conf, wait Sum) {
	for _, r := range rows {
		if r.Flow != "expense" || r.Date < from || r.Date > to {
			continue
		}
		s := &conf
		if r.Provisional {
			s = &wait
		}
		s.Sen -= r.NWE
		s.Rows++
	}
	return
}

// CategorySpend is one top-level category's share of a pay's spending. ID 0 is spending with no category.
type CategorySpend struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Sen      int64  `json:"sen"`
	Rows     int    `json:"rows"`
	WaitSen  int64  `json:"wait_sen"`
	WaitRows int    `json:"wait_rows"`
}

// SpentByCategory splits Spent by the top of each row's category, largest first (confirmed plus waiting).
func SpentByCategory(rows []Row, from, to string) []CategorySpend {
	by := map[int64]*CategorySpend{}
	for _, r := range rows {
		if r.Flow != "expense" || r.Date < from || r.Date > to {
			continue
		}
		c := by[r.CategoryRoot]
		if c == nil {
			c = &CategorySpend{ID: r.CategoryRoot, Name: r.CategoryName}
			by[r.CategoryRoot] = c
		}
		if r.Provisional {
			c.WaitSen -= r.NWE
			c.WaitRows++
		} else {
			c.Sen -= r.NWE
			c.Rows++
		}
	}
	out := make([]CategorySpend, 0, len(by))
	for _, c := range by {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := out[i].Sen+out[i].WaitSen, out[j].Sen+out[j].WaitSen; a != b {
			return a > b
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// PaySpend is what the running pay has spent so far, against the last pay by the same day, and where it went.
type PaySpend struct {
	From string `json:"from"` // payday
	To   string `json:"to"`   // the last day seen
	Conf Sum    `json:"conf"`
	Wait Sum    `json:"wait"`
	// The pay before, from its payday to the same day number (or its last day, if it was shorter).
	LastFrom string `json:"last_from,omitempty"`
	LastTo   string `json:"last_to,omitempty"`
	LastConf Sum    `json:"last_conf"`
	LastWait Sum    `json:"last_wait"`
	// Like for like: this pay's spending counting the waiting rows, less the last pay's by the same day counting its own
	// (Conf + Wait − LastConf − LastWait). The confirmed figure alone says less when the statements cover only part of
	// the days seen, so the comparison is made of the full ones.
	Vs int64 `json:"vs"`
	// This pay's spending by the top of each category, largest first, every category and none.
	Categories []CategorySpend `json:"categories"`
}

// PaySpendOf reads the running pay (the last cycle) up to `seen`. nil with no running pay.
func PaySpendOf(rows []Row, cs []*Cycle, seen string) *PaySpend {
	if len(cs) == 0 || !cs[len(cs)-1].Open {
		return nil
	}
	run := cs[len(cs)-1]
	p := &PaySpend{From: run.Start, To: seen}
	p.Conf, p.Wait = Spent(rows, p.From, p.To)
	p.Categories = SpentByCategory(rows, p.From, p.To)
	if len(cs) >= 2 {
		last := cs[len(cs)-2]
		n := daysBetween(run.Start, seen)
		p.LastFrom, p.LastTo = last.Start, day(last.Start).AddDate(0, 0, n).Format("2006-01-02")
		if end := day(last.End).AddDate(0, 0, -1).Format("2006-01-02"); last.End != "" && p.LastTo > end {
			p.LastTo = end
		}
		p.LastConf, p.LastWait = Spent(rows, p.LastFrom, p.LastTo)
		p.Vs = p.Conf.Sen + p.Wait.Sen - p.LastConf.Sen - p.LastWait.Sen
	}
	return p
}
