package httpapi

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	sessionCookie    = "budget_session"
	familyViewHeader = "X-Family-View"
)

func (a *API) telegramBot(w http.ResponseWriter, r *http.Request) {
	if a.botUsername == "" {
		a.logger.Warn("не задан TELEGRAM_BOT_USERNAME; невозможно открыть бота из панели")
		http.Redirect(w, r, "/?login=telegram-unavailable", http.StatusSeeOther)
		return
	}
	start := "web"
	if id := r.URL.Query().Get("receipt"); receipt.ValidID(id) {
		start = "receipt_" + id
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
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return token
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (a *API) scope(r *http.Request) *int64 {
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || viewer.Admin && r.Header.Get(familyViewHeader) == "1" {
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
	target, targetErr := a.auth.LoginUser(r.Context(), r.URL.Query().Get("token"))
	current, _, currentErr := a.auth.Session(r.Context(), sessionToken(r))
	if targetErr == nil && currentErr == nil && target.UserID != current.UserID {
		a.prepareLogin(w, r, current)
		return
	}
	if targetErr != nil && !errors.Is(targetErr, domain.ErrUnauthorized) {
		a.error(w, targetErr)
		return
	}
	if currentErr != nil && !errors.Is(currentErr, domain.ErrUnauthorized) {
		a.error(w, currentErr)
		return
	}
	session, _, err := a.auth.Login(r.Context(), r.URL.Query().Get("token"))
	if errors.Is(err, domain.ErrUnauthorized) {
		target := "/?login=expired"
		if next := receiptNext(r.URL.Query().Get("next")); next != "/" {
			target += "#receipt=" + strings.TrimPrefix(next, "/#receipt=")
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	if err != nil {
		a.error(w, err)
		return
	}
	a.setSessionCookie(w, r, session)
	http.Redirect(w, r, receiptNext(r.URL.Query().Get("next")), http.StatusSeeOther)
}

type webAppLoginInput struct {
	InitData string `json:"init_data"`
	Version  string `json:"version"`
	Platform string `json:"platform"`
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
	current, _, currentErr := a.auth.Session(r.Context(), sessionToken(r))
	if currentErr != nil && !errors.Is(currentErr, domain.ErrUnauthorized) {
		a.error(w, currentErr)
		return
	}
	session, viewer, err := a.auth.WebAppLogin(r.Context(), input.InitData)
	if err != nil {
		a.error(w, err)
		return
	}
	if currentErr == nil && current.UserID != viewer.UserID {
		if err := a.auth.Logout(r.Context(), session); err != nil {
			a.error(w, err)
			return
		}
		a.error(w, fmt.Errorf("%w: вы уже вошли в другой аккаунт, сначала выйдите из него", domain.ErrForbidden))
		return
	}
	if a.widgets != nil && input.Version != "" {
		if err := a.widgets.RecordClient(r.Context(), viewer.UserID, input.Version, input.Platform); err != nil {
			a.logger.Warn("не удалось сохранить версию Telegram", "user_id", viewer.UserID, "error", err)
		}
	}
	a.setSessionCookie(w, r, session)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, webAppLoginResponse{Session: session})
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

func receiptNext(next string) string {
	prefix := "/#receipt="
	if strings.HasPrefix(next, prefix) && receipt.ValidID(strings.TrimPrefix(next, prefix)) {
		return next
	}
	return "/"
}

const pendingLoginCookie = "budget_pending_login"

var loginConfirmationPage = template.Must(template.New("login").Parse(`<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Смена аккаунта</title><body><h1>Сменить аккаунт?</h1><p>Сейчас вы вошли как Telegram ID {{.Current}}. Ссылка ведёт в аккаунт Telegram ID {{.Target}}.</p><p>Продолжайте, только если это ваш аккаунт.</p><form method="post" action="/api/auth/login/confirm"><input type="hidden" name="nonce" value="{{.Nonce}}"><input type="hidden" name="next" value="{{.Next}}"><button type="submit">Войти в другой аккаунт</button></form><p><a href="/">Остаться в текущем аккаунте</a></p></body></html>`))

func (a *API) prepareLogin(w http.ResponseWriter, r *http.Request, current domain.Viewer) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		a.error(w, err)
		return
	}
	nonce := base64.RawURLEncoding.EncodeToString(raw[:])
	ticket, target, err := a.auth.PrepareLogin(r.Context(), r.URL.Query().Get("token"))
	if err != nil {
		a.error(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: pendingLoginCookie, Value: ticket + "." + nonce, Path: "/api/auth/login", MaxAge: 300, HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteStrictMode})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	if err := loginConfirmationPage.Execute(w, struct {
		Current, Target int64
		Nonce, Next     string
	}{current.UserID, target.UserID, nonce, receiptNext(r.URL.Query().Get("next"))}); err != nil {
		a.logger.Error("не удалось показать подтверждение входа", "error", err)
	}
}

func (a *API) confirmLogin(w http.ResponseWriter, r *http.Request) {
	if a.auth == nil {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil {
		a.error(w, fmt.Errorf("%w: неверное подтверждение входа", domain.ErrValidation))
		return
	}
	cookie, err := r.Cookie(pendingLoginCookie)
	if err != nil {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	ticket, nonce, ok := strings.Cut(cookie.Value, ".")
	if !ok || nonce == "" || subtle.ConstantTimeCompare([]byte(nonce), []byte(r.PostForm.Get("nonce"))) != 1 {
		a.error(w, domain.ErrForbidden)
		return
	}
	session, _, err := a.auth.ConfirmLogin(r.Context(), ticket)
	if err != nil {
		a.error(w, err)
		return
	}
	a.setSessionCookie(w, r, session)
	http.SetCookie(w, &http.Cookie{Name: pendingLoginCookie, Path: "/api/auth/login", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, receiptNext(r.PostForm.Get("next")), http.StatusSeeOther)
}
