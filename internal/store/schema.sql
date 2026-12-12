-- kwgn-ledger schema. Three layers, kept apart on purpose:
--
--   1 · LEDGER   what the bank printed. Written only by import, never updated.
--   2 · DERIVED  what the ledger proves or suggests the money did. Dropped and
--                rebuilt by `rebuild`; every value carries the reason it was given.
--   3 · HUMAN    what you decided: names, categories, labels, overrides, rules.
--                Keyed on the bank's own row key, so it survives any reimport.
--
-- Money is INTEGER sen everywhere. Sign is the issuer's: a cash or e-wallet debit
-- is negative, a CARD debit is POSITIVE (it raises what you owe), so
-- `starting + debits + credits = ending` holds for both. Anything about WORTH
-- reads `nwe` (net-worth effect) from rows_v instead, which points the same way
-- on every account type.

PRAGMA foreign_keys = ON;

-- ═══════════════════════════════ LAYER 1 · LEDGER ═══════════════════════════════

CREATE TABLE IF NOT EXISTS source_files (
    id          INTEGER PRIMARY KEY,
    sha256      TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    path        TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('pdf', 'csv', 'tng-sync')),
    imported_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS accounts (
    account_number TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    account_type   TEXT NOT NULL CHECK (account_type IN ('cash', 'credit_card', 'ewallet')),
    institution    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS statements (
    id                        INTEGER PRIMARY KEY,
    account_number            TEXT NOT NULL REFERENCES accounts (account_number),
    statement_date            TEXT NOT NULL,
    -- 'printed': the issuer printed opening/closing balances and totals, so the
    -- statement can be proven. 'not_printed': nobody did (the TnG eWallet feed);
    -- the balances and totals are NULL and no check may treat the rows as proven.
    balance_basis             TEXT NOT NULL CHECK (balance_basis IN ('printed', 'not_printed')),
    starting_balance          INTEGER,
    ending_balance            INTEGER,
    calculated_ending_balance INTEGER,
    total_debit               INTEGER,
    total_credit              INTEGER,
    nett                      INTEGER,
    period_start              TEXT,
    period_end                TEXT,
    source_file_id            INTEGER NOT NULL REFERENCES source_files (id),
    UNIQUE (account_number, statement_date),
    CHECK (balance_basis = 'not_printed' OR (starting_balance IS NOT NULL AND ending_balance IS NOT NULL
                                             AND total_debit IS NOT NULL AND total_credit IS NOT NULL
                                             AND nett IS NOT NULL)),
    CHECK (balance_basis = 'printed' OR (starting_balance IS NULL AND ending_balance IS NULL
                                         AND total_debit IS NULL AND total_credit IS NULL))
);

CREATE TABLE IF NOT EXISTS ledger_rows (
    -- The bank's natural key, never one we generate: `account|statement_date|sequence`
    -- for statements, `account|ref:<walletRef>` for the TnG feed. Layers 2 and 3
    -- key on it, which is the whole reason they survive a reimport.
    key            TEXT PRIMARY KEY,
    statement_id   INTEGER NOT NULL REFERENCES statements (id),
    account_number TEXT NOT NULL REFERENCES accounts (account_number),
    sequence       INTEGER NOT NULL,
    date           TEXT NOT NULL,
    type           TEXT NOT NULL CHECK (type IN ('debit', 'credit')),
    amount         INTEGER NOT NULL CHECK (amount <> 0),
    balance        INTEGER,
    descriptions   TEXT NOT NULL,          -- JSON array: the document's own line split
    description    TEXT NOT NULL,          -- joined, whitespace collapsed, upper case
    reference      TEXT NOT NULL DEFAULT '',
    op_code        TEXT NOT NULL DEFAULT '', -- the issuer's operation code where it gives one (TnG txnType)
    UNIQUE (statement_id, sequence)
);
CREATE INDEX IF NOT EXISTS ledger_rows_date ON ledger_rows (date);
CREATE INDEX IF NOT EXISTS ledger_rows_account ON ledger_rows (account_number, date);

-- Every write to layer 1, in order. The import is the only writer.
CREATE TABLE IF NOT EXISTS ledger_log (
    id     INTEGER PRIMARY KEY,
    at     TEXT NOT NULL,
    action TEXT NOT NULL,
    detail TEXT NOT NULL
);

-- The tripwire: a hash over every layer-1 column, recorded by the import that
-- produced it. A check recomputes it; a mismatch means something other than an
-- import changed a fact.
CREATE TABLE IF NOT EXISTS ledger_fingerprint (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    digest      TEXT NOT NULL,
    rows        INTEGER NOT NULL,
    recorded_at TEXT NOT NULL
);

-- Present only for the duration of an explicit `import --replace`.
CREATE TABLE IF NOT EXISTS ledger_unlock (reason TEXT NOT NULL);

CREATE TRIGGER IF NOT EXISTS ledger_rows_no_update BEFORE UPDATE ON ledger_rows
BEGIN SELECT RAISE(ABORT, 'layer 1 is append-only: a ledger row cannot be edited'); END;
CREATE TRIGGER IF NOT EXISTS ledger_rows_no_delete BEFORE DELETE ON ledger_rows
WHEN NOT EXISTS (SELECT 1 FROM ledger_unlock)
BEGIN SELECT RAISE(ABORT, 'layer 1 is append-only: a ledger row cannot be deleted'); END;
CREATE TRIGGER IF NOT EXISTS statements_no_update BEFORE UPDATE ON statements
BEGIN SELECT RAISE(ABORT, 'layer 1 is append-only: a statement cannot be edited'); END;
CREATE TRIGGER IF NOT EXISTS statements_no_delete BEFORE DELETE ON statements
WHEN NOT EXISTS (SELECT 1 FROM ledger_unlock)
BEGIN SELECT RAISE(ABORT, 'layer 1 is append-only: a statement cannot be deleted'); END;
CREATE TRIGGER IF NOT EXISTS accounts_no_update BEFORE UPDATE ON accounts
BEGIN SELECT RAISE(ABORT, 'layer 1 is append-only: an account cannot be edited'); END;
CREATE TRIGGER IF NOT EXISTS accounts_no_delete BEFORE DELETE ON accounts
BEGIN SELECT RAISE(ABORT, 'layer 1 is append-only: an account cannot be deleted'); END;
CREATE TRIGGER IF NOT EXISTS source_files_no_update BEFORE UPDATE ON source_files
BEGIN SELECT RAISE(ABORT, 'layer 1 is append-only: a source file record cannot be edited'); END;

-- ═══ Not on a statement yet ═══
-- What a bank's own site listed between statements (Maybank2u, read by the
-- kwgn extension in your browser). Kept apart from layer 1 on purpose: no
-- statement printed these rows, so nothing proves them and no published
-- figure counts them. Append-only like layer 1: a row the bank stops listing is not deleted,
-- it is simply not seen again (pending_sightings). When the statement arrives,
-- its row takes over (pending_matches, rebuilt with layer 2).
CREATE TABLE IF NOT EXISTS feed_snapshots (
    id          INTEGER PRIMARY KEY,
    source      TEXT NOT NULL CHECK (source IN ('m2u')),
    sha256      TEXT NOT NULL UNIQUE,     -- of the saved capture file
    path        TEXT NOT NULL,
    captured_at TEXT NOT NULL,
    imported_at TEXT NOT NULL
);

