package web

import (
	"context"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// A month's figures are complete when every live account with a printed balance has a statement ending on or after
// the month's last day. Which accounts are live, and the date they reach, is store.StatementCoverage (the checks warn
// about the accounts it sets aside). The Overview's JSON carries the answer (monthRow.Complete, statements_to) and
// the browser only reads it.
func statementsCoveredTo(ctx context.Context, db *store.DB) (string, error) {
	to, _, err := store.StatementCoverage(ctx, db)
	return to, err
}

// monthComplete: the statements reach the month's last day.
func monthComplete(coveredTo, month string) bool {
	t, err := time.Parse("2006-01", month)
	if err != nil || coveredTo == "" {
		return false
	}
	return coveredTo >= t.AddDate(0, 1, -1).Format("2006-01-02")
}
