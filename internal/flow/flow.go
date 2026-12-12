// Package flow draws a period as one picture: what came in, which accounts it
// passed through, where it went. A port of kwgn-ios's FlowModel (S17 / D35):
// the picture is a PARTITION of the period's rows and nothing else. Every link
// is a sum of rows' net-worth effect, a residual is a grey node at its true
// size, and nothing is invented to make a column add up. Conservation proves it
// against figures computed straight from the rows (and checks section 7 runs it
// for every month).
//
// Three columns. Left: income by top-level category, money paid back to you,
// your own money coming in from somewhere the ledger does not hold, "From what
// you had" (an account that fell), "Owed on cards" (a card that rose), and the
// grey residuals. Middle: the accounts; a transfer between two of them (both
// legs seen: layer 2's paired tier) is a link between them, drawn once from the
// sender. Right: spending by top-level category, money moved to your own
// savings elsewhere, loans paid, "Still in your accounts" (an account that
// rose), "Paid down debt: cards" (a card that fell), and the grey residuals.
//
// Differences from the app: the ledger knows where off-ledger money went, so
// "somewhere kwgn can't see" becomes "Moved to your own: savings and accounts" and "Paid down debt: loans" (parts of a flow that come in are named for
// what they are: "From your own accounts", "Borrowed, or loan money back"),
// with the buckets as members; and a category whose refunds exceed its
// spending in an account becomes money paid back to you on the left, since a
// link is never negative.
package flow

