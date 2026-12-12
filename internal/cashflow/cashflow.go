// Package cashflow is "Cash flow" on the Overview: the money that came into and went out of your bank accounts each
// month, and the cash they held at the start and the end. Cards and the Touch 'n Go eWallet are outside it: a card
// purchase isn't cash until the card bill is paid, and paying the bill is money out here.
//
// A month's rows are those of its statements (every cash statement ends on the month's last day), so its start and
// end are the statements' printed balances, and start + net = end ties the rows to them (checks section 12). A month
// no statement holds yet reads the rows Maybank2u lists (violet), and its end is where they leave the cash: the
// balance Maybank2u shows today, when the bridge adds up.
//
// It reads and never writes.
package cashflow

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/flow"
	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Parts is a month's money in and out of the bank accounts, by what it did. Out figures are positive.
type Parts struct {
	// In: pay and other earnings (a reversal counts against it), money back from your own accounts and pockets
	// elsewhere, and the rest (refunds, card credits, rows not yet explained).
	Earned  int64 `json:"earned"`
	FromOwn int64 `json:"from_own"`
	OtherIn int64 `json:"other_in"`
	// Out: spending straight from the bank, card bills, loan and financing payments, money put into your own accounts
	// and pockets elsewhere, and rows not yet explained.
	Spent     int64 `json:"spent"`
	CardBills int64 `json:"card_bills"`
	Loans     int64 `json:"loans"`
	ToOwn     int64 `json:"to_own"`
	Unknown   int64 `json:"unknown"`
	// Moves between two of your bank accounts: nothing comes in or goes out, so only what's still in transit at the
	// month end shows (usually 0).
	Between int64 `json:"between"`
}

func (p Parts) In() int64  { return p.Earned + p.FromOwn + p.OtherIn }
func (p Parts) Out() int64 { return p.Spent + p.CardBills + p.Loans + p.ToOwn + p.Unknown }
func (p Parts) Net() int64 { return p.In() - p.Out() + p.Between }

// Month is one month of cash flow.
type Month struct {
	Month string `json:"month"`
	// Cash at the start and the end of the month, over every bank account.
	Start int64 `json:"start"`
	End   int64 `json:"end"`
	// From the statements, and from Maybank2u (rows no statement holds yet).
	Parts   Parts `json:"parts"`
	Waiting Parts `json:"waiting"`
	// The end leans on Maybank2u: some account's statement for the month isn't in yet.
	Seen bool `json:"seen"`
	// In, out and net over both, for the chart and the table.
	In  int64 `json:"in"`
	Out int64 `json:"out"`
	Net int64 `json:"net"`
	// What you owed on cards at the month's end, and the cash less it: the net position, card debt not counted as
	// money you have. OwedSeen: some card's balance leans on Maybank2u (no statement covers the month end yet).
	Owed     int64 `json:"owed"`
	Position int64 `json:"position"`
	OwedSeen bool  `json:"owed_seen"`
}

// Row is one bank-account row, as the sum needs it.
type Row struct {
	Account      string
	Month        string // the statement's month, or the row's own for a waiting row
	Amount       int64  // + in, − out (a bank account's sign)
	Flow         string
	Counterparty string
}

// Statement is a bank account's printed statement.
type Statement struct {
	Account, Month string
	Start, End     int64
}

// Add puts one row in its part. cash and cards are the account numbers of your bank accounts and cards.
func (p *Parts) Add(r Row, cash, cards map[string]bool) {
	other := strings.TrimPrefix(r.Counterparty, "account:")
	if r.Flow == "internal" && strings.HasPrefix(r.Counterparty, "account:") && cash[other] {
		p.Between += r.Amount
		return
	}
	if r.Flow == "income" {
		p.Earned += r.Amount
		return
	}
	if r.Amount >= 0 {
		if r.Flow == "internal" {
			p.FromOwn += r.Amount
		} else {
			p.OtherIn += r.Amount
		}
		return
	}
	out := -r.Amount
	switch r.Flow {
	case "expense":
		p.Spent += out
	case "debt_service":
		if strings.HasPrefix(r.Counterparty, "card:") || (strings.HasPrefix(r.Counterparty, "account:") && cards[other]) {
			p.CardBills += out
		} else {
			p.Loans += out
		}
	case "internal":
		p.ToOwn += out
	default:
		p.Unknown += out
	}
}

