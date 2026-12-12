// Package money converts between ringgit decimals and integer sen. Amounts are
// stored and summed as int64 sen, so arithmetic is exact; decimal.Decimal is
// used only at the edges (extractor output, user input).
package money

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

var hundred = decimal.NewFromInt(100)

// FromDecimal converts ringgit to sen, refusing anything finer than a sen.
func FromDecimal(d decimal.Decimal) (int64, error) {
	s := d.Mul(hundred)
	if !s.IsInteger() {
		return 0, fmt.Errorf("amount %s has fractions of a sen", d.String())
	}
	return s.IntPart(), nil
}

// Parse reads "1,234.50", "-12.3" or "777" as sen.
func Parse(s string) (int64, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	d, err := decimal.NewFromString(s)
	if err != nil {
		return 0, fmt.Errorf("not an amount: %q", s)
	}
	return FromDecimal(d)
}

// Format renders sen as "1,234.50" (with a leading "-" when negative).
func Format(sen int64) string {
	neg := sen < 0
	if neg {
		sen = -sen
	}
	whole, frac := sen/100, sen%100
	digits := fmt.Sprintf("%d", whole)
	var b strings.Builder
	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := fmt.Sprintf("%s.%02d", b.String(), frac)
	if neg {
		return "-" + out
	}
	return out
}

// currencySigns are the everyday signs the web app shows too (web/src/format.ts, currencySigns); a code with none
// shows as itself.
var currencySigns = map[string]string{
	"SGD": "S$", "USD": "US$", "IDR": "Rp", "AUD": "A$", "HKD": "HK$", "TWD": "NT$", "NZD": "NZ$", "CAD": "C$", "EUR": "€",
	"GBP": "£", "JPY": "¥", "CNY": "CN¥", "THB": "฿", "KRW": "₩", "PHP": "₱", "VND": "₫", "INR": "₹",
}

// wholeCurrencies are counted without cents: a whole amount drops its ".00".
var wholeCurrencies = map[string]bool{"IDR": true, "JPY": true, "KRW": true, "VND": true}

// FormatForeign renders an amount in another currency, in hundredths, as "S$ 250.40" / "Rp 987,000" (a non-breaking
// space), the way the web app does, sign dropped: the row's own RM amount says which way it went.
func FormatForeign(hundredths int64, currency string) string {
	a := Abs(hundredths)
	body := Format(a)
	if a%100 == 0 && wholeCurrencies[currency] {
		body = strings.TrimSuffix(body, ".00")
	}
	sign := currencySigns[currency]
	if sign == "" {
		sign = currency
	}
	return sign + "\u00a0" + body // never split across lines
}

// Plain renders sen as "1234.50", with no grouping (for keys and bases).
func Plain(sen int64) string {
	neg := sen < 0
	if neg {
		sen = -sen
	}
	out := fmt.Sprintf("%d.%02d", sen/100, sen%100)
	if neg {
		return "-" + out
	}
	return out
}

// Abs is |sen|.
func Abs(sen int64) int64 {
	if sen < 0 {
		return -sen
	}
	return sen
}