import (
	"context"
	"fmt"
	"sort"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Row is what the flow reads from one ledger row.
type Row struct {
	Key, Account, AccountName, AccountType, Date string
	StatementDate                                string // the statement it was printed on
	NWE                                          int64
	Flow, Source, Counterparty                   string
	Category, CategoryName                       string // top level; "" when none (or it contradicts the row's flow)
	CounterAccount, CounterDate                  string // for paired rows: the other leg's account and date
}

// Load reads every row (the flow of any period is cut from these).
func Load(ctx context.Context, db *store.DB) ([]Row, error) {
	rs, err := db.QueryContext(ctx, `
		SELECT l.key, l.account_number, l.account_name, l.account_type, l.date, l.statement_date, l.nwe,
		       coalesce(l.flow_type, 'unknown'), coalesce(l.flow_source, 'unknown'), coalesce(l.counterparty, ''),
		       coalesce(CASE WHEN c.flow_type = l.flow_type THEN coalesce(top.id, c.id) END, 0),
		       coalesce(CASE WHEN c.flow_type = l.flow_type THEN coalesce(top.name, c.name) END, ''),
		       coalesce(o.account_number, ''), coalesce(o.date, '')
		FROM ledger_v l
		LEFT JOIN categories_v c ON c.id = l.category_id
		LEFT JOIN categories top ON top.id = (SELECT CASE WHEN x.parent_id IS NULL THEN x.id ELSE x.parent_id END FROM categories x WHERE x.id = l.category_id)
		LEFT JOIN ledger_rows o ON o.key = l.counterpart_key AND l.flow_source = 'paired'
		ORDER BY l.date, l.account_number, l.key`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []Row
	for rs.Next() {
		var r Row
		var cat int64
		if err := rs.Scan(&r.Key, &r.Account, &r.AccountName, &r.AccountType, &r.Date, &r.StatementDate, &r.NWE, &r.Flow, &r.Source,
			&r.Counterparty, &cat, &r.CategoryName, &r.CounterAccount, &r.CounterDate); err != nil {
			return nil, err
		}
		if cat != 0 {
			r.Category = fmt.Sprint(cat)
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

// Column of a node.
const (
	Sources  = 0
	Accounts = 1
	Sinks    = 2
)

// Node kinds (the page colours by kind).
const (
	KindIncome    = "income"
	KindAccount   = "account"
	KindSpending  = "spending"
	KindBalancing = "balancing" // what an account's own rise or fall, or your own money elsewhere, balances against
	KindResidual  = "residual"  // grey: money the ledger cannot place
	KindAttention = "attention" // "No category yet"
)

// Member is one part of a node that groups several (a category merged into
// "Everything else", a savings bucket, a category paid back).
type Member struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Amount int64  `json:"amount"`
}

// Node of the picture. Amounts in sen.
type Node struct {
	ID          string   `json:"id"`
	Column      int      `json:"column"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Amount      int64    `json:"amount"`
	Members     []Member `json:"members,omitempty"`
	MovedWithin int64    `json:"moved_within,omitempty"` // an account: money moved between its own two legs
	Account     string   `json:"account,omitempty"`
	AccountType string   `json:"account_type,omitempty"`
}

// Link between two nodes; always positive.
type Link struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Amount int64  `json:"amount"`
}

// Figures are the period's totals computed straight from the rows, the
// second road the flow is checked against.
type Figures struct {
	Income     int64            `json:"income"`
	Spending   int64            `json:"spending"` // net of refunds
	UnknownIn  int64            `json:"unknown_in"`
	UnknownOut int64            `json:"unknown_out"`
	Delta      map[string]int64 `json:"-"` // per account: Σ nwe
	Rows       int              `json:"rows"`
	Cards      []Card           `json:"cards"` // each credit card with rows in the period
}

// Card is what happened on one credit card in the period, read from its rows:
// what was spent on it (net of refunds), what was paid into it, what it sent
// to your own money elsewhere (a wallet reload, a loan payment), and how much
// what you owe on it changed. Change = PaidIn − Spent − MovedOut + Other,
// where Other is every other row on the card (cashback, rows not explained
// yet). Change > 0: you owe less; Change < 0: you owe more.
type Card struct {
	Account  string `json:"account"`
	Name     string `json:"name"`
	Spent    int64  `json:"spent"`
	PaidIn   int64  `json:"paid_in"`
	MovedOut int64  `json:"moved_out"`
	Other    int64  `json:"other"`
	Change   int64  `json:"change"`
}

// Flow is the picture of a period [From, To] (months, YYYY-MM, inclusive).
type Flow struct {
	From    string    `json:"from"`
	To      string    `json:"to"`
	Nodes   []Node    `json:"nodes"`
	Links   []Link    `json:"links"`
	Figures Figures   `json:"figures"`
	Owed    []Balance `json:"owed"`  // what you owe on each card at the end of the period (OwedAt; set by the caller)
	Books   []Book    `json:"books"` // each account: opening, in, out, closing (Books; set by the caller)
}

// MaxCategoryNodes: more categories than this on a side and the smallest merge
// into "Everything else" (which counts among them and holds at least two).
// The names of the kinds of money, the same as the web app's flowWords (web/src/format.ts): a node that is part of
// a flow says the flow's name first and qualifies it.
const (
	nameOwn     = "Moved to your own"
	nameDebt    = "Paid down debt"
	nameUnknown = "Not yet explained"
)

const MaxCategoryNodes = 7

// Node ids.
const (
	IncomeElse, IncomeNone, PaidBack = "in.else", "in.none", "in.paidback"
	SpendElse, SpendNone             = "out.else", "out.none"
	FromWhatYouHad, OwedOnCards      = "in.had", "in.owed"
	StillInAccounts, CardPaidDown    = "out.still", "out.cardpaid"
	FromOwn, ToOwn                   = "in.own", "out.own"
	DebtIn, DebtPaid                 = "in.debt", "out.debt"
	UnknownIn, UnknownOut            = "in.unknown", "out.unknown"
	TransitIn, TransitOut            = "in.transit", "out.transit"
)

func accountID(a string) string { return "acct:" + a }
func incomeID(c string) string  { return "in.cat:" + c }
func spendID(c string) string   { return "out.cat:" + c }

func month(date string) string { return date[:7] }

// Build draws the rows dated in [from, to] (months).
func Build(all []Row, from, to string) *Flow { return build(all, from, to, nil) }

// build, with like: the categories are grouped as in like (a category like names keeps its own node, one like put in
// "Everything else" goes there too), so two pictures of the same period can be drawn as one.
func build(all []Row, from, to string, like *Flow) *Flow {
	f := &Flow{From: from, To: to, Nodes: []Node{}, Links: []Link{}}
	in := func(d string) bool { m := month(d); return m >= from && m <= to }
	var rows []Row
	for _, r := range all {
		if in(r.Date) {
			rows = append(rows, r)
		}
	}
	f.Figures.Delta = map[string]int64{}
	f.Figures.Rows = len(rows)

	type acct struct{ name, typ string }
	accts := map[string]acct{}
	var acctOrder []string
	// Per account and category: net spending, income.
	spend := map[[2]string]int64{}
	income := map[[2]string]int64{}
	catName := map[string]string{"": "No category yet"}

	amounts := map[[2]string]int64{}
	var linkOrder [][2]string
	link := func(from, to string, amount int64) {
		if amount == 0 {
			return
		}
		k := [2]string{from, to}
		if _, ok := amounts[k]; !ok {
			linkOrder = append(linkOrder, k)
		}
		amounts[k] += amount
	}
	members := map[string]map[string]int64{} // node id -> member key -> amount
	member := func(node, key string, amount int64) {
		if members[node] == nil {
			members[node] = map[string]int64{}
		}
		members[node][key] += amount
	}
	within := map[string]int64{}
	cards := map[string]*Card{}

	for _, r := range rows {
		if _, ok := accts[r.Account]; !ok {
			accts[r.Account] = acct{r.AccountName, r.AccountType}
			acctOrder = append(acctOrder, r.Account)
		}
		f.Figures.Delta[r.Account] += r.NWE
		me := accountID(r.Account)
		if r.AccountType == "credit_card" {
			c := cards[r.Account]
			if c == nil {
				c = &Card{Account: r.Account, Name: r.AccountName}
				cards[r.Account] = c
			}
			moved := (r.Flow == "internal" || r.Flow == "debt_service") && !(r.Source == "paired" && r.CounterAccount == r.Account)
			switch {
			case r.Flow == "expense":
				c.Spent -= r.NWE
			case moved && r.NWE > 0:
				c.PaidIn += r.NWE
			case moved:
				c.MovedOut -= r.NWE
			}
		}
		switch r.Flow {
		case "income":
			f.Figures.Income += r.NWE
			income[[2]string{r.Account, r.Category}] += r.NWE
			catName[r.Category] = r.CategoryName
		case "expense":
			f.Figures.Spending -= r.NWE
			spend[[2]string{r.Account, r.Category}] -= r.NWE
			if r.Category != "" {
				catName[r.Category] = r.CategoryName
			}
		case "unknown":
			if r.NWE > 0 {
				f.Figures.UnknownIn += r.NWE
				link(UnknownIn, me, r.NWE)
			} else {
				f.Figures.UnknownOut -= r.NWE
				link(me, UnknownOut, -r.NWE)
			}
		case "internal", "debt_service":
			if r.Source == "paired" && r.CounterAccount != "" {
				otherIn := in(r.CounterDate)
				switch {
				case r.NWE < 0 && otherIn && r.CounterAccount == r.Account:
					within[r.Account] -= r.NWE
				case r.NWE < 0 && otherIn:
					link(me, accountID(r.CounterAccount), -r.NWE)
				case r.NWE < 0:
					link(me, TransitOut, -r.NWE)
				case r.NWE > 0 && otherIn:
					// the sender's leg draws this link (or counted it as within)
				case r.NWE > 0:
					link(TransitIn, me, r.NWE)
				}
				continue
			}
			out, back := ToOwn, FromOwn
			if r.Flow == "debt_service" {
				out, back = DebtPaid, DebtIn
			}
			cp := r.Counterparty
			if r.NWE < 0 {
				link(me, out, -r.NWE)
				member(out, cp, -r.NWE)
			} else {
				link(back, me, r.NWE)
				member(back, cp, r.NWE)
			}
		}
	}

	// Categories: top level, the smallest of a side merged past the limit.
	plan := func(by map[[2]string]int64, prefix, elseID string) (named map[string]bool, merged map[string]bool) {
		if like != nil {
			return planLike(by, like, prefix, elseID)
		}
		tot := map[string]int64{}
		for k, v := range by {
			if k[1] != "" {
				tot[k[1]] += v
			}
		}
		type kv struct {
			k string
			v int64
		}
		var ranked []kv
		for k, v := range tot {
			if v > 0 {
				ranked = append(ranked, kv{k, v})
			}
		}
		sort.Slice(ranked, func(i, j int) bool {
			if ranked[i].v != ranked[j].v {
				return ranked[i].v > ranked[j].v
			}
			return ranked[i].k < ranked[j].k
		})
		named, merged = map[string]bool{}, map[string]bool{}
		for i, x := range ranked {
			if len(ranked) > MaxCategoryNodes && i >= MaxCategoryNodes-1 {
				merged[x.k] = true
			} else {
				named[x.k] = true
			}
		}
		return
	}
	_, inMerged := plan(income, "in.cat:", IncomeElse)
	_, outMerged := plan(spend, "out.cat:", SpendElse)

	sortedKeys := func(m map[[2]string]int64) [][2]string {
		var ks [][2]string
		for k := range m {
			ks = append(ks, k)
		}
		sort.Slice(ks, func(i, j int) bool {
			if ks[i][0] != ks[j][0] {
				return ks[i][0] < ks[j][0]
			}
			return ks[i][1] < ks[j][1]
		})
		return ks
	}
	for _, k := range sortedKeys(income) {
		a, c, v := k[0], k[1], income[k]
		switch {
		case c == "":
			link(IncomeNone, accountID(a), v)
		case inMerged[c]:
			link(IncomeElse, accountID(a), v)
			member(IncomeElse, c, v)
		default:
			link(incomeID(c), accountID(a), v)
		}
	}
	for _, k := range sortedKeys(spend) {
		a, c, v := k[0], k[1], spend[k]
		if v < 0 { // more paid back than spent here: money in
			link(PaidBack, accountID(a), -v)
			member(PaidBack, c, -v)
			continue
		}
		switch {
		case c == "":
			link(accountID(a), SpendNone, v)
		case outMerged[c]:
			link(accountID(a), SpendElse, v)
			member(SpendElse, c, v)
		default:
			link(accountID(a), spendID(c), v)
		}
	}

	// Balance: what each account itself rose or fell by.
	sort.Strings(acctOrder)
	f.Figures.Cards = []Card{}
	for _, a := range acctOrder {
		if c := cards[a]; c != nil {
			c.Change = f.Figures.Delta[a]
			c.Other = c.Change - c.PaidIn + c.Spent + c.MovedOut
			f.Figures.Cards = append(f.Figures.Cards, *c)
		}
	}
	for _, a := range acctOrder {
		d, card := f.Figures.Delta[a], accts[a].typ == "credit_card"
		switch {
		case d > 0 && card:
			link(accountID(a), CardPaidDown, d)
		case d > 0:
			link(accountID(a), StillInAccounts, d)
		case d < 0 && card:
			link(OwedOnCards, accountID(a), -d)
		case d < 0:
			link(FromWhatYouHad, accountID(a), -d)
		}
	}

	for _, k := range linkOrder {
		if v := amounts[k]; v != 0 {
			f.Links = append(f.Links, Link{From: k[0], To: k[1], Amount: v})
		}
	}

	// Nodes: only what has money in it; a node's amount is read back from its links.
	inTotal, outTotal := map[string]int64{}, map[string]int64{}
	for _, l := range f.Links {
		outTotal[l.From] += l.Amount
		inTotal[l.To] += l.Amount
	}
	memberList := func(id string) []Member {
		var ms []Member
		for k, v := range members[id] {
			name := k
			if n, ok := catName[k]; ok {
				name = n
			}
			ms = append(ms, Member{Key: k, Name: name, Amount: v})
		}
		sort.Slice(ms, func(i, j int) bool {
			if ms[i].Amount != ms[j].Amount {
				return ms[i].Amount > ms[j].Amount
			}
			return ms[i].Key < ms[j].Key
		})
		return ms
	}
	add := func(id string, col int, kind, name string) {
		amt := outTotal[id]
		if col == Sinks {
			amt = inTotal[id]
		}
		if amt != 0 {
			f.Nodes = append(f.Nodes, Node{ID: id, Column: col, Kind: kind, Name: name, Amount: amt, Members: memberList(id)})
		}
	}
	// Category nodes, largest first.
	catNodes := func(prefix string, col int, kind string, totals map[string]int64) {
		type kv struct {
			id, c string
			v     int64
		}
		var xs []kv
		for id, v := range totals {
			if len(id) > len(prefix) && id[:len(prefix)] == prefix {
				xs = append(xs, kv{id, id[len(prefix):], v})
			}
		}
		sort.Slice(xs, func(i, j int) bool {
			if xs[i].v != xs[j].v {
				return xs[i].v > xs[j].v
			}
			return xs[i].id < xs[j].id
		})
		for _, x := range xs {
			add(x.id, col, kind, catName[x.c])
		}
	}
	catNodes("in.cat:", Sources, KindIncome, outTotal)
	add(IncomeElse, Sources, KindIncome, "Everything else")
	add(PaidBack, Sources, KindIncome, "Paid back to you")
	add(FromOwn, Sources, KindBalancing, "From your own accounts")
	add(DebtIn, Sources, KindBalancing, "Borrowed, or loan money back")
	add(FromWhatYouHad, Sources, KindBalancing, "From what you had")
	add(OwedOnCards, Sources, KindBalancing, "Owed on cards")
	add(IncomeNone, Sources, KindAttention, "No category yet")
	add(UnknownIn, Sources, KindResidual, nameUnknown)
	add(TransitIn, Sources, KindResidual, "Sent before this period")
	for _, a := range acctOrder {
		id := accountID(a)
		f.Nodes = append(f.Nodes, Node{ID: id, Column: Accounts, Kind: KindAccount, Name: accts[a].name, Amount: inTotal[id],
			MovedWithin: within[a], Account: a, AccountType: accts[a].typ})
	}
	catNodes("out.cat:", Sinks, KindSpending, inTotal)
	add(SpendElse, Sinks, KindSpending, "Everything else")
	add(ToOwn, Sinks, KindBalancing, nameOwn+": savings and accounts")
	add(DebtPaid, Sinks, KindBalancing, nameDebt+": loans")
	add(StillInAccounts, Sinks, KindBalancing, "Still in your accounts")
	add(CardPaidDown, Sinks, KindBalancing, nameDebt+": cards")
	add(SpendNone, Sinks, KindAttention, "No category yet")
	add(UnknownOut, Sinks, KindResidual, nameUnknown)
	add(TransitOut, Sinks, KindResidual, "Arrives after this period")
	return f
}

// Conservation lists every tie that does not hold, to the sen; empty when the
// picture is exactly the period. Each tie is checked against the figures read
// straight from the rows, never against the flow itself.
func (f *Flow) Conservation() []string {
	var p []string
	check := func(name string, a, b int64) {
		if a != b {
			p = append(p, fmt.Sprintf("%s: %d != %d", name, a, b))
		}
	}
	inSum, outSum := map[string]int64{}, map[string]int64{}
	byID := map[string]Node{}
	for _, n := range f.Nodes {
		byID[n.ID] = n
	}
	for _, l := range f.Links {
		if l.Amount <= 0 {
			p = append(p, fmt.Sprintf("link %s -> %s is %d", l.From, l.To, l.Amount))
		}
		if _, ok := byID[l.From]; !ok {
			p = append(p, "link from a missing node "+l.From)
		}
		if _, ok := byID[l.To]; !ok {
			p = append(p, "link to a missing node "+l.To)
		}
		outSum[l.From] += l.Amount
		inSum[l.To] += l.Amount
	}
	var left, right, incomeNodes, spendNodes, paidBack int64
	for _, n := range f.Nodes {
		switch n.Column {
		case Accounts:
			check("account "+n.ID+": in vs out", inSum[n.ID], outSum[n.ID])
		case Sources:
			check("source "+n.ID+": amount vs out", n.Amount, outSum[n.ID])
			check("source "+n.ID+": links in", inSum[n.ID], 0)
			left += n.Amount
			if n.Kind == KindIncome && n.ID != PaidBack || n.ID == IncomeNone {
				incomeNodes += n.Amount
			}
			if n.ID == PaidBack {
				paidBack = n.Amount
			}
		case Sinks:
			check("sink "+n.ID+": amount vs in", n.Amount, inSum[n.ID])
			check("sink "+n.ID+": links out", outSum[n.ID], 0)
			right += n.Amount
			if n.Kind == KindSpending || n.ID == SpendNone {
				spendNodes += n.Amount
			}
		}
	}
	check("left column vs right column", left, right)
	check("income nodes vs income", incomeNodes, f.Figures.Income)
	check("spending nodes − paid back vs spending", spendNodes-paidBack, f.Figures.Spending)
	check("not explained yet, in", byID[UnknownIn].Amount, f.Figures.UnknownIn)
	check("not explained yet, out", byID[UnknownOut].Amount, f.Figures.UnknownOut)
	// Each account: its real money in minus out (balancing links aside) is what it rose or fell by.
	balancing := map[string]bool{FromWhatYouHad: true, OwedOnCards: true, StillInAccounts: true, CardPaidDown: true}
	for a, d := range f.Figures.Delta {
		id := accountID(a)
		if _, ok := byID[id]; !ok {
			p = append(p, "account "+a+" has rows and no node")
			continue
		}
		var realIn, realOut int64
		for _, l := range f.Links {
			if l.To == id && !balancing[l.From] {
				realIn += l.Amount
			}
			if l.From == id && !balancing[l.To] {
				realOut += l.Amount
			}
		}
		check("account "+a+": Σ in − Σ out vs its change", realIn-realOut, d)
	}
	// Each card's figures, read from its rows, against the picture's bands: what it spent, what was paid
	// into it (from an account, before the period, or from your own money elsewhere), what it owes.
	for _, c := range f.Figures.Cards {
		id := accountID(c.Account)
		var spent, paidIn, movedOut, change int64
		for _, l := range f.Links {
			switch {
			case l.From == id && (byID[l.To].Kind == KindSpending || l.To == SpendNone):
				spent += l.Amount
			case l.To == id && l.From == PaidBack:
				spent -= l.Amount
			case l.To == id && (byID[l.From].Column == Accounts || l.From == TransitIn || l.From == FromOwn || l.From == DebtIn):
				paidIn += l.Amount
			case l.From == id && (byID[l.To].Column == Accounts || l.To == TransitOut || l.To == ToOwn || l.To == DebtPaid):
				movedOut += l.Amount
			case l.From == id && l.To == CardPaidDown:
				change += l.Amount
			case l.To == id && l.From == OwedOnCards:
				change -= l.Amount
			}
		}
		check("card "+c.Account+": spent vs its spending bands", spent, c.Spent)
		check("card "+c.Account+": paid in vs the bands into it", paidIn, c.PaidIn)
		check("card "+c.Account+": moved out vs the bands out of it", movedOut, c.MovedOut)
		check("card "+c.Account+": change vs paid off / owed", change, c.Change)
		check("card "+c.Account+": change vs its rows", c.Change, f.Figures.Delta[c.Account])
	}
	return p
}
