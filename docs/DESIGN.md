# kwgn-ledger — design brief

Status: **V1 built** (2026-11-24). This brief was signed off before building; what changed along the way is at the end.

## The goal, in one paragraph

One app that owns the three layers of every transaction and keeps them visibly
apart: **what the bank printed** (fact), **what the ledger proves or suggests it
did** (derived, rebuildable, always with a reason), and **what you decided**
(names, categories, tags, overrides — survives any reimport or rebuild). Its only
dependency is kwgn-cli's extractors. It replaces kwgn-ui, kwgn-accounting-poc and
kwgn-charts, and leaves a clean kwgn-cli behind.

## Decisions from the interview

| topic | decision |
|---|---|
| Data store | One SQLite file owned by the app. No shared Postgres. |
| Stack | Go server (imports kwgn-cli's `extractor` packages as a Go module) + React/Vite UI embedded in the binary |
| Custom name | Attaches to the **payee** ("DIGI*SPOTIFY P2D…" → Spotify for every row); one row can override |
| Layer 2 | What money did (flow type + how decided) · transfer pairing · payee key · recurring bills & salary |
| Rules | Fact-level derivers in Go (versioned); everything opinion-shaped is a DB rule edited in the UI, with a preview |
| Tags | One category from a tree you define (for totals) + any number of free labels (no effect on totals) |
| Migration | Rebuild layer 1 from the PDFs/TnG exports; bring `policies` (11) and `legacy_tags` (4,713) / `categorization_rules` (371) over as rules and suggestions to review. `transaction_decisions` (10 rows) **not** carried |
| Sources v1 | Maybank PDFs (MAE/CASA, cards) and TnG eWallet |
| Screens v1 | Ledger with 3 layers · Payees · Rules + preview · Review queue (+ Checks, Import) |
| Checks | Port the core of `accounting_check.py` to Go; a Checks page; runs after every import/rebuild |
| Hosting | hub.local, behind a login |
| Old repos | Replaced now: commit WIP, tag `archive/2026-11-24`, move to `~/Developer/archived/` — only after parity |
| kwgn-cli | Becomes a pure extractor: Postgres import removed |
| kwgn-ios | Out of scope |

## Shape

```
kwgn-ledger/
├── cmd/kwgn-ledger/      # one binary: serve | import | rebuild | check | migrate-legacy
├── internal/
│   ├── store/            # SQLite schema, migrations, layer guards
│   ├── ledger/           # layer 1: import via kwgn-cli extractors
│   ├── derive/           # layer 2: built-in derivers + rule engine, rebuild
│   ├── human/            # layer 3: payees, categories, tags, overrides, rules CRUD
│   ├── checks/           # statement arithmetic, identity, coverage, fingerprint
│   └── web/              # HTTP API, auth, embedded UI
├── web/                  # React + Vite + TypeScript (built into internal/web/dist)
└── docs/
```

- **SQLite via `modernc.org/sqlite`** (pure Go): cross-compiles to the Pi with no cgo.
- **Money is stored as integer sen** and handled as `shopspring/decimal` in Go —
  exact everywhere, no floats. The UI receives strings.
- **kwgn-cli is a module dependency** (`github.com/aqlanhadi/kwgn-cli`), pinned to a tag in
  `go.mod`; a `go.work` beside the two checkouts uses the local kwgn-cli while developing.

## Layer 1 — the ledger (facts)

Written only by `import`. Never edited.

| table | holds |
|---|---|
| `source_files` | path, sha256, extractor, imported_at — where every fact came from |
| `accounts` | account_number (key), name, type, institution |
| `statements` | account, statement_date, opening/closing balance, printed total debit/credit, source file |
| `ledger_rows` | **row key = `account_number · statement_date · sequence`** (the bank's natural key), date, type, amount, balance, raw narration lines, ref |

- SQLite triggers refuse `UPDATE` on layer-1 tables. A statement that comes back
  with different facts is refused unless `import --replace <statement>`, which is
  logged.
- The row key is the bank's, not a generated id, so layers 2 and 3 key on it and
  survive any reimport (the lesson of the 137 lost decisions).

## Layer 2 — derived (rebuildable, always with a reason)

`rebuild` drops every layer-2 table and recomputes it in one transaction from
layer 1 + the rules. Each run is recorded (engine version, rules hash, counts),
so two runs can be diffed.

Per row: `flow_type` (expense · income · internal · debt_service · unknown),
`flow_source` (the confidence ladder), `basis` (the human-readable why),
`payee_key`, `counterpart_row` (for paired legs), `rail`, `memo`, `recurrence_id`.

Order, strongest first; a later step never overwrites an earlier one:

1. **structural** (Go) — from account type + debit/credit alone (a card debit is a purchase; TnG reload carve-out)
2. **paired** (Go) — both legs of a move between your own accounts, mutually nearest, refused when ambiguous
3. **counterparty** (Go) — the bank's own templates naming you or your instruments (pockets, MIGA-i gold, ATM, own wallet)
4. **recurring** (Go) — salary by cadence on giro rails
5. **rule** (DB) — your layer-2 rules (today's `policies`); may claim **only rows still unknown**, so a rule can never overrule a fact
6. **unknown** — a real answer, shown as such

Also derived: the **payee key** (narration → stable counterparty, e.g.
`DIGI*SPOTIFY P2D…` → `spotify` key) and **recurrences** (bills by cadence with
price steps, salary). Built-in derivers are a port of `classify.py`, checked row by
row against its output (see Parity).

## Layer 3 — human (survives everything)

| table | holds |
|---|---|
| `payees` | payee_key → **display name** ("Spotify"), default category, default labels, note |
| `categories` | your tree (Food › Groceries) |
| `row_overrides` | row key → name, category, flow type, note; stores the amount + narration it was made against and refuses to apply if they changed |
| `row_labels` | row key → free label |
| `rules` | name, **required rationale**, layer (2 or 3), conditions, actions, priority, enabled |

**What a row shows**, highest wins: your row override → your payee setting →
an auto value from a layer-3 rule → nothing. The UI always says which ("you",
"payee: Spotify", "auto · rule *Groceries at Jaya*").

Rules are data, so new kinds of rule need no code change:

- **Conditions** — flat, AND-ed, on named fields only: `payee`, `narration`,
  `memo`, `rail`, `amount`, `type`, `account`, `account_type`, `flow_type`.
  Operators `is`, `contains`, `starts_with`, `equals`, `between`, `one_of`.
  No regex and no OR, on purpose (what made the old rules unpredictable); a
  rule that needs OR is two rules.
- **Actions** — layer 2: set flow type (+ destination for internal/debt_service).
  Layer 3: set name, set category, add label.
- **Preview** before save: rows it would claim, rows newly claimed vs already
  claimed by something stronger, and money total.

A payee name hangs on a derived key, so if a deriver change renames a key, the
rebuild reports the orphaned payee settings on the Review queue instead of
silently dropping them.

## Checks (Go port of `accounting_check.py`'s core)

Run after every import and rebuild; shown on the Checks page; `check` exits
non-zero on failure.

1. Statement arithmetic: opening ± rows = closing; rows sum to the printed totals; running balance chain
2. Sign conventions per account type
3. Pairing integrity: every counterpart is mutual and opposite
4. **The identity**: earned − spent − moved to things you own + paid down debt ± unknown = change in bank balances, to the cent
5. Coverage: proven / inferred / unknown, summing to 100% of rows
6. Ledger fingerprint: a hash over layer-1 columns, so an edited fact is caught

## Screens (v1)

- **Ledger** — each row in three bands: *fact* (date, amount, raw narration, account) | *derived* (flow, payee, paired leg, recurrence — each with its why) | *you* (name, category, labels). Filters by account, month, flow, payee, category, label, "has no name".
- **Payees** — every payee with row count and total; name it, give it a default category and labels in one place.
- **Rules** — list, edit, enable/disable, live preview.
- **Review queue** — unknown flows, unnamed and uncategorised payees, orphaned settings, legacy-tag suggestions; biggest money first.
- **Checks** — the gate, green or the failures.
- **Import** — upload PDFs/TnG exports or import a folder; shows what was new, skipped, refused.

## Parity — how we know the rewrite is right

A dev-only tool (`tools/parity`, reads the old Postgres once; not a runtime
dependency):

- Layer 1: accounts / statements / rows per account equal to Postgres (Maybank: 173 statements / 4,899 rows as of 2026-09-15; TnG rows on top).
- Layer 2: per row, `flow_type` and `flow_source` equal to `classify.py --apply`'s output. Every difference is either fixed or written down as an intended improvement.
- Checks: the identity and statement arithmetic pass.

Only after that are the old repos retired.

## Milestones

| # | what | done when |
|---|---|---|
| M0 | Repo, Go module, SQLite schema + layer guards, UI shell served by the binary | `kwgn-ledger serve` shows an empty app |
| M1 | Layer 1 import (Maybank + TnG) via kwgn-cli; checks 1, 2, 6 | layer-1 parity with Postgres; checks green |
| M2 | Layer 2 derivers + rebuild + recurrences | layer-2 parity with `classify.py`; identity + coverage green |
| M3 | Layer 3 model, rule engine with preview; migrate policies → layer-2 rules, legacy tags/rules → suggestions | rules round-trip; preview counts match a rebuild |
| M4 | Screens: Ledger, Payees, Rules, Review, Checks, Import | each screen exercised in the browser |
| M5 | kwgn-cli → pure extractor (drop `import`, `integrations/postgres`) | `go test ./...` green in both repos |
| M6 | hub.local: arm64 Docker image, SQLite on a volume, login | reachable on the LAN, refuses without login |
| M7 | Retire kwgn-ui, accounting-poc, charts; update workspace CLAUDE.md/README in `docs` | folders in `~/Developer/archived/`, tags present |

## Answers to the open questions

1. Losing kwgn-ui's realtime ingest, budgets, dashboards and the kwgn-finance MCP data source is fine for now.
2. kwgn-cli: `tng-ledger` was fast-forwarded into `main`, then rebuilt as a pure extractor library.
3. Local first; hub.local later (Dockerfile and `make linux-arm64` are ready).

## What changed while building

- **kwgn-cli** now has no configuration file and no database code: the statement patterns live in
  `extractor/common/patterns.go`, `extractor.ExtractFile`/`ExtractDir` are the library entry points,
  and `import`/`integrations/postgres` are gone. Extracting the whole statement folder with the old
  and new binary gives byte-identical JSON (183 statements, 5,171 rows).
- **TnG eWallet** comes from `kwgn tng sync`'s `ewallet.json`, read through kwgn-cli's
  `integrations/tng`. The feed prints no balance, so its months are `not_printed` statements: the
  rows are facts, but sections 1-3 skip them and the identity is checked on printed accounts only.
  The card and RFID feeds are not ledgers (every toll in them is also an eWallet row).
- **Payee/rule categories are defaults**: they apply only to rows whose layer-2 flow matches the
  category's root. Only an explicit row decision can contradict layer 2, and that is flagged.
- **Refund** is a spending category (negative), not income: a refund reverses spending.
- **Old tags** (the user asked mid-build): the web app's `legacy_tags` and the iOS app's category
  decisions and rules were imported and checked against layer 2; see `internal/legacy/tags.go`.
  First run: 2,254 applied, 3 small slips corrected, 19 payee keys corrected by hand-written
  knowledge (`internal/legacy/fixes.go`), 224 flagged (125 contradicting a proven flow,
  mostly pocket transfers and card repayments tagged as spending), 285 waiting on the
  owner because the ledger has not established those rows.

## Between statements (2026-11-25)

Rows Maybank2u lists before a statement exists are kept in their own tables (`pending_rows`,
append-only, keyed on their own content since the site gives no row id), never in layer 1, and never in
a figure, the identity or the coverage bands. `rebuild` matches them again each time (`pending_matches`):
a posted row to the statement row with the same account, type and amount within 3 days (closest first,
then the narration's shared words; a tie that is not the same row twice is `unclear`, never a guess); a
card authorisation to the charge it became. The proof is the bridge: the last statement's closing balance
plus the posted rows seen since must equal the balance the site showed, per account (section 12 of the
checks). They arrive through the kwgn extension in the owner's Chrome (kwgn-cli `integrations/m2u`),
because the site's login refuses a Chrome started with a DevTools port.

Not yet: naming, categorising or deciding a pending row (layer 3), and a provisional layer-2 reading of
one. A pending row's decisions should follow it to its statement row through the match.

**In another currency (2026-12-10).** Where the site gives a row's amount in the currency it was spent in, it is
kept beside the row in `pending_foreign` (hundredths of that currency, the row's sign, the ISO code): cards carry it
in their own fields, the deposit side only in the narration (`*IDR 150000.00`, `SGD12.50 …`), both read by kwgn-cli's
`m2u.Parse`. The RM amount stays the only figure. A hold abroad is converted at one rate and charged at another
(SGD 250.40 held at RM 820.15, charged RM 841.60), so a hold whose RM amount no posted row shares is matched to the
posted row with the same amount in its own currency, by the same nearest-within-5-days rule, refused on a tie, and
only after every hold has had its exact-RM match, so it never takes a charge another hold matches exactly; the
section-12 agreement check accepts such a link only when both rows carry that same foreign amount. `pending_foreign`
is append-only and its own table so a capture imported before it existed fills it when imported again (keys are
recomputed the same way). Statement rows don't carry the foreign amount yet: the card statement prints it
(`TRANSACTED AMOUNT USD 21.60`) and the extractor skips that line. Findings: the docs repo's `m2u-foreign-currency.md`.

## Divergences from classify.py

Parity (`kwgn-ledger parity`) against a fresh `classify.py --apply` over the same 183 statements:
exact on all 5,171 rows as first ported. Then, deliberately:

| change | rows | effect |
|---|---|---|
| A terminal refund (`PRE-AUTH REFUND`, `REFUND SALE`) is an expense credit and never a transfer leg | 67 refunds (61 were unknown, 6 falsely paired) | spending down about 1%; the pre-auth holds they release were counted as spending with nothing offsetting them |
| …which undoes classify's false pairs of those refunds with unrelated transfers | 4 debits now read by their own evidence (QR → spent; a rule) | |
| With the TnG eWallet loaded, a DuitNow from/to your own name pairs with the bank transfer that sent it | 8 own transfers proven internal (were unknown) | |
| …and the 26 Sep 2025 IBK transfer now matches its same-day DuitNow, not a stranger's QR payment two days later | 1 row back to unknown | |
| Own transfers that already read as moved now have their TnG leg seen | 7 rows, `counterparty` → `paired` | flow unchanged, evidence stronger |
| An ATM cash-out and an own TnG transfer that classify had paired with fuel pre-auth refunds stand on their own evidence | 2 rows, `paired` → `counterparty` | flow unchanged (internal) |
| A credit the bank marks as a reversal (`PYMT FROM A/C REV`, `TRNSFR FROM A/C REV`, `TRANSFER FR A/C REV …`) takes the reading of the payment it returns: same account, same amount, dated on or up to 7 days before. Refused when equally near payments read differently or one is unknown; the reversal is never a transfer leg itself | 9 rows, `unknown` → `counterparty`, the payment as counterpart | 6 failed card repayments (RM2,750.39) now cancel inside paid down debt and the `card:unmatched` bucket; 3 duplicate transfers returned (RM3,365.00) cancel inside spending |

In all, 98 of 5,171 rows differ from the reference, every one in the groups above
(`kwgn-ledger parity` lists them).

An e-wallet leg pairs only where its operation code names the other side; amount and date alone
paired a RM100 shop QR payment with a card-funded reload. Card reloads carry a 1% fee, so they
never pair to the sen; both sides sit in the `wallet:tng` bucket, which nets to in-transit money
plus fees. Splitting the fee out as spending needs a split row in layer 2: not in V1.

### The parity export

```sql
-- in a Postgres built by kwgn import + classify.py --apply
COPY (SELECT a.account_number||'|'||s.statement_date||'|'||t.sequence, t.date, t.type, t.amount, t.balance,
        t.description, t.flow_type, t.flow_source, coalesce(t.flow_basis,''), coalesce(t.counterparty,''),
        coalesce(ca.account_number||'|'||cs.statement_date||'|'||c.sequence,''), coalesce(t.commitment,''),
        coalesce(t.commitment_basis,''), coalesce(p.name,'')
      FROM transactions t JOIN statements s ON s.id=t.statement_id JOIN accounts a ON a.id=s.account_id
      LEFT JOIN transactions c ON c.id=t.counterpart_id LEFT JOIN statements cs ON cs.id=c.statement_id
      LEFT JOIN accounts ca ON ca.id=cs.account_id LEFT JOIN policies p ON p.id=t.policy_id ORDER BY 1)
TO STDOUT WITH CSV HEADER;
```

## Not in V1

(Charts are no longer on this list. A chart is allowed when its total equals a figure a check already ties, its axis and
legend are in words, and it carries one message that its title says in a sentence; each opens its rows like every other
figure. `docs/ledger-story/DIRECTION.md` §7, in the docs repo.)

Budgets; realtime notifications; splitting one row across
flows (the TnG reload fee); balance readings for the eWallet; the iOS app reading from here.