-- Per account, per snapshot: the balance the bank showed and how much of its
-- list was seen in full. The balance is in the issuer's sign (a card's is what
-- is owed, positive).
CREATE TABLE IF NOT EXISTS feed_accounts (
    snapshot_id       INTEGER NOT NULL REFERENCES feed_snapshots (id),
    account_number    TEXT NOT NULL REFERENCES accounts (account_number),
    balance           INTEGER,
    balance_as_of     TEXT,
    statement_date    TEXT,            -- cards: the latest statement the site knows
    statement_balance INTEGER,
    posted_seen       INTEGER NOT NULL CHECK (posted_seen IN (0, 1)),
    posted_from       TEXT,            -- every posted row from this day on was seen
    posted_complete   INTEGER NOT NULL CHECK (posted_complete IN (0, 1)),
    held_seen         INTEGER NOT NULL CHECK (held_seen IN (0, 1)),
    PRIMARY KEY (snapshot_id, account_number)
);

CREATE TABLE IF NOT EXISTS pending_rows (
    -- account|state|date|amount|description|n: the site gives no row id, so the
    -- row is its own key; n tells identical rows on one day apart.
    key            TEXT PRIMARY KEY,
    account_number TEXT NOT NULL REFERENCES accounts (account_number),
    state          TEXT NOT NULL CHECK (state IN ('posted', 'held')), -- held: a card authorisation not yet charged
    date           TEXT NOT NULL,
    posting_date   TEXT NOT NULL DEFAULT '',
    type           TEXT NOT NULL CHECK (type IN ('debit', 'credit')),
    amount         INTEGER NOT NULL CHECK (amount <> 0),           -- issuer sign, as ledger_rows
    description    TEXT NOT NULL,
    first_snapshot INTEGER NOT NULL REFERENCES feed_snapshots (id)
);
CREATE INDEX IF NOT EXISTS pending_rows_account ON pending_rows (account_number, date);

