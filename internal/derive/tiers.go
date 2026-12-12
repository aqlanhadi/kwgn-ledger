package derive

import (
	"fmt"
	"sort"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/money"
	"github.com/aqlanhadi/kwgn-ledger/internal/rules"
)

// manual: you decided, on that row.
func (e *engine) manual(ov map[string]Override) map[string]*Claim {
	out := map[string]*Claim{}
	for _, r := range e.rows {
		o, ok := ov[r.Key]
		if !ok || o.Flow == "" {
			continue
		}
		note := strings.TrimSpace(o.Note)
		if note == "" {
			note = "human decision"
		}
		out[r.Key] = &Claim{Flow: o.Flow, Source: "manual", Basis: "manual: " + note, Counterparty: o.Destination}
	}
	return out
}

// structural: a debit on a credit card is a purchase, except a reload of your
// own TnG eWallet (D6), which falls through to be paired or claimed by name.
func (e *engine) structural() map[string]*Claim {
	out := map[string]*Claim{}
	for _, r := range e.rows {
		if r.AccountType == "credit_card" && r.Type == "debit" && !r.reload {
			out[r.Key] = &Claim{Flow: "expense", Source: "structural", Basis: "card-debit"}
		}
	}
	return out
}

type rank struct{ gap, memo int }

func (a rank) less(b rank) bool { return a.gap < b.gap || (a.gap == b.gap && a.memo < b.memo) }

func pairMemo(desc string) string {
	if i := strings.Index(desc, "*"); i >= 0 {
		return strings.ToUpper(strings.TrimSpace(desc[i+1:]))
	}
	return ""
}

// paired: both legs present. Same absolute amount, different accounts, within
// the window, and MUTUALLY nearest; ties broken by a shared memo and REFUSED
// when the memo cannot separate them. An arbitrary choice here would be
// recorded as a fact, which is the one thing this tier must never do.
//
// Extension for e-wallet rows: an e-wallet leg may pair only where its own
// operation code names the other side (see ewalletPairable). Amount and date
// alone are not evidence across institutions: a RM100 QR payment to a shop and
// a RM100 TnG reload funded by a card share both, and mean different things.
func (e *engine) paired() map[string]*Claim {
	var debits []*Row
	byAmount := map[int64][]*Row{}
	for _, r := range e.rows {
		if !e.unclaimed(r) {
			continue
		}
		if r.Type == "debit" {
			if r.reload {
				continue // D6: a wallet reload is never a card repayment
			}
			debits = append(debits, r)
		} else if !posRefundRE.MatchString(r.Desc) && !reversalRE.MatchString(r.Desc) {
			byAmount[money.Abs(r.Amount)] = append(byAmount[money.Abs(r.Amount)], r)
		}
	}
	type proposal struct {
		d, c *Row
		rk   rank
	}
	var proposals []proposal
	for _, d := range debits {
		var best *Row
		var bestRank *rank
		dm := pairMemo(d.Desc)
		for _, c := range byAmount[money.Abs(d.Amount)] {
			if c.Account == d.Account {
				continue
			}
			if (d.AccountType == "ewallet" || c.AccountType == "ewallet") && !e.ewalletPairable(d, c) {
				continue
			}
			gap := int(c.Day.Sub(d.Day).Hours() / 24)
			if gap < 0 {
				gap = -gap
			}
			if gap > pairWindowDays {
				continue
			}
			rk := rank{gap: gap, memo: 1}
			if dm != "" && pairMemo(c.Desc) == dm {
				rk.memo = 0
			}
			if bestRank == nil || rk.less(*bestRank) {
				best, bestRank = c, &rk
			} else if rk == *bestRank {
				best = nil // still ambiguous after the memo: refuse
			}
		}
		if best != nil {
			proposals = append(proposals, proposal{d, best, *bestRank})
		}
	}
	want := map[string][]proposal{}
	var order []string
	for _, p := range proposals {
		if _, ok := want[p.c.Key]; !ok {
			order = append(order, p.c.Key)
		}
		want[p.c.Key] = append(want[p.c.Key], p)
	}
	out := map[string]*Claim{}
	for _, ck := range order {
		cands := want[ck]
		sort.SliceStable(cands, func(i, j int) bool { return cands[i].rk.less(cands[j].rk) })
		if len(cands) > 1 && cands[0].rk == cands[1].rk {
			continue // two debits equally close to one credit: ambiguous
		}
		d, c := cands[0].d, cands[0].c
		flow, why := pairKind(d.AccountType, c.AccountType)
		if flow == "" {
			continue
		}
		out[d.Key] = &Claim{Flow: flow, Source: "paired", Basis: why, Counterparty: "account:" + c.Account, CounterpartKey: c.Key}
		out[c.Key] = &Claim{Flow: flow, Source: "paired", Basis: why, Counterparty: "account:" + d.Account, CounterpartKey: d.Key}
	}
	return out
}

