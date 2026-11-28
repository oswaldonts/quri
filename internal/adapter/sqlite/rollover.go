package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/oswaldoaquinas/go-income-mgr/internal/adapter/sqlite/sqlitedb"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/income"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/period"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/rollover"
)

// Compile-time check that RolloverRepository implements the core port.
var _ rollover.Repository = (*RolloverRepository)(nil)

// RolloverRepository stores the effects of closing and reopening months.
type RolloverRepository struct {
	db *sql.DB
}

// NewRolloverRepository returns a repository backed by db.
func NewRolloverRepository(db *sql.DB) *RolloverRepository { return &RolloverRepository{db: db} }

// Close replaces the incomes carried from the period and records it as the last one closed.
func (r *RolloverRepository) Close(ctx context.Context, from period.Period, carries []income.Income) error {
	return r.inTx(ctx, func(q *sqlitedb.Queries) error {
		if err := q.DeleteCarryIncomes(ctx, sql.NullString{String: from.String(), Valid: true}); err != nil {
			return err
		}
		for _, in := range carries {
			if err := insertIncome(ctx, q, in); err != nil {
				return err
			}
		}
		return setClosedThrough(ctx, q, from.String())
	})
}

// Reopen removes the incomes carried from the period and records the previous one as the last closed.
func (r *RolloverRepository) Reopen(ctx context.Context, from period.Period) error {
	return r.inTx(ctx, func(q *sqlitedb.Queries) error {
		if err := q.DeleteCarryIncomes(ctx, sql.NullString{String: from.String(), Valid: true}); err != nil {
			return err
		}
		return setClosedThrough(ctx, q, from.Shift(-1).String())
	})
}

func setClosedThrough(ctx context.Context, q *sqlitedb.Queries, p string) error {
	cur, err := q.GetSettings(ctx)
	if err != nil {
		return err
	}
	return q.UpdateSettings(ctx, sqlitedb.UpdateSettingsParams{
		DefaultCurrency: cur.DefaultCurrency,
		ClosedThrough:   sql.NullString{String: p, Valid: true},
	})
}

func (r *RolloverRepository) inTx(ctx context.Context, fn func(q *sqlitedb.Queries) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(sqlitedb.New(tx)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
