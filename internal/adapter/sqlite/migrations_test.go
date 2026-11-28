package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

// TestBackfillExchangeExpenses checks that migration 00004 creates the "exchange"
// expense of exchanges registered before it existed.
func TestBackfillExchangeExpenses(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "test.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	fsys, _ := fs.Sub(migrations, "migrations")
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 3); err != nil {
		t.Fatalf("migrate to 3: %v", err)
	}

	// An exchange as it was stored before expenses existed.
	for _, stmt := range []string{
		`INSERT INTO incomes VALUES ('inc-1', '2026-07', 'PEN', 356200, 'exchange', '', '2026-08-01', '2026-08-01T10:00:00Z')`,
		`INSERT INTO exchanges VALUES ('ex-1', '2026-07', 'USD', 109600, 'PEN', 356200, 32500, 'Casa de cambio', '2026-08-01', 'inc-1', '2026-08-01T10:00:00Z')`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("migrate to latest: %v", err)
	}

	var category, currency, exchangeID string
	var amount int64
	err = db.QueryRowContext(ctx, `SELECT category_id, currency, amount_minor, exchange_id FROM expenses`).
		Scan(&category, &currency, &amount, &exchangeID)
	if err != nil {
		t.Fatalf("read backfilled expense: %v", err)
	}
	if category != "exchange" || currency != "USD" || amount != 109600 || exchangeID != "ex-1" {
		t.Errorf("backfilled expense = %s %s %d %s, want exchange USD 109600 ex-1", category, currency, amount, exchangeID)
	}
}

// TestRatePrecisionMigration checks that 00005 rescales rates stored with 4 decimals.
func TestRatePrecisionMigration(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "test.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	fsys, _ := fs.Sub(migrations, "migrations")
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatalf("migrate to 4: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO rates VALUES ('2026-07', 'USD', 'PEN', 32500, '2026-07-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("migrate to latest: %v", err)
	}

	rate, err := NewRateRepository(db).FindRate(ctx, july, "USD", "PEN")
	if err != nil {
		t.Fatalf("FindRate: %v", err)
	}
	if rate.Rate.String() != "3.25" {
		t.Errorf("rate after migration = %s, want 3.25", rate.Rate)
	}
}

// TestCarryIncomesBackfill checks that 00021 gives every month that used to carry the leftover of
// the previous one a real extra income, so the totals stay the same.
func TestCarryIncomesBackfill(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "test.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	fsys, _ := fs.Sub(migrations, "migrations")
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 20); err != nil {
		t.Fatalf("migrate to 20: %v", err)
	}

	// June: salary 1000, spent 400 (600 left). July: spent 100 (500 left). August: real balance 450.
	// September: spent 900 PEN (400 short, nothing carried). USD is used only in June: 50 − 50.
	// An income far ahead is beyond the month in progress: what it leaves over is not carried yet.
	for _, stmt := range []string{
		`INSERT INTO incomes (id, period, currency, amount_minor, kind, description, received_on, created_at, status) VALUES
		   ('i1', '2026-06', 'PEN', 100000, 'salary', '', '2026-06-30', '2026-06-30T10:00:00Z', 'confirmed'),
		   ('i2', '2026-06', 'USD', 5000, 'salary', '', '2026-06-30', '2026-06-30T10:00:00Z', 'confirmed'),
		   ('i3', '2026-06', 'PEN', 99999, 'salary', '', '2026-06-30', '2026-06-30T10:00:00Z', 'planned'),
		   ('i4', '2099-12', 'PEN', 1000, 'salary', '', '2099-12-30', '2026-06-30T10:00:00Z', 'confirmed')`,
		`INSERT INTO expenses (id, period, category_id, currency, amount_minor, description, spent_on, created_at, status, disabled) VALUES
		   ('e1', '2026-06', 'market', 'PEN', 40000, '', '2026-06-10', '2026-06-10T10:00:00Z', 'confirmed', 0),
		   ('e2', '2026-06', 'market', 'USD', 5000, '', '2026-06-10', '2026-06-10T10:00:00Z', 'confirmed', 0),
		   ('e3', '2026-06', 'market', 'PEN', 77777, '', '2026-06-10', '2026-06-10T10:00:00Z', 'confirmed', 1),
		   ('e4', '2026-07', 'market', 'PEN', 10000, '', '2026-07-10', '2026-07-10T10:00:00Z', 'confirmed', 0),
		   ('e5', '2026-09', 'market', 'PEN', 90000, '', '2026-09-10', '2026-09-10T10:00:00Z', 'confirmed', 0)`,
		`INSERT INTO balances (period, currency, amount_minor, updated_at) VALUES ('2026-08', 'PEN', 45000, '2026-08-31T10:00:00Z')`,
		`UPDATE settings SET closed_through = '2026-10'`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed: %v\n%s", err, stmt)
		}
	}

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("migrate to latest: %v", err)
	}

	rows, err := db.QueryContext(ctx, `SELECT period, currency, amount_minor, kind, status, description, carried_from, received_on
		FROM incomes WHERE carried_from IS NOT NULL ORDER BY period, currency`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var period, currency, kind, status, description, from, receivedOn string
		var amount int64
		if err := rows.Scan(&period, &currency, &amount, &kind, &status, &description, &from, &receivedOn); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %s %d %s %s %q from %s on %s", period, currency, amount, kind, status, description, from, receivedOn))
	}
	// Only the months that really had money left: no USD, and nothing after September's shortfall.
	want := []string{
		`2026-07 PEN 60000 extra confirmed "Sobrante de junio" from 2026-06 on 2026-07-01`,
		`2026-08 PEN 50000 extra confirmed "Sobrante de julio" from 2026-07 on 2026-08-01`,
		`2026-09 PEN 45000 extra confirmed "Sobrante de agosto" from 2026-08 on 2026-09-01`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("carried incomes =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
