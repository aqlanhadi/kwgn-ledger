package provisional

import (
	"regexp"
	"strings"
)

// Maybank2u words a bank account's rows differently from the statement that later prints them: it drops the
// statement's framing ("SALE DEBIT …", "SVG GIRO CR … INTERBANK GIRO", "IBK FUND TFR FR A/C … MBB CT") or moves it to
// the front. Layer 2 recognises shops, salary and transfers by the statement's wording, so a waiting row is put back
// into that wording before it is read. Each shape below is taken from rows already matched to their statement row
// (pending_matches); TestWording keeps them honest. Card rows are worded the same on both, so they pass unchanged.
type shape struct {
	typ string // "debit", "credit" or "" for both
	re  *regexp.Regexp
	to  string
}

var shapes = []shape{
	// Already in the statement's own words.
	{"", regexp.MustCompile(`^(SALE DEBIT|PRE-?AUTH|PYMT FROM|PAYMENT FR|TRANSFER (FR|FROM|TO) A/C|IBK FUND|SVG GIRO|DEBIT ADVICE|STANDING INST|WTDRW|CLOSE) .*`), "$0"},
	// Money in: salary and other giro credits.
	{"credit", regexp.MustCompile(`^INTERBANK GIRO (.+)$`), "SVG GIRO CR $1 INTERBANK GIRO"},
	{"credit", regexp.MustCompile(`^\d+ \d{4}-\d{2}-\s+(.+)$`), "SVG GIRO CR $1"},
	{"credit", regexp.MustCompile(`^DUITNOW QR- (.+)$`), "TRANSFER TO A/C $1 DUITNOW QR-"},
	// Money out: your own transfers, QR payments, autodebits, standing instructions, card bills.
	{"debit", regexp.MustCompile(`^MBB CT (.+)$`), "IBK FUND TFR FR A/C $1 MBB CT"},
	{"debit", regexp.MustCompile(`^QR PAY SALES (.+)$`), "PAYMENT FR A/C $1 QR PAY SALES"},
	{"debit", regexp.MustCompile(`^DUITNOW QR (.+)$`), "TRANSFER FR A/C $1 DUITNOW QR"},
	{"debit", regexp.MustCompile(`^DUITNOW PAYMENT (.+)$`), "DUITNOW PAYMENT $1 DUITNOW PAYMENT"},
	{"debit", regexp.MustCompile(`^MAE QR (.+)$`), "TRANSFER FROM A/C $1 MAE QR"},
	{"debit", regexp.MustCompile(`^\d+Q (.*\*.*)$`), "PYMT FROM A/C $1 QR PAY SALES"},
	{"debit", regexp.MustCompile(`^AUTODEBIT (\d+) (.+)$`), "DEBIT ADVICE $2 AUTODEBIT $1"},
	{"debit", regexp.MustCompile(`^(\d{5,7}) ([A-Z][A-Z ]+)$`), "STANDING INST DR $2 $1"},
	{"debit", regexp.MustCompile(`^00 (.+)$`), "PYMT FROM A/C $1 00"},
	{"debit", regexp.MustCompile(`^(.+?)\s*\*\s*SEND MONEY$`), "TRANSFER FR A/C $1* SEND MONEY"},
	// A card terminal: "SHOP NAME *CITY, MY" is a sale on a debit; on a credit, its refund.
	// The town follows the last "*" and has a comma; the shop's name may hold a "*" of its own (KTL*KOPIKU).
	{"debit", regexp.MustCompile(`^(.+?\s*)\*\s*([^*]*,[^*]*)$`), "SALE DEBIT ${1}* $2"},
	{"credit", regexp.MustCompile(`^(.+?\s*)\*\s*([^*]*,[^*]*)$`), "PRE-AUTH REFUND ${1}* $2"},
	// A person, with a note: a transfer.
	{"debit", regexp.MustCompile(`^([A-Z][A-Z .'/@-]+?)\s*\*\s*(.+)$`), "TRANSFER FR A/C $1 * $2"},
	{"credit", regexp.MustCompile(`^([A-Z][A-Z .'/@-]+?)\s*\*\s*(.+)$`), "TRANSFER TO A/C $1 * $2"},
}

// statementWording: the waiting row's description as its statement would print it.
func statementWording(accountType, typ, desc string) string {
	if accountType != "cash" {
		return desc
	}
	d := strings.TrimSpace(desc)
	for _, s := range shapes {
		if s.typ != "" && s.typ != typ {
			continue
		}
		if s.re.MatchString(d) {
			return s.re.ReplaceAllString(d, s.to)
		}
	}
	return d
}