CREATE TABLE IF NOT EXISTS pending_sightings (
    snapshot_id INTEGER NOT NULL REFERENCES feed_snapshots (id),
    key         TEXT NOT NULL REFERENCES pending_rows (key),
    PRIMARY KEY (snapshot_id, key)
);

-- A pending row in the currency it was spent in, where the site says (kwgn-cli m2u Row.Foreign). amount stays what
-- the bank charged in RM; this is the other side of it, never a figure. Its own table, not a column, so a row imported
-- before it existed gains it when its saved capture is imported again (import-pending is idempotent).
CREATE TABLE IF NOT EXISTS pending_foreign (
    key      TEXT PRIMARY KEY REFERENCES pending_rows (key),
    amount   INTEGER NOT NULL CHECK (amount <> 0),   -- hundredths of the currency, the row's own sign
    currency TEXT NOT NULL CHECK (currency <> '')    -- ISO 4217, or the site's label when it has no code
);

CREATE TRIGGER IF NOT EXISTS feed_snapshots_no_update BEFORE UPDATE ON feed_snapshots
BEGIN SELECT RAISE(ABORT, 'pending rows are append-only: a snapshot cannot be edited'); END;
CREATE TRIGGER IF NOT EXISTS feed_snapshots_no_delete BEFORE DELETE ON feed_snapshots
BEGIN SELECT RAISE(ABORT, 'pending rows are append-only: a snapshot cannot be deleted'); END;
CREATE TRIGGER IF NOT EXISTS feed_accounts_no_update BEFORE UPDATE ON feed_accounts
BEGIN SELECT RAISE(ABORT, 'pending rows are append-only: what the bank showed cannot be edited'); END;
CREATE TRIGGER IF NOT EXISTS feed_accounts_no_delete BEFORE DELETE ON feed_accounts
BEGIN SELECT RAISE(ABORT, 'pending rows are append-only: what the bank showed cannot be deleted'); END;
CREATE TRIGGER IF NOT EXISTS pending_sightings_no_delete BEFORE DELETE ON pending_sightings
BEGIN SELECT RAISE(ABORT, 'pending rows are append-only: a sighting cannot be deleted'); END;
CREATE TRIGGER IF NOT EXISTS pending_rows_no_update BEFORE UPDATE ON pending_rows
BEGIN SELECT RAISE(ABORT, 'pending rows are append-only: a row cannot be edited'); END;
CREATE TRIGGER IF NOT EXISTS pending_rows_no_delete BEFORE DELETE ON pending_rows
BEGIN SELECT RAISE(ABORT, 'pending rows are append-only: a row cannot be deleted'); END;
CREATE TRIGGER IF NOT EXISTS pending_foreign_no_update BEFORE UPDATE ON pending_foreign
BEGIN SELECT RAISE(ABORT, 'pending rows are append-only: an amount in another currency cannot be edited'); END;
CREATE TRIGGER IF NOT EXISTS pending_foreign_no_delete BEFORE DELETE ON pending_foreign
BEGIN SELECT RAISE(ABORT, 'pending rows are append-only: an amount in another currency cannot be deleted'); END;

