// kwgn-ledger: one binary for the three layers.
//
//	kwgn-ledger init --owner "YOUR NAME" [--tng-wallet ID]
//	kwgn-ledger import <folder-or-file>...      layer 1 from statements (kwgn-cli extractors)
//	kwgn-ledger import-tng [--dir ~/kwgn-data/tng]  layer 1 from `kwgn tng sync`
//	kwgn-ledger import-pending <capture.json>... rows not on a statement yet, from saved Maybank2u
//	                                             captures (the extension sends them to `serve` itself)
//	kwgn-ledger rebuild                          layer 2 from layer 1 + rules
//	kwgn-ledger check [--json]                   the accounting gate
//	kwgn-ledger serve [--addr 127.0.0.1:8484]    the web app
//	kwgn-ledger parity <layer12.csv>             compare with a classify.py export (dev)
//	kwgn-ledger legacy <folder>                  bring old rules/tags in for review (dev)
//
// The database is --db, or $KWGN_LEDGER_DB, or ~/kwgn-data/kwgn-ledger.db.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aqlanhadi/kwgn-ledger/internal/checks"
	"github.com/aqlanhadi/kwgn-ledger/internal/derive"
	"github.com/aqlanhadi/kwgn-ledger/internal/ledger"
	"github.com/aqlanhadi/kwgn-ledger/internal/legacy"
	"github.com/aqlanhadi/kwgn-ledger/internal/parity"
	"github.com/aqlanhadi/kwgn-ledger/internal/pending"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
	"github.com/aqlanhadi/kwgn-ledger/internal/web"
)

func defaultDB() string {
	if p := os.Getenv("KWGN_LEDGER_DB"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "kwgn-data", "kwgn-ledger.db")
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "kwgn-ledger:", err)
	os.Exit(1)
}

func open(path string) *store.DB {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		die(err)
	}
	db, err := store.Open(path)
	if err != nil {
		die(err)
	}
	return db
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: kwgn-ledger init|import|import-tng|import-pending|rebuild|check|serve|parity|legacy [flags]")
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	dbPath := fs.String("db", defaultDB(), "SQLite database file")
	ctx := context.Background()

	switch cmd {
	case "init":
		owner := fs.String("owner", "", "the name(s) that mean you in a narration, comma-separated (e.g. \"ALI BIN ABU\")")
		wallet := fs.String("tng-wallet", "", "your TnG eWallet id")
		fs.Parse(args)
		db := open(*dbPath)
		if *owner != "" {
			var names []string
			for _, n := range strings.Split(*owner, ",") {
				if n = strings.ToUpper(strings.TrimSpace(n)); n != "" {
					names = append(names, n)
				}
			}
			b, _ := json.Marshal(names)
			must(db.SetSetting("owner_names", string(b)))
		}
		if *wallet != "" {
			must(db.SetSetting("tng_wallet_id", *wallet))
		}
		must(legacy.SeedCategories(ctx, db))
		fmt.Printf("database %s\nowner names %s\ntng wallet %s\n", db.Path, db.Setting("owner_names", "[]"), db.Setting("tng_wallet_id", "(not set)"))

	case "import":
		fs.Parse(args)
		if fs.NArg() == 0 {
			die(fmt.Errorf("import needs a folder or file"))
		}
		db := open(*dbPath)
		rep, err := ledger.ImportPaths(ctx, db, fs.Args())
		printImport(rep)
		if err != nil {
			die(err)
		}

	case "import-tng":
		home, _ := os.UserHomeDir()
		dir := fs.String("dir", filepath.Join(home, "kwgn-data", "tng"), "where `kwgn tng sync` keeps ewallet.json")
		fs.Parse(args)
		db := open(*dbPath)
		rep, err := ledger.ImportTNG(ctx, db, *dir, db.Setting("tng_wallet_id", ""))
		printImport(rep)
		if err != nil {
			die(err)
		}

	case "import-pending":
		fs.Parse(args)
		if fs.NArg() == 0 {
			die(fmt.Errorf("import-pending needs a capture file"))
		}
		db := open(*dbPath)
		for _, f := range fs.Args() {
			rep, err := pending.Import(ctx, db, f)
			if err != nil {
				die(err)
			}
			printPendingImport(f, rep)
		}
		must(printBridges(ctx, db))

	case "rebuild":
		fs.Parse(args)
		db := open(*dbPath)
		sum, err := derive.Rebuild(ctx, db)
		if err != nil {
			die(err)
		}
		b, _ := json.MarshalIndent(sum, "", "  ")
		fmt.Println(string(b))

	case "check":
		asJSON := fs.Bool("json", false, "print the result as JSON")
		fs.Parse(args)
		db := open(*dbPath)
		res, err := checks.Run(ctx, db)
		if err != nil {
			die(err)
		}
		if *asJSON {
			b, _ := json.MarshalIndent(res, "", " ")
			fmt.Println(string(b))
		} else {
			res.Print(os.Stdout)
		}
		if res.Failed > 0 {
			os.Exit(1)
		}

	case "parity":
		max := fs.Int("max", 15, "examples per difference")
		maybankOnly := fs.Bool("maybank-only", true, "compare only the accounts the reference holds")
		fs.Parse(args)
		if fs.NArg() != 1 {
			die(fmt.Errorf("parity needs the layer12.csv path"))
		}
		db := open(*dbPath)
		var only map[string]bool
		if *maybankOnly {
			only = map[string]bool{}
			rs, err := db.Query(`SELECT account_number FROM accounts WHERE institution = 'maybank'`)
			if err != nil {
				die(err)
			}
			for rs.Next() {
				var a string
				rs.Scan(&a)
				only[a] = true
			}
			rs.Close()
		}
		rep, err := parity.Compare(ctx, db, fs.Arg(0), only)
		if err != nil {
			die(err)
		}
		if !rep.Print(os.Stdout, *max) {
			os.Exit(1)
		}

	case "legacy":
		fs.Parse(args)
		if fs.NArg() != 1 {
			die(fmt.Errorf("legacy needs the export folder"))
		}
		db := open(*dbPath)
		rep, err := legacy.Import(ctx, db, fs.Arg(0))
		if err != nil {
			die(err)
		}
		rep.Print(os.Stdout)

	case "serve":
		addr := fs.String("addr", envOr("KWGN_LEDGER_ADDR", "127.0.0.1:8484"), "listen address")
		fs.Parse(args)
		db := open(*dbPath)
		srv := web.New(db, web.Options{Password: os.Getenv("KWGN_LEDGER_PASSWORD")})
		fmt.Printf("kwgn-ledger on http://%s  (db %s)\n", *addr, db.Path)
		die(srv.ListenAndServe(*addr))

	default:
		die(fmt.Errorf("unknown command %q", cmd))
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func must(err error) {
	if err != nil {
		die(err)
	}
}

func printImport(rep *ledger.Report) {
	if rep == nil {
		return
	}
	for _, o := range rep.Outcomes {
		if o.Status == "added" || o.Status == "refused" || o.Status == "failed" {
			fmt.Printf("%-8s %-40s %-18s %-10s %4d  %s\n", o.Status, o.File, o.Account, o.Statement, o.Rows, o.Detail)
		}
	}
	fmt.Printf("\n%d statements added (%d rows), %d already held, %d refused, %d files unreadable\n",
		rep.Added, rep.RowsAdded, rep.Already, rep.Refused, rep.Failed)
}
