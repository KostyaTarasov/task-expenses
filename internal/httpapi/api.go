package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/KostyaTarasov/task-expenses/internal/service"
)

type API struct {
	service     *service.Expenses
	investments *service.Investments
	auth        *service.Auth
	logger      *slog.Logger
	requestID   atomic.Uint64
}

// New собирает HTTP API; investments может быть nil, тогда маршруты инвестиций не регистрируются.
func New(s *service.Expenses, investments *service.Investments, logger *slog.Logger, auth *service.Auth) http.Handler {
	a := &API{service: s, investments: investments, logger: logger, auth: auth}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("GET /api/meta", a.meta)
	mux.HandleFunc("GET /api/auth/login", a.login)
	mux.HandleFunc("GET /api/auth/me", a.me)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("GET /api/categories", a.categories)
	mux.HandleFunc("GET /api/income-categories", a.incomeCategories)
	mux.HandleFunc("GET /api/users", a.users)
	mux.HandleFunc("GET /api/summary", a.summary)
	mux.HandleFunc("GET /api/expenses", a.list)
	mux.HandleFunc("POST /api/expenses", a.create)
	mux.HandleFunc("GET /api/expenses/{id}", a.get)
	mux.HandleFunc("PATCH /api/expenses/{id}", a.update)
	mux.HandleFunc("DELETE /api/expenses/{id}", a.delete)
	mux.HandleFunc("GET /api/incomes", a.listIncomes)
	mux.HandleFunc("POST /api/incomes", a.createIncome)
	mux.HandleFunc("GET /api/incomes/{id}", a.getIncome)
	mux.HandleFunc("PATCH /api/incomes/{id}", a.updateIncome)
	mux.HandleFunc("DELETE /api/incomes/{id}", a.deleteIncome)
	mux.HandleFunc("GET /api/export", a.export)
	if investments != nil {
		mux.HandleFunc("GET /api/portfolio", a.portfolio)
		mux.HandleFunc("GET /api/net-worth", a.netWorth)
		mux.HandleFunc("GET /api/budget", a.budget)
		mux.HandleFunc("GET /api/openings", a.openings)
		mux.HandleFunc("PUT /api/users/{id}/opening", a.setOpening)
		mux.HandleFunc("DELETE /api/holdings/{id}", a.deleteHolding)
		mux.HandleFunc("GET /api/deposits", a.deposits)
		mux.HandleFunc("DELETE /api/deposits/{id}", a.deleteDeposit)
	}
	return a.middleware(mux)
}
func (a *API) health(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }

type metaResponse struct {
	Today string `json:"today"`
}

func (a *API) meta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, metaResponse{Today: a.service.Today().Format("2006-01-02")})
}

type itemsResponse[T any] struct {
	Items T `json:"items"`
}

func (a *API) categories(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, itemsResponse[[]domain.Category]{Items: domain.Categories})
}
func (a *API) incomeCategories(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, itemsResponse[[]domain.IncomeCategory]{Items: domain.IncomeCategories})
}
func (a *API) users(w http.ResponseWriter, r *http.Request) {
	users, err := a.service.Users(r.Context())
	if err != nil {
		a.error(w, err)
		return
	}
	if self := a.scope(r); self != nil {
		visible := []domain.User{}
		for _, user := range users {
			if user.TelegramID == *self {
				visible = append(visible, user)
			}
		}
		users = visible
	}
	writeJSON(w, http.StatusOK, itemsResponse[[]domain.User]{Items: users})
}

type expenseInput struct {
	UserID   int64            `json:"user_id"`
	Amount   json.RawMessage  `json:"amount"`
	Category *domain.Category `json:"category"`
	SpentAt  *string          `json:"spent_at"`
	Comment  *string          `json:"comment"`
}

