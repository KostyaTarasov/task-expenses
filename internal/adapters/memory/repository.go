package memory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Repository struct {
	receipts            map[string]domain.ReceiptDraft
	receiptImages       map[string]receiptImage
	statementBatches    map[string]memoryStatementBatch
	nextFeedbackID      int64
	nextFeedbackImageID int64
	feedback            map[int64]memoryFeedback
	feedbackImages      map[int64]memoryFeedbackImage
	feedbackIntake      map[int64]domain.FeedbackIntake
	widgets             map[int64]domain.WidgetSettings
	globalWidgetMode    domain.WidgetMode
	widgetEvents        map[domain.WidgetEvent]int
	mu                  sync.Mutex
	nextID              int64
	nextIncomeID        int64
	nextDebtID          int64
	nextPaymentID       int64
	nextSettlementID    int64
	nextCreditID        int64
	nextCreditPayID     int64
	expenses            map[int64]domain.Expense
	incomes             map[int64]domain.Income
	debts               map[int64]domain.Debt
	payments            map[int64]domain.DebtPayment
	settlements         map[int64]domain.DebtSettlementRequest
	credits             map[int64]domain.Credit
	creditPayments      map[int64]domain.CreditPayment
	creditPaymentKey    map[string]int64
	creditsDone         time.Time
	inviteHashes        map[int64]string
	languages           map[int64]string
	names               map[int64]string
	paymentDetails      map[int64][]domain.PaymentDetails
	paymentPrompted     map[int64]bool
	inviteEvents        []inviteEvent
	reminded            map[string]map[int64]bool
	limits              map[limitKey]domain.CategoryLimit
	digestEnabled       map[int64]bool
	digestSentOn        map[int64]time.Time
	entryReminderZones  map[int64]string
	entryReminderSentOn map[int64]time.Time
	aiUsage             []domain.AIUsageEvent
	editSessions        map[string]editSessionRecord
}

type editSessionRecord struct {
	userID     int64
	expenseIDs []int64
	incomeIDs  []int64
	expiresAt  time.Time
}

type limitKey struct {
	userID   int64
	category domain.Category
}

type inviteEvent struct {
	creator, invitee int64
	debt             int64
	event            domain.InviteEvent
	at               time.Time
}

func New() *Repository {
	return &Repository{
		expenses:         make(map[int64]domain.Expense),
		incomes:          make(map[int64]domain.Income),
		debts:            make(map[int64]domain.Debt),
		payments:         make(map[int64]domain.DebtPayment),
		settlements:      make(map[int64]domain.DebtSettlementRequest),
		credits:          make(map[int64]domain.Credit),
		creditPayments:   make(map[int64]domain.CreditPayment),
		creditPaymentKey: make(map[string]int64),
		inviteHashes:     make(map[int64]string),
		languages:        make(map[int64]string),
		names:            make(map[int64]string),
		reminded:         make(map[string]map[int64]bool),
		limits:           make(map[limitKey]domain.CategoryLimit),
		statementBatches: make(map[string]memoryStatementBatch),
		editSessions:     make(map[string]editSessionRecord),
	}
}

func (r *Repository) UpsertUser(_ context.Context, id int64, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.names[id] = name
	if _, ok := r.languages[id]; !ok {
		r.languages[id] = domain.LanguageRussian
	}
	return nil
}

func (r *Repository) Language(_ context.Context, id int64) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.languages[id], nil
}

func (r *Repository) SetLanguage(_ context.Context, id int64, lang string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.languages[id] = lang
	return nil
}

func (r *Repository) CreateExpense(_ context.Context, in domain.CreateExpense) (domain.Expense, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.nextID++
	now := time.Now()
	expense := domain.Expense{
		Source:    in.Source,
		ID:        r.nextID,
		UserID:    in.UserID,
		Amount:    in.Amount,
		Category:  in.Category,
		SpentAt:   domain.Date{Time: in.SpentAt},
		Comment:   in.Comment,
		CreatedAt: now,
		UpdatedAt: now,
	}
	expense.AccountID, expense.AccountAmount = placement(in.AccountID, in.AccountAmount)
	r.expenses[expense.ID] = expense
	return expense, nil
}

func (r *Repository) GetExpense(_ context.Context, id int64, userID *int64) (domain.Expense, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.getExpense(id, userID)
}

func (r *Repository) ListExpenses(_ context.Context, filter domain.ExpenseFilter) (domain.ExpenseList, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	result := domain.ExpenseList{Items: []domain.Expense{}}
	for _, expense := range r.expenses {
		if !operationMatches(filter.UserID, filter.Category, filter.From, filter.To, filter.Query, expense.UserID, expense.Category, expense.SpentAt.Time, expense.Comment) {
			continue
		}
		result.Items = append(result.Items, expense)
		result.TotalCount++
		result.TotalAmount += expense.Amount
	}
	return result, nil
}

