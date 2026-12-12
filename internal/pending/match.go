package pending

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/money"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Window is how many days apart a site row and its statement row may be
// dated. The site gives the transaction date and the posting date; the
// statement prints one of them (cards print the posting date).
const Window = 3

// HoldWindow is how many days after authorisation a held charge may post.
const HoldWindow = 5

type prow struct {
	Key, Account, State, Date, Posting, Type, Desc string
	Amount                                         int64
	day, postDay                                   time.Time
	// The row in the currency it was spent in, where the site said (pending_foreign); "" for ringgit.
	FxCur string
	FxAmt int64
}

type lrow struct {
	Key, Account, Date, Type, Desc string
	Amount                         int64
	day                            time.Time
}

// MatchSummary counts the outcome of a match.
type MatchSummary struct {
	ByStatus map[string]int `json:"by_status"`
}

func day(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func gapDays(a, b time.Time) int {
	d := int(a.Sub(b).Hours() / 24)
	if d < 0 {
		return -d
	}
	return d
}

// Match rebuilds pending_matches from scratch.
func Match(ctx context.Context, db *store.DB) (*MatchSummary, error) {
	var ps []*prow
	rs, err := db.QueryContext(ctx, `SELECT p.key, p.account_number, p.state, p.date, p.posting_date, p.type, p.amount, p.description,
	        coalesce(f.currency, ''), coalesce(f.amount, 0)
	        FROM pending_rows p LEFT JOIN pending_foreign f ON f.key = p.key ORDER BY p.date, p.key`)
	if err != nil {
		return nil, err
	}
	minDay := ""
	accts := map[string]bool{}
	for rs.Next() {
		p := &prow{}
		if err := rs.Scan(&p.Key, &p.Account, &p.State, &p.Date, &p.Posting, &p.Type, &p.Amount, &p.Desc, &p.FxCur, &p.FxAmt); err != nil {
			rs.Close()
			return nil, err
		}
		p.day = day(p.Date)
		p.postDay = p.day
		if p.Posting != "" {
			p.postDay = day(p.Posting)
		}
		if minDay == "" || p.Date < minDay {
			minDay = p.Date
		}
		accts[p.Account] = true
		ps = append(ps, p)
	}
	rs.Close()

	sum := &MatchSummary{ByStatus: map[string]int{}}
	if len(ps) == 0 {
		_, err := db.ExecContext(ctx, `DELETE FROM pending_matches`)
		return sum, err
	}

	// Statement rows that could hold them.
	from := day(minDay).AddDate(0, 0, -Window).Format("2006-01-02")
	var ls []*lrow
	rs, err = db.QueryContext(ctx, `SELECT key, account_number, date, type, amount, description FROM ledger_rows WHERE date >= ?`, from)
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		l := &lrow{}
		if err := rs.Scan(&l.Key, &l.Account, &l.Date, &l.Type, &l.Amount, &l.Desc); err != nil {
			rs.Close()
			return nil, err
		}
		if accts[l.Account] {
			l.day = day(l.Date)
			ls = append(ls, l)
		}
	}
	rs.Close()

	// The newest statement per account, and the latest snapshot that read each
	// account's pending list.
	lastStmt := map[string]string{}
	rs, err = db.QueryContext(ctx, `SELECT account_number, max(statement_date) FROM statements GROUP BY account_number`)
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var a, d string
		rs.Scan(&a, &d)
		lastStmt[a] = d
	}
	rs.Close()
	stillHeld := map[string]bool{}
	rs, err = db.QueryContext(ctx, `
		SELECT s.key FROM pending_sightings s
		JOIN pending_rows p ON p.key = s.key AND p.state = 'held'
		WHERE s.snapshot_id = (SELECT max(f.snapshot_id) FROM feed_accounts f
		                       WHERE f.account_number = p.account_number AND f.held_seen = 1)`)
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var k string
		rs.Scan(&k)
		stillHeld[k] = true
	}
	rs.Close()

	type result struct{ status, ledger, posted, basis string }
	out := map[string]result{}
	usedL := map[string]bool{}
	usedP := map[string]bool{} // posted rows a hold became

	// 1. Posted rows → statement rows.
	byKey := map[string][]*lrow{}
	for _, l := range ls {
		k := fmt.Sprintf("%s|%s|%d", l.Account, l.Type, l.Amount)
		byKey[k] = append(byKey[k], l)
	}
	type pair struct {
		p   *prow
		l   *lrow
		gap int
		sim float64
	}
	var pairs []pair
	cands := map[string][]pair{}
	rivals := map[string][]pair{}
	for _, p := range ps {
		if p.State != "posted" {
			continue
		}
		for _, l := range byKey[fmt.Sprintf("%s|%s|%d", p.Account, p.Type, p.Amount)] {
			g := gapDays(l.day, p.day)
			if g2 := gapDays(l.day, p.postDay); g2 < g {
				g = g2
			}
			if g > Window {
				continue
			}
			pr := pair{p, l, g, similarity(p.Desc, l.Desc)}
			pairs = append(pairs, pr)
			cands[p.Key] = append(cands[p.Key], pr)
			rivals[l.Key] = append(rivals[l.Key], pr)
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		if pairs[i].gap != pairs[j].gap {
			return pairs[i].gap < pairs[j].gap
		}
		if pairs[i].sim != pairs[j].sim {
			return pairs[i].sim > pairs[j].sim
		}
		if pairs[i].p.Date != pairs[j].p.Date {
			return pairs[i].p.Date < pairs[j].p.Date
		}
		return pairs[i].l.Key < pairs[j].l.Key
	})
	unclear := map[string]string{}
	for _, pr := range pairs {
		if _, done := out[pr.p.Key]; done || usedL[pr.l.Key] || unclear[pr.p.Key] != "" {
			continue
		}
		// Another free statement row that fits exactly as well, and is not the
		// same row twice over (same day, same narration), makes it a guess.
		tie := 0
		for _, o := range cands[pr.p.Key] {
			if o.l != pr.l && !usedL[o.l.Key] && o.gap == pr.gap && o.sim == pr.sim && !(o.l.Date == pr.l.Date && o.l.Desc == pr.l.Desc) {
				tie++
			}
		}
		for _, o := range rivals[pr.l.Key] {
			if _, done := out[o.p.Key]; o.p != pr.p && !done && o.gap == pr.gap && o.sim == pr.sim && !(o.p.Date == pr.p.Date && o.p.Desc == pr.p.Desc) {
				tie++
			}
		}
		if tie > 0 {
			unclear[pr.p.Key] = fmt.Sprintf("%d statement rows fit equally well", tie+1)
			continue
		}
		usedL[pr.l.Key] = true
		basis := "same account and amount, same day"
		if pr.gap > 0 {
			basis = fmt.Sprintf("same account and amount, %d day(s) apart", pr.gap)
		}
		out[pr.p.Key] = result{status: "matched", ledger: pr.l.Key, basis: basis}
	}
	for _, p := range ps {
		if p.State != "posted" {
			continue
		}
		if _, ok := out[p.Key]; ok {
			continue
		}
		if why := unclear[p.Key]; why != "" {
			out[p.Key] = result{status: "unclear", basis: why}
			continue
		}
		eff := p.Date
		if p.Posting != "" {
			eff = p.Posting
		}
		if s := lastStmt[p.Account]; s != "" && s >= eff {
			out[p.Key] = result{status: "not_on_statement", basis: "the statement of " + s + " covers this day and holds no row like it"}
		} else {
			out[p.Key] = result{status: "waiting", basis: "no statement covers this day yet"}
		}
	}

	// 2. Held rows: still listed, or became a posted row, or a statement row.
	// A hold in another currency is converted at one rate and charged at
	// another (a hotel: SGD 250.40 held at RM 820.15, charged RM 841.60),
	// so when the RM amounts differ it may still be charged at the same amount
	// in its own currency.
	byPosted := map[string][]*prow{}
	byForeign := map[string][]*prow{}
	fxKey := func(p *prow) string { return fmt.Sprintf("%s|%s|%s|%d", p.Account, p.Type, p.FxCur, p.FxAmt) }
	for _, p := range ps {
		if p.State == "posted" {
			k := fmt.Sprintf("%s|%s|%d", p.Account, p.Type, p.Amount)
			byPosted[k] = append(byPosted[k], p)
			if p.FxCur != "" {
				byForeign[fxKey(p)] = append(byForeign[fxKey(p)], p)
			}
		}
	}
	// charge: the nearest free posted row within the hold window; nil when
	// none, or when two different rows fit as well.
	charge := func(h *prow, cands []*prow) *prow {
		var best *prow
		bestGap, ties := -1, 0
		for _, p := range cands {
			g := int(p.day.Sub(h.day).Hours() / 24)
			if usedP[p.Key] || g < -1 || g > HoldWindow {
				continue
			}
			if g < 0 {
				g = -g
			}
			switch {
			case bestGap == -1 || g < bestGap:
				best, bestGap, ties = p, g, 0
			case g == bestGap && !(p.Date == best.Date && p.Desc == best.Desc):
				ties++
			}
		}
		if ties > 0 {
			return nil
		}
		return best
	}
	// Three passes, so a link in another currency never takes a charge that
	// another hold matches exactly: (a) still listed, or charged at the same
	// RM amount; (b) only then, charged at the same amount in its own
	// currency; (c) straight to a statement row, else gone. Posted rows and
	// statement rows are separate pools, so (c) after (a) changes nothing for
	// a ringgit hold.
	var open []*prow
	for _, h := range ps {
		if h.State != "held" {
			continue
		}
		if stillHeld[h.Key] {
			out[h.Key] = result{status: "held", basis: "still listed as pending"}
			continue
		}
		if best := charge(h, byPosted[fmt.Sprintf("%s|%s|%d", h.Account, h.Type, h.Amount)]); best != nil {
			usedP[best.Key] = true
			out[h.Key] = result{status: "posted", posted: best.Key, basis: fmt.Sprintf("charged %s at the same amount", best.Date)}
			continue
		}
		open = append(open, h)
	}
	var rest []*prow
	for _, h := range open {
		if h.FxCur != "" {
			if best := charge(h, byForeign[fxKey(h)]); best != nil {
				usedP[best.Key] = true
				out[h.Key] = result{status: "posted", posted: best.Key, basis: fmt.Sprintf("charged %s for the same %s: first shown as RM %s, charged RM %s",
					best.Date, money.FormatForeign(h.FxAmt, h.FxCur), money.Format(money.Abs(h.Amount)), money.Format(money.Abs(best.Amount)))}
				continue
			}
		}
		rest = append(rest, h)
	}
	for _, h := range rest {
		var bl *lrow
		bestGap, ties := -1, 0
		for _, l := range byKey[fmt.Sprintf("%s|%s|%d", h.Account, h.Type, h.Amount)] {
			g := int(l.day.Sub(h.day).Hours() / 24)
			if usedL[l.Key] || g < -1 || g > HoldWindow {
				continue
			}
			if g < 0 {
				g = -g
			}
			switch {
			case bestGap == -1 || g < bestGap:
				bl, bestGap, ties = l, g, 0
			case g == bestGap && !(l.Date == bl.Date && l.Desc == bl.Desc):
				ties++
			}
		}
		if bl != nil && ties == 0 {
			usedL[bl.Key] = true
			out[h.Key] = result{status: "matched", ledger: bl.Key, basis: fmt.Sprintf("on the statement %s at the same amount", bl.Date)}
			continue
		}
		out[h.Key] = result{status: "gone", basis: "no longer listed as pending, and no charge at this amount followed"}
	}

	err = db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM pending_matches`); err != nil {
			return err
		}
		ins, err := tx.Prepare(`INSERT INTO pending_matches (key, status, ledger_key, posted_key, basis) VALUES (?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer ins.Close()
		for _, p := range ps {
			r := out[p.Key]
			if _, err := ins.Exec(p.Key, r.status, nullStr(r.ledger), nullStr(r.posted), r.basis); err != nil {
				return err
			}
			sum.ByStatus[r.status]++
		}
		return nil
	})
	return sum, err
}

var word = regexp.MustCompile(`[A-Z0-9]{3,}`)

// noise words every narration shares; they say nothing about which row.
var noise = map[string]bool{"PYMT": true, "FROM": true, "TRANSFER": true, "TRNSFR": true, "DUITNOW": true, "PAYMENT": true,
	"SALES": true, "PAY": true, "MBB": true, "IBG": true, "MYS": true, "KUALA": true, "LUMPUR": true, "SEND": true, "MONEY": true}

// similarity is the share of distinctive words two narrations have in common.
func similarity(a, b string) float64 {
	set := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, w := range word.FindAllString(strings.ToUpper(s), -1) {
			if !noise[w] {
				m[w] = true
			}
		}
		return m
	}
	sa, sb := set(a), set(b)
	if len(sa) == 0 || len(sb) == 0 {
		return 0
	}
	in := 0
	for w := range sa {
		if sb[w] {
			in++
		}
	}
	return float64(in) / float64(len(sa)+len(sb)-in)
}
