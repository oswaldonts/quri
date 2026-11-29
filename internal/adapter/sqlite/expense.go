package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/oswaldoaquinas/go-income-mgr/internal/adapter/sqlite/sqlitedb"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/expense"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/money"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/period"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/status"
)

// Compile-time check that ExpenseRepository implements the core port.
var _ expense.Repository = (*ExpenseRepository)(nil)

// ExpenseRepository stores expenses and their tags in SQLite.
type ExpenseRepository struct {
	db *sql.DB
	q  *sqlitedb.Queries
}

// NewExpenseRepository returns a repository backed by db.
func NewExpenseRepository(db *sql.DB) *ExpenseRepository {
	return &ExpenseRepository{db: db, q: sqlitedb.New(db)}
}

// Save inserts the expense and its tags in one transaction.
func (r *ExpenseRepository) Save(ctx context.Context, e expense.Expense) error {
	return r.SaveAll(ctx, []expense.Expense{e})
}

// SaveAll inserts every expense with its tags in one transaction: all or none.
func (r *ExpenseRepository) SaveAll(ctx context.Context, es []expense.Expense) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	q := r.q.WithTx(tx)
	for _, e := range es {
		if err := insertExpense(ctx, q, e); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListByPeriod returns the expenses of the period ordered by date, with their tags.
func (r *ExpenseRepository) ListByPeriod(ctx context.Context, p period.Period) ([]expense.Expense, error) {
	rows, err := r.q.ListExpensesByPeriod(ctx, p.String())
	if err != nil {
		return nil, err
	}
	tagRows, err := r.q.ListExpenseTagsByPeriod(ctx, p.String())
	if err != nil {
		return nil, err
	}
	// Two queries instead of one per expense: all tags of the period, grouped in memory.
	tags := make(map[string][]string)
	for _, t := range tagRows {
		tags[t.ExpenseID] = append(tags[t.ExpenseID], t.Tag)
	}

	out := make([]expense.Expense, 0, len(rows))
	for _, row := range rows {
		e, err := toExpense(row)
		if err != nil {
			return nil, err
		}
		e.Tags = tags[e.ID]
		out = append(out, e)
	}
	return out, nil
}

// insertExpense inserts the expense and its tags. It is shared with ExchangeRepository;
// callers run it inside a transaction.
func insertExpense(ctx context.Context, q *sqlitedb.Queries, e expense.Expense) error {
	if err := q.InsertExpense(ctx, sqlitedb.InsertExpenseParams{
		ID:          e.ID,
		Period:      e.Period.String(),
		CategoryID:  e.CategoryID,
		Currency:    string(e.Amount.Currency()),
		AmountMinor: e.Amount.Amount(),
		Description: e.Description,
		SpentOn:     e.SpentOn.Format(time.DateOnly),
		ExchangeID:  sql.NullString{String: e.ExchangeID, Valid: e.ExchangeID != ""},
		CreatedAt:   formatTime(e.CreatedAt),
		Status:      storedStatus(e.Status),
		AccountID:   sql.NullString{String: e.AccountID, Valid: e.AccountID != ""},
		SeriesID:    sql.NullString{String: e.SeriesID, Valid: e.SeriesID != ""},
		SeriesNo:    sql.NullInt64{Int64: int64(e.SeriesNo), Valid: e.SeriesID != ""},
		SeriesTotal: sql.NullInt64{Int64: int64(e.SeriesTotal), Valid: e.SeriesID != ""},
		ConfirmedAt: confirmedAt(e.Status, e.CreatedAt),
	}); err != nil {
		return fmt.Errorf("insert expense: %w", err)
	}
	for _, tag := range e.Tags {
		if err := q.InsertExpenseTag(ctx, sqlitedb.InsertExpenseTagParams{ExpenseID: e.ID, Tag: tag}); err != nil {
			return fmt.Errorf("insert tag %q: %w", tag, err)
		}
	}
	return nil
}

func toExpense(row sqlitedb.Expense) (expense.Expense, error) {
	p, err := period.Parse(row.Period)
	if err != nil {
		return expense.Expense{}, fmt.Errorf("expense row: %w", err)
	}
	currency, err := money.ParseCurrency(row.Currency)
	if err != nil {
		return expense.Expense{}, fmt.Errorf("expense row: %w", err)
	}
	amount, err := money.New(row.AmountMinor, currency)
	if err != nil {
		return expense.Expense{}, fmt.Errorf("expense row: %w", err)
	}
	spentOn, err := time.Parse(time.DateOnly, row.SpentOn)
	if err != nil {
		return expense.Expense{}, fmt.Errorf("expense row: %w", err)
	}
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return expense.Expense{}, fmt.Errorf("expense row: %w", err)
	}
	return expense.Expense{
		ID:          row.ID,
		Period:      p,
		CategoryID:  row.CategoryID,
		Amount:      amount,
		Description: row.Description,
		SpentOn:     spentOn,
		ExchangeID:  row.ExchangeID.String, // "" when NULL
		Status:      status.Status(row.Status),
		AccountID:   row.AccountID.String, // "" when NULL
		Disabled:    row.Disabled != 0,
		SeriesID:    row.SeriesID.String, // "" when NULL
		SeriesNo:    int(row.SeriesNo.Int64),
		SeriesTotal: int(row.SeriesTotal.Int64),
		CreatedAt:   createdAt,
	}, nil
}

