// Package bills turns layer 2's standing commitments into the Bills page: one bill per thing you pay again and again
// (a subscription, a card instalment plan, a loan, rent), with what it costs, how often it was paid, what changed and
// whether the latest one has shown up.
//
// It reads, never writes. A bill is a set of rows layer 2 already marked with a commitment (derive: commitments and
// bills); this package only groups and summarises them. Two commitments with the same name are one bill (Spotify at
// RM 24.90 and later at RM 27.90 are two amount clusters of one subscription), and a card plan's interest line joins
// its plan. Every sum is integer sen and is checked against the rows it came from (checks section 7).
package bills

import (
	"context"
	"database/sql"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Kind of standing payment, from its commitment's prefix.
const (
	Loan         = "loan"
	Rent         = "rent"
	Instalment   = "instalment"
	Subscription = "subscription"
	Other        = "bill"
)

// State of a bill as of the newest statement that could show its next payment.
const (
	OnTrack  = "on_track" // the next payment isn't due yet, or isn't on a statement yet
	Late     = "late"     // due more than a week ago on a statement that covers the day, and not seen
	Stopped  = "stopped"  // two or more payments not seen: probably cancelled or paid another way
	Finished = "finished" // an instalment plan paid to its last slice
)

// Row is one payment of a bill.
type Row struct {
	Key         string `json:"key"`
	Date        string `json:"date"`
	Account     string `json:"account"`
	AccountType string `json:"account_type"`
	AccountName string `json:"account_name"`
	Paid        int64  `json:"paid"` // sen, money out positive (the row's -nwe)
	Description string `json:"description"`
	Name        string `json:"-"`
	Commitment  string `json:"commitment"`
	// Read from Maybank2u, not on a statement yet (internal/provisional). It shows on the bill (violet) and keeps it
	// from looking late, but never counts in Total, Payments or Amount.
	Provisional bool `json:"provisional,omitempty"`
}

// Month is one calendar month of a bill's strip.
type Month struct {
	Month   string `json:"month"`             // YYYY-MM
	Paid    int64  `json:"paid"`              // sen paid that month (0 when none)
	Pending int64  `json:"pending,omitempty"` // sen paid that month by rows not on a statement yet
	// "paid", "pending" (only Maybank2u has it so far), "missed" (due, covered by a statement, not seen),
	// "open" (not covered yet), or "" (outside the bill's life).
	State string `json:"state"`
}

// Step is a change in a bill's usual amount.
type Step struct {
	From   string `json:"from"` // first payment at this amount
	Amount int64  `json:"amount"`
}

// Bill is one standing payment.
type Bill struct {
	ID          string   `json:"id"`
	Commitments []string `json:"commitments"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Account     string   `json:"account"`
	AccountType string   `json:"account_type"`
	AccountName string   `json:"account_name"`
	Amount      int64    `json:"amount"` // the latest month's payment (a plan's slice plus its interest)
	Payments    int      `json:"payments"`
	Total       int64    `json:"total"`
	First       string   `json:"first"`
	Last        string   `json:"last"`
	Day         int      `json:"day"`     // the day of the month it usually leaves
	Next        string   `json:"next"`    // when the next one is due ("" once finished)
	Covered     string   `json:"covered"` // the last day the account's statements cover
	State       string   `json:"state"`
	Months      []Month  `json:"months"`              // the 12 months to the newest covered month
	Steps       []Step   `json:"steps"`               // amount changes, oldest first (only when it changed)
	Term        int      `json:"term"`                // instalments / loan: slices in all (0 when unknown)
	Number      int      `json:"number"`              // the latest slice paid (0 when unknown)
	Left        int64    `json:"left"`                // what the remaining slices come to (0 when unknown)
	TermFrom    string   `json:"term_from,omitempty"` // where Term/Number were read: "bank" or "your transfer note"
	// Payments Maybank2u listed that no statement holds yet: how much, and the newest one's day.
	Pending     int64  `json:"pending,omitempty"`
	PendingLast string `json:"pending_last,omitempty"`
	Rows        []Row  `json:"-"`
	waiting     []Row
}

var (
	sliceRE = regexp.MustCompile(`:(\d{1,3})/(\d{1,3})\s*$`)           // a card instalment: "EZYPAY PLUS-E12 :006/012"
	noteRE  = regexp.MustCompile(`\b(\d{1,3})/(\d{2,3})\b`)            // your own transfer note: "WXY1234 49/84"
	planRE  = regexp.MustCompile(`(?i)[\s*-]+E\d{1,3}(\s+INTEREST)?$`) // "*E36", "-E12 INTEREST"
)

// Load reads every row layer 2 marked as part of a standing commitment and groups them into bills, newest first.
func Load(ctx context.Context, db *store.DB) ([]*Bill, error) { return LoadWith(ctx, db, nil) }

// LoadWith is Load plus payments not on a statement yet (Provisional rows), which join the bills they belong to.
func LoadWith(ctx context.Context, db *store.DB, waiting []Row) ([]*Bill, error) {
	rows, err := loadRows(ctx, db)
	rows = append(rows, waiting...)
	if err != nil {
		return nil, err
	}
	covered, err := coverage(ctx, db)
	if err != nil {
		return nil, err
	}
	return Group(rows, covered), nil
}

func loadRows(ctx context.Context, db *store.DB) ([]Row, error) {
	rs, err := db.QueryContext(ctx, `SELECT key, date, account_number, account_type, account_name, -nwe, description,
	        coalesce(display_name, ''), commitment FROM ledger_v WHERE commitment IS NOT NULL ORDER BY date, key`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []Row
	for rs.Next() {
		var r Row
		var name sql.NullString
		if err := rs.Scan(&r.Key, &r.Date, &r.Account, &r.AccountType, &r.AccountName, &r.Paid, &r.Description, &name, &r.Commitment); err != nil {
			return nil, err
		}
		r.Name = name.String
		out = append(out, r)
	}
	return out, rs.Err()
}

// coverage: the last day each account's statements are known to hold in full. A printed statement covers up to its
// date; an account without printed balances (the TnG feed) up to its newest row.
func coverage(ctx context.Context, db *store.DB) (map[string]string, error) {
	rs, err := db.QueryContext(ctx, `SELECT a.account_number,
	        coalesce((SELECT max(statement_date) FROM statements s WHERE s.account_number = a.account_number AND s.balance_basis = 'printed'),
	                 (SELECT max(date) FROM ledger_rows l WHERE l.account_number = a.account_number), '')
	        FROM accounts a`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := map[string]string{}
	for rs.Next() {
		var a, d string
		if err := rs.Scan(&a, &d); err != nil {
			return nil, err
		}
		out[a] = d
	}
	return out, rs.Err()
}

// KindOf reads a commitment's kind from its prefix.
func KindOf(commitment string) string {
	p, _, _ := strings.Cut(commitment, ":")
	switch p {
	case "card-installment":
		return Instalment
	case "recurring":
		return Subscription
	case "rent":
		return Rent
	case "car-hp", "hp", "loan", "mortgage", "ptptn":
		return Loan
	}
	return Other
}

// nameOf: the name you gave the payee, else a readable form of the commitment.
func nameOf(r Row) string {
	if r.Name != "" {
		return r.Name
	}
	p, rest, _ := strings.Cut(r.Commitment, ":")
	switch p {
	case "recurring":
		_, v, ok := strings.Cut(rest, ":")
		if !ok {
			v = rest
		}
		return title(v)
	case "card-installment":
		return title(strings.TrimSpace(planRE.ReplaceAllString(rest, "")))
	case "car-hp":
		return "Car loan " + strings.ToUpper(rest)
	case "rent":
		return "Rent · " + title(rest)
	}
	return title(rest)
}

func title(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// Group builds the bills from their rows (sorted by date) and each account's covered-to day.
func Group(rows []Row, covered map[string]string) []*Bill {
	byID := map[string]*Bill{}
	var order []string
	var later []Row
	for _, r := range rows {
		if r.Provisional {
			later = append(later, r)
			continue
		}
		kind := KindOf(r.Commitment)
		name := nameOf(r)
		gk := kind + "|" + strings.ToLower(name)
		if kind == Instalment {
			gk = kind + "|" + strings.ToLower(strings.TrimSpace(planRE.ReplaceAllString(strings.TrimPrefix(r.Commitment, "card-installment:"), "")))
		}
		b := byID[gk]
		if b == nil {
			b = &Bill{ID: r.Commitment, Kind: kind, Name: name}
			byID[gk] = b
			order = append(order, gk)
		}
		if !contains(b.Commitments, r.Commitment) {
			b.Commitments = append(b.Commitments, r.Commitment)
		}
		if r.Name != "" {
			b.Name = r.Name
		}
		b.Rows = append(b.Rows, r)
	}
	// A payment only Maybank2u has seen joins the bill it belongs to; it never starts one.
	for _, r := range later {
		for _, gk := range order {
			if contains(byID[gk].Commitments, r.Commitment) {
				byID[gk].waiting = append(byID[gk].waiting, r)
				break
			}
		}
	}
	// Every strip ends on the newest month any statement reaches, so the months line up from bill to bill.
	endM := ""
	for _, gk := range order {
		b := byID[gk]
		c := covered[b.Rows[len(b.Rows)-1].Account]
		if c == "" {
			c = b.Rows[len(b.Rows)-1].Date
		}
		if c[:7] > endM {
			endM = c[:7]
		}
	}
	var out []*Bill
	for _, gk := range order {
		b := byID[gk]
		b.summarise(covered, endM)
		out = append(out, b)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last > out[j].Last })
	return out
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func (b *Bill) summarise(covered map[string]string, endM string) {
	rows := b.Rows
	last := rows[len(rows)-1]
	b.Account, b.AccountType, b.AccountName = last.Account, last.AccountType, last.AccountName
	b.First, b.Last = rows[0].Date, last.Date
	b.Covered = covered[last.Account]

	// Payments: the rows of one day are one payment, so a plan's slice and its interest line count once. A month can
	// hold two (paid early, or catching up), so amounts are read per payment, not per month.
	type pay struct {
		date string
		amt  int64
	}
	var pays []pay
	perMonth := map[string]int64{}
	for _, r := range rows {
		b.Total += r.Paid
		perMonth[r.Date[:7]] += r.Paid
		if n := len(pays); n > 0 && pays[n-1].date == r.Date {
			pays[n-1].amt += r.Paid
		} else {
			pays = append(pays, pay{r.Date, r.Paid})
		}
	}
	b.Payments = len(pays)
	b.Amount = pays[len(pays)-1].amt
	pendMonth := map[string]int64{}
	for _, r := range b.waiting {
		b.Pending += r.Paid
		pendMonth[r.Date[:7]] += r.Paid
		if r.Date > b.PendingLast {
			b.PendingLast = r.Date
		}
	}

	// The usual day: the median day of the last six payments.
	var days []int
	for _, p := range pays[max(0, len(pays)-6):] {
		d, _ := strconv.Atoi(p.date[8:10])
		days = append(days, d)
	}
	sort.Ints(days)
	b.Day = days[len(days)/2]

	// Amount changes, payment by payment, ignoring jitter under 5%.
	for _, p := range pays {
		if n := len(b.Steps); n == 0 || diffPct(p.amt, b.Steps[n-1].Amount) > 5 {
			b.Steps = append(b.Steps, Step{From: p.date, Amount: p.amt})
		}
	}
	if len(b.Steps) < 2 {
		b.Steps = nil
	}

	// Slices: a card plan prints them; a loan may carry them in your own transfer note.
	switch b.Kind {
	case Instalment:
		// A slice Maybank2u already lists counts: the card prints the same words on both.
		slices := append(append([]Row{}, rows...), b.waiting...)
		sort.SliceStable(slices, func(i, j int) bool { return slices[i].Date < slices[j].Date })
		for i := len(slices) - 1; i >= 0; i-- {
			if m := sliceRE.FindStringSubmatch(slices[i].Description); m != nil {
				b.Number, _ = strconv.Atoi(m[1])
				b.Term, _ = strconv.Atoi(m[2])
				b.TermFrom = "bank"
				break
			}
		}
	case Loan:
		for i := len(rows) - 1; i >= 0; i-- {
			if m := noteRE.FindStringSubmatch(rows[i].Description); m != nil {
				n, _ := strconv.Atoi(m[1])
				t, _ := strconv.Atoi(m[2])
				if t >= 12 && n >= 1 && n <= t {
					// Payments after the noted one count on from it.
					after := 0
					for _, p := range pays {
						if p.date > rows[i].Date {
							after++
						}
					}
					b.Number, b.Term, b.TermFrom = min(n+after, t), t, "your transfer note"
				}
				break
			}
		}
	}
	if b.Term > 0 && b.Number <= b.Term {
		b.Left = int64(b.Term-b.Number) * b.Amount
	}

	// When the next one is due, and whether a statement that covers that day (and a week's grace) shows it. A
	// payment Maybank2u already lists counts as seen.
	seen := last.Date
	if b.PendingLast > seen {
		seen = b.PendingLast
	}
	next := addMonth(seen, b.Day)
	switch {
	case b.Term > 0 && b.Number >= b.Term:
		b.State, next = Finished, ""
	case b.Covered != "" && addDays(next, 40) <= b.Covered:
		b.State = Stopped
	case b.Covered != "" && addDays(next, 7) <= b.Covered:
		b.State = Late
	default:
		b.State = OnTrack
	}
	b.Next = next

	// The strip: the same 12 months for every bill, to the newest month any statement reaches.
	stoppedAfter := addMonth(b.Last, b.Day)[:7]
	for i := 11; i >= 0; i-- {
		m := monthBack(endM, i)
		mo := Month{Month: m, Paid: perMonth[m], Pending: pendMonth[m]}
		due := dayIn(m, b.Day)
		switch {
		case mo.Paid != 0:
			mo.State = "paid"
		case mo.Pending != 0:
			mo.State = "pending"
		case m < b.First[:7]:
			mo.State = ""
		case (b.State == Finished || b.State == Stopped) && m > stoppedAfter:
			mo.State = "" // after it ended: only the first payment not seen is drawn as missed
		case b.State == Finished && m > b.Last[:7]:
			mo.State = ""
		case b.Covered == "" || addDays(due, 7) > b.Covered:
			mo.State = "open"
		default:
			mo.State = "missed"
		}
		b.Months = append(b.Months, mo)
	}
	// A payment that slipped across a month end (paid on the 31st, then the 1st) leaves one month empty beside one
	// with two: that empty month was paid, just early or late.
	for i, mo := range b.Months {
		if mo.State != "missed" {
			continue
		}
		for _, j := range []int{i - 1, i + 1} {
			if j >= 0 && j < len(b.Months) && twoIn(rows, b.Months[j].Month) {
				b.Months[i].State = "paid"
				break
			}
		}
	}
}

// dayIn: the given day in month m (YYYY-MM), kept inside the month.
func dayIn(m string, dom int) string {
	t, _ := time.Parse("2006-01", m)
	lastDay := t.AddDate(0, 1, -1).Day()
	return time.Date(t.Year(), t.Month(), min(dom, lastDay), 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

// twoIn: two payments of the bill (not a plan's slice and its interest) dated in month m.
func twoIn(rows []Row, m string) bool {
	byCommit := map[string]int{}
	for _, r := range rows {
		if r.Date[:7] == m {
			byCommit[r.Commitment]++
			if byCommit[r.Commitment] >= 2 {
				return true
			}
		}
	}
	return false
}

func diffPct(a, b int64) int64 {
	if b == 0 {
		return 100
	}
	d := a - b
	if d < 0 {
		d = -d
	}
	return d * 100 / abs(b)
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

func pad2(n int) string { return strconv.Itoa(100 + n)[1:] }

func day(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

// addMonth: the given day of the month after date, kept inside that month (31 Jan → 28 Feb).
func addMonth(date string, dom int) string {
	t := day(date)
	first := time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	lastDay := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(dom, lastDay), 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

func addDays(date string, n int) string { return day(date).AddDate(0, 0, n).Format("2006-01-02") }

func monthBack(m string, n int) string {
	t, _ := time.Parse("2006-01", m)
	return t.AddDate(0, -n, 0).Format("2006-01")
}
