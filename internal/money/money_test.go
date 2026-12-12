package money

import (
	"strings"
	"testing"
)

func TestParseFormat(t *testing.T) {
	for in, want := range map[string]int64{"1,234.50": 123450, "-12.3": -1230, "777": 77700, "0.01": 1} {
		got, err := Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %d, %v", in, got, err)
		}
	}
	if _, err := Parse("1.005"); err == nil {
		t.Error("fractions of a sen must be refused")
	}
	if Format(-123456789) != "-1,234,567.89" || Format(5) != "0.05" || Plain(-777) != "-7.77" {
		t.Error("format")
	}
}

func TestFormatForeign(t *testing.T) {
	for _, c := range []struct {
		h    int64
		cur  string
		want string
	}{
		{25040, "SGD", "S$ 250.40"}, {-4515, "SGD", "S$ 45.15"}, {-98700000, "IDR", "Rp 987,000"},
		{1234, "IDR", "Rp 12.34"}, {2160, "USD", "US$ 21.60"}, {900, "Z$", "Z$ 9.00"}, {50000, "CHF", "CHF 500.00"},
	} {
		if got := FormatForeign(c.h, c.cur); got != strings.Replace(c.want, " ", "\u00a0", 1) {
			t.Errorf("FormatForeign(%d, %s) = %q, want %q", c.h, c.cur, got, c.want)
		}
	}
}