// Build: the months from the first statement to the last month with a statement or a waiting row. Each account
// carries its last statement's closing balance through a month it has no statement for, moved by its waiting rows.
func Build(stmts []Statement, rows, waiting []Row, cash, cards map[string]bool) []Month {
	if len(stmts) == 0 {
		return nil
	}
	first, last := stmts[0].Month, stmts[0].Month
	byAcct := map[string]map[string]Statement{}
	lastStmt := map[string]string{}
	for _, s := range stmts {
		if s.Month < first {
			first = s.Month
		}
		if s.Month > last {
			last = s.Month
		}
		if byAcct[s.Account] == nil {
			byAcct[s.Account] = map[string]Statement{}
		}
		byAcct[s.Account][s.Month] = s
		if s.Month > lastStmt[s.Account] {
			lastStmt[s.Account] = s.Month
		}
	}
	for _, r := range waiting {
		if r.Month > last {
			last = r.Month
		}
	}
	accts := make([]string, 0, len(byAcct))
	for a := range byAcct {
		accts = append(accts, a)
	}
	sort.Strings(accts)

	parts := map[string]*Parts{}
	wait := map[string]*Parts{}
	waitNet := map[string]map[string]int64{} // month → account → net of its waiting rows
	get := func(m map[string]*Parts, k string) *Parts {
		if m[k] == nil {
			m[k] = &Parts{}
		}
		return m[k]
	}
	for _, r := range rows {
		get(parts, r.Month).Add(r, cash, cards)
	}
	for _, r := range waiting {
		get(wait, r.Month).Add(r, cash, cards)
		if waitNet[r.Month] == nil {
			waitNet[r.Month] = map[string]int64{}
		}
		waitNet[r.Month][r.Account] += r.Amount
	}

	carry := map[string]int64{}
	opened := map[string]bool{}
	var out []Month
	for m := first; m <= last; m = next(m) {
		mo := Month{Month: m}
		for _, a := range accts {
			if s, ok := byAcct[a][m]; ok {
				mo.Start += s.Start
				mo.End += s.End
				carry[a], opened[a] = s.End, true
				continue
			}
			if !opened[a] {
				continue // not opened yet
			}
			mo.Start += carry[a]
			if m > lastStmt[a] {
				mo.Seen = true
				carry[a] += waitNet[m][a]
			}
			mo.End += carry[a]
		}
		if p := parts[m]; p != nil {
			mo.Parts = *p
		}
		if p := wait[m]; p != nil {
			mo.Waiting = *p
		}
		mo.In = mo.Parts.In() + mo.Waiting.In()
		mo.Out = mo.Parts.Out() + mo.Waiting.Out()
		mo.Net = mo.Parts.Net() + mo.Waiting.Net()
		out = append(out, mo)
	}
	return out
}

func next(m string) string {
	y, _ := strconv.Atoi(m[:4])
	mm, _ := strconv.Atoi(m[5:7])
	if mm == 12 {
		y, mm = y+1, 0
	}
	return fmt.Sprintf("%04d-%02d", y, mm+1)
}

// Card is a card row Maybank2u lists that no statement holds yet: what it adds to what you owe (the issuer's sign).
type Card struct {
	Account, Date string
	Amount        int64
}

// Owe fills in each month's owed on cards and net position. Each card's balance at the month end is its statements
// cut at that day by the rows' dates (flow.OwedAt); where no statement covers the month end yet, the rows Maybank2u
// lists up to it are added, so the latest month owes what Maybank2u shows. Loans are left out: no balance for them is
// printed.
func Owe(ms []Month, stmts []flow.Statement, rows []flow.Row, waiting []Card) {
	for i := range ms {
		m := &ms[i]
		end := monthEnd(m.Month)
		for _, b := range flow.OwedAt(rows, stmts, m.Month) {
			m.Owed += b.Amount
			if b.Complete {
				continue
			}
			m.OwedSeen = true
			for _, w := range waiting {
				if w.Account == b.Account && w.Date <= end {
					m.Owed += w.Amount
				}
			}
		}
		m.Position = m.End - m.Owed
	}
}

func monthEnd(m string) string {
	t, err := time.Parse("2006-01", m)
	if err != nil {
		return m + "-31"
	}
	return t.AddDate(0, 1, -1).Format("2006-01-02")
}

