package httpapi

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const sessionCookie = "budget_session"

func (a *API) telegramBot(w http.ResponseWriter, r *http.Request) {
	if a.botUsername == "" {
		a.logger.Warn("не задан TELEGRAM_BOT_USERNAME; невозможно открыть бота из панели")
		http.Redirect(w, r, "/?login=telegram-unavailable", http.StatusSeeOther)
		return
	}
	link := url.URL{
		Scheme:   "https",
		Host:     "t.me",
		Path:     a.botUsername,
		RawQuery: url.Values{"start": {"panel"}}.Encode(),
	}
	http.Redirect(w, r, link.String(), http.StatusSeeOther)
}

type viewerKey struct{}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (a *API) scope(r *http.Request) *int64 {
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || viewer.Admin {
		return nil
	}
	id := viewer.UserID
	return &id
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	if a.auth == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	session, _, err := a.auth.Login(r.Context(), r.URL.Query().Get("token"))
	if errors.Is(err, domain.ErrUnauthorized) {
		http.Redirect(w, r, "/?login=expired", http.StatusSeeOther)
		return
	}
	if err != nil {
		a.error(w, err)
		return
	}
	a.setSessionCookie(w, r, session)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *API) setSessionCookie(w http.ResponseWriter, r *http.Request, session string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    session,
		Path:     "/",
		MaxAge:   int(a.auth.SessionTTL().Seconds()),
		HttpOnly: true,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok {
		writeJSON(w, http.StatusOK, domain.Viewer{Admin: true})
		return
	}
	writeJSON(w, http.StatusOK, viewer)
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if a.auth != nil {
		if err := a.auth.Logout(r.Context(), sessionToken(r)); err != nil {
			a.error(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}
