-- An exchange can carry the extra the real market rate gave over the registered one: the amount and
-- the income it generated. confirmed_at records when a planned expense or exchange was confirmed,
-- because an account balance only deducts what was confirmed after the balance was typed.

-- +goose Up
ALTER TABLE exchanges ADD COLUMN gain_minor INTEGER NOT NULL DEFAULT 0 CHECK (gain_minor >= 0);
ALTER TABLE exchanges ADD COLUMN gain_income_id TEXT REFERENCES incomes(id);
ALTER TABLE exchanges ADD COLUMN confirmed_at TEXT;
ALTER TABLE expenses ADD COLUMN confirmed_at TEXT;

-- +goose Down
ALTER TABLE expenses DROP COLUMN confirmed_at;
ALTER TABLE exchanges DROP COLUMN confirmed_at;
ALTER TABLE exchanges DROP COLUMN gain_income_id;
ALTER TABLE exchanges DROP COLUMN gain_minor;
