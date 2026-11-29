package exchange

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oswaldoaquinas/go-income-mgr/internal/core/account"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/category"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/currency"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/expense"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/income"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/money"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/period"
	"github.com/oswaldoaquinas/go-income-mgr/internal/core/status"
)

const maxDescriptionLength = 200

// RateRepository stores one rate per period and currency pair.
type RateRepository interface {
	// SaveRate creates or replaces the rate for its period and pair.
	SaveRate(ctx context.Context, r PeriodRate) error
	// FindRate returns the rate of the period or, when it has none, the latest earlier one of the
	// pair: the rate rarely changes, so a month starts with the last one used. It returns
	// ErrRateNotFound when the pair never had a rate.
	FindRate(ctx context.Context, p period.Period, from, to money.Currency) (PeriodRate, error)
	// DeleteRate returns ErrRateNotFound when no rate was set.
	DeleteRate(ctx context.Context, p period.Period, from, to money.Currency) error
}

// Repository stores exchanges.
type Repository interface {
	// Save stores the exchange together with the income and the expense it generates, atomically.
	Save(ctx context.Context, e Exchange, in income.Income, out expense.Expense, gain *income.Income) error
	// Get returns ErrNotFound if no exchange has the ID.
	Get(ctx context.Context, id string) (Exchange, error)
	// ListByPeriod returns the exchanges of the period ordered by date.
	ListByPeriod(ctx context.Context, p period.Period) ([]Exchange, error)
	// Delete removes the exchange with its incomes and expense, atomically.
	Delete(ctx context.Context, e Exchange) error
	// Update replaces the exchange, its income (by ID) and its expense (by exchange ID), atomically.
	// A nil gain removes the extra income the exchange had, if any.
	Update(ctx context.Context, e Exchange, in income.Income, out expense.Expense, gain *income.Income) error
}

// Service holds the rate and exchange use cases.
type Service struct {
	rates      RateRepository
	exchanges  Repository
	categories expense.CategoryResolver
	accounts   expense.AccountResolver
	currencies currency.Checker
	now        func() time.Time
	newID      func() string
}

// NewService returns a Service. categories provides the system category that
// receives the source side of each exchange; accounts resolves the optional accounts it moves money between.
func NewService(rates RateRepository, exchanges Repository, categories expense.CategoryResolver, accounts expense.AccountResolver, currencies currency.Checker) *Service {
	return &Service{
		rates:      rates,
		exchanges:  exchanges,
		categories: categories,
		accounts:   accounts,
		currencies: currencies,
		now:        time.Now,
		newID:      rand.Text,
	}
}

// PairInput identifies a currency pair within a period.
type PairInput struct {
	Period string // YYYY-MM
	From   string // ISO 4217 code of the source currency
	To     string // ISO 4217 code of the target currency
}

// SetRateInput carries a new rate for a period and pair.
type SetRateInput struct {
	PairInput
	Rate string // decimal with up to 4 places, e.g. "3.25"
}

// SetRate creates or updates the rate of a period and pair.
// Exchanges already registered keep the rate they were made with.
func (s *Service) SetRate(ctx context.Context, in SetRateInput) (PeriodRate, error) {
	p, from, to, err := parsePair(in.PairInput)
	if err != nil {
		return PeriodRate{}, err
	}
	if err := s.requirePair(ctx, from, to); err != nil {
		return PeriodRate{}, err
	}
	rate, err := money.ParseRate(in.Rate)
	if err != nil {
		return PeriodRate{}, invalid(err)
	}

	r := PeriodRate{Period: p, From: from, To: to, Rate: rate, UpdatedAt: s.now().UTC()}
	if err := s.rates.SaveRate(ctx, r); err != nil {
		return PeriodRate{}, fmt.Errorf("save rate: %w", err)
	}
	return r, nil
}

// Rate returns the rate of a period and pair, or ErrRateNotFound.
func (s *Service) Rate(ctx context.Context, in PairInput) (PeriodRate, error) {
	p, from, to, err := parsePair(in)
	if err != nil {
		return PeriodRate{}, err
	}
	return s.findRate(ctx, p, from, to)
}

// DeleteRate removes the rate of a period and pair. Exchanges already registered
// keep the rate they were made with.
func (s *Service) DeleteRate(ctx context.Context, in PairInput) error {
	p, from, to, err := parsePair(in)
	if err != nil {
		return err
	}
	if err := s.rates.DeleteRate(ctx, p, from, to); err != nil {
		if errors.Is(err, ErrRateNotFound) {
			return fmt.Errorf("%w: no %s→%s rate set for period %s", ErrRateNotFound, from, to, p)
		}
		return err
	}
	return nil
}