// ewalletPairable: the e-wallet leg must be a DuitNow transfer from or to YOUR
// own name, and the other leg a bank transfer (not a QR, terminal or ATM
// payment). A reload never pairs: the eWallet names the card that funded it,
// and the card leg carries a 1% fee, so the two never agree to the sen; both
// sides sit in the wallet:tng bucket instead.
func (e *engine) ewalletPairable(d, c *Row) bool {
	ew, other := d, c
	if c.AccountType == "ewallet" {
		ew, other = c, d
	}
	if other.AccountType != "cash" || !e.ownName(strings.ToUpper(ew.Desc)) {
		return false
	}
	switch ew.OpCode {
	case "DUITNOW_RECEIVEFROM":
		return ew.Type == "credit" && (other.rail == "ibk" || other.rail == "intrabank")
	case "DUITNOW_TRANSFERTO":
		return ew.Type == "debit" && other.rail != "qr" && other.rail != "pos" && other.rail != "atm"
	}
	return false
}

func pairKind(a, b string) (flow, why string) {
	has := func(t string) bool { return a == t || b == t }
	switch {
	case a == "cash" && b == "cash":
		return "internal", "paired cash<->cash"
	case has("cash") && has("credit_card"):
		return "debt_service", "paired cash->card"
	case has("cash") && has("ewallet"):
		return "internal", "paired cash<->wallet"
	case has("credit_card") && has("ewallet"):
		return "internal", "paired card<->wallet"
	}
	return "", "" // card<->card is not a thing here; refuse it
}

// counterparty: the narration names you, or an instrument you own, on a
// template where that name cannot mean anything else; or an operation code
// proves a merchant.
func (e *engine) counterparty() map[string]*Claim {
	out := map[string]*Claim{}
	for _, r := range e.rows {
		if !e.unclaimed(r) {
			continue
		}
		if c := e.counterpartyOne(r); c != nil {
			c.Source = "counterparty"
			out[r.Key] = c
		}
	}
	return out
}

