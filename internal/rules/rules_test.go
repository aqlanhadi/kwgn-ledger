package rules

import (
	"encoding/json"
	"testing"
)

func v(x any) json.RawMessage { b, _ := json.Marshal(x); return b }

func TestConditions(t *testing.T) {
	f := Facts{Description: "IBK FUND TFR FR A/C ALI BIN ABU * WXY1234", Party: "ALI BIN ABU", Rail: "ibk", Type: "debit", Amount: 77700}
	cases := []struct {
		c    Condition
		want bool
	}{
		{Condition{"amount", "equals", v(777.00)}, true},
		{Condition{"amount", "equals", v("777")}, true},
		{Condition{"amount", "between", v([]string{"700", "800"})}, true},
		{Condition{"amount", "between", v([]float64{1, 2})}, false},
		{Condition{"party", "contains", v("ali bin")}, true},
		{Condition{"rail", "is", v("IBK")}, true},
		{Condition{"rail", "one_of", v([]string{"fpx", "ibk"})}, true},
		{Condition{"description", "starts_with", v("ibk fund")}, true},
		{Condition{"flow_type", "is", v("expense")}, false}, // the row has no flow yet
	}
	for _, c := range cases {
		if got := c.c.Holds(f); got != c.want {
			t.Errorf("%s %s %s: got %v", c.c.Field, c.c.Op, c.c.Value, got)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := Rule{Name: "x", Rationale: "y", Layer: 2, Conditions: []Condition{{"memo", "contains", v("RENT")}}, Actions: Actions{FlowType: "expense"}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []Rule{
		{Name: "x", Layer: 2, Conditions: ok.Conditions, Actions: ok.Actions},                                                  // no reason
		{Name: "x", Rationale: "y", Layer: 2, Actions: ok.Actions},                                                             // no condition
		{Name: "x", Rationale: "y", Layer: 2, Conditions: ok.Conditions, Actions: Actions{FlowType: "internal"}},               // no destination
		{Name: "x", Rationale: "y", Layer: 2, Conditions: []Condition{{"flow_type", "is", v("expense")}}, Actions: ok.Actions}, // circular
		{Name: "x", Rationale: "y", Layer: 3, Conditions: ok.Conditions, Actions: Actions{FlowType: "expense"}},                // wrong layer
		{Name: "x", Rationale: "y", Layer: 3, Conditions: []Condition{{"amount", "contains", v("7")}}, Actions: Actions{Name: "n"}},
	}
	for i, r := range bad {
		if r.Validate() == nil {
			t.Errorf("case %d should be refused", i)
		}
	}
}
