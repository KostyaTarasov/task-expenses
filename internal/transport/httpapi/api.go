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

	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type API struct {
	service              *budget.Service
	investments          *invest.Service
	debts                *debt.Service
	credits              *credit.Service
	feedback             *feedback.Service
	receipts             *receipt.Service
	auth                 *auth.Service
	logger               *slog.Logger
	botUsername          string
	sendDocument         DocumentSender
	sendReceiptInvites   ReceiptInvitationSender
	prepareReceiptInvite ReceiptInvitationPreparer
	prepareReceiptPicker func(context.Context, string, int64) (string, error)
	receiptDeleted       func(context.Context, int64)
	widgets              *widget.Service
	requestID            atomic.Uint64
}

// New собирает HTTP API; investments может быть nil, тогда маршруты инвестиций не регистрируются.
func New(s *budget.Service, investments *invest.Service, debts *debt.Service, logger *slog.Logger, auth *auth.Service, botUsername string, creditServices ...*credit.Service) http.Handler {
	a := &API{service: s, investments: investments, debts: debts, logger: logger, auth: auth, botUsername: botUsername}
	if len(creditServices) > 0 {
		a.credits = creditServices[0]
	}
	return a.handler()
}

func NewWithFeedback(s *budget.Service, investments *invest.Service, debts *debt.Service, logger *slog.Logger, auth *auth.Service, botUsername string, credits *credit.Service, feedback *feedback.Service) http.Handler {
	return (&API{service: s, investments: investments, debts: debts, logger: logger, auth: auth, botUsername: botUsername, credits: credits, feedback: feedback}).handler()
}

func NewWithReceipts(s *budget.Service, investments *invest.Service, debts *debt.Service, logger *slog.Logger, auth *auth.Service, botUsername string, credits *credit.Service, feedbackService *feedback.Service, receipts *receipt.Service, options ...Option) http.Handler {
	a := &API{service: s, investments: investments, debts: debts, logger: logger, auth: auth, botUsername: botUsername, credits: credits, feedback: feedbackService, receipts: receipts}
	for _, option := range options {
		option(a)
	}
	return a.handler()
}