func (e *engine) counterpartyOne(r *Row) *Claim {
	d := strings.ToUpper(r.Desc)
	own := e.ownName(d)

	if r.AccountType == "ewallet" {
		return e.ewalletOne(r, d, own)
	}
	// Savings pockets: your name, the placeholder account, a pocket verb.
	if m := pocketRE.FindStringSubmatch(d); m != nil && own {
		return &Claim{Flow: "internal", Basis: "pocket-" + strings.ToLower(m[1]), Counterparty: "pocket:" + strings.TrimSpace(m[2])}
	}
	// Paying a card from cash, where the cash row names the card product.
	// Before the own-name rule: a card payment names you as well.
	if r.AccountType == "cash" && r.Type == "debit" && cardNarrationRE.MatchString(d) {
		return &Claim{Flow: "debt_service", Basis: "names-card-product", Counterparty: "card:unmatched"}
	}
	if goldRE.MatchString(d) {
		return &Claim{Flow: "internal", Basis: "maybank-gold", Counterparty: "instrument:egold"}
	}
	if esiGoalRE.MatchString(d) {
		pocket := "goal"
		if f := strings.Fields(d); len(f) > 3 {
			pocket = f[3]
		}
		return &Claim{Flow: "internal", Basis: "pocket-auto-deduction", Counterparty: "pocket:" + pocket}
	}
	// Cash out of an ATM: it left the bank, not you.
	if atmRE.MatchString(d) || mepsRE.MatchString(d) {
		return &Claim{Flow: "internal", Basis: "atm-withdrawal", Counterparty: "wallet:physical-cash"}
	}
	if r.Type == "credit" && posRefundRE.MatchString(d) {
		return &Claim{Flow: "expense", Basis: "pos-terminal refund"}
	}
	if r.Type == "debit" && posRE.MatchString(d) {
		return &Claim{Flow: "expense", Basis: "pos-terminal"}
	}
	if r.Type == "debit" && qrRE.MatchString(d) {
		return &Claim{Flow: "expense", Basis: "duitnow-qr"}
	}
	if own && walletRE.MatchString(d) {
		return &Claim{Flow: "internal", Basis: "own-name e-wallet", Counterparty: "wallet:tng"}
	}
	if r.AccountType == "credit_card" && r.Type == "debit" && r.reload {
		return &Claim{Flow: "internal", Basis: "card reload of own wallet", Counterparty: "wallet:tng"}
	}
	// You in the counterparty slot: you were both sides of it. Not on the
	// interbank rail, which names the payer (always you).
	if own && !ibkRE.MatchString(d) {
		return &Claim{Flow: "internal", Basis: "own-name counterparty", Counterparty: "account:own-untracked"}
	}
	return nil
}

// ewalletOne reads the TnG eWallet's own operation codes. They are the
// issuer's codes, not narration, so they are evidence of the same kind as a
// POS terminal code. Transfers to and from other people stay unknown.
func (e *engine) ewalletOne(r *Row, d string, own bool) *Claim {
	switch r.OpCode {
	case "PREPAID_PURCHASE", "CARD_TXN", "RFID_TXN", "TRANSIT_PASS":
		if r.Type == "debit" {
			return &Claim{Flow: "expense", Basis: "tng operation " + r.OpCode}
		}
	case "PREPAID_PURCHASE_REV":
		if r.Type == "credit" {
			return &Claim{Flow: "expense", Basis: "tng purchase reversal"}
		}
	case "CASHBACK":
		if r.Type == "credit" {
			return &Claim{Flow: "income", Basis: "tng cashback", Counterparty: "issuer:tng"}
		}
	case "PREPAID_TOPUP":
		if r.Type == "credit" {
			// Money arriving in the wallet from something you own ("via
			// Credit Card(5512)"). The bank side books the same reload into the
			// wallet:tng bucket, so this leg takes it back out of the same
			// bucket: what remains there is money not yet seen arriving, plus
			// the card's reload fees.
			return &Claim{Flow: "internal", Basis: "tng reload " + strings.ToLower(strings.TrimSpace(firstLine(r.Descs))), Counterparty: "wallet:tng"}
		}
	case "DUITNOW_TRANSFERTO", "DUITNOW_RECEIVEFROM", "PREPAID_TRANSFERTO", "PREPAID_RECEIVEFROM":
		if own {
			return &Claim{Flow: "internal", Basis: "own-name e-wallet transfer", Counterparty: "account:own-untracked"}
		}
	}
	return nil
}