-- Layer 2 for pending rows: what became of each one, rebuilt from scratch.
--   posted rows: matched (the statement holds it) · unclear (more than one
--                statement row fits) · not_on_statement (a statement covers
--                its day and none holds it) · waiting (no statement yet)
--   held rows:   posted (charged: matched to a posted row at the same RM amount,
--                or, for a hold in another currency, the same amount in that
--                currency) · matched (straight to a statement row) · held
--                (still listed as pending) · gone (no longer listed and never
--                charged at that amount)
CREATE TABLE IF NOT EXISTS pending_matches (
    key        TEXT PRIMARY KEY REFERENCES pending_rows (key),
    status     TEXT NOT NULL CHECK (status IN ('matched', 'unclear', 'not_on_statement', 'waiting',
                                               'posted', 'held', 'gone')),
    ledger_key TEXT UNIQUE,                          -- the statement row (layer 1)
    posted_key TEXT UNIQUE REFERENCES pending_rows (key),
    basis      TEXT NOT NULL,
    CHECK ((status = 'matched') = (ledger_key IS NOT NULL)),
    CHECK ((status = 'posted') = (posted_key IS NOT NULL))
);

-- Views are recreated on every open: they hold no data, so a changed definition
-- simply takes effect.
DROP VIEW IF EXISTS ledger_v;
DROP VIEW IF EXISTS categories_v;
DROP VIEW IF EXISTS rows_v;

-- Layer 1 joined to its statement and account, plus the net-worth effect.
CREATE VIEW rows_v AS
SELECT r.key, r.statement_id, r.account_number, r.sequence, r.date, r.type, r.amount, r.balance,
       r.descriptions, r.description, r.reference, r.op_code,
       s.statement_date, s.balance_basis, a.account_type, a.institution, a.name AS account_name,
       CASE WHEN a.account_type = 'credit_card' THEN -r.amount ELSE r.amount END AS nwe
FROM ledger_rows r
JOIN statements s ON s.id = r.statement_id
JOIN accounts a ON a.account_number = r.account_number;

-- ═══════════════════════════════ LAYER 2 · DERIVED ══════════════════════════════