func (a *API) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("GET /api/meta", a.meta)
	mux.HandleFunc("POST /api/auth/webapp", a.webAppLogin)
	mux.HandleFunc("GET /api/auth/telegram", a.telegramBot)
	mux.HandleFunc("GET /api/auth/me", a.me)
	mux.HandleFunc("GET /api/categories", a.categories)
	mux.HandleFunc("GET /api/income-categories", a.incomeCategories)
	mux.HandleFunc("GET /api/users", a.users)
	mux.HandleFunc("GET /api/users/{id}/input-currency", a.inputCurrency)
	mux.HandleFunc("PUT /api/users/{id}/input-currency", a.inputCurrency)
	mux.HandleFunc("GET /api/summary", a.summary)
	mux.HandleFunc("GET /api/budget/history", a.budgetHistory)
	mux.HandleFunc("GET /api/budget/totals", a.budgetTotals)
	mux.HandleFunc("GET /api/report/year", a.yearReport)
	mux.HandleFunc("GET /api/report/operations", a.operationsReport)
	mux.HandleFunc("PUT /api/limits", a.setLimit)
	mux.HandleFunc("GET /api/limits/status", a.limitStatuses)
	mux.HandleFunc("GET /api/expenses", a.list)
	mux.HandleFunc("POST /api/expenses", a.create)
	mux.HandleFunc("GET /api/expenses/{id}", a.get)
	mux.HandleFunc("PATCH /api/expenses/{id}", a.update)
	mux.HandleFunc("DELETE /api/expenses/{id}", a.delete)
	mux.HandleFunc("GET /api/operations/edit-session", a.getEditSession)
	mux.HandleFunc("DELETE /api/operations/edit-session", a.deleteEditSession)
	mux.HandleFunc("GET /api/incomes", a.listIncomes)
	mux.HandleFunc("POST /api/incomes", a.createIncome)
	mux.HandleFunc("GET /api/incomes/{id}", a.getIncome)
	mux.HandleFunc("PATCH /api/incomes/{id}", a.updateIncome)
	mux.HandleFunc("DELETE /api/incomes/{id}", a.deleteIncome)
	mux.HandleFunc("GET /api/export", a.export)
	mux.HandleFunc("POST /api/export/telegram", a.exportToTelegram)
	if a.investments != nil {
		mux.HandleFunc("GET /api/portfolio", a.portfolio)
		mux.HandleFunc("GET /api/portfolio/history", a.portfolioHistory)
		mux.HandleFunc("GET /api/net-worth", a.netWorth)
		mux.HandleFunc("GET /api/budget", a.budget)
		mux.HandleFunc("GET /api/openings", a.openings)
		mux.HandleFunc("PUT /api/users/{id}/opening", a.setOpening)
		mux.HandleFunc("DELETE /api/holdings/{id}", a.deleteHolding)
		mux.HandleFunc("PATCH /api/holdings/{id}", a.moveHolding)
		mux.HandleFunc("POST /api/holdings/move", a.moveHoldings)
		mux.HandleFunc("POST /api/holdings/sales", a.sellHolding)
		mux.HandleFunc("POST /api/holdings", a.createHolding)
		mux.HandleFunc("POST /api/deposits", a.createDeposit)
		mux.HandleFunc("DELETE /api/holding-sales/{id}", a.deleteHoldingSale)
		mux.HandleFunc("PATCH /api/deposits/{id}", a.moveDeposit)
		mux.HandleFunc("GET /api/deposits", a.deposits)
		mux.HandleFunc("POST /api/deposits/{id}/close", a.closeDeposit)
		mux.HandleFunc("POST /api/deposits/{id}/prolong", a.prolongDeposit)
		mux.HandleFunc("DELETE /api/deposits/{id}", a.closeDeposit)
		mux.HandleFunc("POST /api/deposits/{id}/operations", a.addDepositOperation)
		mux.HandleFunc("POST /api/deposits/{id}/balance", a.reconcileDeposit)
		mux.HandleFunc("DELETE /api/deposit-operations/{id}", a.deleteDepositOperation)
		mux.HandleFunc("GET /api/accounts", a.listAccounts)
		mux.HandleFunc("POST /api/accounts", a.createAccount)
		mux.HandleFunc("POST /api/accounts/reconcile", a.reconcileAccount)
		mux.HandleFunc("PATCH /api/accounts/{id}", a.updateAccount)
		mux.HandleFunc("DELETE /api/accounts/{id}", a.deleteAccount)
		a.registerSavingsGoal(mux)
		mux.HandleFunc("GET /api/transfers", a.listTransfers)
		mux.HandleFunc("POST /api/transfers", a.createTransfer)
		mux.HandleFunc("DELETE /api/transfers/{id}", a.deleteTransfer)
	}
	if a.debts != nil {
		mux.HandleFunc("GET /api/debts", a.listDebts)
		mux.HandleFunc("PATCH /api/debts/{id}", a.moveDebt)
	}
	if a.credits != nil {
		mux.HandleFunc("GET /api/credits", a.listCredits)
		mux.HandleFunc("POST /api/credits", a.createCredit)
		mux.HandleFunc("PATCH /api/credits/{id}", a.updateCredit)
	}
	if a.feedback != nil {
		mux.HandleFunc("GET /api/feedback", a.listFeedback)
		mux.HandleFunc("PATCH /api/feedback/{id}", a.setFeedbackStatus)
		mux.HandleFunc("GET /api/feedback/{id}/attachments/{attachmentID}", a.feedbackImage)
	}
	if a.receipts != nil {
		mux.HandleFunc("GET /api/receipts", a.listReceipts)
		mux.HandleFunc("POST /api/receipts", a.createReceipt)
		mux.HandleFunc("POST /api/receipts/photo", a.uploadReceiptPhoto)
		mux.HandleFunc("POST /api/statements/photo", a.uploadIntentPhoto("statement"))
		mux.HandleFunc("POST /api/investments/photo", a.uploadIntentPhoto("investments"))
		mux.HandleFunc("POST /api/statements/photos", a.uploadStatementPhotos)
		mux.HandleFunc("GET /api/photo-requests/{id}", a.photoResult)
		if a.investments != nil {
			mux.HandleFunc("GET /api/investment-photo-drafts/{id}", a.investmentPhotoDraft)
			mux.HandleFunc("POST /api/investment-photo-drafts/{id}", a.saveInvestmentPhotoDraft)
			mux.HandleFunc("DELETE /api/investment-photo-drafts/{id}", a.deleteInvestmentPhotoDraft)
		}
		mux.HandleFunc("GET /api/statement-batches/{id}", a.statementResult)
		mux.HandleFunc("GET /api/statement-drafts/{token}", a.statementDraft)
		mux.HandleFunc("POST /api/statement-drafts/{token}", a.saveStatementDraft)
		mux.HandleFunc("POST /api/receipts/forward", a.prepareReceiptInvitation)
		mux.HandleFunc("POST /api/receipts/{id}/photo", a.requestReceiptPhoto)
		mux.HandleFunc("GET /api/receipts/{id}", a.getReceipt)
		mux.HandleFunc("PUT /api/receipts/{id}", a.updateReceipt)
		mux.HandleFunc("DELETE /api/receipts/{id}", a.deleteReceipt)
		mux.HandleFunc("POST /api/receipts/{id}/preview", a.previewReceipt)
		mux.HandleFunc("POST /api/receipts/{id}/commit", a.commitReceipt)
		mux.HandleFunc("GET /api/receipts/{id}/telegram", a.receiptTelegram)
		mux.HandleFunc("GET /api/receipts/{id}/image", a.receiptImage)
		mux.HandleFunc("GET /api/receipts/{id}/collaboration", a.receiptCollaboration)
		mux.HandleFunc("PATCH /api/receipts/{id}/collaboration", a.changeReceiptCollaborationMode)
		mux.HandleFunc("POST /api/receipts/{id}/collaboration/start", a.startReceiptCollaboration)
		mux.HandleFunc("GET /api/receipts/{id}/collaboration/contacts", a.receiptRecentContacts)
		mux.HandleFunc("POST /api/receipts/{id}/collaboration/contacts", a.prepareReceiptContacts)
		mux.HandleFunc("PATCH /api/receipts/{id}/collaboration/contacts", a.changeReceiptContacts)
		mux.HandleFunc("POST /api/receipts/{id}/collaboration/invitations", a.sendReceiptInvitations)
		mux.HandleFunc("POST /api/receipts/{id}/collaboration/submit", a.submitReceiptCollaboration)
		mux.HandleFunc("POST /api/receipts/{id}/collaboration/preview", a.previewReceiptCollaborationShare)
		mux.HandleFunc("POST /api/receipts/{id}/collaboration/expense", a.saveReceiptCollaborationExpense)
		mux.HandleFunc("POST /api/receipts/{id}/collaboration/finish/preview", a.previewFinishReceiptCollaboration)
		mux.HandleFunc("POST /api/receipts/{id}/collaboration/finish", a.finishReceiptCollaboration)
		mux.HandleFunc("POST /api/receipts/{id}/collaboration/cancel", a.cancelReceiptCollaboration)
	}
	return a.middleware(mux)
}

