// Package ledger writes layer 1: the facts, exactly as the issuer printed them,
// read through kwgn-cli's extractors. It is the only writer of layer 1, and it
// only ever appends.
package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/money"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
	"github.com/aqlanhadi/kwgn-cli/extractor"
	"github.com/aqlanhadi/kwgn-cli/extractor/common"
)

// Outcome of one statement in an import.
type Outcome struct {
	File      string `json:"file"`
	Account   string `json:"account,omitempty"`
	Statement string `json:"statement,omitempty"`
	Rows      int    `json:"rows"`
	Status    string `json:"status"` // added | already | refused | failed
	Detail    string `json:"detail,omitempty"`
}

// Report of one import run.
type Report struct {
	Outcomes  []Outcome `json:"outcomes"`
	Added     int       `json:"added"`
	Already   int       `json:"already"`
	Refused   int       `json:"refused"`
	Failed    int       `json:"failed"`
	RowsAdded int       `json:"rows_added"`
}

func (r *Report) add(o Outcome) {
	r.Outcomes = append(r.Outcomes, o)
	switch o.Status {
	case "added":
		r.Added++
		r.RowsAdded += o.Rows
	case "already":
		r.Already++
	case "refused":
		r.Refused++
	case "failed":
		r.Failed++
	}
}

