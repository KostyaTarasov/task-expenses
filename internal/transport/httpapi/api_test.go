package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestHealth(t *testing.T) {
	a := New(nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, "")
	r := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d", w.Code)
	}
}

func TestSavedNotificationFailureIsVisible(t *testing.T) {
	a := &API{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	w := httptest.NewRecorder()
	a.error(w, domain.ErrSavedButUndelivered)
	if w.Code != http.StatusBadGateway || !bytes.Contains(w.Body.Bytes(), []byte("saved_notification_failed")) || !bytes.Contains(w.Body.Bytes(), []byte("не повторяй")) {
		t.Fatalf("response = %d %s", w.Code, w.Body.String())
	}
}

type repo struct{ entries map[int64]domain.Expense }

func (r *repo) UpsertUser(context.Context, int64, string) error { return nil }
func (r *repo) CreateExpense(_ context.Context, in domain.CreateExpense) (domain.Expense, error) {
	if r.entries == nil {
		r.entries = map[int64]domain.Expense{}
	}
	e := domain.Expense{ID: int64(len(r.entries) + 1), UserID: in.UserID, Amount: in.Amount, Category: in.Category, SpentAt: domain.Date{Time: in.SpentAt}, Comment: in.Comment}
	r.entries[e.ID] = e
	return e, nil
}
func (r *repo) GetExpense(_ context.Context, id int64, _ *int64) (domain.Expense, error) {
	e, ok := r.entries[id]
	if !ok {
		return domain.Expense{}, domain.ErrNotFound
	}
	return e, nil
}
func (r *repo) ListExpenses(_ context.Context, _ domain.ExpenseFilter) (domain.ExpenseList, error) {
	out := domain.ExpenseList{Items: []domain.Expense{}}
	for _, e := range r.entries {
		out.Items = append(out.Items, e)
		out.TotalCount++
		out.TotalAmount += e.Amount
	}
	return out, nil
}
func (r *repo) UpdateExpense(_ context.Context, id int64, _ *int64, in domain.UpdateExpense) (domain.Expense, error) {
	e, err := r.GetExpense(context.Background(), id, nil)
	if err != nil {
		return e, err
	}
	if in.Amount != nil {
		e.Amount = *in.Amount
	}
	r.entries[id] = e
	return e, nil
}
func (r *repo) DeleteExpense(_ context.Context, id int64, _ *int64) (domain.Expense, error) {
	e, err := r.GetExpense(context.Background(), id, nil)
	if err == nil {
		delete(r.entries, id)
	}
	return e, err
}
func (r *repo) CreateIncome(context.Context, domain.CreateIncome) (domain.Income, error) {
	return domain.Income{}, domain.ErrValidation
}
func (r *repo) GetIncome(context.Context, int64, *int64) (domain.Income, error) {
	return domain.Income{}, domain.ErrIncomeNotFound
}
func (r *repo) ListIncomes(context.Context, domain.IncomeFilter) (domain.IncomeList, error) {
	return domain.IncomeList{Items: []domain.Income{}}, nil
}
func (r *repo) UpdateIncome(context.Context, int64, *int64, domain.UpdateIncome) (domain.Income, error) {
	return domain.Income{}, domain.ErrIncomeNotFound
}
func (r *repo) DeleteIncome(context.Context, int64, *int64) (domain.Income, error) {
	return domain.Income{}, domain.ErrIncomeNotFound
}
func (r *repo) Summary(context.Context, domain.SummaryFilter) (domain.Summary, error) {
	return domain.Summary{}, nil
}
func (r *repo) OperationTotals(context.Context, domain.SummaryFilter, bool) ([]domain.OperationTotal, error) {
	return nil, nil
}
func (r *repo) OperationDetails(context.Context, domain.OperationFilter, bool) ([]domain.OperationDetail, error) {
	return nil, nil
}
func (r *repo) CategoryLimits(context.Context, *int64) ([]domain.CategoryLimit, error) {
	return nil, nil
}
func (r *repo) SetCategoryLimit(context.Context, domain.CategoryLimit) error { return nil }
func (r *repo) ListUsers(context.Context) ([]domain.User, error)             { return []domain.User{}, nil }
func (r *repo) CreateOperationEditSession(context.Context, int64, []int64, []int64, time.Time) (string, error) {
	return "", nil
}
func (r *repo) GetOperationEditSession(context.Context, string, int64) ([]int64, []int64, error) {
	return nil, nil, domain.ErrNotFound
}
func (r *repo) DeleteOperationEditSession(context.Context, string, int64) error { return nil }
func testAPI() http.Handler {
	return New(budget.New(&repo{}, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, "")
}

func TestCreateAndGetExpense(t *testing.T) {
	a := testAPI()
	body := []byte(`{"user_id":1,"amount":"350.50","category":"продукты","spent_at":"2026-01-02","comment":"кофе"}`)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/expenses", bytes.NewReader(body)))
	if w.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", w.Code, w.Body.String())
	}
	var created map[string]any
	if err := json.NewDecoder(w.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created["amount"] != 350.5 || created["spent_at"] != "2026-01-02" {
		t.Fatalf("wrong dto: %#v", created)
	}
	w = httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/expenses/1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("get status=%d", w.Code)
	}
}
func TestValidationAndNotFoundFormat(t *testing.T) {
	a := testAPI()
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/expenses", bytes.NewBufferString(`{"user_id":1,"amount":0,"category":"продукты"}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte(`"code":"validation"`)) {
		t.Fatalf("body=%s", w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("сумма должна быть больше нуля")) {
		t.Fatalf("validation message is not in Russian: %s", w.Body.String())
	}
	w = httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/expenses/404", nil))
	if w.Code != http.StatusNotFound || !bytes.Contains(w.Body.Bytes(), []byte(`"code":"not_found"`)) {
		t.Fatalf("not found response: %d %s", w.Code, w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("Расход не найден")) {
		t.Fatalf("not-found message is not in Russian: %s", w.Body.String())
	}
}

func TestInvalidUserIDRemainsValidationErrorWithOtherFilters(t *testing.T) {
	for _, query := range []string{
		"user_id=abc&limit=10",
		"user_id=abc&offset=10",
	} {
		w := httptest.NewRecorder()
		testAPI().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/expenses?"+query, nil))
		if w.Code != http.StatusBadRequest {
			t.Errorf("query %q status = %d, want 400; body: %s", query, w.Code, w.Body.String())
		}
	}
}

// Панель ходит в API с того же адреса, поэтому чужим сайтам API не открывается.
func TestAPIIsNotOpenToOtherSites(t *testing.T) {
	w := httptest.NewRecorder()
	testAPI().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("CORS origin = %q, want none", got)
	}
}

func TestCreateExpensePreservesDateInWestOfUTCLocation(t *testing.T) {
	location, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	repository := &repo{}
	handler := New(budget.New(repository, location), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, "")
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/expenses",
		bytes.NewBufferString(`{"user_id":1,"amount":100,"category":"продукты","spent_at":"2026-01-02"}`),
	)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, request)

	if w.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", w.Code, w.Body.String())
	}
	if got := repository.entries[1].SpentAt.Format("2006-01-02"); got != "2026-01-02" {
		t.Fatalf("stored date = %s, want 2026-01-02", got)
	}
}
