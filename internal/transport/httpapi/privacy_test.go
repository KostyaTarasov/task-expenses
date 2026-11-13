package httpapi

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
)

func TestPrivacyPolicyIsPublicAndMatchesWebStaticFiles(t *testing.T) {
	repo := memory.New()
	handler := New(budget.New(repo, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth.New(&memoryTokens{}, nil), "tratkot_bot")

	for _, path := range []string{"/privacy", "/privacy.html"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, rec.Code)
		}
		body := rec.Body.String()
		for _, expected := range []string{"Groq", "OpenRouter", "30 дней", "7 рабочих дней", "data_collection: deny"} {
			if !strings.Contains(body, expected) {
				t.Fatalf("%s missing %q", path, expected)
			}
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
			t.Fatalf("%s unexpected CSP: %q", path, csp)
		}
		staticHTML, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "public", "privacy.html"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(rec.Body.Bytes(), staticHTML) {
			t.Fatalf("%s does not match web/public/privacy.html", path)
		}
	}

	cssRec := httptest.NewRecorder()
	handler.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/privacy.css", nil))
	if cssRec.Code != http.StatusOK {
		t.Fatalf("/privacy.css status = %d, want 200", cssRec.Code)
	}
	staticCSS, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "public", "privacy.css"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cssRec.Body.Bytes(), staticCSS) {
		t.Fatal("/privacy.css does not match web/public/privacy.css")
	}

	apiRec := httptest.NewRecorder()
	handler.ServeHTTP(apiRec, httptest.NewRequest(http.MethodGet, "/api/expenses", nil))
	if apiRec.Code != http.StatusUnauthorized {
		t.Fatalf("/api/expenses without session status = %d, want 401", apiRec.Code)
	}
}
