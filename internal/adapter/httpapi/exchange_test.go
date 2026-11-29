package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

const ratePath = "/periods/2026-07/rates/USD-PEN"

func TestRateEndpoints(t *testing.T) {
	h := newTestRouter(t)

	assertProblem(t, send(h, http.MethodGet, ratePath, ""), http.StatusNotFound)

	rec := send(h, http.MethodPut, ratePath, `{"rate": "3.25"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT: status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body)
	}

	rec = send(h, http.MethodGet, ratePath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: status = %d, want %d", rec.Code, http.StatusOK)
	}
	var got Rate
	decode(t, rec, &got)
	if got.Period != "2026-07" || got.From != "USD" || got.To != "PEN" || got.Rate != "3.25" {
		t.Errorf("response = %+v", got)
	}
}

func TestRateEndpointsErrors(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"pair without dash", http.MethodPut, "/periods/2026-07/rates/USDPEN", `{"rate": "3.25"}`},
		{"same currency", http.MethodPut, "/periods/2026-07/rates/USD-USD", `{"rate": "3.25"}`},
		{"unregistered currency", http.MethodPut, "/periods/2026-07/rates/USD-GBP", `{"rate": "3.25"}`},
		{"rate as number", http.MethodPut, ratePath, `{"rate": 3.25}`},
		{"too many decimals", http.MethodPut, ratePath, `{"rate": "0.123456789"}`},
		{"zero rate", http.MethodPut, ratePath, `{"rate": "0"}`},
		{"GET bad pair", http.MethodGet, "/periods/2026-07/rates/USDPEN", ""},
		{"GET bad period", http.MethodGet, "/periods/julio/rates/USD-PEN", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertProblem(t, send(newTestRouter(t), tt.method, tt.path, tt.body), http.StatusUnprocessableEntity)
		})
	}
}

const exchangeBody = `{
	"from": "USD",
	"to": "PEN",
	"amount": "1096.00",
	"description": "Casa de cambio",
	"exchanged_on": "2026-08-01"
}`

func TestRegisterExchange(t *testing.T) {
	h := newTestRouter(t)
	send(h, http.MethodPut, ratePath, `{"rate": "3.25"}`)

	rec := send(h, http.MethodPost, "/periods/2026-07/exchanges", exchangeBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusCreated, rec.Body)
	}
	var got Exchange
	decode(t, rec, &got)
	if got.From != (Money{"USD", "1096.00"}) {
		t.Errorf("from = %+v, want USD 1096.00", got.From)
	}
	if got.To != (Money{"PEN", "3562.00"}) {
		t.Errorf("to = %+v, want PEN 3562.00", got.To)
	}
	if got.Rate != "3.25" {
		t.Errorf("rate = %s, want 3.25", got.Rate)
	}
	if got.IncomeID == "" {
		t.Error("income_id is empty: the PEN income was not linked")
	}
}

func TestRegisterExchangeWithoutRate(t *testing.T) {
	rec := send(newTestRouter(t), http.MethodPost, "/periods/2026-07/exchanges", exchangeBody)
	assertProblem(t, rec, http.StatusConflict)
}

func TestRegisterExchangeErrors(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{"zero amount", strings.Replace(exchangeBody, `"1096.00"`, `"0"`, 1), http.StatusUnprocessableEntity},
		{"same currency", strings.Replace(exchangeBody, `"PEN"`, `"USD"`, 1), http.StatusUnprocessableEntity},
		{"bad date", strings.Replace(exchangeBody, `"2026-08-01"`, `"01/08/2026"`, 1), http.StatusUnprocessableEntity},
		{"malformed JSON", `{"from": `, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestRouter(t)
			send(h, http.MethodPut, ratePath, `{"rate": "3.25"}`)
			assertProblem(t, send(h, http.MethodPost, "/periods/2026-07/exchanges", tt.body), tt.wantStatus)
		})
	}
}

func TestDeleteRate(t *testing.T) {
	h := newTestRouter(t)
	send(h, http.MethodPut, ratePath, `{"rate": "3.25"}`)

	if rec := send(h, http.MethodDelete, ratePath, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE: status = %d (body: %s)", rec.Code, rec.Body)
	}
	assertProblem(t, send(h, http.MethodGet, ratePath, ""), http.StatusNotFound)
	assertProblem(t, send(h, http.MethodDelete, ratePath, ""), http.StatusNotFound)
}

func TestRateFallsBackToEarlierPeriod(t *testing.T) {
	h := newTestRouter(t)
	send(h, http.MethodPut, ratePath, `{"rate": "3.25"}`)

	rec := send(h, http.MethodGet, "/periods/2026-08/rates/USD-PEN", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: status = %d (body: %s)", rec.Code, rec.Body)
	}
	var got Rate
	decode(t, rec, &got)
	if got.Rate != "3.25" || got.Period != "2026-07" {
		t.Errorf("rate = %+v, want 3.25 set in 2026-07", got)
	}

	// An exchange of the new month uses it without anyone setting it again.
	rec = send(h, http.MethodPost, "/periods/2026-08/exchanges", exchangeBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST: status = %d (body: %s)", rec.Code, rec.Body)
	}
	assertProblem(t, send(h, http.MethodGet, "/periods/2026-06/rates/USD-PEN", ""), http.StatusNotFound)
}

func TestExchangeGainIncome(t *testing.T) {
	h := newTestRouter(t)
	send(h, http.MethodPut, ratePath, `{"rate": "3.25"}`)

	// The extra can't be registered by hand: it comes from the amount really received.
	assertProblem(t, send(h, http.MethodPost, "/periods/2026-07/incomes",
		`{"currency":"PEN","amount":"38.00","kind":"exchange_gain","description":"x","received_on":"2026-07-10"}`), http.StatusUnprocessableEntity)

	rec := send(h, http.MethodPost, "/periods/2026-07/exchanges",
		`{"from":"USD","to":"PEN","amount":"800.00","received":"2700.00","exchanged_on":"2026-07-27"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST: status = %d (body: %s)", rec.Code, rec.Body)
	}
	var ex Exchange
	decode(t, rec, &ex)
	if ex.To.Amount != "2600.00" || ex.Gain.Amount != "100.00" || ex.Received.Amount != "2700.00" {
		t.Errorf("exchange = %+v", ex)
	}

	// It is its own bucket in the summary: not an ordinary extra, but part of the total.
	rec = send(h, http.MethodGet, "/periods/2026-07/summary", "")
	var sum Summary
	decode(t, rec, &sum)
	found := false
	for _, c := range sum.Currencies {
		if c.Currency == "PEN" {
			found = true
			if c.Income.Exchange != "2600.00" || c.Income.ExchangeGain != "100.00" || c.Income.Extra != "0.00" || c.Income.Total != "2700.00" {
				t.Errorf("PEN income = %+v", c.Income)
			}
		}
	}
	if !found {
		t.Fatal("no PEN summary")
	}

	// The extra income belongs to the exchange: it can't be edited or deleted on its own.
	rec = send(h, http.MethodGet, "/periods/2026-07/incomes", "")
	var list []Income
	decode(t, rec, &list)
	for _, in := range list {
		if in.Kind != "exchange_gain" {
			continue
		}
		assertProblem(t, send(h, http.MethodPatch, "/periods/2026-07/incomes/"+in.ID, `{"amount":"40.00"}`), http.StatusConflict)
		assertProblem(t, send(h, http.MethodDelete, "/periods/2026-07/incomes/"+in.ID, ""), http.StatusConflict)
	}

	// Deleting the exchange takes it away.
	if rec := send(h, http.MethodDelete, "/periods/2026-07/exchanges/"+ex.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE: status = %d (body: %s)", rec.Code, rec.Body)
	}
	rec = send(h, http.MethodGet, "/periods/2026-07/incomes", "")
	decode(t, rec, &list)
	if len(list) != 0 {
		t.Errorf("incomes left after deleting the exchange: %+v", list)
	}
}
