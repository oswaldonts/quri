package summary

import (
	"context"
	"testing"

	"github.com/oswaldoaquinas/go-income-mgr/internal/core/balance"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/budget"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/category"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/expense"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/income"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/money"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/period"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/status"
)

// store is an in-test implementation of every reader the service needs.
type store struct {
	incomes  map[period.Period][]income.Income
	expenses map[period.Period][]expense.Expense
	balances map[period.Period][]balance.Balance
}

func newStore() *store {
	return &store{
		incomes:  map[period.Period][]income.Income{},
		expenses: map[period.Period][]expense.Expense{},
		balances: map[period.Period][]balance.Balance{},
	}
}

type incomeReader struct{ *store }
type expenseReader struct{ *store }
type balanceReader struct{ *store }
type categoryReader struct{}
type budgetReader struct{}

func (r incomeReader) ListByPeriod(_ context.Context, p period.Period) ([]income.Income, error) {
	return r.incomes[p], nil
}
func (r expenseReader) ListByPeriod(_ context.Context, p period.Period) ([]expense.Expense, error) {
	return r.expenses[p], nil
}
func (r balanceReader) ListByPeriod(_ context.Context, p period.Period) ([]balance.Balance, error) {
	return r.balances[p], nil
}
func (categoryReader) List(context.Context, bool) ([]category.Category, error) { return catalog, nil }
func (budgetReader) ListByPeriod(context.Context, period.Period) ([]budget.Budget, error) {
	return nil, nil
}

func newCarryService(s *store) *Service {
	return NewService(incomeReader{s}, expenseReader{s}, balanceReader{s}, categoryReader{}, budgetReader{})
}

func mustP(t *testing.T, s string) period.Period {
	t.Helper()
	p, err := period.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// august reproduces the user's first month: 130 USD and 3018 PEN left.
func august(t *testing.T, s *store) {
	aug := mustP(t, "2026-08")
	s.incomes[aug] = []income.Income{
		{Kind: income.KindSalary, Amount: m(t, "1330.00", money.USD)},
		{Kind: income.KindExchange, Amount: m(t, "3900.00", money.PEN)},
		{Kind: income.KindExtra, Amount: m(t, "118.00", money.PEN), CategoryID: "loans"},
	}
	s.expenses[aug] = []expense.Expense{
		{CategoryID: "exchange", Amount: m(t, "1200.00", money.USD), ExchangeID: "ex-1"},
		{CategoryID: "health-insurance", Amount: m(t, "1000.00", money.PEN)},
	}
}

func availableOf(t *testing.T, svc *Service, p string) map[money.Currency]Available {
	t.Helper()
	as, err := svc.Available(context.Background(), p, "")
	if err != nil {
		t.Fatalf("Available(%s): %v", p, err)
	}
	out := map[money.Currency]Available{}
	for _, a := range as {
		out[a.Currency] = a
	}
	return out
}

func TestAvailableDoesNotCarryFromEarlierMonths(t *testing.T) {
	s := newStore()
	august(t, s)
	svc := newCarryService(s)

	if _, ok := availableOf(t, svc, "2026-09")[money.PEN]; ok {
		t.Error("September has no entries: what August left over only arrives as an income when it is closed")
	}
	pen := availableOf(t, svc, "2026-08")[money.PEN]
	if pen.Available.String() != "3018.00" {
		t.Errorf("August PEN available = %s, want 3018.00", pen.Available)
	}
}

func TestCarryIncomeCountsAsExtra(t *testing.T) {
	s := newStore()
	sep := mustP(t, "2026-09")
	s.incomes[sep] = []income.Income{
		{Kind: income.KindSalary, Amount: m(t, "1000.00", money.PEN)},
		{Kind: income.KindExtra, Amount: m(t, "3018.00", money.PEN), CarriedFrom: "2026-08"},
	}
	s.expenses[sep] = []expense.Expense{{CategoryID: "market", Amount: m(t, "200.00", money.PEN)}}
	svc := newCarryService(s)

	sum, err := svc.Get(context.Background(), "2026-09", "")
	if err != nil {
		t.Fatal(err)
	}
	pen := currencyOf(sum, money.PEN)
	if pen.Income.Extra.String() != "3018.00" || pen.Income.Total.String() != "4018.00" || pen.Available.String() != "3818.00" {
		t.Errorf("September PEN extra/total/available = %s/%s/%s, want 3018.00/4018.00/3818.00",
			pen.Income.Extra, pen.Income.Total, pen.Available)
	}
}

func TestTrendsDoNotInventCarry(t *testing.T) {
	s := newStore()
	august(t, s)
	s.expenses[mustP(t, "2026-09")] = []expense.Expense{{CategoryID: "market", Amount: m(t, "200.00", money.PEN)}}
	svc := newCarryService(s)

	tr, err := svc.Trends(context.Background(), TrendsInput{From: "2026-08", To: "2026-10", Currency: "PEN"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"3018.00", "-200.00", "0.00"}
	for i, p := range tr.Periods {
		if p.Available.String() != want[i] {
			t.Errorf("%s available = %s, want %s", p.Period, p.Available, want[i])
		}
	}
}

func TestProjectedView(t *testing.T) {
	s := newStore()
	august(t, s)
	sep := mustP(t, "2026-09")
	// Planning September: salary and an exchange expected, insurance expected, groceries already done.
	s.incomes[sep] = []income.Income{
		{Kind: income.KindSalary, Amount: m(t, "1330.00", money.USD), Status: status.Planned},
	}
	s.expenses[sep] = []expense.Expense{
		{CategoryID: "health-insurance", Amount: m(t, "1000.00", money.PEN), Status: status.Planned},
		{CategoryID: "market", Amount: m(t, "200.00", money.PEN), Status: status.Confirmed},
	}
	svc := newCarryService(s)
	ctx := context.Background()

	confirmed, _ := svc.Available(ctx, "2026-09", "confirmed")
	projected, _ := svc.Available(ctx, "2026-09", "projected")
	byCurrency := func(as []Available) map[money.Currency]string {
		out := map[money.Currency]string{}
		for _, a := range as {
			out[a.Currency] = a.Available.String()
		}
		return out
	}
	// Confirmed: only the 200 PEN already spent. Projected: also the insurance and the salary.
	if got := byCurrency(confirmed); got[money.PEN] != "-200.00" || got[money.USD] != "" {
		t.Errorf("confirmed = %v", got)
	}
	if got := byCurrency(projected); got[money.PEN] != "-1200.00" || got[money.USD] != "1330.00" {
		t.Errorf("projected = %v", got)
	}

	if _, err := svc.Available(ctx, "2026-09", "maybe"); err == nil {
		t.Error("unknown view must fail")
	}
}
