package derive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/ledger"
	"github.com/aqlanhadi/kwgn-ledger/internal/pending"
	"github.com/aqlanhadi/kwgn-ledger/internal/rules"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// LoadRows reads layer 1 for the engine.
func LoadRows(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) ([]*Row, error) {
	rs, err := q.QueryContext(ctx, `SELECT key, account_number, account_type, date, type, amount, description, descriptions, op_code
	                               FROM rows_v ORDER BY date, account_number, sequence`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []*Row
	for rs.Next() {
		r := &Row{}
		var descs string
		if err := rs.Scan(&r.Key, &r.Account, &r.AccountType, &r.Date, &r.Type, &r.Amount, &r.Desc, &descs, &r.OpCode); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(descs), &r.Descs); err != nil {
			return nil, fmt.Errorf("row %s: descriptions: %w", r.Key, err)
		}
		r.Day, err = time.Parse("2006-01-02", r.Date)
		if err != nil {
			return nil, fmt.Errorf("row %s: date: %w", r.Key, err)
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

// LoadRules reads enabled rules (all layers) in priority order.
func LoadRules(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, includeDisabled bool) ([]rules.Rule, error) {
	where := "WHERE enabled = 1"
	if includeDisabled {
		where = ""
	}
	rs, err := q.QueryContext(ctx, `SELECT id, name, rationale, layer, conditions, actions, priority, enabled, origin,
	                               created_at, updated_at FROM rules `+where+` ORDER BY priority, name`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []rules.Rule
	for rs.Next() {
		var r rules.Rule
		var conds, acts string
		if err := rs.Scan(&r.ID, &r.Name, &r.Rationale, &r.Layer, &conds, &acts, &r.Priority, &r.Enabled, &r.Origin,
			&r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(conds), &r.Conditions); err != nil {
			return nil, fmt.Errorf("rule %q conditions: %w", r.Name, err)
		}
		if err := json.Unmarshal([]byte(acts), &r.Actions); err != nil {
			return nil, fmt.Errorf("rule %q actions: %w", r.Name, err)
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

// LoadOverrides reads the row decisions that still apply (made against the
// row as it reads now).
func LoadOverrides(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) (map[string]Override, error) {
	rs, err := q.QueryContext(ctx, `SELECT o.key, coalesce(o.flow_type, ''), coalesce(o.destination, ''), coalesce(o.note, '')
	        FROM row_overrides o JOIN ledger_rows r ON r.key = o.key
	        AND r.amount = o.made_against_amount AND r.description = o.made_against_description`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := map[string]Override{}
	for rs.Next() {
		var k string
		var o Override
		if err := rs.Scan(&k, &o.Flow, &o.Destination, &o.Note); err != nil {
			return nil, err
		}
		out[k] = o
	}
	return out, rs.Err()
}

// OwnerNames reads the names that mean "you" in a narration.
func OwnerNames(db *store.DB) []string {
	var names []string
	json.Unmarshal([]byte(db.Setting("owner_names", "[]")), &names)
	return names
}

// RunSummary is what a rebuild reports.
type RunSummary struct {
	RunID   int64                 `json:"run_id"`
	Stats   Stats                 `json:"stats"`
	Pending *pending.MatchSummary `json:"pending,omitempty"`
}

// Rebuild drops layer 2 (and the layer-3 auto assignments) and recomputes it
// in one transaction.
func Rebuild(ctx context.Context, db *store.DB) (*RunSummary, error) {
	started := store.Now()
	rows, err := LoadRows(ctx, db)
	if err != nil {
		return nil, err
	}
	rls, err := LoadRules(ctx, db, false)
	if err != nil {
		return nil, err
	}
	ov, err := LoadOverrides(ctx, db)
	if err != nil {
		return nil, err
	}
	res := Run(Input{Rows: rows, Rules: rls, Overrides: ov, OwnerNames: OwnerNames(db)})

	rh := hashRules(rls)
	digest, _, err := ledger.Fingerprint(ctx, db)
	if err != nil {
		return nil, err
	}
	sum := &RunSummary{Stats: res.Stats}
	err = db.Tx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{`DELETE FROM auto_labels`, `DELETE FROM auto_assign`, `DELETE FROM derived`} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		ins, err := tx.Prepare(`INSERT INTO derived (key, flow_type, flow_source, flow_basis, counterparty, counterpart_key,
		        rule_id, commitment, commitment_basis, payee_key, rail, memo) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer ins.Close()
		for _, r := range res.Rows {
			c := res.Claims[r.Key]
			flow, src := "unknown", "unknown"
			var basis, cp, cpk, commit, cbasis any
			var ruleID any
			if c != nil {
				if c.Source != "unknown" {
					flow, src, basis = c.Flow, c.Source, c.Basis
					if c.Counterparty != "" {
						cp = c.Counterparty
					}
					if c.CounterpartKey != "" {
						cpk = c.CounterpartKey
					}
					if c.RuleID != 0 {
						ruleID = c.RuleID
					}
				}
				if c.Commitment != "" {
					commit, cbasis = c.Commitment, c.CommitmentBasis
				}
			}
			if _, err := ins.Exec(r.Key, flow, src, basis, cp, cpk, ruleID, commit, cbasis, r.payee, r.rail, r.memo); err != nil {
				return fmt.Errorf("row %s: %w", r.Key, err)
			}
		}
		insA, err := tx.Prepare(`INSERT INTO auto_assign (key, category_id, category_rule_id, display_name, name_rule_id) VALUES (?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer insA.Close()
		insL, err := tx.Prepare(`INSERT INTO auto_labels (key, label, rule_id) VALUES (?, ?, ?)`)
		if err != nil {
			return err
		}
		defer insL.Close()
		for k, a := range res.Auto {
			var cat, catRule, name, nameRule any
			if a.CategoryID != 0 {
				cat, catRule = a.CategoryID, a.CategoryRule
			}
			if a.Name != "" {
				name, nameRule = a.Name, a.NameRule
			}
			if cat != nil || name != nil {
				if _, err := insA.Exec(k, cat, catRule, name, nameRule); err != nil {
					return err
				}
			}
			for l, rid := range a.Labels {
				if _, err := insL.Exec(k, l, rid); err != nil {
					return err
				}
			}
		}
		statsJSON, _ := json.Marshal(res.Stats)
		r, err := tx.Exec(`INSERT INTO derive_runs (started_at, finished_at, engine_version, rules_hash, ledger_digest, summary)
		        VALUES (?, ?, ?, ?, ?, ?)`, started, store.Now(), Version, rh, digest, string(statsJSON))
		if err != nil {
			return err
		}
		sum.RunID, _ = r.LastInsertId()
		return nil
	})
	if err != nil {
		return sum, err
	}
	// Rows not on a statement yet are matched against the statements as they
	// now stand; a new statement takes over the rows it holds.
	if sum.Pending, err = pending.Match(ctx, db); err != nil {
		return sum, fmt.Errorf("match rows not on a statement yet: %w", err)
	}
	return sum, nil
}

func hashRules(rls []rules.Rule) string {
	b, _ := json.Marshal(rls)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// RulesHash is the hash a rebuild would record for the rules as they are now.
func RulesHash(ctx context.Context, db *store.DB) (string, error) {
	rls, err := LoadRules(ctx, db, false)
	if err != nil {
		return "", err
	}
	return hashRules(rls), nil
}
