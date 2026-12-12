package legacy

import "strings"

// Corrections to a payee's usual category, made from knowing what the shop is
// rather than from how often it was tagged. Each says why. Matched on a
// substring of the payee key.
var fixes = []struct{ contains, to, why string }{
	{"GOLDEN SCREEN CINEMAS", "Leisure > Entertainment", "a cinema; the trip was where, not what"},
	{"FOWLBOYS", "Food > Dining", "a fried-chicken restaurant"},
	{"NLBH", "Food > Dining", "Nasi Lemak Burung Hantu, a restaurant"},
	{"AZHAR MAJU", "Food > Dining", "a mamak restaurant; the trip was where, not what"},
	{"PETS VALUE", "Shopping > General", "a pet store, not groceries"},
	{"AEON BIG", "Food > Groceries", "a hypermarket"},
	{"SASA", "Personal > Care", "a cosmetics shop"},
	{"MR DIY", "Shopping > Home & DIY", "a hardware and home store"},
	{"GREENCLOUD", "Bills > Work tools", "server hosting, like AWS"},
	{"ANTHROPIC", "Bills > Work tools", "the Claude subscription, filed with Claude.ai"},
	{"NAME-CHEAP", "Bills > Work tools", "domain names, filed with GitHub and AWS"},
}

type fix struct{ to, why string }

func semanticFix(payee, usual string) (fix, bool) {
	for _, f := range fixes {
		if strings.Contains(payee, f.contains) && f.to != usual {
			return fix{f.to, f.why}, true
		}
	}
	return fix{}, false
}
