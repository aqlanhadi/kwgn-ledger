# kwgn-ledger

One app for the three layers of every transaction, kept visibly apart:

| layer | what | written by | edited? |
|---|---|---|---|
| **1 · facts** | what the bank printed: date, amount, balance, narration | `import` (kwgn-cli's extractors) | never; the database refuses it |
| **2 · what it did** | spent / earned / moved to your own / paid down debt / not yet explained, *how* that was decided, the other side, standing bills | `rebuild`, from layer 1 + your rules | never by hand; dropped and rebuilt (0.15 s) |
| **3 · yours** | payee names ("Spotify"), categories, labels, row decisions, rules | you, in the web app | freely; keyed on the bank's own row key, so it survives any reimport |

Everything lives in one SQLite file. The only dependency is
[kwgn-cli](https://github.com/aqlanhadi/kwgn-cli) (`github.com/aqlanhadi/kwgn-cli`), imported as a Go module at the
version `go.mod` pins. To change both at once, put a `go.work` in the folder holding the two checkouts
(`go work init ./kwgn-cli ./kwgn-ledger`): builds there use your local kwgn-cli. `GOWORK=off` builds the pinned one.

## Run it

```bash
make ui build                     # web UI (pnpm) + Go binary with the UI embedded
./kwgn-ledger init --owner "YOUR NAME AS PRINTED" --tng-wallet <your TnG wallet id>
./kwgn-ledger import "$HOME/Library/Mobile Documents/com~apple~CloudDocs/Documents/Consolidated Statements"
./kwgn-ledger import-tng          # after `kwgn tng sync`
./kwgn-ledger rebuild
./kwgn-ledger check               # the accounting gate; exits non-zero on a failure
./kwgn-ledger serve               # http://127.0.0.1:8484
```

The database is `~/kwgn-data/kwgn-ledger.db` unless `--db` or `KWGN_LEDGER_DB` says otherwise.
`serve` refuses to listen beyond this machine without `KWGN_LEDGER_PASSWORD`.

A new statement month: drop the PDFs in the folder (or on the Import page), import, and the
app rebuilds layer 2 and you run the checks. Nothing else.

## The screens

- **Today** (`/`, the Overview): one story on one clock, this pay (named in the header: "This pay: 26 Nov to 26 Dec"). Where you
  stand now (what you have, what you owe, as the bank last showed it), how this pay is going (the goal, what you can
  spend a day, what it has spent so far against the last pay, the working behind a disclosure), where it went
  (this pay's spending by category), what's coming (the bills expected before payday, and the next change in what
  you pay each month) and what needs you (the Review lists with something in them). Rows only Maybank2u has are a
  violet line under each headline. It tells; the proof is on How we know.
- **History** (`/history`): whole months, the calendar's clock. The last whole month against the one before, what
  still waits for a statement, month by month, cash flow, every month in a table.
- **Rows** (`/rows`): every row, in two views of the same rows (`view=list|table`; search, account, what it did,
  category and dates carry across the toggle, and a line says which filters the other view lacks). The **list**
  shows every row in three bands: open a row to see all three layers and why each derived value was given; name its
  payee, file it, label it, or decide what the money did. The **table** is the Spreadsheet, below. With no filter,
  a line under the net says what it counts and how it differs from the change your statements say (Touch 'n Go
  prints no balance, so its rows are counted but not proven); a check ties that difference to those rows.
  `/ledger` and `/sheet` redirect here (`web/src/redirects.ts`, tested).
- **Spending** (`/spending`, was Where it went): the picture of the months you pick, then what each category took in
  them, then the cards and the books. `/flow` and `/categories?month=|year=` redirect here.
- **Bills**: what you pay every month (subscriptions, card instalment plans, loans, rent), found by layer 2:
  each with its usual amount and day, a year of months (paid, not seen, not on a statement yet), price changes,
  and for plans and loans how many payments are left (a card plan's count is printed by the bank). A bill whose
  due day has passed on a statement that covers it shows as not seen. Its rows carry a repeat tag in Rows,
  which filters by it. A check ties every bill's total to its rows. At the top, the pay
  cycle as a row of chips: what the bills took since the last salary, then each day with bills from today to the
  next salary (a guess: the earliest day of the month of the last six), each running bill at its usual day and
  latest amount, split into from your accounts and on your cards; tap a chip for its bills. Below the totals, the months to come
  as stacked bars (loans, plans, rent, subscriptions), as many as the screen fits: each plan and loan stops after its
  last payment, the rest go on at today's amounts, with a list of when each one ends. Both are forecasts, never
  figures from a statement.
- **Table** (on Rows; was the Spreadsheet): every row in one grid, like Excel or Airtable. Filter by account, what the money did,
  category, months or amount (each choice shows how many rows it leaves); drag across cells, Shift-click,
  ⌘/Ctrl-click or click a column's name, and the bar at the bottom gives the count, sum, average, min and max of
  what you picked, to the sen. ⌘C copies the selection for Excel; Enter opens the row. Columns can be shown,
  hidden, resized and sorted, and the layout is kept in your browser.
- **Payees**: name a payee once, give it a usual category; every past and future row follows.
  Several spellings of one shop can share a name.
- **Categories**: make your tree yours: add, rename, delete; each category shows how many rows are filed in it. What each took in a period is on Spending.
- **Rules**: flat conditions, no regex, no "or"; a required reason; a live preview of exactly
  which rows a rule would change before you save it.
- **Review**: unexplained money, uncategorised spending, unnamed payees, and your older apps'
  tags that disagreed with the ledger.
- **Violet**: anything Maybank2u listed that no statement holds yet, read the same way as statement rows and
  drawn in violet (striped in charts) beside the confirmed figures, never inside them: this month so far on the
  Overview, the month chart and table, striped bands in the Where it went picture and a block under it, the top of
  the Rows list, rows in the Rows table, and payments on Bills. A check ties the violet figures to the waiting rows,
  another the picture's violet bands to them, and each account's last statement + its waiting rows = the balance
  Maybank2u showed.
- **Not on a statement yet**: what Maybank2u listed since your last statements, kept apart, matched to the
  statement rows when they arrive, and "does it add up?" per account (last statement + rows since = the
  balance Maybank2u showed).
- **Where it went** (the picture on Spending): a month (or several) as one picture: what came in, which accounts it passed
  through, where it ended up. A port of the iOS app's month flow (S17 / D35): every band is a sum of
  rows, and a check proves every month's picture ties to that month. What Maybank2u lists that no statement
  holds yet is its own picture, checked the same way and drawn beside it as violet striped bands ("+ RM x" in
  violet beside a node's figure); the figures, cards and books under it stay the statements'. Under it, the books: each
  account's bank balance at the start and end against its money in and out (Rows shows the
  same line for one account in one month), the picture as debit and credit, and what you owe on
  your cards at the end.
- **How fast each pay goes** (on Spending): one line per pay, from the day the salary landed to the
  next payday, so a salary on the 23rd and one on the 29th both start at day 0. The line is the salary less
  what was spent and paid on bills and debt, plus any other money in; moving money between your own accounts
  doesn't count, and card spending counts on the day of the charge. The middle half of your recent pays is
  shaded, with how many ran out before the next pay and on which day. A check ties the pays to the rows from
  the first payday on.
- **How we know** (`/checks`): the proof on one page: the verdict, the road from statement to clean figure (the
  funnel), the identity (do the five readings add up to what the statements say changed?), how sure each row is,
  and every check (90 on the hub; each two independent roads to the same number) by section. The line at the top
  of every page says in words whether it adds up and opens this page.
- **Import**: drop PDFs, bring in the TnG sync, see every account and the change history.

## Between statements: Maybank2u

The kwgn extension (`../kwgn-cli/integrations/m2u/extension`, loaded unpacked in `chrome://extensions`)
reads Maybank2u in your own Chrome. It does nothing on the login page; once you are in, it copies the
balance and history responses the pages already load (never the session) and, when you press *Send to
kwgn-ledger*, posts them to `serve` on this Mac. The capture is kept as `~/kwgn-data/m2u/m2u-<time>.json`
and imported into tables of their own (`pending_rows`), never into layer 1 and never into a figure. Every
rebuild matches them again: posted rows to the statement rows that later hold them (same account, type and
amount within 3 days; refused when two fit equally), card authorisations to the charges they became. The
popup says, while you browse, how far back each account's history must be opened (to the day after its
last statement). A saved capture can be imported again with `./kwgn-ledger import-pending <file>`: nothing is
added twice, but the amounts in another currency an older build couldn't keep are filled in (S$, IDR, US$ on
cards; the deposit side's `*IDR 150000.00` narrations), and the pages show them under the RM amount.

A Chrome started by a program cannot do this: Maybank2u's login stalls in any Chrome launched with a
DevTools port, even with nothing attached.

## Layer 2 in one paragraph

A confidence ladder, strongest first; a later tier never overwrites an earlier one:
**manual** (you, on that row) → **structural** (a card debit is a purchase) → **paired** (both legs
seen, mutually nearest, refused when ambiguous) → **counterparty** (the bank's own template names
you, a pocket, gold, an ATM; or an operation code proves a merchant or a refund) → **recurring**
(salary by cadence) → **rule** (your layer-2 rules, only on rows still unknown) → **unknown**, which
is a real answer. Last, a credit the bank marks as a reversal (`… A/C REV`) takes the reading of the
payment it returns, so a failed or duplicated payment and its return cancel. Direction words, rail prefixes and tags are deliberately not evidence. See
`internal/derive/engine.go`.

## The rules that keep the numbers true

- Layer 1 is append-only (SQLite triggers). A statement already held is skipped; a different
  version of it is refused, never merged.
- Money is integer sen end to end.
- A rule can never overrule a fact. A layer-2 rule that says money moved to something you own
  must say where it went.
- A payee's or rule's category is a default: it applies only to rows that did what the category
  is for. A category you set on a row that contradicts layer 2 is flagged and kept out of totals.
- An old tag may name a category; it may never decide what money did.

## Proving the port

Layer 2 began as a row-by-row port of `kwgn-accounting-poc/classify.py`. `parity` compares this
database with an export of a Postgres ledger that `kwgn import` + `classify.py --apply` built from
the same statements (the export query is in `docs/DESIGN.md`):

```bash
./kwgn-ledger parity .local/parity/layer12.csv
```

As ported, all 5,171 rows were identical on every layer-1 and layer-2 field. The deliberate
improvements since then are listed in `docs/DESIGN.md` under *Divergences from classify.py*.

## Develop

```bash
make test        # go vet, go test, tsc
make dev         # Vite on :5173 proxying /api to a running `make serve` (KWGN_API=http://… to point it elsewhere)
```

The UI is React 19, Tailwind 4 and shadcn/ui, in the iOS app's design language: `web/DESIGN.md` says which piece
to use for what. The fonts (Fraunces, Borel; both SIL Open Font License) are subset copies of the iOS app's, in
`web/src/assets/fonts/`.

## On hub.local (the main copy since 2026-11-25)

The ledger you use lives on the Pi: `https://your-hub.your-tailnet.ts.net`, reachable only through your
Tailscale network. It runs as the systemd service `kwgn-ledger` (`/etc/systemd/system/kwgn-ledger.service`,
user `pi`) from `~/kwgn-ledger/kwgn-ledger`, listening on `127.0.0.1:8091` only (Tailscale serve
`svc:kwgn` proxies to it), so it needs no password. Data: `~/kwgn-data/` on the hub (the database,
`m2u/` captures, `tng/`). New statements go in through its Import page; the extension sends there.

To ship a new build:

```bash
make linux-arm64
rsync -a -e "ssh -4" dist/kwgn-ledger-linux-arm64 hub.local:kwgn-ledger/kwgn-ledger.new
ssh -4 hub.local 'mv ~/kwgn-ledger/kwgn-ledger.new ~/kwgn-ledger/kwgn-ledger && sudo systemctl restart kwgn-ledger'
ssh -4 hub.local '~/kwgn-ledger/kwgn-ledger check'
```

`ssh -4`: hub.local also resolves to an IPv6 address the Mac has no route to. The Docker image
(`make docker`) is the alternative for a host where it must listen beyond loopback, with
`KWGN_LEDGER_PASSWORD` set.
