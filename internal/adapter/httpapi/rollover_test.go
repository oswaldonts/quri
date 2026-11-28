package httpapi

import (
	"net/http"
	"testing"
)

func settingsOf(t *testing.T, h http.Handler) Settings {
	t.Helper()
	var s Settings
	decode(t, send(h, http.MethodGet, "/settings", ""), &s)
	return s
}

func TestCloseTurnsTheLeftoverIntoAnExtra(t *testing.T) {
	h := newTestRouter(t)
	created[Income](t, h, "/periods/2026-08/incomes",
		`{"currency": "PEN", "amount": "3018", "kind": "salary", "received_on": "2026-08-31"}`)
	created[Income](t, h, "/periods/2026-08/incomes",
		`{"currency": "USD", "amount": "1330", "kind": "salary", "received_on": "2026-08-31"}`)
	created[Expense](t, h, "/periods/2026-08/expenses",
		`{"category_id": "health-insurance", "currency": "PEN", "amount": "1000", "spent_on": "2026-08-20"}`)
	send(h, http.MethodPut, "/periods/2026-08/balances/USD", `{"amount": "1300"}`)

	rec := send(h, http.MethodPost, "/periods/2026-08/close", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("close: status = %d (body: %s)", rec.Code, rec.Body)
	}
	var closed ClosedPeriod
	decode(t, rec, &closed)
	if len(closed.Carried) != 2 || len(closed.Shortfalls) != 0 {
		t.Fatalf("closed = %+v, want two extras and no shortfalls", closed)
	}
	// PEN carries what is available; USD, the real balance.
	got := map[string]Income{}
	for _, in := range closed.Carried {
		got[in.Currency] = in
	}
	pen, usd := got["PEN"], got["USD"]
	if pen.Amount != "2018.00" || usd.Amount != "1300.00" {
		t.Errorf("carried PEN/USD = %s/%s, want 2018.00/1300.00", pen.Amount, usd.Amount)
	}
	if pen.Period != "2026-09" || pen.Kind != "extra" || pen.Status != "confirmed" || pen.CarriedFrom != "2026-08" || pen.Description != "Sobrante de agosto" {
		t.Errorf("carried income = %+v", pen)
	}
	if settingsOf(t, h).ClosedThrough != "2026-08" {
		t.Errorf("closed_through = %q, want 2026-08", settingsOf(t, h).ClosedThrough)
	}

	// September lists it, sums it as an extra and has it available.
	var incomes []Income
	decode(t, send(h, http.MethodGet, "/periods/2026-09/incomes", ""), &incomes)
	if len(incomes) != 2 {
		t.Fatalf("September incomes = %+v, want the two extras", incomes)
	}
	var s PeriodCurrencySummary
	decode(t, send(h, http.MethodGet, "/periods/2026-09/summary/PEN", ""), &s)
	if s.Income.Extra != "2018.00" || s.Income.Total != "2018.00" || s.Available != "2018.00" {
		t.Errorf("September PEN extra/total/available = %s/%s/%s, want 2018.00 each", s.Income.Extra, s.Income.Total, s.Available)
	}

	// The extra is managed by the close.
	assertProblem(t, send(h, http.MethodPatch, "/periods/2026-09/incomes/"+pen.ID, `{"amount": "1"}`), http.StatusConflict)
	assertProblem(t, send(h, http.MethodDelete, "/periods/2026-09/incomes/"+pen.ID, ""), http.StatusConflict)

	// A month can't be closed twice.
	assertProblem(t, send(h, http.MethodPost, "/periods/2026-08/close", ""), http.StatusConflict)
}

func TestReopenRemovesTheExtraAndCloseCanBeRedone(t *testing.T) {
	h := newTestRouter(t)
	created[Income](t, h, "/periods/2026-08/incomes",
		`{"currency": "PEN", "amount": "3018", "kind": "salary", "received_on": "2026-08-31"}`)
	send(h, http.MethodPost, "/periods/2026-08/close", "")

	// Only the last month closed can be reopened.
	assertProblem(t, send(h, http.MethodPost, "/periods/2026-07/reopen", ""), http.StatusConflict)
	if rec := send(h, http.MethodPost, "/periods/2026-08/reopen", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("reopen: status = %d (body: %s)", rec.Code, rec.Body)
	}
	if got := settingsOf(t, h).ClosedThrough; got != "2026-07" {
		t.Errorf("closed_through = %q, want 2026-07", got)
	}
	var september []Income
	decode(t, send(h, http.MethodGet, "/periods/2026-09/incomes", ""), &september)
	if len(september) != 0 {
		t.Errorf("September incomes after reopening = %+v, want none", september)
	}

	// The real balance registered meanwhile is what the new close carries.
	send(h, http.MethodPut, "/periods/2026-08/balances/PEN", `{"amount": "3000"}`)
	var closed ClosedPeriod
	decode(t, send(h, http.MethodPost, "/periods/2026-08/close", ""), &closed)
	if len(closed.Carried) != 1 || closed.Carried[0].Amount != "3000.00" {
		t.Errorf("carried = %+v, want 3000.00", closed.Carried)
	}
}

func TestCloseReportsWhatEndedShort(t *testing.T) {
	h := newTestRouter(t)
	created[Income](t, h, "/periods/2026-08/incomes",
		`{"currency": "USD", "amount": "100", "kind": "salary", "received_on": "2026-08-31"}`)
	created[Expense](t, h, "/periods/2026-08/expenses",
		`{"category_id": "health-insurance", "currency": "PEN", "amount": "120", "spent_on": "2026-08-20"}`)

	var closed ClosedPeriod
	decode(t, send(h, http.MethodPost, "/periods/2026-08/close", ""), &closed)
	if len(closed.Carried) != 1 || closed.Carried[0].Currency != "USD" {
		t.Errorf("carried = %+v, want only USD", closed.Carried)
	}
	if len(closed.Shortfalls) != 1 || closed.Shortfalls[0] != (Shortfall{Currency: "PEN", Amount: "-120.00"}) {
		t.Errorf("shortfalls = %+v, want PEN -120.00", closed.Shortfalls)
	}
	assertProblem(t, send(h, http.MethodPost, "/periods/2026-8/close", ""), http.StatusUnprocessableEntity)
}
