package summary

import (
	"context"
	"fmt"
	"slices"

	"github.com/oswaldoaquinas/go-income-mgr/internal/core/balance"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/expense"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/income"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/period"
)

// movements reads what changes the money of a period, as seen from the view.
func (s *Service) movements(ctx context.Context, p period.Period, view View) ([]income.Income, []expense.Expense, []balance.Balance, error) {
	incomes, err := s.incomes.ListByPeriod(ctx, p)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("list incomes: %w", err)
	}
	expenses, err := s.expenses.ListByPeriod(ctx, p)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("list expenses: %w", err)
	}
	balances, err := s.balances.ListByPeriod(ctx, p)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("list balances: %w", err)
	}
	expenses = slices.DeleteFunc(slices.Clone(expenses), func(e expense.Expense) bool { return e.Disabled })
	incomes, expenses = view.filter(incomes, expenses)
	return incomes, expenses, balances, nil
}
