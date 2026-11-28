package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oswaldoaquinas/go-income-mgr/internal/core/rollover"
)

// RolloverService is what the HTTP layer needs from closing and reopening months.
type RolloverService interface {
	Close(ctx context.Context, periodStr string) (rollover.Closed, error)
	Reopen(ctx context.Context, periodStr string) error
}

// Shortfall is a currency that ended the month in the red.
type Shortfall struct {
	Currency string `json:"currency" example:"PEN"`
	Amount   string `json:"amount" example:"-120.00" doc:"Negative: what was spent beyond the money available."`
}

// ClosedPeriod is the outcome of closing a month.
type ClosedPeriod struct {
	Period     string      `json:"period" example:"2026-10"`
	Carried    []Income    `json:"carried" doc:"The extra incomes created in the next period, one per currency with money left."`
	Shortfalls []Shortfall `json:"shortfalls" doc:"Currencies that ended short: nothing is carried for them."`
}

// ClosedPeriodOutput wraps ClosedPeriod as the response body.
type ClosedPeriodOutput struct {
	Body ClosedPeriod
}

func registerRollover(api huma.API, svc RolloverService) {
	huma.Register(api, huma.Operation{
		OperationID: "close-period",
		Method:      http.MethodPost,
		Path:        "/periods/{period}/close",
		Summary:     "Close a month",
		Description: "Finishes the period: what it left over in each currency (its real balance if registered, " +
			"otherwise the available money) becomes an extra income of the next period, described as " +
			"\"Sobrante de <month>\". A currency that ended short carries nothing and is reported in shortfalls. " +
			"The period is recorded as the last one closed.",
		Tags:   []string{tagRollover},
		Errors: []int{http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *PeriodParam) (*ClosedPeriodOutput, error) {
		closed, err := svc.Close(ctx, in.Period)
		if err != nil {
			return nil, toHTTPError(ctx, "close period", err)
		}
		out := ClosedPeriod{Period: closed.Period.String(), Carried: []Income{}, Shortfalls: []Shortfall{}}
		for _, c := range closed.Carried {
			out.Carried = append(out.Carried, toIncome(c))
		}
		for _, s := range closed.Shortfalls {
			out.Shortfalls = append(out.Shortfalls, Shortfall{Currency: string(s.Currency), Amount: s.Amount.String()})
		}
		return &ClosedPeriodOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "reopen-period",
		Method:        http.MethodPost,
		Path:          "/periods/{period}/reopen",
		Summary:       "Reopen the last closed month",
		Description:   "Undoes the closing: the extra incomes it created in the next period are removed and the previous period becomes the last one closed.",
		Tags:          []string{tagRollover},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *PeriodParam) (*struct{}, error) {
		if err := svc.Reopen(ctx, in.Period); err != nil {
			return nil, toHTTPError(ctx, "reopen period", err)
		}
		return nil, nil
	})
}
