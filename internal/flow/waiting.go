package flow

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// The rows Maybank2u lists that no statement holds yet (provisional) get a picture of their own, built and checked
// exactly as the statements' one, and the page draws the two together: the waiting share in violet, beside the
// confirmed bands and never inside them. Neither picture's figures change the other's.

// FromWaiting reads the waiting rows the way Load reads ledger rows. A transfer between your own accounts is drawn
// between them only when both legs are waiting; one whose other leg is on a statement already is money moved to or
// from your own, since that leg belongs to the confirmed picture.
func FromWaiting(ctx context.Context, db *store.DB, ws []provisional.Row) ([]Row, error) {
	top := map[int64][2]string{}
	rs, err := db.QueryContext(ctx, `SELECT c.id, coalesce(p.id, c.id), coalesce(p.name, c.name)
		FROM categories c LEFT JOIN categories p ON p.id = c.parent_id`)
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var id, tid int64
		var name string
		if err := rs.Scan(&id, &tid, &name); err != nil {
			rs.Close()
			return nil, err
		}
		top[id] = [2]string{fmt.Sprint(tid), name}
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return nil, err
	}
	byKey := map[string]provisional.Row{}
	for _, w := range ws {
		byKey["pending:"+w.Key] = w
	}
	out := make([]Row, 0, len(ws))
	for _, w := range ws {
		r := Row{Key: "pending:" + w.Key, Account: w.Account, AccountName: w.AccountName, AccountType: w.AccountType,
			Date: w.Date, NWE: w.NWE, Flow: w.Flow, Source: w.Source, Counterparty: w.Counterparty}
		if w.CategoryID != nil {
			t := top[*w.CategoryID]
			r.Category, r.CategoryName = t[0], t[1]
		}
		// With no other account, Build draws a paired row as money moved to or from your own.
		if o, ok := byKey[w.CounterpartKey]; ok && w.Source == "paired" {
			r.CounterAccount, r.CounterDate = o.Account, o.Date
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

// BuildLike draws rows as Build does, grouping the categories as like does.
func BuildLike(all []Row, from, to string, like *Flow) *Flow { return build(all, from, to, like) }

// planLike: a category like has a node for keeps one; one like merged into "Everything else" goes there; one like
// never saw keeps its own node unless like already has "Everything else" (then it joins it).
func planLike(by map[[2]string]int64, like *Flow, prefix, elseID string) (named, merged map[string]bool) {
	has := map[string]bool{}
	for _, n := range like.Nodes {
		has[n.ID] = true
	}
	named, merged = map[string]bool{}, map[string]bool{}
	for k := range by {
		c := k[1]
		switch {
		case c == "":
		case has[prefix+c] || !has[elseID]:
			named[c] = true
		default:
			merged[c] = true
		}
	}
	return
}

// ChartNode is a node as drawn: Amount is the confirmed and waiting money together (it sizes the bar), Pending the
// waiting share. Members are both together too.
type ChartNode struct {
	Node
	Pending int64 `json:"pending,omitempty"`
}

// ChartLink is one band: confirmed, or waiting (Pending), never both.
type ChartLink struct {
	Link
	Pending bool `json:"pending,omitempty"`
}

// Chart is the two pictures drawn as one.
type Chart struct {
	Nodes []ChartNode `json:"nodes"`
	Links []ChartLink `json:"links"`
}

// Merge draws the confirmed picture with the waiting one beside it.
func Merge(conf, wait *Flow) *Chart {
	c := &Chart{Nodes: []ChartNode{}, Links: []ChartLink{}}
	at := map[string]int{}
	add := func(n Node, pending bool) {
		i, ok := at[n.ID]
		if !ok {
			at[n.ID] = len(c.Nodes)
			cn := ChartNode{Node: n}
			cn.Members = append([]Member(nil), n.Members...)
			cn.Amount = 0
			c.Nodes = append(c.Nodes, cn)
			i = at[n.ID]
		} else {
			cn := &c.Nodes[i]
			for _, m := range n.Members {
				j := -1
				for k := range cn.Members {
					if cn.Members[k].Key == m.Key {
						j = k
					}
				}
				if j < 0 {
					cn.Members = append(cn.Members, m)
				} else {
					cn.Members[j].Amount += m.Amount
				}
			}
			cn.MovedWithin += n.MovedWithin
		}
		c.Nodes[i].Amount += n.Amount
		if pending {
			c.Nodes[i].Pending += n.Amount
		}
	}
	for _, n := range conf.Nodes {
		add(n, false)
	}
	for _, n := range wait.Nodes {
		add(n, true)
	}
	for _, l := range conf.Links {
		c.Links = append(c.Links, ChartLink{Link: l})
	}
	for _, l := range wait.Links {
		c.Links = append(c.Links, ChartLink{Link: l, Pending: true})
	}
	// The order Build gives each column, over both pictures: by kind, categories largest first, accounts by number.
	sort.SliceStable(c.Nodes, func(i, j int) bool {
		a, b := c.Nodes[i], c.Nodes[j]
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		if ra, rb := rank(a.ID), rank(b.ID); ra != rb {
			return ra < rb
		}
		if a.Column == Accounts {
			return a.ID < b.ID
		}
		if a.Amount != b.Amount {
			return a.Amount > b.Amount
		}
		return a.ID < b.ID
	})
	for i := range c.Nodes {
		sort.Slice(c.Nodes[i].Members, func(x, y int) bool {
			ms := c.Nodes[i].Members
			if ms[x].Amount != ms[y].Amount {
				return ms[x].Amount > ms[y].Amount
			}
			return ms[x].Key < ms[y].Key
		})
	}
	return c
}

var ranks = map[string]int{
	IncomeElse: 1, PaidBack: 2, FromOwn: 3, DebtIn: 4, FromWhatYouHad: 5, OwedOnCards: 6, IncomeNone: 7, UnknownIn: 8, TransitIn: 9,
	SpendElse: 1, ToOwn: 2, DebtPaid: 3, StillInAccounts: 4, CardPaidDown: 5, SpendNone: 6, UnknownOut: 7, TransitOut: 8,
}

func rank(id string) int {
	if strings.HasPrefix(id, "in.cat:") || strings.HasPrefix(id, "out.cat:") || strings.HasPrefix(id, "acct:") {
		return 0
	}
	return ranks[id]
}

// Ties lists every way the chart fails to be the two pictures side by side, to the sen: each node's bands, all of
// them and the waiting ones alone, add up to its amount and its waiting share.
func (c *Chart) Ties() []string {
	var p []string
	in, out, pin, pout := map[string]int64{}, map[string]int64{}, map[string]int64{}, map[string]int64{}
	for _, l := range c.Links {
		in[l.To] += l.Amount
		out[l.From] += l.Amount
		if l.Pending {
			pin[l.To] += l.Amount
			pout[l.From] += l.Amount
		}
	}
	for _, n := range c.Nodes {
		var all, wait int64
		switch n.Column {
		case Sources:
			all, wait = out[n.ID], pout[n.ID]
		case Sinks:
			all, wait = in[n.ID], pin[n.ID]
		default:
			if in[n.ID] != out[n.ID] || pin[n.ID] != pout[n.ID] {
				p = append(p, fmt.Sprintf("account %s: in %d / out %d, waiting in %d / out %d", n.ID, in[n.ID], out[n.ID], pin[n.ID], pout[n.ID]))
			}
			all, wait = in[n.ID], pin[n.ID]
		}
		if all != n.Amount || wait != n.Pending {
			p = append(p, fmt.Sprintf("node %s: bands %d (waiting %d) vs %d (waiting %d)", n.ID, all, wait, n.Amount, n.Pending))
		}
	}
	return p
}
