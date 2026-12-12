package store

// SpentOrEarnedPayees is every payee you spend with or earn from: payees with rows whose flow is expense or income.
// One row per payee: payee_key, whether every one of those rows has a name (1/0), and the money in sen (the sum of
// abs(nwe) over those rows only). Money moved between your own accounts, card payments and debt service have
// nothing to name, so they never count here.
const SpentOrEarnedPayees = `SELECT payee_key, min(display_name IS NOT NULL) AS named, sum(abs(nwe)) AS sen FROM ledger_v
	WHERE payee_key <> '?' AND flow_type IN ('expense', 'income') GROUP BY payee_key`

// UnnamedPayees is the one definition of "payees without a name": those of SpentOrEarnedPayees not yet named. The
// review queue, the Payees page's "Without a name" filter, the Overview funnel's step 4 and the check that ties
// the money to spent plus earned all read it.
const UnnamedPayees = `SELECT payee_key, sen FROM (` + SpentOrEarnedPayees + `) WHERE named = 0`

// SpendingWithoutCategory is the one definition of "spending without a category", for a query over ledger_v aliased `l`:
// spent rows with no category, and spent rows filed under a category of another kind (which category totals leave out,
// so they are as good as none). Review's queue counts it and the filter `need=category` returns it, so the number
// on Review is the number of rows its link opens.
const SpendingWithoutCategory = `l.flow_type = 'expense' AND (l.category_id IS NULL OR l.category_id IN (SELECT id FROM categories_v c WHERE c.flow_type <> 'expense'))`