// recurring: payroll, established by cadence on a business giro rail.
func (e *engine) recurring() map[string]*Claim {
	groups := map[string][]*Row{}
	var order []string
	for _, r := range e.rows {
		if !e.unclaimed(r) || r.Type != "credit" || !payrollRailRE.MatchString(strings.ToUpper(r.Desc)) {
			continue
		}
		body := strings.TrimSpace(payrollRailRE.ReplaceAllString(strings.ToUpper(r.Desc), ""))
		emp := truncRunes(strings.TrimSpace(employerSplitRE.Split(body, 2)[0]), 28)
		if _, ok := groups[emp]; !ok {
			order = append(order, emp)
		}
		groups[emp] = append(groups[emp], r)
	}
	out := map[string]*Claim{}
	for _, emp := range order {
		grp := groups[emp]
		var big []*Row
		for _, r := range grp {
			if money.Abs(r.Amount) >= payrollMinAmount {
				big = append(big, r)
			}
		}
		months, best := cadence(big)
		if months < payrollMinMonths || best < payrollMinRun {
			continue
		}
		for _, r := range grp {
			out[r.Key] = &Claim{Flow: "income", Source: "recurring",
				Basis: fmt.Sprintf("payroll %dmo run%d", months, best), Counterparty: "payroll:" + emp}
		}
	}
	return out
}

// cadence is (distinct months, longest consecutive run) over the rows' dates.
func cadence(rows []*Row) (int, int) {
	seen := map[int]bool{}
	for _, r := range rows {
		seen[r.Day.Year()*12+int(r.Day.Month())] = true
	}
	ords := make([]int, 0, len(seen))
	for o := range seen {
		ords = append(ords, o)
	}
	sort.Ints(ords)
	if len(ords) == 0 {
		return 0, 0
	}
	run, best := 1, 1
	for i := 1; i < len(ords); i++ {
		if ords[i] == ords[i-1]+1 {
			run++
		} else {
			run = 1
		}
		if run > best {
			best = run
		}
	}
	return len(ords), best
}

// rule: your layer-2 rules, in priority order, first match wins, and only on
// rows nothing stronger has taken -- a rule can never overrule a fact.
func (e *engine) rule(l2 []rules.Rule) map[string]*Claim {
	out := map[string]*Claim{}
	for _, r := range e.rows {
		if !e.unclaimed(r) {
			continue
		}
		f := r.Facts("")
		for _, p := range l2 {
			if p.Matches(f) {
				out[r.Key] = &Claim{Flow: p.Actions.FlowType, Source: "rule", Basis: "rule: " + p.Name,
					Counterparty: p.Actions.Counterparty, RuleID: p.ID}
				break
			}
		}
	}
	return out
}

// canonicalPockets folds a pocket name that extends another by at most three
// characters into the shorter one: the statement truncates narrations at a
// fixed width, so one pocket arrives under two spellings.
func (e *engine) canonicalPockets() int {
	set := map[string]bool{}
	for _, c := range e.claims {
		if strings.HasPrefix(c.Counterparty, "pocket:") {
			set[strings.TrimPrefix(c.Counterparty, "pocket:")] = true
		}
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if len(names[i]) != len(names[j]) {
			return len(names[i]) < len(names[j])
		}
		return names[i] < names[j]
	})
	canon := map[string]string{}
	var canonOrder []string
	for _, n := range names {
		short := ""
		for _, c := range canonOrder {
			v := canon[c]
			if v != n && strings.HasPrefix(n, v) && len(n)-len(v) <= 3 {
				short = v
				break
			}
		}
		if short == "" {
			short = n
		}
		canon[n] = short
		canonOrder = append(canonOrder, n)
	}
	folded := 0
	for _, c := range e.claims {
		if strings.HasPrefix(c.Counterparty, "pocket:") {
			n := strings.TrimPrefix(c.Counterparty, "pocket:")
			if canon[n] != n {
				c.Counterparty = "pocket:" + canon[n]
				folded++
			}
		}
	}
	return folded
}