// RegisterInput carries the raw values of a new exchange.
type RegisterInput struct {
	PairInput
	Amount string // amount spent in the source currency, e.g. "1096.00"
	// Received is the amount really received in the target currency, when the market rate gave
	// more than the registered one; the difference becomes an extra income. Optional.
	Received    string
	Description string // optional, up to 200 characters
	ExchangedOn string // YYYY-MM-DD
	Status      string // "planned" or "confirmed" (default)
	// FromAccountID and ToAccountID are the optional accounts the source money comes out of and
	// the converted amount goes into; each must be in its side's currency.
	FromAccountID string
	ToAccountID   string
}

// Register converts Amount with the period rate and stores, in one transaction, the
// exchange, an expense of Amount in the exchange category (source currency) and an
// income of the converted amount (target currency).
func (s *Service) Register(ctx context.Context, in RegisterInput) (Exchange, error) {
	p, from, to, err := parsePair(in.PairInput)
	if err != nil {
		return Exchange{}, err
	}
	if err := s.requirePair(ctx, from, to); err != nil {
		return Exchange{}, err
	}

	amount, err := money.Parse(in.Amount, from)
	if err != nil {
		return Exchange{}, invalid(err)
	}
	if !amount.IsPositive() {
		return Exchange{}, invalid(errors.New("amount must be greater than zero"))
	}

	description := strings.TrimSpace(in.Description)
	if utf8.RuneCountInString(description) > maxDescriptionLength {
		return Exchange{}, invalid(fmt.Errorf("description longer than %d characters", maxDescriptionLength))
	}

	exchangedOn, err := time.Parse(time.DateOnly, in.ExchangedOn)
	if err != nil {
		return Exchange{}, invalid(fmt.Errorf("exchanged_on %q (want YYYY-MM-DD)", in.ExchangedOn))
	}

	st, err := status.Parse(in.Status)
	if err != nil {
		return Exchange{}, invalid(err)
	}

	pr, err := s.findRate(ctx, p, from, to)
	if err != nil {
		return Exchange{}, err
	}

	converted, err := amount.Convert(pr.Rate, to)
	if err != nil {
		return Exchange{}, invalid(err)
	}
	if !converted.IsPositive() {
		return Exchange{}, invalid(fmt.Errorf("%s %s converts to %s %s", amount, from, converted, to))
	}

	gain, err := s.gain(in.Received, converted)
	if err != nil {
		return Exchange{}, err
	}

	fromAccount, err := s.checkAccount(ctx, in.FromAccountID, from)
	if err != nil {
		return Exchange{}, err
	}
	toAccount, err := s.checkAccount(ctx, in.ToAccountID, to)
	if err != nil {
		return Exchange{}, err
	}

	// The source amount is an expense in the system exchange category of the period.
	if _, err := s.categories.EnsureInPeriod(ctx, p, category.ExchangeCategoryID); err != nil {
		return Exchange{}, fmt.Errorf("exchange category: %w", err)
	}

	ex := Exchange{
		ID:          s.newID(),
		Period:      p,
		From:        amount,
		To:          converted,
		Rate:        pr.Rate,
		Description: description,
		ExchangedOn: exchangedOn,
		IncomeID:    s.newID(),
		Gain:        gain,
		Status:      st,
		CreatedAt:   s.now().UTC(),

		FromAccountID: fromAccount,
		ToAccountID:   toAccount,
	}
	if gain.IsPositive() {
		ex.GainIncomeID = s.newID()
	}
	inc, out, gainInc := derived(ex, s.newID())

	if err := s.exchanges.Save(ctx, ex, inc, out, gainInc); err != nil {
		return Exchange{}, fmt.Errorf("save exchange: %w", err)
	}
	return ex, nil
}

// gain returns what received exceeds converted by (zero money when received is empty or not larger).
func (s *Service) gain(received string, converted money.Money) (money.Money, error) {
	received = strings.TrimSpace(received)
	if received == "" {
		return money.Zero(converted.Currency()), nil
	}
	got, err := money.Parse(received, converted.Currency())
	if err != nil {
		return money.Money{}, invalid(err)
	}
	if got.Amount() <= converted.Amount() {
		return money.Zero(converted.Currency()), nil
	}
	return got.Sub(converted)
}

