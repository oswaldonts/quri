package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oswaldoaquinas/go-income-mgr/internal/core/exchange"
)

// RateManager is what the HTTP layer needs to manage period rates.
type RateManager interface {
	SetRate(ctx context.Context, in exchange.SetRateInput) (exchange.PeriodRate, error)
	Rate(ctx context.Context, in exchange.PairInput) (exchange.PeriodRate, error)
	DeleteRate(ctx context.Context, in exchange.PairInput) error
}

// ExchangeService is what the HTTP layer needs from the exchange use cases.
type ExchangeService interface {
	Register(ctx context.Context, in exchange.RegisterInput) (exchange.Exchange, error)
	List(ctx context.Context, period string) ([]exchange.Exchange, error)
	Update(ctx context.Context, period, id string, in exchange.UpdateInput) (exchange.Exchange, error)
	Delete(ctx context.Context, period, id string) error
}

// UpdateExchangeInput is the request of PATCH /periods/{period}/exchanges/{id}.
type UpdateExchangeInput struct {
	EntryParams
	Body struct {
		Amount      *string `json:"amount,omitempty" pattern:"^[0-9]{1,13}(\\.[0-9]{1,2})?$" doc:"Source amount; the target is recomputed with the exchange's own rate."`
		Received    *string `json:"received,omitempty" doc:"Amount really received in the target currency; the part above the rate becomes an extra income. Empty removes it."`
		Description *string `json:"description,omitempty" maxLength:"200"`
		ExchangedOn *string `json:"exchanged_on,omitempty" format:"date"`
		Status      *string `json:"status,omitempty" enum:"planned,confirmed" doc:"Set confirmed when a planned entry happens; amount and date can be corrected in the same request."`

		FromAccountID *string `json:"from_account_id,omitempty" doc:"Account the source money comes out of; empty removes it."`
		ToAccountID   *string `json:"to_account_id,omitempty" doc:"Account that receives the converted amount; empty removes it."`
	}
}

// ExchangeListOutput is the response of GET /periods/{period}/exchanges.
type ExchangeListOutput struct {
	Body []Exchange
}

// PairParams are the {period} and {pair} path parameters of the rate routes.
type PairParams struct {
	PeriodParam
	Pair string `path:"pair" pattern:"^[A-Z]{3}-[A-Z]{3}$" example:"USD-PEN" doc:"Currency pair as SOURCE-TARGET. The rate says how many units of TARGET you get for 1 unit of SOURCE: USD-PEN with rate 3.25 means 1 USD = 3.25 PEN."`
}

func (p PairParams) toInput() exchange.PairInput {
	from, to, _ := strings.Cut(p.Pair, "-") // the pattern guarantees the dash
	return exchange.PairInput{Period: p.Period, From: from, To: to}
}

// SetRateInput is the request of PUT /periods/{period}/rates/{pair}.
type SetRateInput struct {
	PairParams
	Body struct {
		Rate string `json:"rate" pattern:"^[0-9]{1,10}(\\.[0-9]{1,8})?$" example:"3.25" doc:"Positive decimal with up to 8 decimal places, e.g. 3.25, 1150 or 0.00025."`
	}
}

// GetRateInput is the request of GET /periods/{period}/rates/{pair}.
type GetRateInput struct {
	PairParams
}

// Rate is a period rate as returned by the API.
type Rate struct {
	Period    string    `json:"period" example:"2026-07"`
	From      string    `json:"from" example:"USD"`
	To        string    `json:"to" example:"PEN"`
	Rate      string    `json:"rate" example:"3.25" doc:"Without trailing zeros."`
	UpdatedAt time.Time `json:"updated_at"`
}

// RateOutput wraps a Rate as the response body.
type RateOutput struct {
	Body Rate
}

func toRate(r exchange.PeriodRate) Rate {
	return Rate{
		Period:    r.Period.String(),
		From:      string(r.From),
		To:        string(r.To),
		Rate:      r.Rate.String(),
		UpdatedAt: r.UpdatedAt,
	}
}

