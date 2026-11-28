-- What a month leaves over used to be carried forward on the fly ("Arrastrado"). Now closing a month
-- turns it into a real "Extra" income of the next one: carried_from is the period it comes from.
-- Months that already carried something get that income here, so their totals don't change.
-- Only positive leftovers are kept (an income can't be negative), and the chain continues from the
-- amount actually carried.

-- +goose Up
ALTER TABLE incomes ADD COLUMN carried_from TEXT;

CREATE UNIQUE INDEX incomes_carried_from_idx ON incomes (carried_from, currency) WHERE carried_from IS NOT NULL;

-- The history starts at the first period with data and runs up to the one in progress: the month
-- after the last one closed when that is ahead of the calendar, the calendar month otherwise.
-- +goose StatementBegin
CREATE TEMP TABLE carry_backfill AS
WITH RECURSIVE
bounds(first, live) AS (
    SELECT
        (SELECT MIN(period) FROM (
            SELECT period FROM incomes UNION ALL SELECT period FROM expenses UNION ALL SELECT period FROM balances)),
        MAX(
            strftime('%Y-%m', 'now'),
            COALESCE((SELECT strftime('%Y-%m', closed_through || '-01', '+1 month')
                      FROM settings WHERE id = 1 AND closed_through IS NOT NULL AND closed_through <> ''), ''))
),
currencies(code) AS (
    SELECT currency FROM incomes UNION SELECT currency FROM expenses UNION SELECT currency FROM balances
),
chain(period, currency, carry) AS (
    SELECT bounds.first, currencies.code, 0 FROM bounds, currencies WHERE bounds.first IS NOT NULL
    UNION ALL
    SELECT
        strftime('%Y-%m', chain.period || '-01', '+1 month'),
        chain.currency,
        MAX(0, COALESCE(
            (SELECT b.amount_minor FROM balances b WHERE b.period = chain.period AND b.currency = chain.currency),
            chain.carry
              + COALESCE((SELECT SUM(i.amount_minor) FROM incomes i
                          WHERE i.period = chain.period AND i.currency = chain.currency AND i.status <> 'planned'), 0)
              - COALESCE((SELECT SUM(e.amount_minor) FROM expenses e
                          WHERE e.period = chain.period AND e.currency = chain.currency
                            AND e.status <> 'planned' AND e.disabled = 0), 0)))
    FROM chain
    WHERE chain.period < (SELECT live FROM bounds)
)
SELECT period, currency, carry FROM chain WHERE carry > 0;
-- +goose StatementEnd

-- +goose StatementBegin
INSERT INTO incomes (id, period, currency, amount_minor, kind, description, received_on, created_at, status, carried_from)
SELECT
    lower(hex(randomblob(16))),
    period,
    currency,
    carry,
    'extra',
    'Sobrante de ' || CASE substr(strftime('%Y-%m', period || '-01', '-1 month'), 6, 2)
        WHEN '01' THEN 'enero' WHEN '02' THEN 'febrero' WHEN '03' THEN 'marzo' WHEN '04' THEN 'abril'
        WHEN '05' THEN 'mayo' WHEN '06' THEN 'junio' WHEN '07' THEN 'julio' WHEN '08' THEN 'agosto'
        WHEN '09' THEN 'septiembre' WHEN '10' THEN 'octubre' WHEN '11' THEN 'noviembre' ELSE 'diciembre' END,
    period || '-01',
    strftime('%Y-%m-%dT%H:%M:%SZ', 'now'),
    'confirmed',
    strftime('%Y-%m', period || '-01', '-1 month')
FROM carry_backfill;
-- +goose StatementEnd

DROP TABLE carry_backfill;

-- +goose Down
DELETE FROM incomes WHERE carried_from IS NOT NULL;
DROP INDEX incomes_carried_from_idx;
ALTER TABLE incomes DROP COLUMN carried_from;