CREATE TABLE IF NOT EXISTS derive_runs (
    id             INTEGER PRIMARY KEY,
    started_at     TEXT NOT NULL,
    finished_at    TEXT,
    engine_version TEXT NOT NULL,
    rules_hash     TEXT NOT NULL,
    ledger_digest  TEXT NOT NULL,
    summary        TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS derived (
    key              TEXT PRIMARY KEY REFERENCES ledger_rows (key),
    -- What the money did to net worth: down (expense), up from outside (income),
    -- flat between things you own (internal), flat settling a debt already
    -- counted at purchase (debt_service), or not established (unknown).
    flow_type        TEXT NOT NULL CHECK (flow_type IN ('expense', 'income', 'internal', 'debt_service', 'unknown')),
    -- HOW it was decided, strongest first. A later tier never overwrites an earlier one.
    flow_source      TEXT NOT NULL CHECK (flow_source IN ('manual', 'structural', 'paired', 'counterparty',
                                                          'recurring', 'rule', 'unknown')),
    flow_basis       TEXT,
    counterparty     TEXT,            -- the other side: merchant:X, pocket:X, wallet:X, account:X, payroll:X, loan:X ...
    counterpart_key  TEXT,            -- the other leg, for paired rows
    rule_id          INTEGER,         -- the layer-2 rule behind a 'rule' verdict
    commitment       TEXT,            -- a standing obligation this row belongs to
    commitment_basis TEXT,
    payee_key        TEXT NOT NULL,   -- grouping key for the payee named in the narration
    rail             TEXT NOT NULL,   -- the payment network the narration names
    memo             TEXT NOT NULL,   -- the free text after the `*`
    CHECK ((flow_type = 'unknown') = (flow_source = 'unknown')),
    CHECK (flow_source = 'unknown' OR flow_basis IS NOT NULL),
    CHECK (flow_source <> 'paired' OR counterpart_key IS NOT NULL),
    CHECK (flow_source <> 'rule' OR rule_id IS NOT NULL),
    CHECK (commitment IS NULL OR commitment_basis IS NOT NULL)
);
CREATE INDEX IF NOT EXISTS derived_payee ON derived (payee_key);

-- Layer-3 rules applied to the ledger. Derived (rebuilt with layer 2) because a
-- rule is yours but what it matches is a function of the ledger.
CREATE TABLE IF NOT EXISTS auto_assign (
    key              TEXT PRIMARY KEY REFERENCES ledger_rows (key),
    category_id      INTEGER,
    category_rule_id INTEGER,
    display_name     TEXT,
    name_rule_id     INTEGER
);
CREATE TABLE IF NOT EXISTS auto_labels (
    key     TEXT NOT NULL REFERENCES ledger_rows (key),
    label   TEXT NOT NULL,
    rule_id INTEGER NOT NULL,
    PRIMARY KEY (key, label)
);

-- ════════════════════════════════ LAYER 3 · HUMAN ═══════════════════════════════

CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- Your category tree. A root says which flow its rows must have (Spending →
-- expense, Income → income ...); children inherit it, so a category can never
-- quietly contradict what layer 2 proved the money did.
CREATE TABLE IF NOT EXISTS categories (
    id        INTEGER PRIMARY KEY,
    parent_id INTEGER REFERENCES categories (id) ON DELETE RESTRICT,
    name      TEXT NOT NULL CHECK (length(trim(name)) > 0),
    flow_type TEXT CHECK (flow_type IN ('expense', 'income', 'internal', 'debt_service')),
    sort      INTEGER NOT NULL DEFAULT 0,
    CHECK ((parent_id IS NULL) = (flow_type IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS categories_root_name ON categories (name) WHERE parent_id IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS categories_child_name ON categories (parent_id, name) WHERE parent_id IS NOT NULL;

-- A payee, as you name it. Keyed on the derived payee_key; a rebuild that stops
-- producing a key leaves the setting orphaned and the Review queue says so.
CREATE TABLE IF NOT EXISTS payees (
    payee_key    TEXT PRIMARY KEY,
    display_name TEXT,
    category_id  INTEGER REFERENCES categories (id) ON DELETE SET NULL,
    note         TEXT,
    updated_at   TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS payee_labels (
    payee_key TEXT NOT NULL,
    label     TEXT NOT NULL,
    PRIMARY KEY (payee_key, label)
);

-- One row, decided by you. Records the amount and narration it was made against
-- and is ignored (and flagged) if the row it names ever reads differently.
CREATE TABLE IF NOT EXISTS row_overrides (
    key                      TEXT PRIMARY KEY,
    display_name             TEXT,
    category_id              INTEGER REFERENCES categories (id) ON DELETE SET NULL,
    flow_type                TEXT CHECK (flow_type IN ('expense', 'income', 'internal', 'debt_service')),
    destination              TEXT,   -- where internal/debt_service money went, e.g. pocket:TRIP
    note                     TEXT,
    made_against_amount      INTEGER NOT NULL,
    made_against_description TEXT NOT NULL,
    updated_at               TEXT NOT NULL,
    CHECK (flow_type IS NULL OR flow_type NOT IN ('internal', 'debt_service') OR destination IS NOT NULL)
);
CREATE TABLE IF NOT EXISTS row_labels (
    key   TEXT NOT NULL,
    label TEXT NOT NULL,
    PRIMARY KEY (key, label)
);

-- Rules are data. Layer 2 rules may set a flow (and must say where neutral money
-- went) and may only claim rows nothing stronger settled. Layer 3 rules set a
-- name, a category, labels. Conditions are flat and AND-ed; no regex, no OR.
CREATE TABLE IF NOT EXISTS rules (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE CHECK (length(trim(name)) > 0),
    rationale  TEXT NOT NULL CHECK (length(trim(rationale)) > 0),
    layer      INTEGER NOT NULL CHECK (layer IN (2, 3)),
    conditions TEXT NOT NULL CHECK (json_valid(conditions) AND json_array_length(conditions) > 0),
    actions    TEXT NOT NULL CHECK (json_valid(actions)),
    priority   INTEGER NOT NULL DEFAULT 100,
    enabled    INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    origin     TEXT NOT NULL DEFAULT 'you',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- What an older build said about a row, kept for review rather than trusted.
CREATE TABLE IF NOT EXISTS suggestions (
    id      INTEGER PRIMARY KEY,
    key     TEXT NOT NULL,
    source  TEXT NOT NULL,            -- web-tag | ios
    field   TEXT NOT NULL,            -- category | name | flow_type
    value   TEXT NOT NULL,
    status  TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'applied', 'corrected', 'flagged', 'rejected')),
    detail  TEXT NOT NULL DEFAULT '',
    UNIQUE (key, source, field)
);

-- Every human change, newest last.
CREATE TABLE IF NOT EXISTS audit_log (
    id     INTEGER PRIMARY KEY,
    at     TEXT NOT NULL,
    action TEXT NOT NULL,
    target TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT ''
);

-- ════════════════════════════════ READING ALL THREE ═════════════════════════════

-- Category path, e.g. "Spending › Food › Groceries", with the root's flow.
CREATE VIEW categories_v AS
WITH RECURSIVE tree (id, parent_id, name, path, root_flow, depth) AS (
    SELECT id, parent_id, name, name, flow_type, 0 FROM categories WHERE parent_id IS NULL
    UNION ALL
    SELECT c.id, c.parent_id, c.name, t.path || ' › ' || c.name, t.root_flow, t.depth + 1
    FROM categories c JOIN tree t ON c.parent_id = t.id
)
SELECT id, parent_id, name, path, root_flow AS flow_type, depth FROM tree;

-- One row per ledger row with all three layers, and where each human value came
-- from: 'you' (row override) > 'payee' (payee setting) > 'rule' (auto).
--
-- A payee's or a rule's category is a DEFAULT, so it applies only to rows that
-- did what the category says (a Food payee's refund is not spending on Food).
-- A row override is an explicit decision and always shows; if it contradicts
-- layer 2, a check flags it and the totals leave it out (see categories_ok).
CREATE VIEW ledger_v AS
SELECT r.*,
       d.flow_type, d.flow_source, d.flow_basis, d.counterparty, d.counterpart_key, d.rule_id,
       d.commitment, d.commitment_basis, d.payee_key, d.rail, d.memo,
       COALESCE(o.display_name, p.display_name, aa.display_name) AS display_name,
       CASE WHEN o.display_name IS NOT NULL THEN 'you'
            WHEN p.display_name IS NOT NULL THEN 'payee'
            WHEN aa.display_name IS NOT NULL THEN 'rule' END AS name_source,
       COALESCE(o.category_id,
                CASE WHEN pc.flow_type = d.flow_type THEN p.category_id END,
                CASE WHEN ac.flow_type = d.flow_type THEN aa.category_id END) AS category_id,
       CASE WHEN o.category_id IS NOT NULL THEN 'you'
            WHEN pc.flow_type = d.flow_type THEN 'payee'
            WHEN ac.flow_type = d.flow_type THEN 'rule' END AS category_source,
       aa.category_rule_id, aa.name_rule_id,
       o.note AS note,
       o.key IS NOT NULL AS has_override
FROM rows_v r
LEFT JOIN derived d ON d.key = r.key
LEFT JOIN row_overrides o ON o.key = r.key AND o.made_against_amount = r.amount
                         AND o.made_against_description = r.description
LEFT JOIN payees p ON p.payee_key = d.payee_key
LEFT JOIN categories_v pc ON pc.id = p.category_id
LEFT JOIN auto_assign aa ON aa.key = r.key
LEFT JOIN categories_v ac ON ac.id = aa.category_id;
