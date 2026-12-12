// Package rules defines the rule language: flat, AND-ed conditions over a fixed
// set of named fields, and the actions a rule may take on each layer.
//
// No regex and no OR, on purpose: both make a rule impossible to predict, which
// is how the old tag rules went wrong unnoticed. A rule that needs OR is two rules.
package rules

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/money"
)

// Fields a condition may test. Text fields are upper case.
var Fields = map[string]FieldSpec{
	"description":  {Label: "Narration", Kind: "text"},
	"party":        {Label: "Name in narration", Kind: "text"},
	"memo":         {Label: "Memo (after *)", Kind: "text"},
	"payee":        {Label: "Payee key", Kind: "text"},
	"rail":         {Label: "Payment rail", Kind: "enum", Values: []string{"pos", "qr", "atm", "direct_debit", "fpx", "ibk", "intrabank", "tng", "other"}},
	"type":         {Label: "Debit or credit", Kind: "enum", Values: []string{"debit", "credit"}},
	"account_type": {Label: "Account type", Kind: "enum", Values: []string{"cash", "credit_card", "ewallet"}},
	"account":      {Label: "Account number", Kind: "text"},
	"amount":       {Label: "Amount (RM, unsigned)", Kind: "amount"},
	"flow_type":    {Label: "What the money did", Kind: "enum", Values: []string{"expense", "income", "internal", "debt_service", "unknown"}, Layer3Only: true},
}

// FieldSpec describes a field for validation and the UI.
type FieldSpec struct {
	Label      string   `json:"label"`
	Kind       string   `json:"kind"` // text | enum | amount
	Values     []string `json:"values,omitempty"`
	Layer3Only bool     `json:"layer3_only,omitempty"`
}

// Ops by field kind.
var Ops = map[string][]string{
	"text":   {"is", "contains", "starts_with", "one_of"},
	"enum":   {"is", "one_of"},
	"amount": {"equals", "between"},
}

// Condition is one test: field op value.
type Condition struct {
	Field string          `json:"field"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value"`
}

// Actions a rule takes. Layer 2: FlowType (+ Counterparty for neutral flows,
// optional Commitment). Layer 3: Name, CategoryID, Labels.
type Actions struct {
	FlowType     string   `json:"flow_type,omitempty"`
	Counterparty string   `json:"counterparty,omitempty"`
	Commitment   string   `json:"commitment,omitempty"`
	Name         string   `json:"name,omitempty"`
	CategoryID   int64    `json:"category_id,omitempty"`
	Labels       []string `json:"labels,omitempty"`
}

// Rule as stored.
type Rule struct {
	ID         int64       `json:"id"`
	Name       string      `json:"name"`
	Rationale  string      `json:"rationale"`
	Layer      int         `json:"layer"`
	Conditions []Condition `json:"conditions"`
	Actions    Actions     `json:"actions"`
	Priority   int         `json:"priority"`
	Enabled    bool        `json:"enabled"`
	Origin     string      `json:"origin"`
	CreatedAt  string      `json:"created_at,omitempty"`
	UpdatedAt  string      `json:"updated_at,omitempty"`
}

// Facts are the values a row exposes to conditions. Amount is unsigned sen.
type Facts struct {
	Description, Party, Memo, Payee, Rail, Type, AccountType, Account, FlowType string
	Amount                                                                      int64
}

func (f Facts) text(field string) (string, bool) {
	switch field {
	case "description":
		return f.Description, true
	case "party":
		return f.Party, true
	case "memo":
		return f.Memo, true
	case "payee":
		return f.Payee, true
	case "rail":
		return f.Rail, true
	case "type":
		return f.Type, true
	case "account_type":
		return f.AccountType, true
	case "account":
		return f.Account, true
	case "flow_type":
		return f.FlowType, f.FlowType != ""
	case "amount":
		return money.Plain(f.Amount), true
	}
	return "", false
}

// Holds reports whether one condition holds. A field the row does not have
// never holds.
func (c Condition) Holds(f Facts) bool {
	got, ok := f.text(c.Field)
	if !ok {
		return false
	}
	switch c.Op {
	case "is":
		want, _ := c.str()
		return strings.ToUpper(got) == strings.ToUpper(want)
	case "contains":
		want, _ := c.str()
		return strings.Contains(got, strings.ToUpper(want))
	case "starts_with":
		want, _ := c.str()
		return strings.HasPrefix(strings.ToUpper(got), strings.ToUpper(want))
	case "one_of":
		var wants []string
		if json.Unmarshal(c.Value, &wants) != nil {
			return false
		}
		for _, w := range wants {
			if strings.ToUpper(got) == strings.ToUpper(w) {
				return true
			}
		}
		return false
	case "equals":
		want, err := amountOf(c.Value)
		return err == nil && c.Field == "amount" && f.Amount == want
	case "between":
		var pair []json.RawMessage
		if json.Unmarshal(c.Value, &pair) != nil || len(pair) != 2 || c.Field != "amount" {
			return false
		}
		lo, err1 := amountOf(pair[0])
		hi, err2 := amountOf(pair[1])
		return err1 == nil && err2 == nil && lo <= f.Amount && f.Amount <= hi
	}
	return false
}

