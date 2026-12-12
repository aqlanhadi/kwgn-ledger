package legacy

import "strings"

// The web app's tags read <root>:<account>:<purpose...>[:<brand>], e.g.
// expenses:credit_card:bills:subscriptions:entertainment:spotify. The account
// segment is noise (layer 1 knows the account), the root is a claim about what
// the money DID (which layer 2 settles, so it is only compared, never trusted),
// the purpose maps to a category, and a trailing brand is a name hint.

type tagMeaning struct {
	Category string // "Root" or "Root > Child"; "" when the tag names no purpose
	Flow     string // what the tag claims the money did; "" when it claims nothing
	Brand    string // a trailing merchant name, if any
	Note     string
}

// purposeMap is matched by longest prefix on the purpose segments.
var purposeMap = []struct{ prefix, category, flow string }{
	// Tags that are really claims about flow, not purposes.
	{"pockets", "", "internal"},
	{"credit_card_repayments", "", "debt_service"},
	{"reloads", "", "internal"},
	{"cash_withdrawal", "", "internal"},
	{"car:loan", "", "debt_service"},
	{"investment", "", "internal"},
	{"finance:investment", "", "internal"},
	{"transfers", "", "expense"},
	{"personal_transfers:qr_payment", "", "expense"},
	{"personal_transfers:other", "People", "expense"},
	{"personal_transfers:food", "Food > Dining", "expense"},
	{"personal_transfers:grab", "Transport > Ride-hailing", "expense"},
	{"other", "", "expense"},

	{"bank_fees:finance_charge", "Fees > Interest paid", "expense"},
	{"bank_fees", "Fees > Bank fees", "expense"},
	{"bills:installments", "Financing", "expense"},
	{"bills:recurring", "Bills", "expense"},
	{"bills:rent", "Home > Rent", "expense"},
	{"bills:subscriptions:professional", "Bills > Work tools", "expense"},
	{"bills:subscriptions", "Bills > Subscriptions", "expense"},
	{"bills:utilities:insurance", "Bills > Insurance", "expense"},
	{"bills:utilities:internet", "Home > Internet & phone", "expense"},
	{"bills:utilities:telco", "Home > Internet & phone", "expense"},
	{"bills:utilities", "Home > Utilities", "expense"},
	{"car:ev_charging", "Transport > Fuel", "expense"},
	{"car", "Transport > Car", "expense"},
	{"charitable:zakat", "Giving > Zakat", "expense"},
	{"charitable", "Giving > Donation", "expense"},
	{"entertainment:travel", "Leisure > Travel", "expense"},
	{"entertainment", "Leisure > Entertainment", "expense"},
	{"travel", "Leisure > Travel", "expense"},
	{"fitness", "Health > Fitness", "expense"},
	{"lifestyle:fitness", "Health > Fitness", "expense"},
	{"lifestyle:laundry", "Personal > Care", "expense"},
	{"food:cafe", "Food > Coffee", "expense"},
	{"food:coffee", "Food > Coffee", "expense"},
	{"food:delivery", "Food > Delivery", "expense"},
	{"food:fastfood", "Food > Fast food", "expense"},
	{"food:groceries", "Food > Groceries", "expense"},
	{"food", "Food > Dining", "expense"},
	{"health:pharmacy", "Shopping > Pharmacy", "expense"},
	{"healthcare:pharmacy", "Shopping > Pharmacy", "expense"},
	{"health", "Health", "expense"},
	{"healthcare", "Health", "expense"},
	{"personal", "Personal > Care", "expense"},
	{"services", "Shopping > General", "expense"},
	{"shopping:groceries", "Food > Groceries", "expense"},
	{"shopping:grocery", "Food > Groceries", "expense"},
	{"shopping:convenience", "Shopping > Convenience", "expense"},
	{"shopping:online", "Shopping > Online", "expense"},
	{"shopping:pharmacy", "Shopping > Pharmacy", "expense"},
	{"shopping:home", "Shopping > Home & DIY", "expense"},
	{"shopping:electronics", "Shopping > Electronics", "expense"},
	{"shopping:clothing", "Shopping > Clothing", "expense"},
	{"shopping:beauty", "Personal > Care", "expense"},
	{"shopping:personal_care:optical", "Health", "expense"},
	{"shopping:personal_care", "Personal > Care", "expense"},
	{"shopping:gift_cards", "Personal > Gifts", "expense"},
	{"shopping:gifts", "Personal > Gifts", "expense"},
	{"shopping:bnpl", "Financing", "expense"},
	{"shopping", "Shopping > General", "expense"},
	{"transport:fuel", "Transport > Fuel", "expense"},
	{"transport:parking", "Transport > Parking", "expense"},
	{"transport:toll", "Transport > Toll", "expense"},
	{"transport:transit", "Transport > Transit", "expense"},
	{"transport:trains", "Transport > Transit", "expense"},
	{"transport:reload", "Transport > Transit", "expense"},
	{"transport:ridehailing", "Transport > Ride-hailing", "expense"},
	{"transport", "Transport", "expense"},
}