// realRate is the rate the money really got: received over spent, truncated to 4 decimals.
func realRate(from, received money.Money) money.Rate {
	n := new(big.Int).Mul(big.NewInt(received.Amount()), big.NewInt(10_000))
	n.Quo(n, big.NewInt(from.Amount()))
	r, err := money.NewRate(n.Int64() * 10_000)
	if err != nil {
		return money.Rate{}
	}
	return r
}

// derived builds the income (target currency), the expense (source currency, system exchange
// category) and, when the money received beat the rate, the extra income for the difference.
// They share the exchange's date and status.
func derived(ex Exchange, expenseID string) (income.Income, expense.Expense, *income.Income) {
	inc := income.Income{
		ID:          ex.IncomeID,
		Period:      ex.Period,
		Amount:      ex.To,
		Kind:        income.KindExchange,
		Description: fmt.Sprintf("Exchange %s %s at %s", ex.From, ex.From.Currency(), ex.Rate),
		ReceivedOn:  ex.ExchangedOn,
		Status:      ex.Status,
		CreatedAt:   ex.CreatedAt,
	}
	out := expense.Expense{
		ID:          expenseID,
		Period:      ex.Period,
		CategoryID:  category.ExchangeCategoryID,
		Amount:      ex.From,
		Description: fmt.Sprintf("Exchange to %s %s at %s", ex.To, ex.To.Currency(), ex.Rate),
		SpentOn:     ex.ExchangedOn,
		ExchangeID:  ex.ID,
		Status:      ex.Status,
		CreatedAt:   ex.CreatedAt,
		AccountID:   ex.FromAccountID,
	}
	var gain *income.Income
	if ex.GainIncomeID != "" && ex.Gain.IsPositive() {
		received, _ := ex.To.Add(ex.Gain)
		gain = &income.Income{
			ID:          ex.GainIncomeID,
			Period:      ex.Period,
			Amount:      ex.Gain,
			Kind:        income.KindExchangeGain,
			Description: fmt.Sprintf("Exchange %s %s at %s", ex.From, ex.From.Currency(), realRate(ex.From, received)),
			ReceivedOn:  ex.ExchangedOn,
			Status:      ex.Status,
			CreatedAt:   ex.CreatedAt,
		}
	}
	return inc, out, gain
}

// UpdateInput is a partial update of an exchange: nil fields keep their value.
type UpdateInput struct {
	Amount      *string // source amount; the target is recomputed with the exchange's own rate
	Received    *string // amount really received; "" removes the extra income
	Description *string
	ExchangedOn *string
	Status      *string
	// FromAccountID and ToAccountID change the accounts; "" removes them.
	FromAccountID *string
	ToAccountID   *string
}

// Update changes an exchange of the period together with its income and expense,
// e.g. to confirm a planned exchange with the amount really exchanged. The rate
// stays the one the exchange was registered with.
func (s *Service) Update(ctx context.Context, periodStr, id string, in UpdateInput) (Exchange, error) {
	p, err := period.Parse(periodStr)
	if err != nil {
		return Exchange{}, invalid(err)
	}
	ex, err := s.exchanges.Get(ctx, id)
	if err != nil {
		return Exchange{}, err
	}
	if ex.Period != p {
		return Exchange{}, fmt.Errorf("%w: %q in %s", ErrNotFound, id, p)
	}

	if in.Amount != nil {
		amount, err := money.Parse(*in.Amount, ex.From.Currency())
		if err != nil {
			return Exchange{}, invalid(err)
		}
		if !amount.IsPositive() {
			return Exchange{}, invalid(errors.New("amount must be greater than zero"))
		}
		converted, err := amount.Convert(ex.Rate, ex.To.Currency())
		if err != nil {
			return Exchange{}, invalid(err)
		}
		if !converted.IsPositive() {
			return Exchange{}, invalid(fmt.Errorf("%s %s converts to %s %s", amount, ex.From.Currency(), converted, ex.To.Currency()))
		}
		ex.From, ex.To = amount, converted
	}
	if in.Received != nil {
		if ex.Gain, err = s.gain(*in.Received, ex.To); err != nil {
			return Exchange{}, err
		}
	} else if ex.Gain.IsPositive() && in.Amount != nil {
		ex.Gain = money.Zero(ex.To.Currency())
	}
	switch {
	case ex.Gain.IsPositive() && ex.GainIncomeID == "":
		ex.GainIncomeID = s.newID()
	case !ex.Gain.IsPositive():
		ex.Gain, ex.GainIncomeID = money.Zero(ex.To.Currency()), ""
	}
	if in.Description != nil {
		description := strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(description) > maxDescriptionLength {
			return Exchange{}, invalid(fmt.Errorf("description longer than %d characters", maxDescriptionLength))
		}
		ex.Description = description
	}
	if in.ExchangedOn != nil {
		exchangedOn, err := time.Parse(time.DateOnly, *in.ExchangedOn)
		if err != nil {
			return Exchange{}, invalid(fmt.Errorf("exchanged_on %q (want YYYY-MM-DD)", *in.ExchangedOn))
		}
		ex.ExchangedOn = exchangedOn
	}
	if in.Status != nil {
		if ex.Status, err = status.Parse(*in.Status); err != nil {
			return Exchange{}, invalid(err)
		}
	}

	if in.FromAccountID != nil {
		if ex.FromAccountID, err = s.checkAccount(ctx, *in.FromAccountID, ex.From.Currency()); err != nil {
			return Exchange{}, err
		}
	}
	if in.ToAccountID != nil {
		if ex.ToAccountID, err = s.checkAccount(ctx, *in.ToAccountID, ex.To.Currency()); err != nil {
			return Exchange{}, err
		}
	}

	inc, out, gainInc := derived(ex, "") // the expense is updated through its exchange ID
	if err := s.exchanges.Update(ctx, ex, inc, out, gainInc); err != nil {
		return Exchange{}, fmt.Errorf("update exchange: %w", err)
	}
	return ex, nil
}

