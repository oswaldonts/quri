package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/oswaldoaquinas/go-income-mgr/internal/core/account"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/expense"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/money"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/status"
)

// A planned expense registered before the balance was typed is deducted once it is confirmed.
func TestConfirmingPlannedExpenseChargesTheAccount(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	accounts, expenses := NewAccountRepository(db), NewExpenseRepository(db)

	typedAt := now
	acc := account.Account{ID: "acc-1", Name: "BCP", Kind: account.Bank, Amount: mustMoney(t, "1000.00", money.PEN), UpdatedAt: typedAt}
	if err := accounts.Save(ctx, acc); err != nil {
		t.Fatal(err)
	}
	planned := expense.Expense{
		ID: "exp-1", Period: july, CategoryID: "loans", Amount: mustMoney(t, "210.00", money.PEN),
		SpentOn: typedAt, CreatedAt: typedAt.Add(-48 * time.Hour), Status: status.Planned, AccountID: "acc-1",
	}
	if err := expenses.Save(ctx, planned); err != nil {
		t.Fatal(err)
	}
	if got, err := expenses.ChargedSince(ctx, "acc-1", money.PEN, typedAt); err != nil || got.Amount() != 0 {
		t.Fatalf("planned: charged = %v, %v; want 0", got, err)
	}

	planned.Status = status.Confirmed
	if err := expenses.Update(ctx, planned); err != nil {
		t.Fatal(err)
	}
	got, err := expenses.ChargedSince(ctx, "acc-1", money.PEN, typedAt)
	if err != nil || got.String() != "210.00" {
		t.Fatalf("confirmed: charged = %v, %v; want 210.00", got, err)
	}
}
