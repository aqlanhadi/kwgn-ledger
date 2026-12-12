package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
	"github.com/aqlanhadi/kwgn-cli/integrations/tng"
)

var kl, _ = time.LoadLocation("Asia/Kuala_Lumpur")

type ewalletRow struct {
	Category  string `json:"category"`
	TxnAmount string `json:"txnAmount"` // sen, signed, as a string
	TxnDate   string `json:"txnDate"`
	TxnDesc   string `json:"txnDesc"`
	TxnID     string `json:"txnId"`
	TxnTitle  string `json:"txnTitle"`
	TxnType   string `json:"txnType"`
	WalletRef string `json:"walletRef"`
}

// ImportTNG appends the TnG eWallet history that `kwgn tng sync` keeps in dir
// (ewallet.json) to layer 1, as the account walletID.
//
// The feed prints no balance, so its statements are 'not_printed': one per
// calendar month, totals and balances NULL, and no check treats them as proven.
// The card and RFID histories are not ledgers here: every toll they list is
// also an eWallet row (PayDirect / RFID payments), so loading them would count
// the same ringgit twice.
func ImportTNG(ctx context.Context, db *store.DB, dir, walletID string) (*Report, error) {
	rep := &Report{}
	if walletID == "" {
		return rep, fmt.Errorf("the TnG wallet id is not set: pass --wallet-id once")
	}
	raw, err := tng.LoadRows(dir, tng.SourceEwallet)
	if err != nil {
		return rep, err
	}
	if len(raw) == 0 {
		return rep, fmt.Errorf("no eWallet rows in %s (run `kwgn tng sync` first)", dir)
	}
	h := sha256.New()
	for _, r := range raw {
		h.Write(r)
		h.Write([]byte{'\n'})
	}
	sha := hex.EncodeToString(h.Sum(nil))
	var seen int
	db.QueryRow(`SELECT count(*) FROM source_files WHERE sha256 = ?`, sha).Scan(&seen)
	if seen > 0 {
		rep.add(Outcome{File: "ewallet.json", Account: walletID, Status: "already", Detail: "no new eWallet rows since the last import"})
		return rep, nil
	}

	type parsed struct {
		r      ewalletRow
		at     time.Time
		amount int64
	}
	byMonth := map[string][]parsed{}
	for _, b := range raw {
		var r ewalletRow
		if err := json.Unmarshal(b, &r); err != nil {
			return rep, fmt.Errorf("an eWallet row does not parse: %w", err)
		}
		if r.WalletRef == "" {
			return rep, fmt.Errorf("an eWallet row has no walletRef: %s", string(b))
		}
		at, err := time.Parse(time.RFC3339, r.TxnDate)
		if err != nil {
			return rep, fmt.Errorf("eWallet row %s: date %q: %w", r.WalletRef, r.TxnDate, err)
		}
		amt, err := strconv.ParseInt(strings.TrimSpace(r.TxnAmount), 10, 64)
		if err != nil {
			return rep, fmt.Errorf("eWallet row %s: amount %q: %w", r.WalletRef, r.TxnAmount, err)
		}
		if amt == 0 {
			continue // moves nothing; nothing to account for
		}
		at = at.In(kl)
		month := at.Format("2006-01")
		byMonth[month] = append(byMonth[month], parsed{r: r, at: at, amount: amt})
	}

	err = db.Tx(ctx, func(tx *sql.Tx) error {
		var haveType string
		err := tx.QueryRow(`SELECT account_type FROM accounts WHERE account_number = ?`, walletID).Scan(&haveType)
		if err == sql.ErrNoRows {
			if _, err := tx.Exec(`INSERT INTO accounts (account_number, name, account_type, institution) VALUES (?, 'TNG EWALLET', 'ewallet', 'tng')`, walletID); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if haveType != "ewallet" {
			return fmt.Errorf("account %s is held as %s, not an e-wallet", walletID, haveType)
		}
		res, err := tx.Exec(`INSERT INTO source_files (sha256, name, path, kind, imported_at) VALUES (?, 'ewallet.json', ?, 'tng-sync', ?)`,
			sha, filepath.Join(dir, "ewallet.json"), store.Now())
		if err != nil {
			return err
		}
		fileID, _ := res.LastInsertId()

		months := make([]string, 0, len(byMonth))
		for m := range byMonth {
			months = append(months, m)
		}
		sort.Strings(months)
		for _, m := range months {
			first, _ := time.ParseInLocation("2006-01", m, kl)
			stmtDate := first.AddDate(0, 1, -1).Format("2006-01-02")
			var stmtID int64
			err := tx.QueryRow(`SELECT id FROM statements WHERE account_number = ? AND statement_date = ?`, walletID, stmtDate).Scan(&stmtID)
			if err == sql.ErrNoRows {
				res, err := tx.Exec(`INSERT INTO statements (account_number, statement_date, balance_basis, period_start, period_end, source_file_id)
				        VALUES (?, ?, 'not_printed', ?, ?, ?)`, walletID, stmtDate, first.Format("2006-01-02"), stmtDate, fileID)
				if err != nil {
					return err
				}
				stmtID, _ = res.LastInsertId()
			} else if err != nil {
				return err
			}
			var maxSeq int
			tx.QueryRow(`SELECT coalesce(max(sequence), 0) FROM ledger_rows WHERE statement_id = ?`, stmtID).Scan(&maxSeq)

			rows := byMonth[m]
			sort.SliceStable(rows, func(i, j int) bool {
				if !rows[i].at.Equal(rows[j].at) {
					return rows[i].at.Before(rows[j].at)
				}
				return rows[i].r.WalletRef < rows[j].r.WalletRef
			})
			added := 0
			for _, p := range rows {
				key := walletID + "|ref:" + p.r.WalletRef
				var exists int
				tx.QueryRow(`SELECT count(*) FROM ledger_rows WHERE key = ?`, key).Scan(&exists)
				if exists > 0 {
					continue // facts already held; the feed only ever adds
				}
				maxSeq++
				typ := "credit"
				if p.amount < 0 {
					typ = "debit"
				}
				lines := []string{p.r.TxnDesc, p.r.TxnTitle}
				descs, _ := json.Marshal(lines)
				op := p.r.TxnType
				if op == "" {
					op = "UNTYPED"
				}
				if _, err := tx.Exec(`INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount,
				        balance, descriptions, description, reference, op_code) VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?)`,
					key, stmtID, walletID, maxSeq, p.at.Format("2006-01-02"), typ, p.amount, string(descs),
					Normalize(lines), p.r.WalletRef, op); err != nil {
					return fmt.Errorf("eWallet row %s: %w", p.r.WalletRef, err)
				}
				added++
			}
			status := "already"
			if added > 0 {
				status = "added"
				tx.Exec(`INSERT INTO ledger_log (at, action, detail) VALUES (?, 'add tng rows', ?)`, store.Now(),
					fmt.Sprintf("%s %s: %d rows", walletID, m, added))
			}
			rep.add(Outcome{File: "ewallet.json", Account: walletID, Statement: stmtDate, Rows: added, Status: status,
				Detail: "no printed balance: rows only"})
		}
		return nil
	})
	if err != nil {
		return rep, err
	}
	if rep.Added > 0 {
		return rep, RecordFingerprint(ctx, db)
	}
	return rep, nil
}