// RegisterExchangeInput is the request of POST /periods/{period}/exchanges.
type RegisterExchangeInput struct {
	PeriodParam
	Body struct {
		From        CurrencyCode `json:"from" doc:"Source currency (spent)."`
		To          CurrencyCode `json:"to" doc:"Target currency (received)."`
		Amount      string       `json:"amount" pattern:"^[0-9]{1,13}(\\.[0-9]{1,2})?$" example:"1096.00" doc:"Amount spent in the source currency."`
		Received    string       `json:"received,omitempty" pattern:"^[0-9]{1,13}(\\.[0-9]{1,2})?$" example:"2700.00" doc:"Amount really received in the target currency. When it exceeds amount × rate, the difference is registered as an extra income (extra de cambio)."`
		Description string       `json:"description,omitempty" maxLength:"200" example:"Casa de cambio"`
		ExchangedOn string       `json:"exchanged_on" format:"date" example:"2026-08-01"`
		Status      string       `json:"status,omitempty" enum:"planned,confirmed" doc:"planned: expected, not happened yet (only counts in view=projected). confirmed (default): happened."`

		FromAccountID string `json:"from_account_id,omitempty" doc:"Account the source money comes out of (an account in the source currency). Its balance goes down by amount."`
		ToAccountID   string `json:"to_account_id,omitempty" doc:"Account that receives the converted amount (an account in the target currency). Its balance goes up."`
	}
}

// Exchange is an exchange as returned by the API.
type Exchange struct {
	ID          string    `json:"id"`
	Period      string    `json:"period" example:"2026-07"`
	From        Money     `json:"from"`
	To          Money     `json:"to" doc:"What the rate gives (amount × rate)."`
	Gain        Money     `json:"gain" doc:"What was received above the rate; zero when nothing extra."`
	Received    Money     `json:"received" doc:"What was really received (to + gain)."`
	Rate        string    `json:"rate" example:"3.25"`
	Description string    `json:"description"`
	ExchangedOn string    `json:"exchanged_on" format:"date" example:"2026-08-01"`
	IncomeID    string    `json:"income_id" doc:"ID of the exchange income created in the target currency."`
	Status      string    `json:"status" enum:"planned,confirmed"`
	CreatedAt   time.Time `json:"created_at"`

	FromAccountID string `json:"from_account_id" doc:"Account the source money came out of; empty when not tracked."`
	ToAccountID   string `json:"to_account_id" doc:"Account that received the converted amount; empty when not tracked."`
}

// ExchangeOutput wraps an Exchange as the response body.
type ExchangeOutput struct {
	Body Exchange
}

func toExchange(e exchange.Exchange) Exchange {
	received, _ := e.To.Add(e.Gain)
	return Exchange{
		Gain:        toMoney(e.Gain),
		Received:    toMoney(received),
		ID:          e.ID,
		Period:      e.Period.String(),
		From:        toMoney(e.From),
		To:          toMoney(e.To),
		Rate:        e.Rate.String(),
		Description: e.Description,
		ExchangedOn: e.ExchangedOn.Format(time.DateOnly),
		IncomeID:    e.IncomeID,
		Status:      string(e.Status),
		CreatedAt:   e.CreatedAt,

		FromAccountID: e.FromAccountID,
		ToAccountID:   e.ToAccountID,
	}
}

