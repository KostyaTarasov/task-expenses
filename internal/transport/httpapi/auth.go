package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (a *API) telegramBot(w http.ResponseWriter, r *http.Request) {
	if a.botUsername == "" {
		a.logger.Warn("не задан TELEGRAM_BOT_USERNAME; невозможно открыть бота из панели")
		http.Redirect(w, r, "/app?login=telegram-unavailable", http.StatusSeeOther)
		return
	}
	start := "panel"
	switch strings.ToLower(r.Host) {
	case "tratkot.ward-hub.com":
		start = "panel_tratkot"
	case "spendcat.ward-hub.com":
		start = "panel_spendcat"
	}
	link := url.URL{
		Scheme:   "https",
		Host:     "t.me",
		Path:     a.botUsername,
		RawQuery: url.Values{"start": {start}}.Encode(),
	}
	http.Redirect(w, r, link.String(), http.StatusSeeOther)
}

type viewerKey struct{}

func sessionToken(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return token
}

func (a *API) scope(r *http.Request) *int64 {
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok {
		return nil
	}
	id := viewer.UserID
	return &id
}

type webAppLoginInput struct {
	InitData   string `json:"init_data"`
	PanelToken string `json:"panel_token"`
	Version    string `json:"version"`
	Platform   string `json:"platform"`
	TimeZone   string `json:"time_zone"`
}

func WithWidgets(service *widget.Service) Option {
	return func(a *API) { a.widgets = service }
}

type webAppLoginResponse struct {
	Session string `json:"session"`
}

func (a *API) webAppLogin(w http.ResponseWriter, r *http.Request) {
	if a.auth == nil {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		a.error(w, domain.ErrForbidden)
		return
	}
	var input webAppLoginInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	current, currentErr := a.auth.Session(r.Context(), sessionToken(r))
	if currentErr != nil && !errors.Is(currentErr, domain.ErrUnauthorized) {
		a.error(w, currentErr)
		return
	}
	var session string
	var viewer domain.Viewer
	var err error
	if input.InitData != "" {
		session, viewer, err = a.auth.WebAppLogin(r.Context(), input.InitData)
	} else if input.PanelToken != "" {
		session, viewer, err = a.auth.PanelTokenLogin(r.Context(), input.PanelToken)
	} else {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	if err != nil {
		a.error(w, err)
		return
	}
	if currentErr == nil && current.UserID != viewer.UserID {
		if err := a.auth.Logout(r.Context(), session); err != nil {
			a.error(w, err)
			return
		}
		a.error(w, fmt.Errorf("%w: ты уже в другом аккаунте, сначала выйди из него", domain.ErrForbidden))
		return
	}
	if a.widgets != nil && input.Version != "" {
		if err := a.widgets.RecordClient(r.Context(), viewer.UserID, input.Version, input.Platform); err != nil {
			a.logger.Warn("не удалось сохранить версию Telegram", "user_id", viewer.UserID, "error", err)
		}
	}
	if a.service != nil && input.TimeZone != "" {
		if err := a.service.RememberNotificationZone(r.Context(), viewer.UserID, input.TimeZone); err != nil {
			a.logger.Warn("не удалось сохранить часовой пояс клиента", "user_id", viewer.UserID, "error", err)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, webAppLoginResponse{Session: session})
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok {
		writeJSON(w, http.StatusOK, domain.Viewer{Admin: true, Language: domain.DefaultLanguage()})
		return
	}
	if a.service != nil {
		if lang, err := a.service.Language(r.Context(), viewer.UserID); err == nil {
			viewer.Language = lang
		}
	}
	if viewer.Language == "" {
		viewer.Language = domain.DefaultLanguage()
	}
	writeJSON(w, http.StatusOK, viewer)
}
