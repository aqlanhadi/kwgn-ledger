package flow

import (
	"context"
	"fmt"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// The books of a period: each account's balance at the start and the end,
// taken from the banks' printed statements, and the money in and out between,
// taken from the rows. The two roads meet: opening + in − out = closing.

// Statement is an account's printed statement: its balance on its date.
type Statement struct {
	Account, Name, Type, Date string
	Ending                    int64 // in sen, the issuer's sign (a card: what you owed, positive)
}

// LoadStatements reads every printed statement, oldest first per account.
func LoadStatements(ctx context.Context, db *store.DB) ([]Statement, error) {
	rs, err := db.QueryContext(ctx, `
		SELECT s.account_number, a.name, a.account_type, s.statement_date, s.ending_balance
		FROM statements s JOIN accounts a ON a.account_number = s.account_number
		WHERE s.balance_basis = 'printed'
		ORDER BY s.account_number, s.statement_date`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []Statement
	for rs.Next() {
		var s Statement
		if err := rs.Scan(&s.Account, &s.Name, &s.Type, &s.Date, &s.Ending); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rs.Err()
}

// Balance is an account's balance at the end of a month, in the issuer's sign
// (a card's is what you owed). Complete: every row dated up to that day is on
// a statement already. Otherwise no statement after the month end is in yet,
// and the balance is the latest statement's, as of its date (AsOf); no row
// dated after it is in the ledger either.
type Balance struct {
	Account  string `json:"account"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Amount   int64  `json:"amount"`
	AsOf     string `json:"as_of"`
	Complete bool   `json:"complete"`
}

// NWE is the balance's effect on net worth: a card's is minus what you owed.
func (b Balance) NWE() int64 {
	if b.Type == "credit_card" {
		return -b.Amount
	}
	return b.Amount
}

func monthEnd(m string) string {
	t, err := time.Parse("2006-01", m)
	if err != nil {
		return m + "-31"
	}
	return t.AddDate(0, 1, -1).Format("2006-01-02")
}

func addMonth(m string, k int) string {
	t, err := time.Parse("2006-01", m)
	if err != nil {
		return m
	}
	return t.AddDate(0, k, 0).Format("2006-01")
}

// balanceAt: one account's balance at the end of month m. It starts from the
// first statement printed on or after the month end, takes back that statement's
// rows (and earlier ones') dated after the month end, and adds any later
// statement's rows dated before it, so a statement date mid-month is no
// matter. ss is the account's statements, oldest first; rows may hold others.
func balanceAt(ss []Statement, rows []Row, m string) Balance {
	end := monthEnd(m)
	anchor, complete := ss[len(ss)-1], false
	for _, s := range ss {
		if s.Date >= end { // a statement dated on the month end holds every row up to it
			anchor, complete = s, true
			break
		}
	}
	b := Balance{Account: anchor.Account, Name: anchor.Name, Type: anchor.Type, Amount: anchor.Ending, AsOf: anchor.Date, Complete: complete}
	if complete {
		b.AsOf = end
	}
	sign := int64(1) // a row's amount in the issuer's sign
	if anchor.Type == "credit_card" {
		sign = -1
	}
	for _, r := range rows {
		if r.Account != anchor.Account {
			continue
		}
		switch {
		case r.StatementDate <= anchor.Date && r.Date > b.AsOf:
			b.Amount -= sign * r.NWE // a row after the cut, taken back
		case r.StatementDate > anchor.Date && r.Date <= b.AsOf:
			b.Amount += sign * r.NWE // a row before the cut, printed later
		}
	}
	return b
}

func byAccount(stmts []Statement) (map[string][]Statement, []string) {
	m := map[string][]Statement{}
	var order []string
	for _, s := range stmts {
		if _, ok := m[s.Account]; !ok {
			order = append(order, s.Account)
		}
		m[s.Account] = append(m[s.Account], s)
	}
	return m, order
}

// BalancesAt is every account's balance at the end of month m: each account
// with a printed statement dated in m or before, but not a closed one (its
// last statement over a month before m, with nothing in it).
func BalancesAt(rows []Row, stmts []Statement, m string) []Balance {
	by, order := byAccount(stmts)
	out := []Balance{}
	for _, a := range order {
		ss := by[a]
		if month(ss[0].Date) > m {
			continue // not open yet
		}
		b := balanceAt(ss, rows, m)
		if !b.Complete && b.Amount == 0 && month(b.AsOf) < addMonth(m, -1) {
			continue
		}
		out = append(out, b)
	}
	return out
}

// OwedAt is what you owed on each credit card at the end of month m.
func OwedAt(rows []Row, stmts []Statement, m string) []Balance {
	out := []Balance{}
	for _, b := range BalancesAt(rows, stmts, m) {
		if b.Type == "credit_card" {
			out = append(out, b)
		}
	}
	return out
}

// BalanceTies lists every account and month where the balance at the month's
// end, less the balance a month earlier, is not that account's rows dated in
// the month (two roads: the statements' printed balances, and the rows).
func BalanceTies(rows []Row, stmts []Statement) (n int, problems []string) {
	if len(stmts) == 0 {
		return 0, nil
	}
	first, last := "9999-99", "0000-00"
	for _, s := range stmts {
		first, last = min(first, month(s.Date)), max(last, month(s.Date))
	}
	moved := map[[2]string]int64{} // account, month → Σ nwe
	for _, r := range rows {
		moved[[2]string{r.Account, month(r.Date)}] += r.NWE
	}
	for m := first; m <= last; m = addMonth(m, 1) {
		prev := map[string]Balance{}
		for _, b := range BalancesAt(rows, stmts, addMonth(m, -1)) {
			prev[b.Account] = b
		}
		for _, b := range BalancesAt(rows, stmts, m) {
			p, ok := prev[b.Account]
			if !ok || !b.Complete || !p.Complete {
				continue
			}
			n++
			if got := b.NWE() - p.NWE(); got != moved[[2]string{b.Account, m}] {
				problems = append(problems, fmt.Sprintf("%s %s: balance moved %d, rows %d", b.Account, m, got, moved[[2]string{b.Account, m}]))
			}
		}
	}
	return
}

// Book is one account over a period. Opening and Closing come from the
// statements, In and Out from the rows dated in the period; all in net-worth
// terms (a card's balance is minus what you owed; In is what lowered it).
// Printed is false for an account no issuer prints a balance for (the TnG
// eWallet): it has rows, and no balance to tie them to.
type Book struct {
	Account   string `json:"account"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Printed   bool   `json:"printed"`
	Opening   int64  `json:"opening"`
	OpeningAt string `json:"opening_at"`
	In        int64  `json:"in"`
	Out       int64  `json:"out"`
	Rows      int    `json:"rows"`
	Closing   int64  `json:"closing"`
	ClosingAt string `json:"closing_at"`
	Complete  bool   `json:"complete"` // the closing is the period end's (else the latest statement's)
}

// Books is every account with rows in the months [from, to], or a balance at
// the end of it.
func Books(rows []Row, stmts []Statement, from, to string) []Book {
	by, order := byAccount(stmts)
	books := map[string]*Book{}
	var keys []string
	get := func(a, name, typ string) *Book {
		if b, ok := books[a]; ok {
			return b
		}
		b := &Book{Account: a, Name: name, Type: typ}
		books[a] = b
		keys = append(keys, a)
		return b
	}
	for _, a := range order {
		for _, x := range BalancesAt(rows, stmts, to) {
			if x.Account == a {
				get(a, x.Name, x.Type)
			}
		}
	}
	for _, r := range rows {
		if m := month(r.Date); m < from || m > to {
			continue
		}
		b := get(r.Account, r.AccountName, r.AccountType)
		b.Rows++
		if r.NWE > 0 {
			b.In += r.NWE
		} else {
			b.Out -= r.NWE
		}
	}
	out := []Book{}
	for _, a := range keys {
		b := books[a]
		if ss := by[a]; len(ss) > 0 {
			o, c := balanceAt(ss, rows, addMonth(from, -1)), balanceAt(ss, rows, to)
			b.Printed = true
			b.Opening, b.OpeningAt = o.NWE(), o.AsOf
			b.Closing, b.ClosingAt, b.Complete = c.NWE(), c.AsOf, c.Complete
		}
		out = append(out, *b)
	}
	return out
}
