package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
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

func (m *memoryTokens) TokenUser(_ context.Context, hash, kind string) (int64, time.Time, error) {
	token, ok := m.tokens[hash]
	if !ok || token.kind != kind || time.Now().After(token.expires) {
		return 0, time.Time{}, domain.ErrUnauthorized
	}
	return token.user, token.expires, nil
}

func (m *memoryTokens) ExtendToken(_ context.Context, hash string, expires time.Time) error {
	token := m.tokens[hash]
	token.expires = expires
	m.tokens[hash] = token
	return nil
}

func (m *memoryTokens) DeleteToken(_ context.Context, hash string) error {
	delete(m.tokens, hash)
	return nil
}

type scopedRepo struct {
	repo
	lastFilter  domain.ExpenseFilter
	lastSummary domain.SummaryFilter
	lastLimit   domain.CategoryLimit
}

func (r *scopedRepo) OperationTotals(_ context.Context, f domain.SummaryFilter, _ bool) ([]domain.OperationTotal, error) {
	r.lastSummary = f
	return nil, nil
}
func (r *scopedRepo) OperationDetails(_ context.Context, f domain.OperationFilter, _ bool) ([]domain.OperationDetail, error) {
	r.lastSummary = f.SummaryFilter
	return nil, nil
}

func (r *scopedRepo) SetCategoryLimit(_ context.Context, limit domain.CategoryLimit) error {
	r.lastLimit = limit
	return nil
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

func loginAs(t *testing.T, handler http.Handler, service *auth.Service, userID int64) *string {
	t.Helper()
	const botToken = "123:secret"
	service.WithBotToken(botToken)
	initData := signedInitData(botToken, url.Values{
		"auth_date": {strconv.FormatInt(time.Now().Unix(), 10)},
		"user":      {`{"id":` + strconv.FormatInt(userID, 10) + `}`},
	})
	body, err := json.Marshal(webAppLoginInput{InitData: initData})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/auth/webapp", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, request)
	if w.Code != http.StatusOK || len(w.Result().Cookies()) != 0 {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	var response webAppLoginResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil || response.Session == "" {
		t.Fatalf("no session: %v", err)
	}
	return &response.Session
}

func authorize(r *http.Request, session *string) {
	if session != nil {
		r.Header.Set("Authorization", "Bearer "+*session)
	}
}

func TestAuthScopesEveryViewerToOwnData(t *testing.T) {
	store := &scopedRepo{entries: map[int64]domain.Expense{
		1: {ID: 1, UserID: 1, Amount: 100, Category: domain.Food},
		2: {ID: 2, UserID: 2, Amount: 200, Category: domain.Food},
	}}
	auth := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
	handler := New(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "")

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/expenses", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status %d", w.Code)
	}
	if got := w.Result().Header.Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("anonymous cache control = %q", got)
	}

	member := loginAs(t, handler, auth, 2)
	send := func(method, path string, session *string, family bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		authorize(r, session)
		if family {
			r.Header.Set("X-Family-View", "1")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	request := func(method, path string, session *string) *httptest.ResponseRecorder {
		return send(method, path, session, false)
	}
	family := func(method, path string, session *string) *httptest.ResponseRecorder {
		return send(method, path, session, true)
	}
	userIDs := func(w *httptest.ResponseRecorder) []int64 {
		var users struct {
			Items []domain.User `json:"items"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &users); err != nil {
			t.Fatalf("users = %s", w.Body.String())
		}
		ids := []int64{}
		for _, user := range users.Items {
			ids = append(ids, user.TelegramID)
		}
		return ids
	}
	if w := request(http.MethodGet, "/api/expenses?user_id=1", member); w.Code != http.StatusOK || store.lastFilter.UserID == nil || *store.lastFilter.UserID != 2 {
		t.Fatalf("member list status %d filter %+v", w.Code, store.lastFilter.UserID)
	} else if got := w.Result().Header.Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("expenses cache control = %q", got)
	}
	if w := family(http.MethodGet, "/api/expenses", member); w.Code != http.StatusOK || store.lastFilter.UserID == nil || *store.lastFilter.UserID != 2 {
		t.Fatalf("member family list status %d filter %+v", w.Code, store.lastFilter.UserID)
	}
	if w := family(http.MethodGet, "/api/expenses/1", member); w.Code != http.StatusNotFound {
		t.Fatalf("member family read other's expense: %d", w.Code)
	}
	if ids := userIDs(family(http.MethodGet, "/api/users", member)); len(ids) != 1 || ids[0] != 2 {
		t.Fatalf("member family users = %v", ids)
	}
	if w := request(http.MethodGet, "/api/expenses/1", member); w.Code != http.StatusNotFound {
		t.Fatalf("member read other's expense: %d", w.Code)
	}
	if w := family(http.MethodGet, "/api/report/operations?kind=expenses&from=2025-01-01&to=2025-01-31&user_id=1", member); w.Code != http.StatusOK || store.lastSummary.UserID == nil || *store.lastSummary.UserID != 2 {
		t.Fatalf("member report status %d filter %+v", w.Code, store.lastSummary.UserID)
	} else if got := w.Result().Header.Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("report cache control = %q", got)
	}
	setLimit := func(session *string, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, "/api/limits", strings.NewReader(body))
		authorize(r, session)
		r.Header.Set("X-Family-View", "1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := setLimit(member, `{"category":"продукты","amount":"5000"}`); w.Code != http.StatusNoContent || store.lastLimit.UserID != 2 || store.lastLimit.Amount != 500000 {
		t.Fatalf("member limit status %d limit %+v", w.Code, store.lastLimit)
	}
	if w := setLimit(member, `{"category":"продукты","amount":"5000","currency":"RUB"}`); w.Code != http.StatusNoContent || store.lastLimit.Currency != "RUB" {
		t.Fatalf("member limit with currency status %d limit %+v", w.Code, store.lastLimit)
	}
	if w := setLimit(member, `{"category":"продукты","amount":"5000","currency":"ZZ"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("member limit with invalid currency status %d", w.Code)
	}
	if w := setLimit(member, `{"user_id":1,"category":"продукты","amount":"1"}`); w.Code != http.StatusBadRequest || store.lastLimit.Amount != 500000 {
		t.Fatalf("member set limit for another user: status %d limit %+v", w.Code, store.lastLimit)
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
	if w := request(http.MethodGet, "/api/expenses?user_id=2", admin); w.Code != http.StatusOK || store.lastFilter.UserID == nil || *store.lastFilter.UserID != 1 {
		t.Fatalf("admin own filter %+v", store.lastFilter.UserID)
	}
	if w := request(http.MethodGet, "/api/expenses", admin); w.Code != http.StatusOK || store.lastFilter.UserID == nil || *store.lastFilter.UserID != 1 {
		t.Fatalf("admin own all filter %+v", store.lastFilter.UserID)
	}
	if w := request(http.MethodGet, "/api/expenses/2", admin); w.Code != http.StatusNotFound {
		t.Fatalf("admin own read other's expense: %d", w.Code)
	}
	if ids := userIDs(request(http.MethodGet, "/api/users", admin)); len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("admin own users = %v", ids)
	}
	if w := family(http.MethodGet, "/api/expenses?user_id=2", admin); w.Code != http.StatusOK || store.lastFilter.UserID == nil || *store.lastFilter.UserID != 1 {
		t.Fatalf("admin filter %+v", store.lastFilter.UserID)
	}
	if w := family(http.MethodGet, "/api/expenses", admin); w.Code != http.StatusOK || store.lastFilter.UserID == nil || *store.lastFilter.UserID != 1 {
		t.Fatalf("admin all filter %+v", store.lastFilter.UserID)
	}
	if w := family(http.MethodGet, "/api/expenses/2", admin); w.Code != http.StatusNotFound {
		t.Fatalf("admin read: %d", w.Code)
	}
	if ids := userIDs(family(http.MethodGet, "/api/users", admin)); len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("admin family users = %v", ids)
	}
	if w := setLimit(admin, `{"category":"продукты","amount":"700"}`); w.Code != http.StatusNoContent || store.lastLimit.UserID != 1 || store.lastLimit.Amount != 70000 {
		t.Fatalf("admin family limit status %d limit %+v", w.Code, store.lastLimit)
	}
}

func TestLegacyFamilyHeaderKeepsMutationsScoped(t *testing.T) {
	for _, userID := range []int64{1, 2} {
		for _, kind := range []string{"expenses", "incomes"} {
			t.Run(strconv.FormatInt(userID, 10)+"/"+kind, func(t *testing.T) {
				ctx := context.Background()
				store := memory.New()
				foreignUser := 3 - userID
				if _, err := store.CreateExpense(ctx, domain.CreateExpense{UserID: foreignUser, Amount: 12500, Category: domain.Food, SpentAt: time.Now()}); err != nil {
					t.Fatal(err)
				}
				if _, err := store.CreateIncome(ctx, domain.CreateIncome{UserID: foreignUser, Amount: 12500, Category: domain.Salary, ReceivedAt: time.Now()}); err != nil {
					t.Fatal(err)
				}
				authentication := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
				handler := New(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), authentication, "")
				session := loginAs(t, handler, authentication, userID)
				request := func(method, path, body string) *httptest.ResponseRecorder {
					r := httptest.NewRequest(method, path, strings.NewReader(body))
					authorize(r, session)
					r.Header.Set("X-Family-View", "1")
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, r)
					return w
				}
				for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
					if w := request(method, "/api/"+kind+"/1", `{"amount":"999"}`); w.Code != http.StatusNotFound {
						t.Fatalf("foreign %s %s: %d %s", method, kind, w.Code, w.Body)
					}
				}
				category := string(domain.Food)
				if kind == "incomes" {
					category = string(domain.Salary)
				}
				body, err := json.Marshal(map[string]any{"user_id": foreignUser, "amount": "10", "category": category})
				if err != nil {
					t.Fatal(err)
				}
				w := request(http.MethodPost, "/api/"+kind, string(body))
				var created struct {
					UserID int64 `json:"user_id"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
					t.Fatal(err)
				}
				if w.Code != http.StatusCreated || created.UserID != userID {
					t.Fatalf("create %s: %d %s", kind, w.Code, w.Body)
				}
				if expense, err := store.GetExpense(ctx, 1, &foreignUser); err != nil || expense.Amount != 12500 {
					t.Fatalf("foreign expense changed: %+v %v", expense, err)
				}
				if income, err := store.GetIncome(ctx, 1, &foreignUser); err != nil || income.Amount != 12500 {
					t.Fatalf("foreign income changed: %+v %v", income, err)
				}
			})
		}
	}
}

func TestTelegramBotLinkOpensPanelInBot(t *testing.T) {
	handler := New(
		budget.New(&repo{}, time.UTC),
		nil,
		nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		auth.New(&memoryTokens{}, nil),
		"family_expense_diary_bot",
	)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/auth/telegram", nil))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "https://t.me/family_expense_diary_bot?start=panel" {
		t.Fatalf("status %d location %q", w.Code, w.Header().Get("Location"))
	}
}

func TestTelegramBotLinkReturnsToKnownAppHost(t *testing.T) {
	handler := New(budget.New(&repo{}, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth.New(&memoryTokens{}, nil), "family_expense_diary_bot")
	for host, start := range map[string]string{
		"tratkot.ward-hub.com":                  "panel_tratkot",
		"spendcat.ward-hub.com":                 "panel_spendcat",
		"spendcat.ward-hub.com.example.invalid": "panel",
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://"+host+"/api/auth/telegram", nil))
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "https://t.me/family_expense_diary_bot?start="+start {
			t.Fatalf("host %s: status %d location %q", host, w.Code, w.Header().Get("Location"))
		}
	}
}

func TestTelegramBotLinkWithoutUsernameReturnsToConfigurationHint(t *testing.T) {
	handler := New(
		budget.New(&repo{}, time.UTC),
		nil,
		nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		auth.New(&memoryTokens{}, nil),
		"",
	)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/auth/telegram", nil))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/app?login=telegram-unavailable" {
		t.Fatalf("status %d location %q", w.Code, w.Header().Get("Location"))
	}
}

func TestSessionSlidesForwardOncePerDay(t *testing.T) {
	tokens := &memoryTokens{}
	auth := auth.New(tokens, nil)
	handler := New(budget.New(&repo{}, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "")
	session := loginAs(t, handler, auth, 3)
	call := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
		authorize(r, session)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := call(); w.Code != http.StatusOK {
		t.Fatalf("session rejected: %d", w.Code)
	}
	for hash, token := range tokens.tokens {
		token.expires = time.Now().Add(10 * 24 * time.Hour)
		tokens.tokens[hash] = token
	}
	if w := call(); w.Code != http.StatusOK || len(w.Result().Cookies()) != 0 {
		t.Fatalf("session refresh: %d", w.Code)
	}
	for _, token := range tokens.tokens {
		if time.Until(token.expires) < 29*24*time.Hour {
			t.Fatalf("session expiry did not extend: %v", token.expires)
		}
	}
}

func TestBrowserSessionsAndLoginLinksAreRejected(t *testing.T) {
	tokens := &memoryTokens{}
	service := auth.New(tokens, nil)
	handler := New(budget.New(&repo{}, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), service, "")
	const oldToken = "old-browser-session"
	sum := sha256.Sum256([]byte(oldToken))
	if err := tokens.SaveToken(context.Background(), hex.EncodeToString(sum[:]), 2, "session", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	session := loginAs(t, handler, service, 2)
	for _, test := range []struct {
		method, path, header, cookie string
		want                         int
	}{
		{"GET", "/api/auth/me", "", *session, http.StatusUnauthorized},
		{"GET", "/api/auth/me", "Bearer " + oldToken, oldToken, http.StatusUnauthorized},
		{"GET", "/api/auth/login?token=old-link", "Bearer " + *session, "", http.StatusNotFound},
		{"POST", "/api/auth/login/confirm", "Bearer " + *session, "", http.StatusNotFound},
	} {
		r := httptest.NewRequest(test.method, test.path, nil)
		if test.header != "" {
			r.Header.Set("Authorization", test.header)
		}
		if test.cookie != "" {
			r.AddCookie(&http.Cookie{Name: "budget_session", Value: test.cookie})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != test.want || len(w.Result().Cookies()) != 0 {
			t.Errorf("%s %s: got %d, want %d", test.method, test.path, w.Code, test.want)
		}
	}
}

func TestExportDownloadsOnlyOwnMonth(t *testing.T) {
	store := &scopedRepo{entries: map[int64]domain.Expense{
		1: {ID: 1, UserID: 1, Amount: 10000, Category: domain.Food, SpentAt: domain.Date{Time: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}},
	}}
	auth := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
	handler := New(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "")
	get := func(path string, cookie *string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if cookie != nil {
			authorize(r, cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := get("/api/export?month=2026-01", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous export: %d", w.Code)
	}
	for _, user := range []int64{2, 1} {
		cookie := loginAs(t, handler, auth, user)
		w := get("/api/export?month=2026-01", cookie)
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "spreadsheetml") || !strings.Contains(w.Header().Get("Content-Disposition"), "budget-2026-01.xlsx") || w.Body.Len() == 0 {
			t.Fatalf("user %d export: %d %v", user, w.Code, w.Header())
		}
		if got := w.Result().Header.Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("export cache control = %q", got)
		}
		if store.lastFilter.UserID == nil || *store.lastFilter.UserID != user {
			t.Fatalf("user %d exported %v", user, store.lastFilter.UserID)
		}
		if w := get("/api/export?month=2026-1", cookie); w.Code != http.StatusBadRequest {
			t.Fatalf("bad month: %d", w.Code)
		}
	}
}

func signedInitData(token string, values url.Values) string {
	lines := []string{}
	for key := range values {
		lines = append(lines, key+"="+values.Get(key))
	}
	sort.Strings(lines)
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(token))
	mac := hmac.New(sha256.New, secret.Sum(nil))
	mac.Write([]byte(strings.Join(lines, "\n")))
	values.Set("hash", hex.EncodeToString(mac.Sum(nil)))
	return values.Encode()
}

func TestWebAppLoginAcceptsOnlySignedFreshInitData(t *testing.T) {
	auth := auth.New(&memoryTokens{}, nil).WithBotToken("123:secret")
	handler := New(budget.New(&scopedRepo{}, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "")
	fresh := strconv.FormatInt(time.Now().Unix(), 10)
	valid := signedInitData("123:secret", url.Values{"auth_date": {fresh}, "user": {`{"id":2,"first_name":"Лена"}`}})
	for name, test := range map[string]struct {
		initData string
		status   int
	}{
		"valid":     {valid, http.StatusOK},
		"tampered":  {strings.Replace(valid, "%3A2%2C", "%3A1%2C", 1), http.StatusUnauthorized},
		"other bot": {signedInitData("456:other", url.Values{"auth_date": {fresh}, "user": {`{"id":2}`}}), http.StatusUnauthorized},
		"expired":   {signedInitData("123:secret", url.Values{"auth_date": {strconv.FormatInt(time.Now().Add(-2*time.Hour).Unix(), 10)}, "user": {`{"id":2}`}}), http.StatusUnauthorized},
		"no user":   {signedInitData("123:secret", url.Values{"auth_date": {fresh}}), http.StatusUnauthorized},
		"future":    {signedInitData("123:secret", url.Values{"auth_date": {strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)}, "user": {`{"id":2}`}}), http.StatusUnauthorized},
		"duplicate": {valid + "&user=%7B%22id%22%3A1%7D", http.StatusUnauthorized},
	} {
		body, _ := json.Marshal(map[string]string{"init_data": test.initData})
		w := httptest.NewRecorder()
		login := httptest.NewRequest(http.MethodPost, "/api/auth/webapp", strings.NewReader(string(body)))
		login.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(w, login)
		if w.Code != test.status {
			t.Fatalf("%s: status %d; want %d: %s", name, w.Code, test.status, w.Body.String())
		}
		if test.status != http.StatusOK {
			continue
		}
		var response struct{ Session string }
		if err := json.NewDecoder(w.Body).Decode(&response); err != nil || response.Session == "" {
			t.Fatalf("no session: %v", err)
		}
		me := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
		me.Header.Set("Authorization", "Bearer "+response.Session)
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, me)
		var viewer domain.Viewer
		if err := json.NewDecoder(w.Body).Decode(&viewer); err != nil || viewer.UserID != 2 || viewer.Admin {
			t.Fatalf("viewer %+v err %v", viewer, err)
		}
	}
	for name, header := range map[string][2]string{"plain text": {"text/plain", ""}, "cross-site": {"application/json", "cross-site"}} {
		body, _ := json.Marshal(map[string]string{"init_data": valid})
		login := httptest.NewRequest(http.MethodPost, "/api/auth/webapp", strings.NewReader(string(body)))
		login.Header.Set("Content-Type", header[0])
		login.Header.Set("Sec-Fetch-Site", header[1])
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, login)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s: status %d; want 403", name, w.Code)
		}
	}
}
func TestWebAppLoginDoesNotSwapExistingSession(t *testing.T) {
	service := auth.New(&memoryTokens{}, nil).WithBotToken("123:secret")
	handler := New(budget.New(&scopedRepo{}, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), service, "")
	session := loginAs(t, handler, service, 2)
	fresh := strconv.FormatInt(time.Now().Unix(), 10)
	for userID, want := range map[string]int{"1": http.StatusForbidden, "2": http.StatusOK} {
		initData := signedInitData("123:secret", url.Values{"auth_date": {fresh}, "user": {`{"id":` + userID + `}`}})
		body, _ := json.Marshal(map[string]string{"init_data": initData})
		login := httptest.NewRequest(http.MethodPost, "/api/auth/webapp", strings.NewReader(string(body)))
		login.Header.Set("Content-Type", "application/json")
		authorize(login, session)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, login)
		if w.Code != want {
			t.Fatalf("user %s: status %d; want %d", userID, w.Code, want)
		}
		if want == http.StatusForbidden && len(w.Result().Cookies()) != 0 {
			t.Fatal("foreign login changed the current session")
		}
	}
}

func TestExportToTelegramSendsOnlyToViewerChat(t *testing.T) {
	store := &scopedRepo{entries: map[int64]domain.Expense{}}
	auth := auth.New(&memoryTokens{}, nil)
	var chats []int64
	var names []string
	send := func(_ context.Context, chatID int64, name string, data []byte) error {
		if len(data) == 0 {
			t.Fatal("empty workbook")
		}
		chats, names = append(chats, chatID), append(names, name)
		return nil
	}
	handler := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "", nil, nil, nil, WithDocumentSender(send))
	post := func(session *string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/export/telegram?month=2026-01", nil)
		if session != nil {
			authorize(r, session)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	if code := post(nil); code != http.StatusUnauthorized {
		t.Fatalf("anonymous export: %d", code)
	}
	if code := post(loginAs(t, handler, auth, 2)); code != http.StatusNoContent {
		t.Fatalf("export: %d", code)
	}
	if len(chats) != 1 || chats[0] != 2 || names[0] != "budget-2026-01.xlsx" {
		t.Fatalf("sent to %v as %v", chats, names)
	}
	withoutSender := New(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "")
	r := httptest.NewRequest(http.MethodPost, "/api/export/telegram?month=2026-01", nil)
	authorize(r, loginAs(t, withoutSender, auth, 2))
	w := httptest.NewRecorder()
	withoutSender.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("export without sender: %d", w.Code)
	}
}
