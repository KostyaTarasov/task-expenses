package httpapi

import (
	"net/http"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/excel"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (a *API) export(w http.ResponseWriter, r *http.Request) {
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || viewer.UserID <= 0 {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	month := r.URL.Query().Get("month")
	data, err := invest.MonthReport(r.Context(), a.service, a.investments, viewer.UserID, month)
	if err != nil {
		a.error(w, err)
		return
	}
	if a.debts != nil {
		debts, err := a.debts.List(r.Context(), domain.DebtFilter{UserID: viewer.UserID})
		if err != nil {
			a.error(w, err)
			return
		}
		data.Debts = debts.Items
	}
	file, err := excel.MonthWorkbook(data)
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