var incomeMap = []struct{ prefix, category, flow string }{
	{"salary", "Salary", "income"},
	{"interest", "Interest", "income"},
	{"refund", "Refund", "expense"}, // a refund reverses spending; it is not earnings
	{"other", "Other income", "income"},
	{"investment", "", "internal"},
	{"cash_deposit", "", "internal"},
	{"pocket", "", "internal"},
	{"transfers", "", ""},
}

// brands: trailing tag segments that name a merchant, and how to write them.
var brands = map[string]string{
	"gamepass": "Xbox Game Pass", "geoguessr": "GeoGuessr", "netflix": "Netflix", "spotify": "Spotify",
	"aws": "AWS", "claude": "Claude", "cursor": "Cursor", "github": "GitHub", "namecheap": "Namecheap",
	"time": "TIME Internet", "digi": "Digi", "umobile": "U Mobile", "air_selangor": "Air Selangor",
	"teamlab": "teamLab", "gsc": "GSC", "tgv": "TGV", "golive": "GoLive", "airbnb": "Airbnb",
	"able": "Able", "boost_juice": "Boost Juice", "cbtl": "Coffee Bean", "whisk": "Whisk", "zus": "ZUS Coffee",
	"foodpanda": "foodpanda", "grab": "Grab", "dunkin": "Dunkin'", "mcdonalds": "McDonald's", "subway": "Subway",
	"kyochon": "Kyochon", "ayam_gepuk": "Ayam Gepuk", "kapten_batik": "Kapten Batik", "tokku": "Tokku",
	"anytime": "Anytime Fitness", "uniqlo": "Uniqlo", "7eleven": "7-Eleven", "99speedmart": "99 Speedmart",
	"emart24": "emart24", "familymart": "FamilyMart", "harvey_norman": "Harvey Norman", "ninjaz": "Ninjaz",
	"checkers": "Checkers", "strm": "STRM", "village_grocer": "Village Grocer", "ikea": "IKEA", "mr_diy": "MR DIY",
	"shopee": "Shopee", "tiktok": "TikTok Shop", "herbaline": "Herbaline", "caring": "Caring Pharmacy",
	"guardian": "Guardian", "watsons": "Watsons", "aeon": "AEON", "sogo": "SOGO", "anta": "Anta",
	"sports_direct": "Sports Direct", "petronas": "Petronas", "setel": "Setel", "shell": "Shell", "beam": "Beam",
}

// meaningOf reads one tag.
func meaningOf(tag string) tagMeaning {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(tag)), ":")
	if len(parts) == 0 {
		return tagMeaning{}
	}
	switch parts[0] {
	case "transfer":
		switch strings.Join(parts[1:], ":") {
		case "internal":
			return tagMeaning{Flow: "internal"}
		case "repayment":
			return tagMeaning{Flow: "debt_service"}
		}
		return tagMeaning{}
	case "expenses", "income":
	default:
		return tagMeaning{}
	}
	if len(parts) < 3 {
		return tagMeaning{Flow: map[string]string{"expenses": "expense", "income": "income"}[parts[0]]}
	}
	purpose := strings.Join(parts[2:], ":")
	table := purposeMap
	if parts[0] == "income" {
		table = incomeMap
	}
	best := -1
	for i, m := range table {
		if (purpose == m.prefix || strings.HasPrefix(purpose, m.prefix+":")) && (best < 0 || len(m.prefix) > len(table[best].prefix)) {
			best = i
		}
	}
	out := tagMeaning{Flow: map[string]string{"expenses": "expense", "income": "income"}[parts[0]]}
	if best >= 0 {
		out.Category, out.Flow = table[best].category, table[best].flow
	}
	if b, ok := brands[parts[len(parts)-1]]; ok && out.Category != "" {
		out.Brand = b
	}
	return out
}