func (c Condition) str() (string, error) {
	var s string
	if err := json.Unmarshal(c.Value, &s); err == nil {
		return s, nil
	}
	var n json.Number
	if err := json.Unmarshal(c.Value, &n); err == nil {
		return n.String(), nil
	}
	return "", fmt.Errorf("value is not text")
}

func amountOf(raw json.RawMessage) (int64, error) {
	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil {
		return money.Parse(n.String())
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return money.Parse(s)
	}
	return 0, fmt.Errorf("not an amount")
}

// Matches reports whether every condition holds.
func (r Rule) Matches(f Facts) bool {
	if len(r.Conditions) == 0 {
		return false
	}
	for _, c := range r.Conditions {
		if !c.Holds(f) {
			return false
		}
	}
	return true
}

// Validate checks a rule before it is saved.
func (r Rule) Validate() error {
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("a rule needs a name")
	}
	if strings.TrimSpace(r.Rationale) == "" {
		return fmt.Errorf("a rule needs a reason: a verdict without one is what rots")
	}
	if r.Layer != 2 && r.Layer != 3 {
		return fmt.Errorf("layer must be 2 or 3")
	}
	if len(r.Conditions) == 0 {
		return fmt.Errorf("a rule needs at least one condition")
	}
	for i, c := range r.Conditions {
		spec, ok := Fields[c.Field]
		if !ok {
			return fmt.Errorf("condition %d: unknown field %q", i+1, c.Field)
		}
		if spec.Layer3Only && r.Layer == 2 {
			return fmt.Errorf("condition %d: a layer-2 rule cannot test %s, which layer 2 is deciding", i+1, c.Field)
		}
		okOp := false
		for _, op := range Ops[spec.Kind] {
			okOp = okOp || op == c.Op
		}
		if !okOp {
			return fmt.Errorf("condition %d: %s cannot be tested with %q", i+1, spec.Label, c.Op)
		}
		switch c.Op {
		case "equals":
			if _, err := amountOf(c.Value); err != nil {
				return fmt.Errorf("condition %d: %v", i+1, err)
			}
		case "between":
			var pair []json.RawMessage
			if json.Unmarshal(c.Value, &pair) != nil || len(pair) != 2 {
				return fmt.Errorf("condition %d: between needs [low, high]", i+1)
			}
			lo, e1 := amountOf(pair[0])
			hi, e2 := amountOf(pair[1])
			if e1 != nil || e2 != nil || lo > hi {
				return fmt.Errorf("condition %d: between needs two amounts, low first", i+1)
			}
		case "one_of":
			var ws []string
			if json.Unmarshal(c.Value, &ws) != nil || len(ws) == 0 {
				return fmt.Errorf("condition %d: one_of needs a list of values", i+1)
			}
		default:
			s, err := c.str()
			if err != nil || strings.TrimSpace(s) == "" {
				return fmt.Errorf("condition %d: needs a value", i+1)
			}
		}
	}
	a := r.Actions
	if r.Layer == 2 {
		switch a.FlowType {
		case "expense", "income":
		case "internal", "debt_service":
			if a.Counterparty == "" {
				return fmt.Errorf("money that moved to something you own, or paid down a debt, must say where it went (e.g. pocket:TRIP, loan:car)")
			}
		case "":
			return fmt.Errorf("a layer-2 rule must set what the money did")
		default:
			return fmt.Errorf("a rule cannot set flow %q", a.FlowType)
		}
		if a.Name != "" || a.CategoryID != 0 || len(a.Labels) > 0 {
			return fmt.Errorf("names, categories and labels are layer-3 actions")
		}
	} else {
		if a.FlowType != "" || a.Counterparty != "" || a.Commitment != "" {
			return fmt.Errorf("what money did is a layer-2 action")
		}
		if a.Name == "" && a.CategoryID == 0 && len(a.Labels) == 0 {
			return fmt.Errorf("a layer-3 rule must set a name, a category or a label")
		}
	}
	return nil
}