var BuildCommit = "unknown"

func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("X-App-Commit", BuildCommit)
	w.WriteHeader(http.StatusNoContent)
}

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

// account_id: 0 или null — основной счёт; currency — валюта суммы (по умолчанию рубли).
type expenseInput struct {
	UserID    int64            `json:"user_id"`
	Amount    json.RawMessage  `json:"amount"`
	Currency  string           `json:"currency"`
	Category  *domain.Category `json:"category"`
	SpentAt   *string          `json:"spent_at"`
	Comment   *string          `json:"comment"`
	AccountID *int64           `json:"account_id"`
}

type incomeInput struct {
	UserID     int64                  `json:"user_id"`
	Amount     json.RawMessage        `json:"amount"`
	Currency   string                 `json:"currency"`
	Category   *domain.IncomeCategory `json:"category"`
	ReceivedAt *string                `json:"received_at"`
	Comment    *string                `json:"comment"`
	AccountID  *int64                 `json:"account_id"`
}

// explicitAccount: в панели счёт выбирают явно, поэтому без account_id запись идёт на основной счёт.
func explicitAccount(id *int64) *int64 {
	if id == nil {
		main := int64(0)
		return &main
	}
	return id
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
		a.error(w, fmt.Errorf("%w: укажи категорию", domain.ErrValidation))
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
	e, err := a.service.Create(r.Context(), domain.CreateExpense{UserID: input.UserID, Amount: amount, Category: *input.Category, SpentAt: spent, Comment: comment, Currency: input.Currency, AccountID: explicitAccount(input.AccountID), AllowDuplicate: true})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, e)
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
	writeJSON(w, http.StatusOK, e)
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
	amount, spentAt, err := a.updateValues(input.Amount, input.SpentAt)
	if err != nil {
		a.error(w, err)
		return
	}
	update := domain.UpdateExpense{Amount: amount, Currency: input.Currency, Category: input.Category, SpentAt: spentAt, Comment: input.Comment, AccountID: input.AccountID}
	e, err := a.service.Update(r.Context(), id, a.scope(r), update)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}