func (r *Repository) UpdateExpense(
	_ context.Context,
	id int64,
	userID *int64,
	update domain.UpdateExpense,
) (domain.Expense, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	expense, err := r.getExpense(id, userID)
	if err != nil {
		return domain.Expense{}, err
	}
	if update.Source != nil {
		expense.Source = update.Source
	}
	if update.Amount != nil {
		expense.Amount = *update.Amount
	}
	if update.Category != nil {
		expense.Category = *update.Category
	}
	if update.SpentAt != nil {
		expense.SpentAt = domain.Date{Time: *update.SpentAt}
	}
	if update.Comment != nil {
		expense.Comment = *update.Comment
	}
	expense.AccountID, expense.AccountAmount = moved(expense.AccountID, expense.AccountAmount, update.AccountID, update.AccountAmount)
	now := time.Now()
	if !now.After(expense.CreatedAt) {
		now = expense.CreatedAt.Add(time.Millisecond)
	}
	expense.UpdatedAt = now
	r.expenses[id] = expense
	return expense, nil
}

func (r *Repository) DeleteExpense(_ context.Context, id int64, userID *int64) (domain.Expense, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	expense, err := r.getExpense(id, userID)
	if err != nil {
		return domain.Expense{}, err
	}
	delete(r.expenses, id)
	for debtID, debt := range r.debts {
		if debt.ReceiptExpenseID == id && debt.Debtor(expense.UserID) {
			debt.ReceiptExpenseID, debt.DebtorPaidFor = 0, true
			r.debts[debtID] = debt
		}
	}
	return expense, nil
}

func (r *Repository) ListUsers(context.Context) ([]domain.User, error) {
	return []domain.User{{TelegramID: 1, Name: "Eval"}}, nil
}

func (r *Repository) CreateIncome(_ context.Context, in domain.CreateIncome) (domain.Income, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.nextIncomeID++
	now := time.Now()
	income := domain.Income{
		Source:     in.Source,
		ID:         r.nextIncomeID,
		UserID:     in.UserID,
		Amount:     in.Amount,
		Category:   in.Category,
		ReceivedAt: domain.Date{Time: in.ReceivedAt},
		Comment:    in.Comment,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	income.AccountID, income.AccountAmount = placement(in.AccountID, in.AccountAmount)
	r.incomes[income.ID] = income
	return income, nil
}

func (r *Repository) GetIncome(_ context.Context, id int64, userID *int64) (domain.Income, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.getIncome(id, userID)
}

func (r *Repository) ListIncomes(_ context.Context, filter domain.IncomeFilter) (domain.IncomeList, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	result := domain.IncomeList{Items: []domain.Income{}}
	for _, income := range r.incomes {
		if !operationMatches(filter.UserID, filter.Category, filter.From, filter.To, filter.Query, income.UserID, income.Category, income.ReceivedAt.Time, income.Comment) {
			continue
		}
		result.Items = append(result.Items, income)
		result.TotalCount++
		result.TotalAmount += income.Amount
	}
	return result, nil
}

func (r *Repository) UpdateIncome(
	_ context.Context,
	id int64,
	userID *int64,
	update domain.UpdateIncome,
) (domain.Income, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	income, err := r.getIncome(id, userID)
	if err != nil {
		return domain.Income{}, err
	}
	if update.Source != nil {
		income.Source = update.Source
	}
	if update.Amount != nil {
		income.Amount = *update.Amount
	}
	if update.Category != nil {
		income.Category = *update.Category
	}
	if update.ReceivedAt != nil {
		income.ReceivedAt = domain.Date{Time: *update.ReceivedAt}
	}
	if update.Comment != nil {
		income.Comment = *update.Comment
	}
	income.AccountID, income.AccountAmount = moved(income.AccountID, income.AccountAmount, update.AccountID, update.AccountAmount)
	r.incomes[id] = income
	return income, nil
}

func (r *Repository) DeleteIncome(_ context.Context, id int64, userID *int64) (domain.Income, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	income, err := r.getIncome(id, userID)
	if err != nil {
		return domain.Income{}, err
	}
	delete(r.incomes, id)
	return income, nil
}

func (r *Repository) Summary(_ context.Context, filter domain.SummaryFilter) (domain.Summary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var summary domain.Summary
	for _, income := range r.incomes {
		if filter.UserID != nil && income.UserID != *filter.UserID {
			continue
		}
		if filter.From != nil && income.ReceivedAt.Before(*filter.From) {
			continue
		}
		if filter.To != nil && income.ReceivedAt.After(*filter.To) {
			continue
		}
		summary.IncomeAmount += income.Amount
	}
	for _, expense := range r.expenses {
		if filter.UserID != nil && expense.UserID != *filter.UserID {
			continue
		}
		if filter.From != nil && expense.SpentAt.Before(*filter.From) {
			continue
		}
		if filter.To != nil && expense.SpentAt.After(*filter.To) {
			continue
		}
		summary.ExpenseAmount += expense.Amount
	}
	summary.Balance = summary.IncomeAmount - summary.ExpenseAmount
	return summary, nil
}

func (r *Repository) OperationTotals(_ context.Context, filter domain.SummaryFilter, income bool) ([]domain.OperationTotal, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	totals := []domain.OperationTotal{}
	add := func(userID int64, date time.Time, category, comment string, amount domain.Money) {
		if filter.UserID != nil && userID != *filter.UserID || filter.From != nil && date.Before(*filter.From) || filter.To != nil && date.After(*filter.To) {
			return
		}
		totals = append(totals, domain.OperationTotal{Date: date, Category: category, Comment: comment, Amount: amount})
	}
	if income {
		for _, income := range r.incomes {
			add(income.UserID, income.ReceivedAt.Time, string(income.Category), income.Comment, income.Amount)
		}
		return totals, nil
	}
	for _, expense := range r.expenses {
		add(expense.UserID, expense.SpentAt.Time, string(expense.Category), expense.Comment, expense.Amount)
	}
	return totals, nil
}

func (r *Repository) CategoryLimits(_ context.Context, userID *int64) ([]domain.CategoryLimit, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	limits := []domain.CategoryLimit{}
	for key, limit := range r.limits {
		if userID == nil || key.userID == *userID {
			limits = append(limits, limit)
		}
	}
	return limits, nil
}

func (r *Repository) SetCategoryLimit(_ context.Context, limit domain.CategoryLimit) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	key := limitKey{limit.UserID, limit.Category}
	if limit.Amount == 0 {
		delete(r.limits, key)
	} else {
		if limit.Currency == "" {
			limit.Currency = "RUB"
		}
		r.limits[key] = limit
	}
	return nil
}

