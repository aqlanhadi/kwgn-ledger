package derive

import (
	"encoding/json"
	"regexp"
	"strings"
)

// The patterns below read the bank's own templates and operation codes. Each
// is a port of kwgn-accounting-poc/classify.py, where the reasoning behind it
// is recorded at length; the short version is kept beside each one.

// Both legs of a real transfer land within a few days of each other.
const pairWindowDays = 3

// Maybank's savings-pocket template: placeholder account 00000001, a verb, the pocket.
var pocketRE = regexp.MustCompile(`\*\s*0*1?\s*(FUND|WTDRW|CLOSE|BOOSTER)\s+([A-Z0-9][A-Z0-9 ]*?)\s*$`)

// Maybank gold. A DEBIT reads "EGOLD BANK SELL": the bank's voice, not yours.
var goldRE = regexp.MustCompile(`MIGA-?I|EGOLD`)
var atmRE = regexp.MustCompile(`^ATM CASH-?OUT`)
var mepsRE = regexp.MustCompile(`^WITHDRAWAL AT MEPS`)

// Your own e-wallet; only with your own name beside it.
var walletRE = regexp.MustCompile(`\bTNG\b|TOUCH ?N ?GO`)

// D6: a card debit that reloads your own TnG eWallet is not a purchase.
var tngReloadRE = []*regexp.Regexp{
	regexp.MustCompile(`^T N G EWALLET RELOAD-FCR`),
	regexp.MustCompile(`^TNG-EWALLET ECOM 2-EC`),
	regexp.MustCompile(`^T N G EWALLET RELOAD-OTRD?KUALA`),
	regexp.MustCompile(`^T N G EWALLET RELOAD-OTR KUALA`),
	regexp.MustCompile(`^TNG EWALLET E-COMM 3`),
	regexp.MustCompile(`^TNG-EWALLET ECOM-EC`),
}

func isTNGReload(desc string) bool {
	d := strings.ToUpper(desc)
	for _, rx := range tngReloadRE {
		if rx.MatchString(d) {
			return true
		}
	}
	return false
}

// The interbank rail names the PAYER (always you), not the payee.
var ibkRE = regexp.MustCompile(`^IBK FUND TFR`)

// Operation codes that prove a merchant: a terminal, or a scanned QR.
var posRE = regexp.MustCompile(`^SALE DEBIT|^PRE-?AUTH DEBIT|^PAYMENT VIA MYDEBIT`)

// A terminal refund: the merchant's own system reverses a sale or releases a
// pre-authorisation hold. It reverses spending, so it is an expense credit,
// and it is never one leg of a transfer.
var posRefundRE = regexp.MustCompile(`^PRE-?AUTH REFUND|^REFUND SALE`)

// A reversal: the bank returning a payment it could not complete, or one of
// two it took twice. Maybank prints it as "PYMT FROM A/C REV", "TRNSFR FROM A/C
// REV" or "TRANSFER FR A/C REV <ref>". It undoes a debit; it is never a transfer
// leg of its own.
var reversalRE = regexp.MustCompile(`^(PYMT|TRNSFR|TRANSFER) (FROM|FR) A/C REV\b`)
var qrRE = regexp.MustCompile(`DUITNOW QR|\bQR\d|MBBQR|MAE QR|\bQR PAY SALES?\b`)

// A goal-pocket auto-deduction.
var esiGoalRE = regexp.MustCompile(`^ESI PYMT DEBIT.*AUTO-?DEDUCTION GOAL`)

// A card instalment slice, e.g. "KEDAI GAJET*E36 :016/036".
var installmentRE = regexp.MustCompile(`^(.*?)\s*:\d{1,3}/\d{1,3}\s*$`)

// The cash row names the card product it pays; `type` gives the direction.
var cardNarrationRE = regexp.MustCompile(`(?i)MAYBANK MASTER CARD|AMERICAN EXPRESS|\bCC PAYMENT\b|CREDIT CARD PAYMENT|CREDIT CARD REP`)

