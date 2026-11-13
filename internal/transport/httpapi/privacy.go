package httpapi

import (
	_ "embed"
	"net/http"
)

//go:embed privacy.html
var privacyHTML []byte

//go:embed privacy.css
var privacyCSS []byte

func (a *API) privacyPage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'self' https://web.telegram.org")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(privacyHTML)
}

func (a *API) privacyStyle(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(privacyCSS)
}