func (a *API) updateValues(rawAmount json.RawMessage, rawDate *string) (*domain.Money, *time.Time, error) {
	var amount *domain.Money
	if rawAmount != nil {
		value, err := domain.ParseMoneyJSON(rawAmount)
		if err != nil {
			return nil, nil, err
		}
		amount = &value
	}
	if rawDate == nil {
		return amount, nil, nil
	}
	date, err := a.service.ParseDate(*rawDate)
	if err != nil {
		return nil, nil, err
	}
	return amount, &date, nil
}

func categoryOf[C ~string](value string) *C {
	if value == "" {
		return nil
	}
	category := C(value)
	return &category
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
	DisplayCurrency string
	UserID          *int64
	Category        string
	From            *time.Time
	To              *time.Time
	Query           string
	Order           string
	Limit           int
	Offset          int
}

func (a *API) parseListParameters(r *http.Request) (listParameters, error) {
	q := r.URL.Query()
	input := listParameters{Category: q.Get("category"), Query: q.Get("query"), Order: q.Get("order"), DisplayCurrency: q.Get("display_currency")}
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
	f := domain.ExpenseFilter{UserID: input.UserID, Category: categoryOf[domain.Category](input.Category), From: input.From, To: input.To, Query: input.Query, Order: input.Order, Limit: input.Limit, Offset: input.Offset, DisplayCurrency: input.DisplayCurrency}
	result, err := a.service.List(r.Context(), f)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) createIncome(w http.ResponseWriter, r *http.Request) {
	var input incomeInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.Category == nil {
		a.error(w, fmt.Errorf("%w: укажи категорию дохода", domain.ErrValidation))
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
	income, err := a.service.CreateIncome(r.Context(), domain.CreateIncome{UserID: input.UserID, Amount: amount, Category: *input.Category, ReceivedAt: received, Comment: comment, Currency: input.Currency, AccountID: explicitAccount(input.AccountID), AllowDuplicate: true})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, income)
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
	writeJSON(w, http.StatusOK, income)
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
	amount, receivedAt, err := a.updateValues(input.Amount, input.ReceivedAt)
	if err != nil {
		a.error(w, err)
		return
	}
	update := domain.UpdateIncome{Amount: amount, Currency: input.Currency, Category: input.Category, ReceivedAt: receivedAt, Comment: input.Comment, AccountID: input.AccountID}
	income, err := a.service.UpdateIncome(r.Context(), id, a.scope(r), update)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, income)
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
	f := domain.IncomeFilter{UserID: input.UserID, Category: categoryOf[domain.IncomeCategory](input.Category), From: input.From, To: input.To, Query: input.Query, Order: input.Order, Limit: input.Limit, Offset: input.Offset, DisplayCurrency: input.DisplayCurrency}
	result, err := a.service.ListIncomes(r.Context(), f)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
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