// merchants gives every expense claim without a counterparty its payee:
// the rule's name for a rule verdict, else the merchant key of the narration.
// It adds a fact to rows already established; it establishes nothing.
func (e *engine) merchants(l2 []rules.Rule) {
	byID := map[int64]rules.Rule{}
	for _, p := range l2 {
		byID[p.ID] = p
	}
	for _, r := range e.rows {
		c, ok := e.claims[r.Key]
		if !ok || c.Flow != "expense" || c.Counterparty != "" {
			continue
		}
		key := r.payee
		if p, ok := byID[c.RuleID]; ok && c.RuleID != 0 {
			key = p.Name
		}
		c.Counterparty = "merchant:" + key
	}
}

// reversalWindow is how far back, in days, a reversal looks for the payment it returns.
const reversalWindow = 7

// reversal: the bank's own narration says it returned a payment. The credit
// takes the reading of the debit it returns -- same account, the same amount
// the other way, dated on or up to a week before -- so the two cancel in
// whatever line that payment sits in (a failed card repayment leaves "paid down
// debt" and its bucket; a duplicate transfer leaves spending). It runs after
// every tier and the merchant pass because it inherits the original's verdict
// and other side. It claims nothing when the original is unknown, and refuses
// when equally near candidates read differently. Equally near candidates that
// read the same (a transfer taken twice) need no choice: either one returned
// leaves the same reading, and the basis says it was one of them.
func (e *engine) reversal() map[string]*Claim {
	out := map[string]*Claim{}
	byAcctAmt := map[string][]*Row{}
	var revs []*Row
	for _, r := range e.rows {
		switch {
		case r.Type == "credit" && reversalRE.MatchString(r.Desc):
			if e.unclaimed(r) {
				revs = append(revs, r)
			}
		case r.Type == "debit" && !reversalRE.MatchString(r.Desc):
			k := fmt.Sprintf("%s|%d", r.Account, -r.Amount)
			byAcctAmt[k] = append(byAcctAmt[k], r)
		}
	}
	sort.SliceStable(revs, func(i, j int) bool {
		if !revs[i].Day.Equal(revs[j].Day) {
			return revs[i].Day.Before(revs[j].Day)
		}
		return revs[i].Key < revs[j].Key
	})
	used := map[string]bool{}
	for _, rv := range revs {
		var near []*Row
		best := -1
		for _, o := range byAcctAmt[fmt.Sprintf("%s|%d", rv.Account, rv.Amount)] {
			gap := int(rv.Day.Sub(o.Day).Hours() / 24)
			if used[o.Key] || gap < 0 || gap > reversalWindow {
				continue
			}
			switch {
			case best == -1 || gap < best:
				best, near = gap, []*Row{o}
			case gap == best:
				near = append(near, o)
			}
		}
		if len(near) == 0 {
			continue
		}
		// Every equally near candidate must be established and read alike; an
		// unknown one is a real alternative, so it blocks the claim too.
		first, ok := e.claims[near[0].Key]
		alike := ok && first.Source != "unknown"
		for _, o := range near[1:] {
			c, ok := e.claims[o.Key]
			alike = alike && ok && c.Flow == first.Flow && c.Counterparty == first.Counterparty
		}
		if !alike {
			continue
		}
		o := near[len(near)-1]
		used[o.Key] = true
		basis := "reversal of the payment on " + o.Date + ", same account and amount"
		if len(near) > 1 {
			basis = fmt.Sprintf("reversal of one of %d identical payments on %s, same account and amount", len(near), o.Date)
		}
		out[rv.Key] = &Claim{Flow: first.Flow, Source: "counterparty", Basis: basis,
			Counterparty: first.Counterparty, CounterpartKey: o.Key}
	}
	return out
}

// commitments: which standing obligation a row belongs to -- a rule that names
// one, or a card instalment counter. Separate from flow: an instalment slice
// is an expense AND a commitment.
func (e *engine) commitments(l2 []rules.Rule) map[string][2]string {
	out := map[string][2]string{}
	for _, r := range e.rows {
		f := r.Facts("")
		done := false
		for _, p := range l2 {
			if p.Actions.Commitment != "" && p.Matches(f) {
				out[r.Key] = [2]string{p.Actions.Commitment, "rule"}
				done = true
				break
			}
		}
		if done {
			continue
		}
		if m := installmentRE.FindStringSubmatch(r.Desc); m != nil && r.AccountType == "credit_card" {
			out[r.Key] = [2]string{"card-installment:" + strings.TrimSpace(m[1]), "installment counter"}
		}
	}
	return out
}

