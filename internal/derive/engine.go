// Package derive rebuilds layer 2: what each ledger row did to net worth, how
// that was decided, who the other side was, and which standing commitment it
// belongs to. Layer 2 is a function of layer 1 plus your rules; it is dropped
// and recomputed whole, never patched.
//
// THE CONFIDENCE LADDER, strongest first. A later tier never overwrites an
// earlier one, and a tier may only claim a row if it can say why in a form
// someone else can check. Everything else stays 'unknown', which is a real
// answer: the honest size of what has not been worked out yet.
//
//	manual        you decided, on that row (a row override with a flow)
//	structural    true from the account type alone: a card debit IS a purchase
//	paired        both legs found in the ledger, mutually nearest; counterpart recorded
//	counterparty  the bank's own template names you or an instrument you own,
//	              or an operation code proves a merchant (terminal, QR, TnG purchase)
//	recurring     salary, by cadence on a business giro rail
//	rule          your layer-2 rules; may claim only rows still unknown
//	(reversal)    the bank says it returned a payment: the credit takes that
//	              payment's reading so the two cancel. Recorded as counterparty
//	              (the bank's own template), with the payment as counterpart;
//	              runs last because it inherits a verdict.
//	unknown       nothing above could
//
// Deliberately NOT evidence: direction words ("TRANSFER FROM A/C" is boilerplate
// chosen by the row's own type), rail prefixes (IBK/FPX name the network, not
// the purpose), and tags (what money was FOR is opinion; this layer settles
// what it DID).
//
// Port of kwgn-accounting-poc/classify.py, checked row by row against it
// (`kwgn-ledger parity`). Every deliberate difference is listed in
// docs/DESIGN.md under *Divergences from classify.py*.
package derive

import (
	"strings"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/rules"
)

// Version of the derivation logic, recorded with every run.
const Version = "2026.11.25-1"

// Row is a ledger row as the engine sees it.
type Row struct {
	Key, Account, AccountType, Date, Type, Desc, OpCode string
	Day                                                 time.Time
	Amount                                              int64
	Descs                                               []string

	// computed once
	party, memo, rail, slot, payee string
	reload                         bool
}

// Claim is a layer-2 verdict on one row.
type Claim struct {
	Flow, Source, Basis         string
	Counterparty                string // "" = none
	CounterpartKey              string
	RuleID                      int64
	Commitment, CommitmentBasis string
}

// Result of a rebuild.
type Result struct {
	Claims map[string]*Claim // by row key; rows absent are unknown
	Rows   []*Row
	Auto   map[string]*Auto
	Stats  Stats
}

// Auto is what layer-3 rules assign to a row.
type Auto struct {
	CategoryID, CategoryRule int64
	Name                     string
	NameRule                 int64
	Labels                   map[string]int64
}

// Override is a row decision from layer 3 that layer 2 must honour.
type Override struct {
	Flow, Destination, Note string
}

// Input to a rebuild.
type Input struct {
	Rows       []*Row
	Rules      []rules.Rule // enabled, sorted by priority, name
	Overrides  map[string]Override
	OwnerNames []string
}

// Stats summarises a run.
type Stats struct {
	Rows          int            `json:"rows"`
	ByTier        map[string]int `json:"by_tier"`
	ByFlow        map[string]int `json:"by_flow"`
	PocketsFolded int            `json:"pockets_folded"`
	Bills         int            `json:"bill_rows"`
	Commitments   int            `json:"commitment_rows"`
}

func (r *Row) prepare() {
	head, memo := splitMemo(r.Desc)
	r.memo = memo
	r.party = strings.TrimSpace(railPrefixRE.ReplaceAllString(head, ""))
	r.rail = railOf(r.Desc, r.OpCode)
	r.slot = merchantSlot(r.Descs, r.Desc)
	r.payee = MerchantKey(r.slot)
	r.reload = isTNGReload(r.Desc)
}

// Facts exposes the row to rule conditions; flow is "" for layer-2 rules.
func (r *Row) Facts(flow string) rules.Facts {
	amt := r.Amount
	if amt < 0 {
		amt = -amt
	}
	return rules.Facts{Description: r.Desc, Party: r.party, Memo: r.memo, Payee: r.payee, Rail: r.rail,
		Type: r.Type, AccountType: r.AccountType, Account: r.Account, FlowType: flow, Amount: amt}
}

