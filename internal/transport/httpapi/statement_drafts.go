package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (a *API) statementDraft(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	draft, err := a.service.GetStatementDraft(r.Context(), r.PathValue("token"), owner)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func (a *API) saveStatementDraft(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input struct {
		Rows     []domain.StatementDraftRow `json:"rows"`
		Excluded []int                      `json:"excluded"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := a.service.ConfirmStatementDraft(ctx, r.PathValue("token"), owner, input.Rows, input.Excluded); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
