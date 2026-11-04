package httpapi

import (
	"net/http"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (a *API) limitStatuses(w http.ResponseWriter, r *http.Request) {
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || viewer.UserID <= 0 {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	result, err := a.service.CategoryLimitStatuses(r.Context(), viewer.UserID)
	if err != nil {
		a.error(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}
