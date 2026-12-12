# CLAUDE.md

kwgn-ledger owns the three layers of every transaction (facts / what it did / yours) in one SQLite
file, with a Go server and an embedded React UI. Read `README.md` first, then `docs/DESIGN.md`.

## Layout

```
cmd/kwgn-ledger/     CLI: init, import, import-tng, import-pending, rebuild, check, serve, parity, legacy
internal/store/      schema.sql (all three layers, triggers, views), Open
internal/ledger/     layer 1: import via kwgn-cli's extractor + the TnG sync store; fingerprint
internal/derive/     layer 2: the engine (engine.go, tiers.go, text.go), rebuild
internal/rules/      the rule language (fields, ops, validation, matching)
internal/checks/     the accounting gate (port of accounting_check.py + layer-3 checks)
internal/legacy/     category seed; import of Postgres policies, web tags, iOS categories
internal/flow/       "Where it went" (the picture on Spending): the period as one picture (port of kwgn-ios FlowModel), with Conservation; books.go: balances at a month end, the books; waiting.go: the waiting rows' own picture, merged with it as violet bands
internal/cycles/     "How fast each pay goes": the ledger cut into pay cycles, payday to payday; all.go: the confirmed and waiting rows every pay figure starts from; spend.go: what a pay has spent (flow `expense` only), by category
internal/glance/     "This pay" on Today (the Overview) (now.go: `Now`, the one road from the database to it, the checks take it too): what you have (cash − owed on cards) day by day, a day's allowance, when it runs out, this pay against the last twelve; observed.go: the sidebar's "You have" / "You owe", the balances the bank last showed
internal/cashflow/   "Cash flow" on History (`/history`): the bank accounts' money in and out each month by kind, cash at each month's start and end
internal/bills/      Bills (`/bills`): layer 2's standing commitments grouped into bills (amount, day, months, slices left, late); ahead.go: the pay cycle, bills seen and expected until the next salary (the chips at the top); future.go: the months to come, each plan and loan stopping after its last payment
internal/provisional/ rows not on a statement yet read like statement rows (never saved): the violet figures
internal/pending/    rows not on a statement yet (Maybank2u captures): import, match, bridge to the balance shown
internal/parity/     row-by-row comparison with a classify.py export (dev only)
internal/web/        HTTP API + embedded UI (dist/ is built by `make ui`); checkcache.go: one checks run shared until the data or the day changes
web/                 React 19 + Vite + Tailwind 4 + shadcn/ui; web/DESIGN.md is the design system (the iOS app's)
```

## Rules for changing it

- **Never write layer 1 outside `internal/ledger`**, and never edit a fact to make a sum close.
  If a section 1-3 check fails, the import is wrong.
- **Layer 2 is a function of layer 1 + rules.** Change the engine, rebuild, then run
  `./kwgn-ledger check` and `./kwgn-ledger parity .local/parity/layer12.csv`. Every new
  difference from the reference must be explained in `docs/DESIGN.md` under *Divergences*, with
  the rows it moves; otherwise it is a regression.
- **A tier may only claim a row if it can say why** in its basis, in a form someone else can check.
  Unknown is a real answer.
- **Money is int64 sen.** No floats anywhere, including the UI (`web/src/format.ts`).
- **Every check is two independent roads to one number.** A new published figure gets a check
  that it partitions a figure already trusted.
- **The UI's look** follows `web/DESIGN.md`: the iOS app's fonts (Fraunces for headings and every amount, Borel for
  the wordmark), its palette, one colour per flow. Pages are built from `web/src/components/kit.tsx` and shadcn's
  primitives in `web/src/components/ui/`; no page-level CSS.
- **User-visible words** follow `docs/money-flow/04-UX.md §3` in the docs repo: plain words
  (Spent, Earned, Moved to your own, Paid down debt, Not yet explained). Code keeps the model's
  terms (`expense`, `internal`, `debt_service`).
- **Rows not on a statement yet are never layer 1** and never reach a confirmed figure or the identity. They live in
  `pending_rows` (append-only; the amount in another currency, where the site gives one, in `pending_foreign`, never a
  figure), their matches in `pending_matches` (rebuilt by `rebuild`), and only section 12
  of the checks reads them. `internal/provisional` reads the waiting ones like statement rows (the engine over the
  ledger plus them, nothing saved), and the screens draw that in violet beside the confirmed figures, never inside
  them; a check ties the violet figures to the waiting rows, and the bridge ties each account to the balance
  Maybank2u showed.
- After a schema change: views are dropped and recreated on every open; tables use
  `CREATE TABLE IF NOT EXISTS`, so a new column needs an explicit migration step in
  `store.Open`.

## Verify

```bash
go vet ./... && go test ./...        # engine, checks, rules, money
cd web && pnpm typecheck && pnpm build
./kwgn-ledger rebuild && ./kwgn-ledger check
```

`.local/` (gitignored) holds the dev database, the parity export and the legacy exports. It
contains full account numbers: never commit it.
