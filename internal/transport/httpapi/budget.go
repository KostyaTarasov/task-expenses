package httpapi

import (
	"fmt"
	"net/http"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type EditSessionResponse struct {
	Expenses []domain.Expense `json:"expenses"`
	Incomes  []domain.Income  `json:"incomes"`
}

func (a *API) getEditSession(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		a.error(w, fmt.Errorf("%w: укажи токен сессии", domain.ErrValidation))
		return
	}
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || viewer.UserID <= 0 {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	expenses, incomes, err := a.service.GetEditSession(r.Context(), token, viewer.UserID)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, EditSessionResponse{Expenses: expenses, Incomes: incomes})
}

func (a *API) deleteEditSession(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || viewer.UserID <= 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	_ = a.service.DeleteEditSession(r.Context(), token, viewer.UserID)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) budgetTotals(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.service.BudgetTotalsInCurrency(r.Context(), domain.SummaryFilter{UserID: input.UserID, From: input.From, To: input.To}, input.DisplayCurrency)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