type incomeInput struct {
	UserID     int64                  `json:"user_id"`
	Amount     json.RawMessage        `json:"amount"`
	Category   *domain.IncomeCategory `json:"category"`
	ReceivedAt *string                `json:"received_at"`
	Comment    *string                `json:"comment"`
}

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%w: некорректный JSON", domain.ErrValidation)
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("%w: некорректный JSON", domain.ErrValidation)
	}
	return nil
}
func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var input expenseInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.Category == nil {
		a.error(w, fmt.Errorf("%w: укажите категорию", domain.ErrValidation))
		return
	}
	amount, err := domain.ParseMoneyJSON(input.Amount)
	if err != nil {
		a.error(w, err)
		return
	}
	var spent time.Time
	if input.SpentAt != nil {
		spent, err = a.service.ParseDate(*input.SpentAt)
		if err != nil {
			a.error(w, err)
			return
		}
	}
	comment := ""
	if input.Comment != nil {
		comment = *input.Comment
	}
	if self := a.scope(r); self != nil {
		input.UserID = *self
	}
	e, err := a.service.Create(r.Context(), domain.CreateExpense{UserID: input.UserID, Amount: amount, Category: *input.Category, SpentAt: spent, Comment: comment, AllowDuplicate: true})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, expenseDTO(e))
}
func (a *API) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	e, err := a.service.Get(r.Context(), id, a.scope(r))
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, expenseDTO(e))
}
func (a *API) update(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var input expenseInput
	if err = decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	var update domain.UpdateExpense
	if input.Amount != nil {
		v, err := domain.ParseMoneyJSON(input.Amount)
		if err != nil {
			a.error(w, err)
			return
		}
		update.Amount = &v
	}
	update.Category = input.Category
	update.Comment = input.Comment
	if input.SpentAt != nil {
		v, err := a.service.ParseDate(*input.SpentAt)
		if err != nil {
			a.error(w, err)
			return
		}
		update.SpentAt = &v
	}
	e, err := a.service.Update(r.Context(), id, a.scope(r), update)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, expenseDTO(e))
}
func (a *API) delete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	if _, err = a.service.Delete(r.Context(), id, a.scope(r)); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type listParameters struct {
	UserID   *int64
	Category string
	From     *time.Time
	To       *time.Time
	Query    string
	Order    string
	Limit    int
	Offset   int
}

func (a *API) parseListParameters(r *http.Request) (listParameters, error) {
	q := r.URL.Query()
	input := listParameters{Category: q.Get("category"), Query: q.Get("query"), Order: q.Get("order")}
	if raw := q.Get("user_id"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			return input, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
		}
		input.UserID = &v
	}
	if raw := q.Get("from"); raw != "" {
		v, err := a.service.ParseDate(raw)
		if err != nil {
			return input, err
		}
		input.From = &v
	}
	if raw := q.Get("to"); raw != "" {
		v, err := a.service.ParseDate(raw)
		if err != nil {
			return input, err
		}
		input.To = &v
	}
	if raw := q.Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil {
			return input, fmt.Errorf("%w: некорректный limit", domain.ErrValidation)
		}
		input.Limit = v
	}
	if raw := q.Get("offset"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil {
			return input, fmt.Errorf("%w: некорректный offset", domain.ErrValidation)
		}
		input.Offset = v
	}
	if self := a.scope(r); self != nil {
		input.UserID = self
	}
	return input, nil
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	f := domain.ExpenseFilter{UserID: input.UserID, From: input.From, To: input.To, Query: input.Query, Order: input.Order, Limit: input.Limit, Offset: input.Offset}
	if input.Category != "" {
		category := domain.Category(input.Category)
		f.Category = &category
	}
	result, err := a.service.List(r.Context(), f)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, listDTO(result))
}

func (a *API) createIncome(w http.ResponseWriter, r *http.Request) {
	var input incomeInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.Category == nil {
		a.error(w, fmt.Errorf("%w: укажите категорию дохода", domain.ErrValidation))
		return
	}
	amount, err := domain.ParseMoneyJSON(input.Amount)
	if err != nil {
		a.error(w, err)
		return
	}
	var received time.Time
	if input.ReceivedAt != nil {
		received, err = a.service.ParseDate(*input.ReceivedAt)
		if err != nil {
			a.error(w, err)
			return
		}
	}
	comment := ""
	if input.Comment != nil {
		comment = *input.Comment
	}
	if self := a.scope(r); self != nil {
		input.UserID = *self
	}
	income, err := a.service.CreateIncome(r.Context(), domain.CreateIncome{UserID: input.UserID, Amount: amount, Category: *input.Category, ReceivedAt: received, Comment: comment, AllowDuplicate: true})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, incomeDTO(income))
}

func (a *API) getIncome(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	income, err := a.service.GetIncome(r.Context(), id, a.scope(r))
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, incomeDTO(income))
}

func (a *API) updateIncome(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var input incomeInput
	if err = decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	var update domain.UpdateIncome
	if input.Amount != nil {
		value, err := domain.ParseMoneyJSON(input.Amount)
		if err != nil {
			a.error(w, err)
			return
		}
		update.Amount = &value
	}
	update.Category = input.Category
	update.Comment = input.Comment
	if input.ReceivedAt != nil {
		value, err := a.service.ParseDate(*input.ReceivedAt)
		if err != nil {
			a.error(w, err)
			return
		}
		update.ReceivedAt = &value
	}
	income, err := a.service.UpdateIncome(r.Context(), id, a.scope(r), update)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, incomeDTO(income))
}

func (a *API) deleteIncome(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	if _, err = a.service.DeleteIncome(r.Context(), id, a.scope(r)); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listIncomes(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	f := domain.IncomeFilter{UserID: input.UserID, From: input.From, To: input.To, Query: input.Query, Order: input.Order, Limit: input.Limit, Offset: input.Offset}
	if input.Category != "" {
		category := domain.IncomeCategory(input.Category)
		f.Category = &category
	}
	result, err := a.service.ListIncomes(r.Context(), f)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, incomeListDTO(result))
}

