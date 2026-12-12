// Package legacy brings what older builds knew into this ledger, as data to be
// checked rather than trusted: the Postgres `policies` become layer-2 rules,
// and the web app's tags and the iOS app's categories become layer-3 decisions
// only after they are checked against layer 2 (see tags.go).
package legacy

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/derive"
	"github.com/aqlanhadi/kwgn-ledger/internal/rules"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// DefaultTree is the category tree, taken from the one designed for the iOS
// app. Every root says what the money did; children inherit it.
var DefaultTree = []struct {
	Root, Flow string
	Children   []string
}{
	{"Bills", "expense", []string{"Insurance", "Subscriptions", "Work tools"}},
	{"Cash & e-wallets", "expense", []string{"Cash", "TnG"}},
	{"Education", "expense", nil},
	{"Fees", "expense", []string{"Bank fees", "Foreign exchange", "Interest paid"}},
	{"Financing", "expense", nil},
	{"Food", "expense", []string{"Coffee", "Delivery", "Dining", "Fast food", "Groceries"}},
	{"Giving", "expense", []string{"Donation", "Zakat"}},
	{"Health", "expense", []string{"Fitness"}},
	{"Home", "expense", []string{"Internet & phone", "Rent", "Utilities"}},
	{"Leisure", "expense", []string{"Entertainment", "Travel"}},
	{"People", "expense", nil},
	{"Personal", "expense", []string{"Care", "Gifts"}},
	{"Shopping", "expense", []string{"Clothing", "Convenience", "Electronics", "General", "Home & DIY", "Online", "Pharmacy"}},
	{"Transport", "expense", []string{"Car", "Fuel", "Parking", "Ride-hailing", "Toll", "Transit"}},
	// A refund reverses spending, so it lives under spending (and is negative
	// there); it is not earnings.
	{"Refund", "expense", nil},
	{"Bonus", "income", nil},
	{"Interest", "income", nil},
	{"Other income", "income", nil},
	{"Salary", "income", nil},
}

// SeedCategories creates the default tree once (only into an empty table).
func SeedCategories(ctx context.Context, db *store.DB) error {
	var n int
	db.QueryRow(`SELECT count(*) FROM categories`).Scan(&n)
	if n > 0 {
		return nil
	}
	return db.Tx(ctx, func(tx *sql.Tx) error {
		for i, r := range DefaultTree {
			res, err := tx.Exec(`INSERT INTO categories (parent_id, name, flow_type, sort) VALUES (NULL, ?, ?, ?)`, r.Root, r.Flow, i)
			if err != nil {
				return err
			}
			id, _ := res.LastInsertId()
			for j, c := range r.Children {
				if _, err := tx.Exec(`INSERT INTO categories (parent_id, name, flow_type, sort) VALUES (?, ?, NULL, ?)`, id, c, j); err != nil {
					return err
				}
			}
		}
		return store.Audit(tx, "seed categories", "categories", fmt.Sprintf("%d roots", len(DefaultTree)))
	})
}

// Report of a legacy import.
type Report struct {
	Lines []string
}

func (r *Report) add(format string, a ...any) { r.Lines = append(r.Lines, fmt.Sprintf(format, a...)) }

// Print writes the report.
func (r *Report) Print(w io.Writer) {
	for _, l := range r.Lines {
		fmt.Fprintln(w, l)
	}
}

type policy struct {
	Name         string            `json:"name"`
	Rationale    string            `json:"rationale"`
	Conditions   []rules.Condition `json:"conditions"`
	FlowType     string            `json:"flow_type"`
	Counterparty *string           `json:"counterparty"`
	Commitment   *string           `json:"commitment"`
	Priority     int               `json:"priority"`
	Enabled      bool              `json:"enabled"`
}

// Import reads an export folder: policies.json (the Postgres `policies`),
// legacy_tags.csv (the web app's archived tags) and ios.sqlite (a copy of the
// iOS database). Each part is optional and idempotent.
func Import(ctx context.Context, db *store.DB, dir string) (*Report, error) {
	rep := &Report{}
	if err := SeedCategories(ctx, db); err != nil {
		return rep, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, "policies.json")); err == nil {
		if err := importPolicies(ctx, db, b, rep); err != nil {
			return rep, err
		}
	}
	tagsPath := filepath.Join(dir, "legacy_tags.csv")
	iosPath := filepath.Join(dir, "ios.sqlite")
	_, e1 := os.Stat(tagsPath)
	_, e2 := os.Stat(iosPath)
	if e1 == nil || e2 == nil {
		// Tags are checked against layer 2, so it must reflect the rules above.
		if _, err := derive.Rebuild(ctx, db); err != nil {
			return rep, err
		}
		if err := ImportTags(ctx, db, dir, rep); err != nil {
			return rep, err
		}
		// The iOS rules are layer-3 rules: applying them is part of a rebuild.
		if _, err := derive.Rebuild(ctx, db); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

func importPolicies(ctx context.Context, db *store.DB, b []byte, rep *Report) error {
	var ps []policy
	if err := json.Unmarshal(b, &ps); err != nil {
		return fmt.Errorf("policies.json: %w", err)
	}
	added := 0
	err := db.Tx(ctx, func(tx *sql.Tx) error {
		for _, p := range ps {
			var exists int
			tx.QueryRow(`SELECT count(*) FROM rules WHERE name = ?`, p.Name).Scan(&exists)
			if exists > 0 {
				continue
			}
			conds := make([]rules.Condition, len(p.Conditions))
			for i, c := range p.Conditions {
				// The policy field `counterparty` is the name in the narration;
				// here that field is `party`, so it is not confused with layer 2's
				// counterparty (the other side of the movement).
				if c.Field == "counterparty" {
					c.Field = "party"
				}
				conds[i] = c
			}
			r := rules.Rule{Name: p.Name, Rationale: p.Rationale, Layer: 2, Conditions: conds, Priority: p.Priority,
				Enabled: p.Enabled, Origin: "policy",
				Actions: rules.Actions{FlowType: p.FlowType}}
			if p.Counterparty != nil {
				r.Actions.Counterparty = *p.Counterparty
			}
			if p.Commitment != nil {
				r.Actions.Commitment = *p.Commitment
			}
			if err := r.Validate(); err != nil {
				return fmt.Errorf("policy %q: %w", p.Name, err)
			}
			if err := InsertRule(tx, &r); err != nil {
				return err
			}
			added++
		}
		return nil
	})
	rep.add("policies: %d in the export, %d added as layer-2 rules", len(ps), added)
	return err
}

// InsertRule stores a validated rule.
func InsertRule(tx *sql.Tx, r *rules.Rule) error {
	conds, _ := json.Marshal(r.Conditions)
	acts, _ := json.Marshal(r.Actions)
	now := store.Now()
	if r.Origin == "" {
		r.Origin = "you"
	}
	res, err := tx.Exec(`INSERT INTO rules (name, rationale, layer, conditions, actions, priority, enabled, origin, created_at, updated_at)
	        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, strings.TrimSpace(r.Name), strings.TrimSpace(r.Rationale), r.Layer,
		string(conds), string(acts), r.Priority, r.Enabled, r.Origin, now, now)
	if err != nil {
		return fmt.Errorf("rule %q: %w", r.Name, err)
	}
	r.ID, _ = res.LastInsertId()
	return store.Audit(tx, "add rule", r.Name, string(acts))
}
