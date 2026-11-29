-- name: InsertExpense :exec
INSERT INTO expenses (id, period, category_id, currency, amount_minor, description, spent_on, exchange_id, created_at, status, account_id, series_id, series_no, series_total, confirmed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListExpensesByPeriod :many
SELECT id, period, category_id, currency, amount_minor, description, spent_on, exchange_id, created_at, status, account_id, disabled, series_id, series_no, series_total, confirmed_at
FROM expenses
WHERE period = ?
ORDER BY spent_on, created_at;

-- Expenses, contributions (extra incomes assigned to the category) or budgets in the period.
-- name: CategoryHasEntries :one
SELECT EXISTS (SELECT 1 FROM expenses WHERE expenses.period = sqlc.arg(period) AND expenses.category_id = sqlc.arg(category_id))
    OR EXISTS (SELECT 1 FROM incomes WHERE incomes.period = sqlc.arg(period) AND incomes.category_id = sqlc.arg(category_id))
    OR EXISTS (SELECT 1 FROM budgets WHERE budgets.period = sqlc.arg(period) AND budgets.category_id = sqlc.arg(category_id))
    AS has_entries;

-- name: InsertExpenseTag :exec
INSERT INTO expense_tags (expense_id, tag) VALUES (?, ?);

-- name: ListExpenseTagsByPeriod :many
SELECT expense_tags.expense_id, expense_tags.tag
FROM expense_tags
JOIN expenses ON expenses.id = expense_tags.expense_id
WHERE expenses.period = ?
ORDER BY expense_tags.expense_id, expense_tags.tag;

-- name: GetExpense :one
SELECT id, period, category_id, currency, amount_minor, description, spent_on, exchange_id, created_at, status, account_id, disabled, series_id, series_no, series_total, confirmed_at
FROM expenses
WHERE id = ?;

-- name: ListExpenseTags :many
SELECT tag FROM expense_tags WHERE expense_id = ? ORDER BY tag;

-- name: UpdateExpense :execrows
UPDATE expenses
SET category_id = sqlc.arg(category_id), currency = sqlc.arg(currency), amount_minor = sqlc.arg(amount_minor),
    description = sqlc.arg(description), spent_on = sqlc.arg(spent_on),
    confirmed_at = CASE WHEN sqlc.arg(status) = 'confirmed'
                        THEN CASE WHEN status = 'confirmed' THEN confirmed_at ELSE sqlc.arg(now) END
                   END,
    status = sqlc.arg(status), account_id = sqlc.arg(account_id), disabled = sqlc.arg(disabled)
WHERE id = sqlc.arg(id);

-- name: DeleteExpenseTags :exec
DELETE FROM expense_tags WHERE expense_id = ?;

-- Tags go away through ON DELETE CASCADE.
-- name: DeleteExpense :execrows
DELETE FROM expenses WHERE id = ?;

-- name: DeleteExchangeExpense :exec
DELETE FROM expenses WHERE exchange_id = ?;

-- The expense of an exchange follows its exchange: amount, date, status and source account.
-- name: UpdateExchangeExpense :exec
UPDATE expenses
SET amount_minor = sqlc.arg(amount_minor), description = sqlc.arg(description), spent_on = sqlc.arg(spent_on),
    confirmed_at = CASE WHEN sqlc.arg(status) = 'confirmed'
                        THEN CASE WHEN status = 'confirmed' THEN confirmed_at ELSE sqlc.arg(now) END
                   END,
    status = sqlc.arg(status), account_id = sqlc.arg(account_id)
WHERE exchange_id = sqlc.arg(exchange_id);

-- name: SetExpenseSeries :execrows
UPDATE expenses SET series_id = ?, series_no = ?, series_total = ? WHERE id = ?;

-- Tags go away through ON DELETE CASCADE.
-- name: DeleteSeriesFrom :execrows
DELETE FROM expenses WHERE series_id = ? AND period >= ?;
