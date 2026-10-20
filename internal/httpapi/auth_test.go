package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/KostyaTarasov/task-expenses/internal/service"
)

type memoryTokens struct {
	tokens map[string]struct {
		user    int64
		kind    string
		expires time.Time
	}
}

func (m *memoryTokens) SaveToken(_ context.Context, hash string, userID int64, kind string, expires time.Time) error {
	if m.tokens == nil {
		m.tokens = map[string]struct {
			user    int64
			kind    string
			expires time.Time
		}{}
	}
	m.tokens[hash] = struct {
		user    int64
		kind    string
		expires time.Time
	}{userID, kind, expires}
	return nil
}

func (m *memoryTokens) ConsumeToken(ctx context.Context, hash, kind string) (int64, error) {
	user, err := m.TokenUser(ctx, hash, kind)
	if err == nil {
		delete(m.tokens, hash)
	}
	return user, err
}

func (m *memoryTokens) TokenUser(_ context.Context, hash, kind string) (int64, error) {
	token, ok := m.tokens[hash]
	if !ok || token.kind != kind || time.Now().After(token.expires) {
		return 0, domain.ErrUnauthorized
	}
	return token.user, nil
}

func (m *memoryTokens) DeleteToken(_ context.Context, hash string) error {
	delete(m.tokens, hash)
	return nil
}

type scopedRepo struct {
	repo
	lastFilter domain.ExpenseFilter
}

func (r *scopedRepo) ListExpenses(ctx context.Context, f domain.ExpenseFilter) (domain.ExpenseList, error) {
	r.lastFilter = f
	return r.repo.ListExpenses(ctx, f)
}

func (r *scopedRepo) GetExpense(_ context.Context, id int64, userID *int64) (domain.Expense, error) {
	e, ok := r.entries[id]
	if !ok || userID != nil && e.UserID != *userID {
		return domain.Expense{}, domain.ErrNotFound
	}
	return e, nil
}

func (r *scopedRepo) ListUsers(context.Context) ([]domain.User, error) {
	return []domain.User{{TelegramID: 1, Name: "Админ"}, {TelegramID: 2, Name: "Лена"}}, nil
}

func loginAs(t *testing.T, handler http.Handler, auth *service.Auth, userID int64) *http.Cookie {
	t.Helper()
	token, err := auth.IssueLogin(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/auth/login?token="+url.QueryEscape(token), nil))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("login status %d location %q", w.Code, w.Header().Get("Location"))
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == sessionCookie && cookie.HttpOnly {
			return cookie
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func TestAuthScopesMemberToOwnData(t *testing.T) {
	store := &scopedRepo{repo: repo{entries: map[int64]domain.Expense{
		1: {ID: 1, UserID: 1, Amount: 100, Category: domain.Food},
		2: {ID: 2, UserID: 2, Amount: 200, Category: domain.Food},
	}}}
	auth := service.NewAuth(&memoryTokens{}, map[int64]struct{}{1: {}})
	handler := New(service.New(store, time.UTC), nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/expenses", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status %d", w.Code)
	}

	member := loginAs(t, handler, auth, 2)
	request := func(method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := request(http.MethodGet, "/api/expenses?user_id=1", member); w.Code != http.StatusOK || store.lastFilter.UserID == nil || *store.lastFilter.UserID != 2 {
		t.Fatalf("member list status %d filter %+v", w.Code, store.lastFilter.UserID)
	}
	if w := request(http.MethodGet, "/api/expenses/1", member); w.Code != http.StatusNotFound {
		t.Fatalf("member read other's expense: %d", w.Code)
	}
	if w := request(http.MethodGet, "/api/expenses/2", member); w.Code != http.StatusOK {
		t.Fatalf("member own expense: %d", w.Code)
	}
	w = request(http.MethodGet, "/api/users", member)
	var users struct {
		Items []domain.User `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &users); err != nil || len(users.Items) != 1 || users.Items[0].TelegramID != 2 {
		t.Fatalf("member users = %s", w.Body.String())
	}
	if w := request(http.MethodGet, "/api/auth/me", member); !strings.Contains(w.Body.String(), `"admin":false`) {
		t.Fatalf("me = %s", w.Body.String())
	}

	admin := loginAs(t, handler, auth, 1)
	if w := request(http.MethodGet, "/api/expenses?user_id=2", admin); w.Code != http.StatusOK || store.lastFilter.UserID == nil || *store.lastFilter.UserID != 2 {
		t.Fatalf("admin filter %+v", store.lastFilter.UserID)
	}
	if w := request(http.MethodGet, "/api/expenses", admin); w.Code != http.StatusOK || store.lastFilter.UserID != nil {
		t.Fatalf("admin all filter %+v", store.lastFilter.UserID)
	}
	if w := request(http.MethodGet, "/api/expenses/2", admin); w.Code != http.StatusOK {
		t.Fatalf("admin read: %d", w.Code)
	}

	if w := request(http.MethodPost, "/api/auth/logout", member); w.Code != http.StatusNoContent {
		t.Fatalf("logout %d", w.Code)
	}
	if w := request(http.MethodGet, "/api/expenses", member); w.Code != http.StatusUnauthorized {
		t.Fatalf("after logout %d", w.Code)
	}
}

func TestLoginTokenWorksOnce(t *testing.T) {
	auth := service.NewAuth(&memoryTokens{}, nil)
	handler := New(service.New(&repo{}, time.UTC), nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth)
	token, err := auth.IssueLogin(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"/", "/?login=expired"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/auth/login?token="+url.QueryEscape(token), nil))
		if got := w.Header().Get("Location"); got != want {
			t.Fatalf("attempt %d location %q; want %q", i+1, got, want)
		}
	}
}
