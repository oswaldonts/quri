package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/oswaldoaquinas/go-income-mgr/internal/adapter/sqlite/sqlitedb"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/income"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/money"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/period"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/status"
)

// Compile-time check that IncomeRepository implements the core port.
var _ income.Repository = (*IncomeRepository)(nil)

// IncomeRepository stores incomes in SQLite.
type IncomeRepository struct {
	q *sqlitedb.Queries
}

// NewIncomeRepository returns a repository backed by db.
func NewIncomeRepository(db *sql.DB) *IncomeRepository {
	return &IncomeRepository{q: sqlitedb.New(db)}
}

// Save inserts the income.
func (r *IncomeRepository) Save(ctx context.Context, in income.Income) error {
	return insertIncome(ctx, r.q, in)
}

// ListByPeriod returns the incomes of the period ordered by date.
func (r *IncomeRepository) ListByPeriod(ctx context.Context, p period.Period) ([]income.Income, error) {
	rows, err := r.q.ListIncomesByPeriod(ctx, p.String())
	if err != nil {
		return nil, err
	}
	out := make([]income.Income, 0, len(rows))
	for _, row := range rows {
		in, err := toIncome(row)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, nil
}

// insertIncome is shared with ExchangeRepository, which inserts inside a transaction.
// An exchange gain is stored as an extra with its flag set: the kind column can't take a new value
// without rebuilding the table.
func storedKind(k income.Kind) string {
	if k == income.KindExchangeGain {
		return string(income.KindExtra)
	}
	return string(k)
}

func exchangeGainFlag(k income.Kind) int64 {
	if k == income.KindExchangeGain {
		return 1
	}
	return 0
}

func incomeKind(stored string, exchangeGain int64) income.Kind {
	if exchangeGain != 0 {
		return income.KindExchangeGain
	}
	return income.Kind(stored)
}

func insertIncome(ctx context.Context, q *sqlitedb.Queries, in income.Income) error {
	return q.InsertIncome(ctx, sqlitedb.InsertIncomeParams{
		ID:           in.ID,
		Period:       in.Period.String(),
		Currency:     string(in.Amount.Currency()),
		AmountMinor:  in.Amount.Amount(),
		Kind:         storedKind(in.Kind),
		Description:  in.Description,
		ReceivedOn:   in.ReceivedOn.Format(time.DateOnly),
		CreatedAt:    formatTime(in.CreatedAt),
		CategoryID:   sql.NullString{String: in.CategoryID, Valid: in.CategoryID != ""},
		Status:       storedStatus(in.Status),
		CarriedFrom:  sql.NullString{String: in.CarriedFrom, Valid: in.CarriedFrom != ""},
		ExchangeGain: exchangeGainFlag(in.Kind),
	})
}

func toIncome(row sqlitedb.Income) (income.Income, error) {
	p, err := period.Parse(row.Period)
	if err != nil {
		return income.Income{}, fmt.Errorf("income row: %w", err)
	}
	currency, err := money.ParseCurrency(row.Currency)
	if err != nil {
		return income.Income{}, fmt.Errorf("income row: %w", err)
	}
	amount, err := money.New(row.AmountMinor, currency)
	if err != nil {
		return income.Income{}, fmt.Errorf("income row: %w", err)
	}
	receivedOn, err := time.Parse(time.DateOnly, row.ReceivedOn)
	if err != nil {
		return income.Income{}, fmt.Errorf("income row: %w", err)
	}
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return income.Income{}, fmt.Errorf("income row: %w", err)
	}
	return income.Income{
		ID:          row.ID,
		Period:      p,
		Amount:      amount,
		Kind:        incomeKind(row.Kind, row.ExchangeGain),
		CategoryID:  row.CategoryID.String, // "" when NULL
		Status:      status.Status(row.Status),
		CarriedFrom: row.CarriedFrom.String,
		Description: row.Description,
		ReceivedOn:  receivedOn,
		CreatedAt:   createdAt,
	}, nil
}

// Get returns income.ErrNotFound if no income has the ID.
func (r *IncomeRepository) Get(ctx context.Context, id string) (income.Income, error) {
	row, err := r.q.GetIncome(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return income.Income{}, fmt.Errorf("%w: %q", income.ErrNotFound, id)
	}
	if err != nil {
		return income.Income{}, err
	}
	return toIncome(row)
}

// Update replaces the editable fields of an income.
func (r *IncomeRepository) Update(ctx context.Context, in income.Income) error {
	return updateIncome(ctx, r.q, in)
}

func updateIncome(ctx context.Context, q *sqlitedb.Queries, in income.Income) error {
	n, err := q.UpdateIncome(ctx, sqlitedb.UpdateIncomeParams{
		Currency:     string(in.Amount.Currency()),
		AmountMinor:  in.Amount.Amount(),
		Kind:         storedKind(in.Kind),
		Description:  in.Description,
		ReceivedOn:   in.ReceivedOn.Format(time.DateOnly),
		CategoryID:   sql.NullString{String: in.CategoryID, Valid: in.CategoryID != ""},
		Status:       storedStatus(in.Status),
		ExchangeGain: exchangeGainFlag(in.Kind),
		ID:           in.ID,
	})
	return notFoundIfNone(n, err, income.ErrNotFound, in.ID)
}

// Delete removes an income.
func (r *IncomeRepository) Delete(ctx context.Context, id string) error {
	n, err := r.q.DeleteIncome(ctx, id)
	return notFoundIfNone(n, err, income.ErrNotFound, id)
}

// notFoundIfNone turns "no row affected" into the given not-found error.
func notFoundIfNone(rows int64, err error, notFound error, id string) error {
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("%w: %q", notFound, id)
	}
	return nil
}