// ImportPaths imports every PDF/CSV directly inside each directory, or each file.
func ImportPaths(ctx context.Context, db *store.DB, paths []string) (*Report, error) {
	rep := &Report{}
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return rep, err
		}
		files := []string{p}
		if info.IsDir() {
			files = nil
			entries, err := os.ReadDir(p)
			if err != nil {
				return rep, err
			}
			for _, e := range entries {
				ext := strings.ToLower(filepath.Ext(e.Name()))
				if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && (ext == ".pdf" || ext == ".csv") {
					files = append(files, filepath.Join(p, e.Name()))
				}
			}
			sort.Strings(files)
		}
		for _, f := range files {
			if err := importFile(ctx, db, f, rep); err != nil {
				return rep, err
			}
		}
	}
	if rep.Added > 0 {
		if err := RecordFingerprint(ctx, db); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func importFile(ctx context.Context, db *store.DB, path string, rep *Report) error {
	name := filepath.Base(path)
	sha, err := fileSHA(path)
	if err != nil {
		return err
	}
	var seen int
	db.QueryRow(`SELECT count(*) FROM source_files WHERE sha256 = ?`, sha).Scan(&seen)
	if seen > 0 {
		rep.add(Outcome{File: name, Status: "already", Detail: "file already imported"})
		return nil
	}
	statements, err := extractor.ExtractFile(path)
	if err != nil {
		rep.add(Outcome{File: name, Status: "failed", Detail: err.Error()})
		return nil
	}
	kind := "pdf"
	if strings.EqualFold(filepath.Ext(path), ".csv") {
		kind = "csv"
	}
	return db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO source_files (sha256, name, path, kind, imported_at) VALUES (?, ?, ?, ?, ?)`,
			sha, name, path, kind, store.Now())
		if err != nil {
			return err
		}
		fileID, _ := res.LastInsertId()
		for _, st := range statements {
			o := importStatement(tx, fileID, name, st)
			rep.add(o)
		}
		return nil
	})
}

// Normalize is how a narration becomes `description`: lines joined, whitespace
// collapsed, upper case. Kept identical to the Postgres import it replaces.
func Normalize(lines []string) string {
	return strings.ToUpper(strings.TrimSpace(spaces.ReplaceAllString(strings.Join(lines, " "), " ")))
}

var spaces = regexp.MustCompile(`\s+`)

type rowFact struct {
	seq                    int
	date, typ, desc, descs string
	ref                    string
	amount                 int64
	balance                sql.NullInt64
}

func importStatement(tx *sql.Tx, fileID int64, file string, st common.Statement) Outcome {
	acct := st.Account.AccountNumber
	o := Outcome{File: file, Account: acct}
	refuse := func(why string) Outcome { o.Status, o.Detail = "refused", why; return o }

	if acct == "" {
		return refuse("the statement names no account number")
	}
	if st.StatementDate == nil || st.StatementDate.IsZero() {
		return refuse("the statement has no statement date")
	}
	o.Statement = st.StatementDate.Format("2006-01-02")
	accType := st.Account.AccountType
	if accType != "cash" && accType != "credit_card" {
		return refuse(fmt.Sprintf("account type %q is not one this ledger reads from a statement", accType))
	}
	if st.Account.Institution == "" {
		return refuse("the extractor did not say which institution issued it")
	}
	if st.BalanceBasis != "printed" {
		return refuse(fmt.Sprintf("balance basis %q: only statements with printed balances are imported from documents", st.BalanceBasis))
	}

	// The account: new, or the same as we already hold.
	var haveType, haveInst string
	err := tx.QueryRow(`SELECT account_type, institution FROM accounts WHERE account_number = ?`, acct).Scan(&haveType, &haveInst)
	switch {
	case err == sql.ErrNoRows:
		if _, err := tx.Exec(`INSERT INTO accounts (account_number, name, account_type, institution) VALUES (?, ?, ?, ?)`,
			acct, st.Account.AccountName, accType, st.Account.Institution); err != nil {
			return refuse(err.Error())
		}
	case err != nil:
		return refuse(err.Error())
	case haveType != accType || haveInst != st.Account.Institution:
		return refuse(fmt.Sprintf("account %s is held as %s/%s but this statement says %s/%s",
			acct, haveType, haveInst, accType, st.Account.Institution))
	}

	// Convert every figure to sen up front; a figure that is not whole sen is refused.
	var start, end, calc, debit, credit, nett int64
	var cerr error
	if start, cerr = money.FromDecimal(st.StartingBalance); cerr != nil {
		return refuse("starting balance: " + cerr.Error())
	}
	if end, cerr = money.FromDecimal(st.EndingBalance); cerr != nil {
		return refuse("ending balance: " + cerr.Error())
	}
	if calc, cerr = money.FromDecimal(st.CalculatedEndingBalance); cerr != nil {
		return refuse("calculated ending balance: " + cerr.Error())
	}
	if debit, cerr = money.FromDecimal(st.TotalDebit); cerr != nil {
		return refuse("total debit: " + cerr.Error())
	}
	if credit, cerr = money.FromDecimal(st.TotalCredit); cerr != nil {
		return refuse("total credit: " + cerr.Error())
	}
	if nett, cerr = money.FromDecimal(st.Nett); cerr != nil {
		return refuse("nett: " + cerr.Error())
	}

	rows := make([]rowFact, 0, len(st.Transactions))
	for _, t := range st.Transactions {
		amt, err := money.FromDecimal(t.Amount)
		if err != nil {
			return refuse(fmt.Sprintf("row %d amount: %v", t.Sequence, err))
		}
		bal, err := money.FromDecimal(t.Balance)
		if err != nil {
			return refuse(fmt.Sprintf("row %d balance: %v", t.Sequence, err))
		}
		if t.Type != "debit" && t.Type != "credit" {
			return refuse(fmt.Sprintf("row %d has type %q", t.Sequence, t.Type))
		}
		descs, _ := json.Marshal(t.Descriptions)
		rows = append(rows, rowFact{seq: t.Sequence, date: t.Date.Format("2006-01-02"), typ: t.Type,
			amount: amt, balance: sql.NullInt64{Int64: bal, Valid: true},
			desc: Normalize(t.Descriptions), descs: string(descs), ref: t.Reference})
	}
	o.Rows = len(rows)

	// Already held? Identical is a no-op; different is refused, never merged.
	var stmtID int64
	err = tx.QueryRow(`SELECT id FROM statements WHERE account_number = ? AND statement_date = ?`, acct, o.Statement).Scan(&stmtID)
	if err == nil {
		if same, why := sameRows(tx, stmtID, rows); !same {
			return refuse("a different version of this statement is already in the ledger: " + why)
		}
		o.Status, o.Detail = "already", "statement already in the ledger"
		return o
	} else if err != sql.ErrNoRows {
		return refuse(err.Error())
	}

	var pstart, pend any
	if !st.TransactionStartDate.IsZero() {
		pstart = st.TransactionStartDate.Format("2006-01-02")
	}
	if !st.TransactionEndDate.IsZero() {
		pend = st.TransactionEndDate.Format("2006-01-02")
	}
	res, err := tx.Exec(`INSERT INTO statements (account_number, statement_date, balance_basis, starting_balance,
	        ending_balance, calculated_ending_balance, total_debit, total_credit, nett, period_start, period_end, source_file_id)
	        VALUES (?, ?, 'printed', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		acct, o.Statement, start, end, calc, debit, credit, nett, pstart, pend, fileID)
	if err != nil {
		return refuse(err.Error())
	}
	stmtID, _ = res.LastInsertId()
	for _, r := range rows {
		key := fmt.Sprintf("%s|%s|%d", acct, o.Statement, r.seq)
		if _, err := tx.Exec(`INSERT INTO ledger_rows (key, statement_id, account_number, sequence, date, type, amount,
		        balance, descriptions, description, reference) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			key, stmtID, acct, r.seq, r.date, r.typ, r.amount, r.balance, r.descs, r.desc, r.ref); err != nil {
			return refuse(fmt.Sprintf("row %d: %v", r.seq, err))
		}
	}
	tx.Exec(`INSERT INTO ledger_log (at, action, detail) VALUES (?, 'add statement', ?)`, store.Now(),
		fmt.Sprintf("%s %s: %d rows from %s", acct, o.Statement, len(rows), file))
	o.Status = "added"
	return o
}

func sameRows(tx *sql.Tx, stmtID int64, rows []rowFact) (bool, string) {
	q, err := tx.Query(`SELECT sequence, date, type, amount, balance, description FROM ledger_rows
	                    WHERE statement_id = ? ORDER BY sequence`, stmtID)
	if err != nil {
		return false, err.Error()
	}
	defer q.Close()
	have := map[int]rowFact{}
	for q.Next() {
		var r rowFact
		q.Scan(&r.seq, &r.date, &r.typ, &r.amount, &r.balance, &r.desc)
		have[r.seq] = r
	}
	if len(have) != len(rows) {
		return false, fmt.Sprintf("%d rows held, %d in the document", len(have), len(rows))
	}
	for _, r := range rows {
		h, ok := have[r.seq]
		if !ok || h.date != r.date || h.typ != r.typ || h.amount != r.amount || h.balance != r.balance || h.desc != r.desc {
			return false, fmt.Sprintf("row %d differs", r.seq)
		}
	}
	return true, ""
}