func (a *API) summary(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.service.Summary(r.Context(), domain.SummaryFilter{UserID: input.UserID, From: input.From, To: input.To})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type expenseResponse struct {
	ID        int64           `json:"id"`
	UserID    int64           `json:"user_id"`
	Amount    domain.Money    `json:"amount"`
	Category  domain.Category `json:"category"`
	SpentAt   string          `json:"spent_at"`
	Comment   string          `json:"comment"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

func expenseDTO(e domain.Expense) expenseResponse {
	return expenseResponse{ID: e.ID, UserID: e.UserID, Amount: e.Amount, Category: e.Category, SpentAt: e.SpentAt.Format("2006-01-02"), Comment: e.Comment, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}
}

type incomeResponse struct {
	ID         int64                 `json:"id"`
	UserID     int64                 `json:"user_id"`
	Amount     domain.Money          `json:"amount"`
	Category   domain.IncomeCategory `json:"category"`
	ReceivedAt string                `json:"received_at"`
	Comment    string                `json:"comment"`
	CreatedAt  time.Time             `json:"created_at"`
	UpdatedAt  time.Time             `json:"updated_at"`
}

func incomeDTO(income domain.Income) incomeResponse {
	return incomeResponse{ID: income.ID, UserID: income.UserID, Amount: income.Amount, Category: income.Category, ReceivedAt: income.ReceivedAt.Format("2006-01-02"), Comment: income.Comment, CreatedAt: income.CreatedAt, UpdatedAt: income.UpdatedAt}
}

type expenseListResponse struct {
	Items       []expenseResponse `json:"items"`
	TotalCount  int               `json:"total_count"`
	TotalAmount domain.Money      `json:"total_amount"`
}

type apiErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type apiErrorResponse struct {
	Error apiErrorDetail `json:"error"`
}

func listDTO(list domain.ExpenseList) expenseListResponse {
	items := make([]expenseResponse, 0, len(list.Items))
	for _, e := range list.Items {
		items = append(items, expenseDTO(e))
	}
	return expenseListResponse{Items: items, TotalCount: list.TotalCount, TotalAmount: list.TotalAmount}
}

type incomeListResponse struct {
	Items       []incomeResponse `json:"items"`
	TotalCount  int              `json:"total_count"`
	TotalAmount domain.Money     `json:"total_amount"`
}

func incomeListDTO(list domain.IncomeList) incomeListResponse {
	items := make([]incomeResponse, 0, len(list.Items))
	for _, income := range list.Items {
		items = append(items, incomeDTO(income))
	}
	return incomeListResponse{Items: items, TotalCount: list.TotalCount, TotalAmount: list.TotalAmount}
}
func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, fmt.Errorf("%w: некорректный ID", domain.ErrValidation)
	}
	return id, nil
}
func (a *API) error(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal"
	message := "Внутренняя ошибка сервера"
	if errors.Is(err, domain.ErrValidation) {
		status = http.StatusBadRequest
		code = "validation"
		message = strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": ")
	} else if errors.Is(err, domain.ErrNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Расход не найден"
	} else if errors.Is(err, domain.ErrIncomeNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Доход не найден"
	} else if errors.Is(err, domain.ErrUnauthorized) {
		status = http.StatusUnauthorized
		code = "unauthorized"
		message = "Войдите через бота: отправьте ему /panel"
	} else if errors.Is(err, domain.ErrForbidden) {
		status = http.StatusForbidden
		code = "forbidden"
		message = "Нет доступа"
	} else if errors.Is(err, domain.ErrHoldingNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Актив не найден"
	} else if errors.Is(err, domain.ErrDepositNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Вклад не найден"
	}
	a.logger.Error("ошибка обработки запроса", "error", err, "status", status)
	writeJSON(w, status, apiErrorResponse{Error: apiErrorDetail{Code: code, Message: message}})
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (a *API) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Request-ID")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		id := strconv.FormatUint(a.requestID.Add(1), 10)
		w.Header().Set("X-Request-ID", id)
		sw := &statusWriter{ResponseWriter: w, status: 200}
		start := time.Now()
		if a.auth != nil && strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/auth/login" {
			viewer, extended, err := a.auth.Session(r.Context(), sessionToken(r))
			if err == nil && extended {
				a.setSessionCookie(sw, r, sessionToken(r))
			}
			if err != nil {
				a.error(sw, err)
				a.logger.Info("HTTP-запрос", "method", r.Method, "path", r.URL.Path, "status", sw.status, "request_id", id, "duration", time.Since(start).String())
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), viewerKey{}, viewer))
		}
		next.ServeHTTP(sw, r)
		a.logger.Info("HTTP-запрос", "method", r.Method, "path", r.URL.Path, "status", sw.status, "request_id", id, "duration", time.Since(start).String())
	})
}
func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
