-- An extra of its own for what exchanges returned over the rate (a better rate than the month's).
-- The kind column only allows salary/extra/exchange and SQLite can't relax a CHECK in place, so it is
-- stored as an extra flagged exchange_gain and the adapter exposes it as its own kind.

-- +goose Up
ALTER TABLE incomes ADD COLUMN exchange_gain INTEGER NOT NULL DEFAULT 0 CHECK (exchange_gain IN (0, 1));

-- +goose Down
ALTER TABLE incomes DROP COLUMN exchange_gain;