// bills: a payee's cadence establishes a standing bill. Rows are clustered by
// amount first, because a bill steps (Spotify 24.90 -> 27.90); each cluster is
// judged on cadence alone. Annotates expense/debt_service rows only; never
// sets a flow.
func (e *engine) bills(commit map[string][2]string) map[string][2]string {
	byKey := map[string][]*Row{}
	var order []string
	for _, r := range e.rows {
		c, ok := e.claims[r.Key]
		if !ok || (c.Flow != "expense" && c.Flow != "debt_service") || c.Source == "paired" {
			continue
		}
		if r.Type != "debit" {
			continue
		}
		if _, ok := commit[r.Key]; ok {
			continue
		}
		key := c.Counterparty
		if key == "" || billExcludedKeys[key] {
			continue
		}
		if _, ok := byKey[key]; !ok {
			order = append(order, key)
		}
		byKey[key] = append(byKey[key], r)
	}
	out := map[string][2]string{}
	for _, key := range order {
		type q struct {
			rows  []*Row
			basis string
		}
		var qual []q
		for _, cl := range clusterAmounts(byKey[key]) {
			months, run := cadence(cl)
			med := median(cl)
			if months >= billMinMonths && run >= billMinRun && med >= billMinAmount && 2*len(cl) <= 3*months {
				qual = append(qual, q{cl, fmt.Sprintf("cluster %s ±%d%% %dmo run%d %drows", money.Plain(med), billTolerancePct, months, run, len(cl))})
			}
		}
		if len(qual) == 0 {
			continue
		}
		var bases []string
		for _, x := range qual {
			bases = append(bases, x.basis)
		}
		basis := strings.Join(bases, "; ")
		for _, x := range qual {
			for _, r := range x.rows {
				out[r.Key] = [2]string{"recurring:" + key, basis}
			}
		}
	}
	return out
}

func median(rows []*Row) int64 {
	amts := make([]int64, len(rows))
	for i, r := range rows {
		amts[i] = money.Abs(r.Amount)
	}
	sort.Slice(amts, func(i, j int) bool { return amts[i] < amts[j] })
	return amts[len(amts)/2]
}

// clusterAmounts: greedy clusters over amounts ascending; a row joins the open
// cluster if, with it, every member is still within ±5% of the cluster's
// median, else it opens a new one. The median moves as rows join, so checking
// the newcomer alone let a slow climb (100, 104, 108, 109) carry the median
// away from the first rows, and the basis then named a ±5% band they were
// outside. Amounts ascend, so the smallest and the newcomer are the ends.
func clusterAmounts(rows []*Row) [][]*Row {
	sorted := append([]*Row(nil), rows...)
	sort.SliceStable(sorted, func(i, j int) bool { return money.Abs(sorted[i].Amount) < money.Abs(sorted[j].Amount) })
	within := func(amt, med int64) bool {
		diff := amt - med
		if diff < 0 {
			diff = -diff
		}
		return med != 0 && diff*100 <= int64(billTolerancePct)*med
	}
	var clusters [][]*Row
	for _, r := range sorted {
		if n := len(clusters); n > 0 {
			cand := append(clusters[n-1][:len(clusters[n-1]):len(clusters[n-1])], r)
			med := median(cand)
			if within(money.Abs(cand[0].Amount), med) && within(money.Abs(r.Amount), med) {
				clusters[n-1] = cand
				continue
			}
		}
		clusters = append(clusters, []*Row{r})
	}
	return clusters
}

func firstLine(descs []string) string {
	if len(descs) > 0 {
		return descs[0]
	}
	return ""
}