// Load reads the bank accounts' printed statements and rows (each in its statement's month), and the waiting rows
// Maybank2u lists for them (each in its own month).
func Load(ctx context.Context, db *store.DB) ([]Month, error) {
	cash, cards := map[string]bool{}, map[string]bool{}
	rs, err := db.QueryContext(ctx, `SELECT account_number, account_type FROM accounts WHERE account_type IN ('cash', 'credit_card')`)
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var n, t string
		if err := rs.Scan(&n, &t); err != nil {
			rs.Close()
			return nil, err
		}
		if t == "cash" {
			cash[n] = true
		} else {
			cards[n] = true
		}
	}
	rs.Close()

	var stmts []Statement
	rs, err = db.QueryContext(ctx, `SELECT s.account_number, substr(s.statement_date, 1, 7), s.starting_balance, s.ending_balance
		FROM statements s JOIN accounts a ON a.account_number = s.account_number
		WHERE a.account_type = 'cash' AND s.balance_basis = 'printed' ORDER BY s.statement_date`)
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var s Statement
		if err := rs.Scan(&s.Account, &s.Month, &s.Start, &s.End); err != nil {
			rs.Close()
			return nil, err
		}
		stmts = append(stmts, s)
	}
	rs.Close()

	var rows []Row
	rs, err = db.QueryContext(ctx, `SELECT r.account_number, substr(r.statement_date, 1, 7), r.amount, coalesce(d.flow_type, 'unknown'),
		       coalesce(d.counterparty, '')
		FROM rows_v r LEFT JOIN derived d ON d.key = r.key
		WHERE r.account_type = 'cash' AND r.balance_basis = 'printed'`)
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var r Row
		if err := rs.Scan(&r.Account, &r.Month, &r.Amount, &r.Flow, &r.Counterparty); err != nil {
			rs.Close()
			return nil, err
		}
		rows = append(rows, r)
	}
	rs.Close()

	var waiting []Row
	if pv, err := provisional.Read(ctx, db); err == nil {
		for _, x := range pv.Rows {
			if x.AccountType == "cash" && len(x.Date) >= 7 {
				waiting = append(waiting, Row{Account: x.Account, Month: x.Date[:7], Amount: x.Amount, Flow: x.Flow, Counterparty: x.Counterparty})
			}
		}
	}
	// The card rows Maybank2u counts in the balance it shows and no statement holds: those waiting for one, and those
	// its statement left out (checks section 12 warns of them), as "What you have" (internal/glance) reads them.
	var waitingCards []Card
	rs, err = db.QueryContext(ctx, `SELECT p.account_number, p.date, p.amount
		FROM pending_sightings g JOIN pending_rows p ON p.key = g.key JOIN pending_matches m ON m.key = p.key
		JOIN accounts a ON a.account_number = p.account_number
		WHERE a.account_type = 'credit_card' AND p.state = 'posted' AND m.status <> 'matched'
		  AND g.snapshot_id = (SELECT max(snapshot_id) FROM feed_accounts f WHERE f.account_number = p.account_number)`)
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var c Card
		if err := rs.Scan(&c.Account, &c.Date, &c.Amount); err != nil {
			rs.Close()
			return nil, err
		}
		waitingCards = append(waitingCards, c)
	}
	rs.Close()
	ms := Build(stmts, rows, waiting, cash, cards)

	// What you owed on cards at each month end: the cards' statements and rows.
	all, err := flow.LoadStatements(ctx, db)
	if err != nil {
		return nil, err
	}
	var cardStmts []flow.Statement
	for _, s := range all {
		if s.Type == "credit_card" {
			cardStmts = append(cardStmts, s)
		}
	}
	var cardRows []flow.Row
	rs, err = db.QueryContext(ctx, `SELECT account_number, date, statement_date, nwe FROM rows_v
		WHERE account_type = 'credit_card' AND balance_basis = 'printed'`)
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var r flow.Row
		if err := rs.Scan(&r.Account, &r.Date, &r.StatementDate, &r.NWE); err != nil {
			rs.Close()
			return nil, err
		}
		cardRows = append(cardRows, r)
	}
	rs.Close()
	Owe(ms, cardStmts, cardRows, waitingCards)
	return ms, nil
}
