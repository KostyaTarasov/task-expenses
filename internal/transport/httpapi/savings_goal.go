package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (a *API) registerSavingsGoal(mux *http.ServeMux) {
	mux.HandleFunc("PUT /api/accounts/savings-goal", a.setSavingsGoal)
	mux.HandleFunc("DELETE /api/accounts/savings-goal", a.removeSavingsGoal)
}

func (a *API) setSavingsGoal(w http.ResponseWriter, r *http.Request) {
	userID := a.scope(r)
	if userID == nil {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	var input struct {
		AccountID int64           `json:"account_id"`
		Target    json.RawMessage `json:"target"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	target, err := domain.ParseMoneyJSON(input.Target)
	if err != nil {
		a.error(w, err)
		return
	}
	if err := a.service.SetSavingsGoal(r.Context(), *userID, input.AccountID, target); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) removeSavingsGoal(w http.ResponseWriter, r *http.Request) {
	userID := a.scope(r)
	if userID == nil {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	if err := a.service.RemoveSavingsGoal(r.Context(), *userID); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
