package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (a *API) receiptCollaboration(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	view, err := a.receipts.Collaboration(r.Context(), r.PathValue("id"), userID)
	if err != nil {
		a.error(w, err)
		return
	}
	if err := a.receipts.RecordParticipantOpen(r.Context(), view.ReceiptID, userID); err != nil {
		a.logger.Warn("не удалось учесть открытие совместного чека", "error", err)
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *API) startReceiptCollaboration(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input struct {
		Revision int64  `json:"revision"`
		Mode     string `json:"mode"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	view, err := a.receipts.StartCollaboration(r.Context(), r.PathValue("id"), userID, input.Revision, input.Mode)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *API) previewReceiptCollaborationShare(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input struct {
		Version int64    `json:"version"`
		ItemIDs []string `json:"item_ids"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	preview, err := a.receipts.PreviewCollaborationShare(r.Context(), r.PathValue("id"), userID, input.Version, input.ItemIDs)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (a *API) submitReceiptCollaboration(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input struct {
		Version  int64           `json:"version"`
		Revision *int64          `json:"revision"`
		ItemIDs  []string        `json:"item_ids"`
		Amount   json.RawMessage `json:"amount"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	var amount *domain.Money
	if len(input.Amount) > 0 && string(input.Amount) != "null" {
		value, err := domain.ParseMoneyOrZeroJSON(input.Amount)
		if err != nil {
			a.error(w, err)
			return
		}
		amount = &value
	}
	var view domain.ReceiptCollaborationView
	var err error
	if input.Revision == nil {
		view, err = a.receipts.SubmitCollaboration(r.Context(), r.PathValue("id"), userID, input.Version, input.ItemIDs, amount)
	} else if amount != nil {
		err = domain.ErrValidation
	} else {
		view, err = a.receipts.SubmitPreviewedCollaboration(r.Context(), r.PathValue("id"), userID, input.Version, *input.Revision, input.ItemIDs)
	}
	if err != nil {
		a.error(w, err)
		return
	}
	a.receipts.NotifyOwnerUpdated(r.Context(), view.OwnerID, view.ReceiptID)
	writeJSON(w, http.StatusOK, view)
}

func (a *API) saveReceiptCollaborationExpense(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input struct {
		Category domain.Category `json:"category"`
	}
	if r.ContentLength != 0 {
		if err := decode(w, r, &input); err != nil {
			a.error(w, err)
			return
		}
	}
	view, err := a.receipts.SaveCollaborationExpense(r.Context(), r.PathValue("id"), userID, input.Category)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *API) previewFinishReceiptCollaboration(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input struct {
		Revision int64 `json:"revision"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	preview, err := a.receipts.PreviewFinishWithoutPending(r.Context(), r.PathValue("id"), userID, input.Revision)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (a *API) finishReceiptCollaboration(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input struct {
		Revision       int64 `json:"revision"`
		WithoutPending bool  `json:"without_pending"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	finish := a.receipts.FinishCollaboration
	if input.WithoutPending {
		finish = a.receipts.FinishWithoutPending
	}
	view, err := finish(r.Context(), r.PathValue("id"), userID, input.Revision)
	if err != nil {
		a.error(w, err)
		return
	}
	a.receipts.NotifyOwnerUpdated(r.Context(), view.OwnerID, view.ReceiptID)
	writeJSON(w, http.StatusOK, view)
}

func (a *API) cancelReceiptCollaboration(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input struct {
		Revision int64 `json:"revision"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	view, err := a.receipts.CancelCollaboration(r.Context(), r.PathValue("id"), userID, input.Revision)
	if err != nil {
		a.error(w, err)
		return
	}
	a.receipts.NotifyOwnerUpdated(r.Context(), view.OwnerID, view.ReceiptID)
	w.WriteHeader(http.StatusNoContent)
}

type ReceiptInvitationSender func(context.Context, string, int64, int64) (domain.ReceiptInvitationResult, error)

func WithReceiptInvitationSender(send ReceiptInvitationSender) Option {
	return func(a *API) { a.sendReceiptInvites = send }
}

type ReceiptInvitationPreparer func(context.Context, int64, string, bool) (string, error)

func WithReceiptContactPreparer(prepare func(context.Context, string, int64) (string, error)) Option {
	return func(a *API) { a.prepareReceiptPicker = prepare }
}

func (a *API) prepareReceiptContacts(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	if a.prepareReceiptPicker == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	id, err := a.prepareReceiptPicker(ctx, r.PathValue("id"), userID)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, id)
}

func WithReceiptInvitationPreparer(prepare ReceiptInvitationPreparer) Option {
	return func(a *API) { a.prepareReceiptInvite = prepare }
}

func (a *API) prepareReceiptInvitation(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	if a.prepareReceiptInvite == nil {
		http.Error(w, "Подготовка приглашения недоступна.", http.StatusServiceUnavailable)
		return
	}
	var input struct {
		Query  string `json:"query"`
		Legacy bool   `json:"legacy"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.Query == "" || len(input.Query) > 256 {
		a.error(w, domain.ErrValidation)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	id, err := a.prepareReceiptInvite(ctx, userID, input.Query, input.Legacy)
	if err != nil {
		a.error(w, err)
		return
	}
	if input.Legacy {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, id)
}

func (a *API) sendReceiptInvitations(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	if a.sendReceiptInvites == nil {
		http.Error(w, "Отправка приглашений недоступна.", http.StatusServiceUnavailable)
		return
	}
	var input struct {
		Revision  int64 `json:"revision"`
		Confirmed bool  `json:"confirmed"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if !input.Confirmed || input.Revision <= 0 {
		a.error(w, domain.ErrValidation)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	id := r.PathValue("id")
	if _, err := a.receipts.Get(ctx, id, userID); err != nil {
		a.error(w, err)
		return
	}
	result, err := a.sendReceiptInvites(ctx, id, userID, input.Revision)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