// Business giro rails: corporate-to-individual bulk payment channels.
var payrollRailRE = regexp.MustCompile(`(?i)^SVG GIRO CR|^MAS PAYMENT CREDIT`)
var employerSplitRE = regexp.MustCompile(`\s{2,}|\s+[A-Z0-9]{8,}\s+`)

const (
	payrollMinMonths = 4
	payrollMinRun    = 3
	payrollMinAmount = 100000 // sen: RM1,000
)

// Bills by cadence.
const (
	billTolerancePct  = 5    // a row joins a cluster within ±5% of its median
	billMinMonths     = 4    // distinct months a cluster must span
	billMinRun        = 3    // of which this many consecutive
	billMinAmount     = 2000 // sen: RM20; below it a steady price is a routine
	billMaxRowsPerMon = 1.5  // a payee hit more often at one price is a habit
)

var billExcludedKeys = map[string]bool{"merchant:?": true, "card:unmatched": true}

// Maybank writes: <RAIL> <A/C phrase> <COUNTERPARTY>* <memo>.
var railPrefixRE = regexp.MustCompile(`^(IBK FUND TFR|FUND TRANSFER|TRANSFER|PYMT|PAYMENT)( FUND)?( TFR)?( FROM| FR| TO)?\s*A/C?\s*`)

var rails = []struct {
	name string
	rx   *regexp.Regexp
}{
	{"pos", regexp.MustCompile(`^SALE DEBIT|^PRE-?AUTH DEBIT|^PAYMENT VIA MYDEBIT`)},
	{"qr", qrRE},
	{"atm", regexp.MustCompile(`^ATM CASH-?OUT|^WITHDRAWAL AT MEPS`)},
	{"direct_debit", regexp.MustCompile(`^CMS-?DIRECT DEBIT|^DEBIT ADVICE|^ESI PYMT DEBIT`)},
	{"fpx", regexp.MustCompile(`^FPX PAYMENT`)},
	{"ibk", regexp.MustCompile(`^IBK FUND TFR`)},
	{"intrabank", regexp.MustCompile(`^TRANSFER|^FUND TRANSFER|^PYMT|^PAYMENT`)},
}

// MerchantKey normalises a payee slot into a grouping key: drop everything
// after the aggregator `*`, drop tokens carrying three or more digits
// (references, phone numbers, terminal ids). An empty result is "?", a real key.
// Idempotent; a check asserts it over every live slot.
func MerchantKey(slot string) string {
	s := strings.ToUpper(slot)
	if i := strings.Index(s, "*"); i >= 0 {
		s = s[:i]
	}
	var kept []string
	for _, t := range strings.Fields(s) {
		if !refTokenRE.MatchString(t) {
			kept = append(kept, t)
		}
	}
	key := strings.TrimSpace(strings.Join(kept, " "))
	if key == "" {
		return "?"
	}
	return key
}

var refTokenRE = regexp.MustCompile(`\d.*\d.*\d`)

// merchantSlot is the template slot that names the payee: the second line of
// the narration for a cash row, the only line for a card row.
func merchantSlot(descs []string, desc string) string {
	if len(descs) >= 2 {
		return descs[1]
	}
	if len(descs) == 1 {
		return descs[0]
	}
	return desc
}

func railOf(desc, opCode string) string {
	if opCode != "" {
		return "tng"
	}
	for _, r := range rails {
		if r.rx.MatchString(desc) {
			return r.name
		}
	}
	return "other"
}

func splitMemo(desc string) (head, memo string) {
	if i := strings.Index(desc, "*"); i >= 0 {
		return desc[:i], strings.TrimSpace(desc[i+1:])
	}
	return desc, ""
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// SlotOf is merchantSlot over the stored JSON narration lines.
func SlotOf(descsJSON, desc string) string {
	var descs []string
	json.Unmarshal([]byte(descsJSON), &descs)
	return merchantSlot(descs, desc)
}
