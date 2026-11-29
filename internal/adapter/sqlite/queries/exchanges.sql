-- name: UpsertRate :exec
INSERT INTO rates (period, from_currency, to_currency, rate_scaled, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (period, from_currency, to_currency) DO UPDATE
SET rate_scaled = excluded.rate_scaled,
    updated_at  = excluded.updated_at;

-- name: GetRate :one
SELECT period, from_currency, to_currency, rate_scaled, updated_at
FROM rates
WHERE period = ? AND from_currency = ? AND to_currency = ?;

-- name: GetLatestRate :one
SELECT period, from_currency, to_currency, rate_scaled, updated_at
FROM rates
WHERE period <= ? AND from_currency = ? AND to_currency = ?
ORDER BY period DESC
LIMIT 1;

-- name: InsertExchange :exec
INSERT INTO exchanges (
    id, period, from_currency, from_amount_minor, to_currency, to_amount_minor,
    rate_scaled, description, exchanged_on, income_id, created_at, status, from_account_id, to_account_id,
    gain_minor, gain_income_id, confirmed_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetExchange :one
SELECT id, period, from_currency, from_amount_minor, to_currency, to_amount_minor,
       rate_scaled, description, exchanged_on, income_id, created_at, status, from_account_id, to_account_id,
       gain_minor, gain_income_id, confirmed_at
FROM exchanges
WHERE id = ?;

-- name: ListExchangesByPeriod :many
SELECT id, period, from_currency, from_amount_minor, to_currency, to_amount_minor,
       rate_scaled, description, exchanged_on, income_id, created_at, status, from_account_id, to_account_id,
       gain_minor, gain_income_id, confirmed_at
FROM exchanges
WHERE period = ?
ORDER BY exchanged_on, created_at;

-- name: DeleteExchange :exec
DELETE FROM exchanges WHERE id = ?;

-- name: DeleteRate :execrows
DELETE FROM rates WHERE period = ? AND from_currency = ? AND to_currency = ?;

-- name: UpdateExchange :execrows
UPDATE exchanges
SET from_amount_minor = sqlc.arg(from_amount_minor), to_amount_minor = sqlc.arg(to_amount_minor),
    description = sqlc.arg(description), exchanged_on = sqlc.arg(exchanged_on),
    confirmed_at = CASE WHEN sqlc.arg(status) = 'confirmed'
                        THEN CASE WHEN status = 'confirmed' THEN confirmed_at ELSE sqlc.arg(now) END
                   END,
    status = sqlc.arg(status),
    from_account_id = sqlc.arg(from_account_id), to_account_id = sqlc.arg(to_account_id),
    gain_minor = sqlc.arg(gain_minor), gain_income_id = sqlc.arg(gain_income_id)
WHERE id = sqlc.arg(id);
