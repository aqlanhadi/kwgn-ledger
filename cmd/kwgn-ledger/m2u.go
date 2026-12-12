package main

import (
	"context"
	"fmt"

	"github.com/aqlanhadi/kwgn-ledger/internal/money"
	"github.com/aqlanhadi/kwgn-ledger/internal/pending"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

func printPendingImport(path string, rep *pending.ImportReport) {
	if rep.Already {
		if rep.Foreign > 0 {
			fmt.Printf("%s: already imported; %d amount(s) in another currency added\n", path, rep.Foreign)
		} else {
			fmt.Printf("%s: already imported\n", path)
		}
		return
	}
	fmt.Printf("%s\n", path)
	for _, a := range rep.Accounts {
		fmt.Printf("  %-28s %3d posted, %2d pending, %3d new\n", a.Name, a.Posted, a.Held, a.New)
	}
	if rep.Foreign > 0 {
		fmt.Printf("  %d amount(s) in another currency\n", rep.Foreign)
	}
	for _, s := range rep.Skipped {
		fmt.Printf("  %-28s not in the ledger (no statements imported); skipped\n", s)
	}
	for _, w := range rep.Warnings {
		fmt.Printf("  warning: %s\n", w)
	}
}

func printBridges(ctx context.Context, db *store.DB) error {
	brs, err := pending.Bridges(ctx, db)
	if err != nil {
		return err
	}
	fmt.Println("\nDoes it add up? (last statement + rows since = the balance Maybank showed)")
	for _, b := range brs {
		mark := map[string]string{"adds_up": "✓", "off": "✗", "statement_differs": "✗"}[b.State]
		if mark == "" {
			mark = "·"
		}
		fmt.Printf("  %s %-28s %s\n", mark, b.Name, b.Detail)
		if b.Held > 0 {
			fmt.Printf("    %-28s %d pending charge(s), %s, not in the balance yet\n", "", b.Held, money.Format(b.HeldSen))
		}
	}
	return nil
}
