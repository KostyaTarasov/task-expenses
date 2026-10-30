package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/excel"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type DocumentSender func(ctx context.Context, chatID int64, name string, data []byte) error

type Option func(*API)

func WithDocumentSender(send DocumentSender) Option {
	return func(a *API) { a.sendDocument = send }
}

func (a *API) export(w http.ResponseWriter, r *http.Request) {
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || viewer.UserID <= 0 {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	month := r.URL.Query().Get("month")
	file, err := a.monthWorkbook(r.Context(), viewer.UserID, month)
	if err != nil {
		a.error(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+excel.FileName(month)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(file); err != nil {
		a.logger.Warn("не удалось отправить файл выгрузки", "error", err)
	}
}

func (a *API) exportToTelegram(w http.ResponseWriter, r *http.Request) {
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || viewer.UserID <= 0 {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	if a.sendDocument == nil {
		a.error(w, fmt.Errorf("%w: отправка файлов в Telegram не настроена", domain.ErrValidation))
		return
	}
	month := r.URL.Query().Get("month")
	file, err := a.monthWorkbook(r.Context(), viewer.UserID, month)
	if err != nil {
		a.error(w, err)
		return
	}
	if err := a.sendDocument(r.Context(), viewer.UserID, excel.FileName(month), file); err != nil {
		a.logger.Error("не удалось отправить выгрузку в Telegram", "error", err, "user_id", viewer.UserID)
		a.error(w, fmt.Errorf("не удалось отправить файл в Telegram: %w", err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) monthWorkbook(ctx context.Context, userID int64, month string) ([]byte, error) {
	data, err := invest.MonthReport(ctx, a.service, a.investments, userID, month)
	if err != nil {
		return nil, err
	}
	if a.debts != nil {
		debts, err := a.debts.List(ctx, domain.DebtFilter{UserID: userID})
		if err != nil {
			return nil, err
		}
		data.Debts = debts.Items
	}
	return excel.MonthWorkbook(data)
}
