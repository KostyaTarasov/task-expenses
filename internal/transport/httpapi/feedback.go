package httpapi

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (a *API) feedbackAdmin(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || a.auth == nil {
		a.error(w, domain.ErrUnauthorized)
		return false
	}
	if !viewer.Admin {
		a.error(w, domain.ErrForbidden)
		return false
	}
	return true
}

func (a *API) listFeedback(w http.ResponseWriter, r *http.Request) {
	if !a.feedbackAdmin(w, r) {
		return
	}
	limit, offset := 25, 0
	var err error
	if value := r.URL.Query().Get("limit"); value != "" {
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 {
			a.error(w, fmt.Errorf("%w: неверный limit", domain.ErrValidation))
			return
		}
	}
	if value := r.URL.Query().Get("offset"); value != "" {
		offset, err = strconv.Atoi(value)
		if err != nil {
			a.error(w, fmt.Errorf("%w: неверный offset", domain.ErrValidation))
			return
		}
	}
	list, err := a.feedback.List(r.Context(), limit, offset, r.URL.Query().Get("status"))
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) setFeedbackStatus(w http.ResponseWriter, r *http.Request) {
	if !a.feedbackAdmin(w, r) {
		return
	}
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var input struct {
		Status string `json:"status"`
	}
	if err = decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if err = a.feedback.SetStatus(r.Context(), id, input.Status); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) feedbackImage(w http.ResponseWriter, r *http.Request) {
	if !a.feedbackAdmin(w, r) {
		return
	}
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	imageID, err := strconv.ParseInt(r.PathValue("attachmentID"), 10, 64)
	if err != nil {
		a.error(w, fmt.Errorf("%w: неверный скриншот", domain.ErrValidation))
		return
	}
	img, err := a.feedback.Image(r.Context(), id, imageID)
	if err != nil {
		a.error(w, err)
		return
	}
	w.Header().Set("Content-Type", img.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(img.Data)))
	w.Header().Set("Content-Disposition", `inline; filename="screenshot"`)
	w.WriteHeader(http.StatusOK)
	if _, err = w.Write(img.Data); err != nil {
		a.logger.Warn("не удалось отправить скриншот предложения", "error", err)
	}
}
