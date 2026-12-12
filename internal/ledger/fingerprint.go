package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// Fingerprint hashes every column the issuer owns, row by row in key order.
// Layer 2 and 3 are excluded on purpose: they are meant to change.
func Fingerprint(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) (string, int, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.key, s.statement_date, s.balance_basis, s.starting_balance, s.ending_balance,
	        r.date, r.type, r.amount, r.balance, r.description, r.descriptions, r.reference, r.op_code
	    FROM ledger_rows r JOIN statements s ON s.id = r.statement_id ORDER BY r.key`)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()
	h := sha256.New()
	n := 0
	for rows.Next() {
		var key, sdate, basis, date, typ, desc, descs, ref, op string
		var start, end, bal sql.NullInt64
		var amt int64
		if err := rows.Scan(&key, &sdate, &basis, &start, &end, &date, &typ, &amt, &bal, &desc, &descs, &ref, &op); err != nil {
			return "", 0, err
		}
		fmt.Fprintf(h, "%s|%s|%s|%v|%v|%s|%s|%d|%v|%s|%s|%s|%s\n", key, sdate, basis, start, end, date, typ, amt, bal, desc, descs, ref, op)
		n++
	}
	return hex.EncodeToString(h.Sum(nil)), n, rows.Err()
}

// RecordFingerprint stores the current fingerprint. Only an import calls it.
func RecordFingerprint(ctx context.Context, db *store.DB) error {
	digest, n, err := Fingerprint(ctx, db)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO ledger_fingerprint (id, digest, rows, recorded_at) VALUES (1, ?, ?, ?)
	                  ON CONFLICT (id) DO UPDATE SET digest = excluded.digest, rows = excluded.rows,
	                  recorded_at = excluded.recorded_at`, digest, n, store.Now())
	return err
}
