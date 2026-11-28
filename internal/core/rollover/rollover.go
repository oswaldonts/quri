// Package rollover closes and reopens months. Closing a month turns what it leaves over into an
// "Extra" income of the next one, so the money keeps adding up without any hidden carry-over.
package rollover

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/oswaldoaquinas/go-income-mgr/internal/core/income"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/money"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/period"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/settings"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/status"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/summary"
)

var (
	// ErrInvalidInput wraps a bad period.
	ErrInvalidInput = errors.New("invalid input")
	// ErrState means the month can't be closed or reopened in the state it is in.
	ErrState = errors.New("the month is not in a state to do that")
)

// Summaries is what the service needs to know how much a month left over.
type Summaries interface {
	Get(ctx context.Context, periodStr, viewStr string) (summary.Summary, error)
}

// SettingsReader gives the last period closed.
type SettingsReader interface {
	Get(ctx context.Context) (settings.Settings, error)
}

// Repository persists the effects of closing and reopening, each as a single change.
type Repository interface {
	// Close replaces the incomes carried from the period by carries and records the period as
	// the last one closed.
	Close(ctx context.Context, from period.Period, carries []income.Income) error
	// Reopen removes the incomes carried from the period and records the one before it as the
	// last one closed.
	Reopen(ctx context.Context, from period.Period) error
}

// Shortfall is a currency that ran out of money in the month: nothing is carried, and the user
// should know the next month starts without covering it.
type Shortfall struct {
	Currency money.Currency
	Amount   money.Money // negative
}

// Closed is the outcome of closing a month.
type Closed struct {
	Period     period.Period
	Carried    []income.Income // the extras created in the next period
	Shortfalls []Shortfall
}

// Service holds the use cases.
type Service struct {
	summaries Summaries
	settings  SettingsReader
	repo      Repository
	now       func() time.Time
	newID     func() string
}

// NewService returns a Service.
func NewService(summaries Summaries, settings SettingsReader, repo Repository) *Service {
	return &Service{summaries: summaries, settings: settings, repo: repo, now: time.Now, newID: rand.Text}
}

// Close finishes the month: what it left over in each currency (its real balance if registered,
// otherwise the available money) becomes an extra income of the next month. Currencies without
// money left carry nothing; the ones that ended short are reported.
func (s *Service) Close(ctx context.Context, periodStr string) (Closed, error) {
	p, err := period.Parse(periodStr)
	if err != nil {
		return Closed{}, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	cur, err := s.settings.Get(ctx)
	if err != nil {
		return Closed{}, err
	}
	if cur.ClosedThrough != "" {
		last, err := period.Parse(cur.ClosedThrough)
		if err != nil {
			return Closed{}, fmt.Errorf("closed period %q: %w", cur.ClosedThrough, err)
		}
		if p.Compare(last) <= 0 {
			return Closed{}, fmt.Errorf("%w: %s is already closed", ErrState, p)
		}
	}

	sum, err := s.summaries.Get(ctx, p.String(), string(summary.ViewConfirmed))
	if err != nil {
		return Closed{}, err
	}
	out := Closed{Period: p}
	next := p.Next()
	now := s.now()
	for _, cs := range sum.Currencies {
		left := cs.Available
		if cs.Real != nil {
			left = *cs.Real
		}
		switch {
		case left.IsPositive():
			out.Carried = append(out.Carried, income.Income{
				ID:          s.newID(),
				Period:      next,
				Amount:      left,
				Kind:        income.KindExtra,
				Status:      status.Confirmed,
				CarriedFrom: p.String(),
				Description: "Sobrante de " + monthName(p.Month()),
				ReceivedOn:  time.Date(next.Year(), next.Month(), 1, 0, 0, 0, 0, time.UTC),
				CreatedAt:   now,
			})
		case left.Amount() < 0:
			out.Shortfalls = append(out.Shortfalls, Shortfall{Currency: cs.Currency, Amount: left})
		}
	}
	if err := s.repo.Close(ctx, p, out.Carried); err != nil {
		return Closed{}, fmt.Errorf("close %s: %w", p, err)
	}
	return out, nil
}

// Reopen undoes closing the last closed month: the extras it created are removed.
func (s *Service) Reopen(ctx context.Context, periodStr string) error {
	p, err := period.Parse(periodStr)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	cur, err := s.settings.Get(ctx)
	if err != nil {
		return err
	}
	if cur.ClosedThrough != p.String() {
		return fmt.Errorf("%w: %s is not the last month closed", ErrState, p)
	}
	if err := s.repo.Reopen(ctx, p); err != nil {
		return fmt.Errorf("reopen %s: %w", p, err)
	}
	return nil
}

func monthName(m time.Month) string {
	return [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto",
		"septiembre", "octubre", "noviembre", "diciembre"}[m-1]
}