func (a *API) operationsReport(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind != "expenses" && kind != "incomes" {
		a.error(w, fmt.Errorf("%w: kind должен быть expenses или incomes", domain.ErrValidation))
		return
	}
	result, err := a.service.OperationsReportInCurrency(r.Context(), domain.SummaryFilter{UserID: input.UserID, From: input.From, To: input.To}, kind == "incomes", input.Category, input.DisplayCurrency)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type limitInput struct {
	Category domain.Category `json:"category"`
	Amount   json.RawMessage `json:"amount"`
	Currency string          `json:"currency"`
}

func (a *API) setLimit(w http.ResponseWriter, r *http.Request) {
	viewer, ok := r.Context().Value(viewerKey{}).(domain.Viewer)
	if !ok || viewer.UserID <= 0 {
		a.error(w, domain.ErrUnauthorized)
		return
	}
	var input limitInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	amount, err := domain.ParseMoneyOrZeroJSON(input.Amount)
	if err != nil {
		a.error(w, err)
		return
	}
	if err := a.service.SetCategoryLimit(r.Context(), domain.CategoryLimit{UserID: viewer.UserID, Category: input.Category, Amount: amount, Currency: input.Currency}); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) yearReport(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	year, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil {
		a.error(w, fmt.Errorf("%w: некорректный год", domain.ErrValidation))
		return
	}
	result, err := a.service.YearReportInCurrency(r.Context(), input.UserID, year, input.DisplayCurrency)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type apiErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type apiErrorResponse struct {
	Error apiErrorDetail `json:"error"`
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
	if errors.Is(err, domain.ErrReceiptLimit) {
		status = http.StatusTooManyRequests
		code = "rate_limit"
		message = err.Error()
	} else if errors.Is(err, domain.ErrReceiptNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = err.Error()
	} else if errors.Is(err, domain.ErrReceiptStale) {
		status = http.StatusConflict
		code = "conflict"
		message = err.Error()
	} else if errors.Is(err, domain.ErrReceiptExpired) {
		status = http.StatusGone
		code = "expired"
		message = err.Error()
	} else if errors.Is(err, domain.ErrSavedButUndelivered) {
		status = http.StatusBadGateway
		code = "saved_notification_failed"
		message = domain.ErrSavedButUndelivered.Error() + "; не повторяй действие"
	} else if errors.Is(err, domain.ErrValidation) {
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
		message = "Войди через бота: нажми «🌐 Веб-панель»."
	} else if errors.Is(err, domain.ErrForbidden) {
		status = http.StatusForbidden
		code = "forbidden"
		message = "Нет доступа"
	} else if errors.Is(err, domain.ErrHoldingNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Актив не найден"
	} else if errors.Is(err, domain.ErrSaleNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Продажа не найдена"
	} else if errors.Is(err, domain.ErrDepositNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Вклад не найден"
	} else if errors.Is(err, domain.ErrAccountNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Счёт не найден"
	} else if errors.Is(err, domain.ErrTransferNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Перевод не найден"
	} else if errors.Is(err, domain.ErrFeedbackNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Предложение не найдено"
	} else if errors.Is(err, domain.ErrCreditNotFound) {
		status = http.StatusNotFound
		code = "not_found"
		message = "Кредит не найден"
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
		id := strconv.FormatUint(a.requestID.Add(1), 10)
		w.Header().Set("X-Request-ID", id)
		sw := &statusWriter{ResponseWriter: w, status: 200}
		start := time.Now()
		if a.auth != nil && strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/auth/telegram" && r.URL.Path != "/api/auth/webapp" {
			w.Header().Set("Cache-Control", "private, no-store")
			viewer, err := a.auth.Session(r.Context(), sessionToken(r))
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
