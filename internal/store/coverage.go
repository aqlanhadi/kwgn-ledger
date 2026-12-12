package store

import (
	"context"
	"time"
)

// ClosedAfter: an account whose newest statement is more than this much older than the newest of all is treated as
// closed. It will never get another statement, so it can't hold a month back (see StatementCoverage).
const ClosedAfter = 92 * 24 * time.Hour

// ClosedAccount is an account StatementCoverage set aside, with the date of its newest statement.
type ClosedAccount struct {
	Number string
	Name   string
	Last   string
}

// StatementCoverage is the date up to which every live account's printed statements go: the earliest of their newest
// statement dates ("" when no account has a printed statement), and the accounts it treated as closed. Touch 'n Go
// has no printed balance, so it is aside from the start. This is the one place the rule lives: the Overview reads
// the date, and the checks warn about the closed accounts so a forgotten import shows up.
func StatementCoverage(ctx context.Context, db *DB) (string, []ClosedAccount, error) {
	rs, err := db.QueryContext(ctx, `SELECT s.account_number, coalesce(a.name, s.account_number), max(s.statement_date)
	        FROM statements s LEFT JOIN accounts a ON a.account_number = s.account_number
	        WHERE s.balance_basis = 'printed' GROUP BY s.account_number ORDER BY s.account_number`)
	if err != nil {
		return "", nil, err
	}
	defer rs.Close()
	var all []ClosedAccount
	for rs.Next() {
		var c ClosedAccount
		if err := rs.Scan(&c.Number, &c.Name, &c.Last); err != nil {
			return "", nil, err
		}
		all = append(all, c)
	}
	if err := rs.Err(); err != nil {
		return "", nil, err
	}
	newest := ""
	for _, c := range all {
		if c.Last > newest {
			newest = c.Last
		}
	}
	nt, err := time.Parse("2006-01-02", newest)
	if err != nil {
		return "", nil, nil
	}
	to := newest
	var closed []ClosedAccount
	for _, c := range all {
		if t, err := time.Parse("2006-01-02", c.Last); err == nil && nt.Sub(t) > ClosedAfter {
			closed = append(closed, c)
		} else if c.Last < to {
			to = c.Last
		}
	}
	return to, closed, nil
}
