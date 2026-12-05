package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (a *API) receiptOwner(w http.ResponseWriter, r *http.Request) (int64, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || a.auth == nil || viewer.UserID <= 0 {
		a.error(w, domain.ErrUnauthorized)
		return 0, false
	}
	return viewer.UserID, true
}
func (a *API) listReceipts(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	list := a.receipts.ListCollaborations
	if r.URL.Query().Get("closed") == "1" {
		list = a.receipts.ListClosed
	}
	views, err := list(r.Context(), userID)
	if err != nil {
		a.error(w, err)
		return
	}
	if views == nil {
		views = []domain.ReceiptCollaborationView{}
	}
	writeJSON(w, http.StatusOK, itemsResponse[[]domain.ReceiptCollaborationView]{Items: views})
}

func (a *API) createReceipt(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input domain.ReceiptInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	draft, err := a.receipts.Create(r.Context(), userID, input)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, draft)
}
func (a *API) getReceipt(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	draft, err := a.receipts.Get(r.Context(), r.PathValue("id"), userID)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func (a *API) requestReceiptPhoto(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	outcome, err := a.receipts.RequestPhoto(ctx, r.PathValue("id"), owner)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, outcome)
}

func (a *API) uploadReceiptPhoto(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, receipt.MaxImageBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, apiErrorResponse{Error: apiErrorDetail{Code: "photo_too_large", Message: "Выбери фото чека до 2 МБ"}})
		} else {
			a.error(w, fmt.Errorf("%w: не удалось прочитать фото чека", domain.ErrValidation))
		}
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := a.receipts.UploadPhoto(ctx, r.URL.Query().Get("id"), owner, data); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) photoAccount(w http.ResponseWriter, r *http.Request, owner int64, raw string) (*int64, bool) {
	if raw == "" {
		return nil, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 0 {
		a.error(w, fmt.Errorf("%w: неверный счёт", domain.ErrValidation))
		return nil, false
	}
	account, err := a.service.Account(r.Context(), owner, &id)
	if err != nil {
		a.error(w, err)
		return nil, false
	}
	if account.ID == 0 {
		return nil, true
	}
	return &account.ID, true
}

func (a *API) uploadIntentPhoto(intent string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner, ok := a.receiptOwner(w, r)
		if !ok {
			return
		}
		accountID, ok := a.photoAccount(w, r, owner, r.URL.Query().Get("account_id"))
		if !ok {
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, receipt.MaxImageBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeJSON(w, http.StatusRequestEntityTooLarge, apiErrorResponse{Error: apiErrorDetail{Code: "photo_too_large", Message: "Выбери фото до 2 МБ"}})
			} else {
				a.error(w, fmt.Errorf("%w: не удалось прочитать фото", domain.ErrValidation))
			}
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		id, err := a.receipts.UploadIntentPhoto(ctx, owner, data, intent, accountID)
		if err != nil {
			a.error(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"id": id})
	}
}

func (a *API) uploadStatementPhotos(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, receipt.MaxStatementUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(receipt.MaxStatementUploadBytes); err != nil {
		a.error(w, fmt.Errorf("%w: не удалось прочитать скриншоты выписки", domain.ErrValidation))
		return
	}
	accountID, ok := a.photoAccount(w, r, owner, r.FormValue("account_id"))
	if !ok {
		return
	}
	headers := r.MultipartForm.File["images"]
	if len(headers) == 0 {
		a.error(w, fmt.Errorf("%w: выбери хотя бы один скриншот выписки", domain.ErrValidation))
		return
	}
	if len(headers) > receipt.MaxStatementPhotos {
		a.error(w, fmt.Errorf("%w: выбери от 1 до %d скриншотов выписки", domain.ErrValidation, receipt.MaxStatementPhotos))
		return
	}
	images := make([][]byte, 0, len(headers))
	for _, header := range headers {
		file, err := header.Open()
		if err != nil {
			a.error(w, fmt.Errorf("%w: не удалось прочитать скриншот выписки", domain.ErrValidation))
			return
		}
		data, err := io.ReadAll(io.LimitReader(file, receipt.MaxImageBytes+1))
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			a.error(w, fmt.Errorf("%w: не удалось прочитать скриншот выписки", domain.ErrValidation))
			return
		}
		images = append(images, data)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	id, err := a.receipts.UploadStatementPhotos(ctx, owner, images, accountID)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (a *API) photoResult(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	result, err := a.receipts.PhotoResult(r.Context(), r.PathValue("id"), owner)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) statementResult(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	result, err := a.receipts.StatementResult(r.Context(), r.PathValue("id"), owner)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) updateReceipt(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input struct {
		Revision int64               `json:"revision"`
		Input    domain.ReceiptInput `json:"input"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	draft, err := a.receipts.Update(r.Context(), r.PathValue("id"), userID, input.Revision, input.Input)
	if err != nil {
		a.error(w, err)
		return
	}
	if draft.Collaboration != nil {
		a.receipts.NotifyOwnerUpdated(r.Context(), userID, draft.ID)
	}
	writeJSON(w, http.StatusOK, draft)
}
func WithReceiptDeleted(notify func(context.Context, int64)) Option {
	return func(a *API) { a.receiptDeleted = notify }
}

func (a *API) deleteReceipt(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	revision, err := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
	if err != nil || revision <= 0 {
		a.error(w, fmt.Errorf("%w: неверная ревизия чека", domain.ErrValidation))
		return
	}
	if err := a.receipts.Delete(r.Context(), r.PathValue("id"), userID, revision); err != nil {
		a.error(w, err)
		return
	}
	if a.receiptDeleted != nil {
		a.receiptDeleted(r.Context(), userID)
	}
	w.WriteHeader(http.StatusNoContent)
}
func (a *API) previewReceipt(w http.ResponseWriter, r *http.Request) {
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
	preview, err := a.receipts.Preview(r.Context(), r.PathValue("id"), userID, input.Revision)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}
func (a *API) commitReceipt(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input struct {
		Revision int64 `json:"revision"`
		Reviewed bool  `json:"reviewed"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if !input.Reviewed {
		a.error(w, fmt.Errorf("%w: подтверди, что проверили итоговые доли", domain.ErrValidation))
		return
	}
	result, err := a.receipts.Commit(r.Context(), r.PathValue("id"), userID, input.Revision)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type telegramLinkResponse struct {
	Link string `json:"link"`
}

func (a *API) receiptTelegram(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	_, err := a.receipts.Get(r.Context(), id, userID)
	if errors.Is(err, domain.ErrReceiptNotFound) {
		_, err = a.receipts.Collaboration(r.Context(), id, userID)
	}
	if err != nil {
		a.error(w, err)
		return
	}
	if a.botUsername == "" {
		a.error(w, fmt.Errorf("%w: имя бота не настроено", domain.ErrValidation))
		return
	}
	link := url.URL{Scheme: "https", Host: "t.me", Path: a.botUsername, RawQuery: url.Values{"start": {"receipt_" + id}}.Encode()}
	writeJSON(w, http.StatusOK, telegramLinkResponse{Link: link.String()})
}

func (a *API) receiptImage(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	mime, data, err := a.receipts.Image(r.Context(), r.PathValue("id"), userID)
	if err != nil {
		a.error(w, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline")
	_, _ = w.Write(data)
}