func registerRates(api huma.API, rates RateManager) {
	huma.Register(api, deleteOperation("delete-rate", "/periods/{period}/rates/{pair}", "Delete the rate of a period",
		"Exchanges already registered keep the rate they were made with.", tagRates),
		func(ctx context.Context, in *GetRateInput) (*struct{}, error) {
			err := rates.DeleteRate(ctx, in.toInput())
			if errors.Is(err, exchange.ErrRateNotFound) {
				return nil, huma.Error404NotFound(err.Error())
			}
			if err != nil {
				return nil, toHTTPError(ctx, "delete rate", err)
			}
			return nil, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "set-rate",
		Method:      http.MethodPut,
		Path:        "/periods/{period}/rates/{pair}",
		Summary:     "Set the rate of a period",
		Description: "Creates or replaces the rate. Exchanges already registered keep the rate they were made with. " +
			"A period without a rate uses the latest earlier one of the pair.",
		Tags:   []string{tagRates},
		Errors: []int{http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *SetRateInput) (*RateOutput, error) {
		pr, err := rates.SetRate(ctx, exchange.SetRateInput{PairInput: in.toInput(), Rate: in.Body.Rate})
		if err != nil {
			return nil, toHTTPError(ctx, "set rate", err)
		}
		return &RateOutput{Body: toRate(pr)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-rate",
		Method:      http.MethodGet,
		Path:        "/periods/{period}/rates/{pair}",
		Summary:     "Get the rate of a period",
		Description: "A period without its own rate gets the latest earlier one of the pair: its period field says which month it was set in.",
		Tags:        []string{tagRates},
		Errors:      []int{http.StatusNotFound, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *GetRateInput) (*RateOutput, error) {
		pr, err := rates.Rate(ctx, in.toInput())
		if errors.Is(err, exchange.ErrRateNotFound) {
			return nil, huma.Error404NotFound(err.Error())
		}
		if err != nil {
			return nil, toHTTPError(ctx, "get rate", err)
		}
		return &RateOutput{Body: toRate(pr)}, nil
	})
}

func registerExchanges(api huma.API, exchanges ExchangeService) {
	huma.Register(api, huma.Operation{
		OperationID: "list-exchanges",
		Method:      http.MethodGet,
		Path:        "/periods/{period}/exchanges",
		Summary:     "List the exchanges of a period",
		Tags:        []string{tagExchanges},
		Errors:      []int{http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *PeriodParam) (*ExchangeListOutput, error) {
		es, err := exchanges.List(ctx, in.Period)
		if err != nil {
			return nil, toHTTPError(ctx, "list exchanges", err)
		}
		out := &ExchangeListOutput{Body: make([]Exchange, 0, len(es))}
		for _, e := range es {
			out.Body = append(out.Body, toExchange(e))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-exchange",
		Method:      http.MethodPatch,
		Path:        "/periods/{period}/exchanges/{id}",
		Summary:     "Update an exchange",
		Description: "Changes the exchange together with its income and expense, e.g. to confirm a planned " +
			"exchange with the amount really exchanged. The rate stays the one it was registered with.",
		Tags:   []string{tagExchanges},
		Errors: []int{http.StatusNotFound, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *UpdateExchangeInput) (*ExchangeOutput, error) {
		ex, err := exchanges.Update(ctx, in.Period, in.ID, exchange.UpdateInput{
			Amount:      in.Body.Amount,
			Received:    in.Body.Received,
			Description: in.Body.Description,
			ExchangedOn: in.Body.ExchangedOn,
			Status:      in.Body.Status,

			FromAccountID: in.Body.FromAccountID,
			ToAccountID:   in.Body.ToAccountID,
		})
		if err != nil {
			return nil, toHTTPError(ctx, "update exchange", err)
		}
		return &ExchangeOutput{Body: toExchange(ex)}, nil
	})

	huma.Register(api, deleteOperation("delete-exchange", "/periods/{period}/exchanges/{id}", "Delete an exchange",
		"Deletes the exchange together with the income and the expense it created, in one transaction. "+
			"To correct an exchange, delete it and register it again.", tagExchanges),
		func(ctx context.Context, in *EntryParams) (*struct{}, error) {
			if err := exchanges.Delete(ctx, in.Period, in.ID); err != nil {
				return nil, toHTTPError(ctx, "delete exchange", err)
			}
			return nil, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "register-exchange",
		Method:      http.MethodPost,
		Path:        "/periods/{period}/exchanges",
		Summary:     "Register an exchange",
		Description: "Converts amount with the period rate (truncating), stores the exchange and registers " +
			"the converted amount as an income of kind \"exchange\" in the target currency. " +
			"Returns 409 if the period has no rate for the pair.",
		Tags:          []string{tagExchanges},
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *RegisterExchangeInput) (*ExchangeOutput, error) {
		ex, err := exchanges.Register(ctx, exchange.RegisterInput{
			PairInput:   exchange.PairInput{Period: in.Period, From: string(in.Body.From), To: string(in.Body.To)},
			Amount:      in.Body.Amount,
			Received:    in.Body.Received,
			Description: in.Body.Description,
			ExchangedOn: in.Body.ExchangedOn,
			Status:      in.Body.Status,

			FromAccountID: in.Body.FromAccountID,
			ToAccountID:   in.Body.ToAccountID,
		})
		if err != nil {
			return nil, toHTTPError(ctx, "register exchange", err)
		}
		return &ExchangeOutput{Body: toExchange(ex)}, nil
	})
}