// PayeeKey, Rail, Memo are the row's derived text fields.
func (r *Row) PayeeKey() string { return r.payee }
func (r *Row) Rail() string     { return r.rail }
func (r *Row) Memo() string     { return r.memo }

// Prepare computes the derived text fields; Run calls it, tests may too.
func Prepare(rows []*Row) {
	for _, r := range rows {
		r.prepare()
	}
}

// Run derives layer 2 (and the layer-3 auto assignments) from the input.
func Run(in Input) *Result {
	Prepare(in.Rows)
	res := &Result{Claims: map[string]*Claim{}, Rows: in.Rows, Auto: map[string]*Auto{}}
	var l2, l3 []rules.Rule
	for _, r := range in.Rules {
		if r.Layer == 2 {
			l2 = append(l2, r)
		} else {
			l3 = append(l3, r)
		}
	}
	e := &engine{rows: in.Rows, claims: res.Claims, owner: in.OwnerNames}

	tiers := []struct {
		name string
		fn   func() map[string]*Claim
	}{
		{"manual", func() map[string]*Claim { return e.manual(in.Overrides) }},
		{"structural", e.structural},
		{"paired", e.paired},
		{"counterparty", e.counterparty},
		{"recurring", e.recurring},
		{"rule", func() map[string]*Claim { return e.rule(l2) }},
	}
	stats := Stats{ByTier: map[string]int{}, ByFlow: map[string]int{}}
	for _, t := range tiers {
		for k, c := range t.fn() {
			if _, taken := e.claims[k]; !taken {
				e.claims[k] = c
				stats.ByTier[t.name]++
			}
		}
	}
	stats.PocketsFolded = e.canonicalPockets()
	e.merchants(l2)
	for k, c := range e.reversal() {
		e.claims[k] = c
		stats.ByTier["reversal"]++
	}
	commit := e.commitments(l2)
	bills := e.bills(commit)
	for k, c := range commit {
		e.claimOrUnknown(k).setCommitment(c[0], c[1])
	}
	for k, c := range bills {
		e.claimOrUnknown(k).setCommitment(c[0], c[1])
	}
	stats.Commitments = len(commit)
	stats.Bills = len(bills)

	for _, r := range in.Rows {
		flow := "unknown"
		if c, ok := e.claims[r.Key]; ok && c.Source != "unknown" {
			flow = c.Flow
		}
		stats.ByFlow[flow]++
		if a := applyLayer3(r, flow, l3); a != nil {
			res.Auto[r.Key] = a
		}
	}
	stats.Rows = len(in.Rows)
	stats.ByTier["unknown"] = stats.ByFlow["unknown"]
	res.Stats = stats
	return res
}

// A commitment can sit on a row no tier claimed; it is then an annotation on
// an unknown row (the reference behaves the same way).
func (e *engine) claimOrUnknown(key string) *Claim {
	if c, ok := e.claims[key]; ok {
		return c
	}
	c := &Claim{Flow: "unknown", Source: "unknown"}
	e.claims[key] = c
	return c
}

func (c *Claim) setCommitment(name, basis string) {
	c.Commitment, c.CommitmentBasis = name, basis
}

func applyLayer3(r *Row, flow string, l3 []rules.Rule) *Auto {
	var a *Auto
	f := r.Facts(flow)
	for _, rule := range l3 {
		if !rule.Matches(f) {
			continue
		}
		if a == nil {
			a = &Auto{Labels: map[string]int64{}}
		}
		if rule.Actions.CategoryID != 0 && a.CategoryID == 0 {
			a.CategoryID, a.CategoryRule = rule.Actions.CategoryID, rule.ID
		}
		if rule.Actions.Name != "" && a.Name == "" {
			a.Name, a.NameRule = rule.Actions.Name, rule.ID
		}
		for _, l := range rule.Actions.Labels {
			if _, ok := a.Labels[l]; !ok {
				a.Labels[l] = rule.ID
			}
		}
	}
	return a
}

type engine struct {
	rows   []*Row
	claims map[string]*Claim
	owner  []string
}

func (e *engine) ownName(desc string) bool {
	for _, n := range e.owner {
		if n != "" && strings.Contains(desc, strings.ToUpper(n)) {
			return true
		}
	}
	return false
}

func (e *engine) unclaimed(r *Row) bool {
	_, ok := e.claims[r.Key]
	return !ok
}