// List returns the exchanges of a period ordered by date.
func (s *Service) List(ctx context.Context, periodStr string) ([]Exchange, error) {
	p, err := period.Parse(periodStr)
	if err != nil {
		return nil, invalid(err)
	}
	return s.exchanges.ListByPeriod(ctx, p)
}

// Delete removes an exchange of the period together with the income and the
// expense it created. To correct an exchange, delete it and register it again.
func (s *Service) Delete(ctx context.Context, periodStr, id string) error {
	p, err := period.Parse(periodStr)
	if err != nil {
		return invalid(err)
	}
	e, err := s.exchanges.Get(ctx, id)
	if err != nil {
		return err
	}
	if e.Period != p {
		return fmt.Errorf("%w: %q in %s", ErrNotFound, id, p)
	}
	return s.exchanges.Delete(ctx, e)
}

func (s *Service) findRate(ctx context.Context, p period.Period, from, to money.Currency) (PeriodRate, error) {
	r, err := s.rates.FindRate(ctx, p, from, to)
	if errors.Is(err, ErrRateNotFound) {
		return PeriodRate{}, fmt.Errorf("%w: no %s→%s rate set for period %s", ErrRateNotFound, from, to, p)
	}
	if err != nil {
		return PeriodRate{}, fmt.Errorf("find rate: %w", err)
	}
	return r, nil
}

// checkAccount checks that an optional account exists and uses the currency of its side of the
// exchange, and returns its ID ("" when none was given).
func (s *Service) checkAccount(ctx context.Context, id string, c money.Currency) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", nil
	}
	a, err := s.accounts.Get(ctx, id)
	if errors.Is(err, account.ErrNotFound) {
		return "", invalid(err)
	}
	if err != nil {
		return "", fmt.Errorf("check account: %w", err)
	}
	if a.Amount.Currency() != c {
		return "", invalid(fmt.Errorf("account %s is in %s, this side of the exchange in %s", a.Name, a.Amount.Currency(), c))
	}
	return a.ID, nil
}

// requirePair checks that both currencies of a new rate or exchange are registered.
func (s *Service) requirePair(ctx context.Context, from, to money.Currency) error {
	if err := s.currencies.Require(ctx, from); err != nil {
		return err
	}
	return s.currencies.Require(ctx, to)
}

// parsePair validates the period and two different supported currencies.
func parsePair(in PairInput) (period.Period, money.Currency, money.Currency, error) {
	p, err := period.Parse(in.Period)
	if err != nil {
		return period.Period{}, "", "", invalid(err)
	}
	from, err := money.ParseCurrency(in.From)
	if err != nil {
		return period.Period{}, "", "", invalid(err)
	}
	to, err := money.ParseCurrency(in.To)
	if err != nil {
		return period.Period{}, "", "", invalid(err)
	}
	if from == to {
		return period.Period{}, "", "", invalid(fmt.Errorf("source and target currency are both %s", from))
	}
	return p, from, to, nil
}

// invalid marks err as a validation error while keeping the original error in the chain.
func invalid(err error) error {
	return fmt.Errorf("%w: %w", ErrInvalidInput, err)
}