// placement — счёт операции и сумма в его валюте; основной счёт хранится как nil.
func placement(accountID *int64, amount domain.Money) (*int64, *domain.Money) {
	if accountID == nil || *accountID == 0 {
		return nil, nil
	}
	id := *accountID
	return &id, &amount
}

func operationMatches[C comparable](userID *int64, category *C, from, to *time.Time, query string, owner int64, value C, date time.Time, comment string) bool {
	return (userID == nil || owner == *userID) &&
		(category == nil || value == *category) &&
		(from == nil || !date.Before(*from)) &&
		(to == nil || !date.After(*to)) &&
		strings.Contains(strings.ToLower(comment), strings.ToLower(strings.TrimSpace(query)))
}

func moved(currentID *int64, currentAmount *domain.Money, accountID *int64, amount *domain.Money) (*int64, *domain.Money) {
	switch {
	case accountID != nil && *accountID == 0:
		return nil, nil
	case accountID != nil:
		id, value := *accountID, *amount
		return &id, &value
	case amount != nil:
		value := *amount
		return currentID, &value
	}
	return currentID, currentAmount
}

func (r *Repository) getExpense(id int64, userID *int64) (domain.Expense, error) {
	expense, exists := r.expenses[id]
	if !exists || userID != nil && expense.UserID != *userID {
		return domain.Expense{}, domain.ErrNotFound
	}
	return expense, nil
}

func (r *Repository) getIncome(id int64, userID *int64) (domain.Income, error) {
	income, exists := r.incomes[id]
	if !exists || userID != nil && income.UserID != *userID {
		return domain.Income{}, domain.ErrIncomeNotFound
	}
	return income, nil
}

func (r *Repository) CreateOperationEditSession(_ context.Context, userID int64, expenseIDs, incomeIDs []int64, expiresAt time.Time) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for token, session := range r.editSessions {
		if now.After(session.expiresAt) {
			delete(r.editSessions, token)
		}
	}
	token, err := newEditTokenMemory()
	if err != nil {
		return "", err
	}
	r.editSessions[token] = editSessionRecord{userID: userID, expenseIDs: expenseIDs, incomeIDs: incomeIDs, expiresAt: expiresAt}
	return token, nil
}

func (r *Repository) GetOperationEditSession(_ context.Context, token string, userID int64) ([]int64, []int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.editSessions[token]
	if !ok || s.userID != userID || time.Now().After(s.expiresAt) {
		return nil, nil, errEditSessionNotFound
	}
	return s.expenseIDs, s.incomeIDs, nil
}

func (r *Repository) DeleteOperationEditSession(_ context.Context, token string, userID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.editSessions[token]
	if !ok || s.userID != userID {
		return errEditSessionNotFound
	}
	delete(r.editSessions, token)
	return nil
}

func newEditTokenMemory() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

var errEditSessionNotFound = fmt.Errorf("%w: сессия редактирования не найдена или истекла", domain.ErrNotFound)