// Get returns expense.ErrNotFound if no expense has the ID.
func (r *ExpenseRepository) Get(ctx context.Context, id string) (expense.Expense, error) {
	row, err := r.q.GetExpense(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return expense.Expense{}, fmt.Errorf("%w: %q", expense.ErrNotFound, id)
	}
	if err != nil {
		return expense.Expense{}, err
	}
	e, err := toExpense(row)
	if err != nil {
		return expense.Expense{}, err
	}
	if e.Tags, err = r.q.ListExpenseTags(ctx, id); err != nil {
		return expense.Expense{}, err
	}
	return e, nil
}

// Update replaces the editable fields and all the tags of an expense, atomically.
func (r *ExpenseRepository) Update(ctx context.Context, e expense.Expense) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	q := r.q.WithTx(tx)
	n, err := q.UpdateExpense(ctx, sqlitedb.UpdateExpenseParams{
		CategoryID:  e.CategoryID,
		Currency:    string(e.Amount.Currency()),
		AmountMinor: e.Amount.Amount(),
		Description: e.Description,
		SpentOn:     e.SpentOn.Format(time.DateOnly),
		Status:      storedStatus(e.Status),
		AccountID:   sql.NullString{String: e.AccountID, Valid: e.AccountID != ""},
		Disabled:    boolToInt(e.Disabled),
		Now:         nowText(),
		ID:          e.ID,
	})
	if err := notFoundIfNone(n, err, expense.ErrNotFound, e.ID); err != nil {
		return err
	}
	if err := q.DeleteExpenseTags(ctx, e.ID); err != nil {
		return err
	}
	for _, tag := range e.Tags {
		if err := q.InsertExpenseTag(ctx, sqlitedb.InsertExpenseTagParams{ExpenseID: e.ID, Tag: tag}); err != nil {
			return fmt.Errorf("insert tag %q: %w", tag, err)
		}
	}
	return tx.Commit()
}

// Delete removes an expense; its tags go away through ON DELETE CASCADE.
func (r *ExpenseRepository) Delete(ctx context.Context, id string) error {
	n, err := r.q.DeleteExpense(ctx, id)
	return notFoundIfNone(n, err, expense.ErrNotFound, id)
}

// StartSeries stores first's series fields (none clears them) and inserts the following occurrences, atomically.
func (r *ExpenseRepository) StartSeries(ctx context.Context, first expense.Expense, following []expense.Expense) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	q := r.q.WithTx(tx)
	n, err := q.SetExpenseSeries(ctx, sqlitedb.SetExpenseSeriesParams{
		SeriesID:    sql.NullString{String: first.SeriesID, Valid: first.SeriesID != ""},
		SeriesNo:    sql.NullInt64{Int64: int64(first.SeriesNo), Valid: first.SeriesID != ""},
		SeriesTotal: sql.NullInt64{Int64: int64(first.SeriesTotal), Valid: first.SeriesID != ""},
		ID:          first.ID,
	})
	if err := notFoundIfNone(n, err, expense.ErrNotFound, first.ID); err != nil {
		return err
	}
	for _, e := range following {
		if err := insertExpense(ctx, q, e); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteSeriesFrom removes the occurrences of the series from the period on.
func (r *ExpenseRepository) DeleteSeriesFrom(ctx context.Context, seriesID string, from period.Period) error {
	_, err := r.q.DeleteSeriesFrom(ctx, sqlitedb.DeleteSeriesFromParams{
		SeriesID: sql.NullString{String: seriesID, Valid: true},
		Period:   from.String(),
	})
	return err
}

// confirmedAt is the confirmation time stored with a new row: its creation when it starts confirmed.
func confirmedAt(st status.Status, createdAt time.Time) sql.NullString {
	if st != status.Confirmed {
		return sql.NullString{}
	}
	return sql.NullString{String: formatTime(createdAt), Valid: true}
}

// nowText is the current time as stored, used when an update confirms a planned row.
func nowText() sql.NullString {
	return sql.NullString{String: formatTime(time.Now().UTC()), Valid: true}
}
