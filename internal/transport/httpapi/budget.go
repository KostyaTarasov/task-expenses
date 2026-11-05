package httpapi

import (
	"net/http"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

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
