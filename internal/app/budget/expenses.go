package budget

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Repository interface {
	UpsertUser(context.Context, int64, string) error
	CreateExpense(context.Context, domain.CreateExpense) (domain.Expense, error)
	GetExpense(context.Context, int64, *int64) (domain.Expense, error)
	ListExpenses(context.Context, domain.ExpenseFilter) (domain.ExpenseList, error)
	UpdateExpense(context.Context, int64, *int64, domain.UpdateExpense) (domain.Expense, error)
	DeleteExpense(context.Context, int64, *int64) (domain.Expense, error)
	CreateIncome(context.Context, domain.CreateIncome) (domain.Income, error)
	GetIncome(context.Context, int64, *int64) (domain.Income, error)
	ListIncomes(context.Context, domain.IncomeFilter) (domain.IncomeList, error)
	UpdateIncome(context.Context, int64, *int64, domain.UpdateIncome) (domain.Income, error)
	DeleteIncome(context.Context, int64, *int64) (domain.Income, error)
	Summary(context.Context, domain.SummaryFilter) (domain.Summary, error)
	OperationTotals(context.Context, domain.SummaryFilter, bool) ([]domain.OperationTotal, error)
	OperationDetails(context.Context, domain.OperationFilter, bool) ([]domain.OperationDetail, error)
	CategoryLimits(context.Context, *int64) ([]domain.CategoryLimit, error)
	SetCategoryLimit(context.Context, domain.CategoryLimit) error
	ListUsers(context.Context) ([]domain.User, error)
}

type Service struct {
	repo          Repository
	accounts      AccountRepository
	now           func() time.Time
	location      *time.Location
	rates         *RateCache
	limitEvents   LimitEventRepository
	limitNotifier LimitNotifier
	investments   InvestmentResults
}

type InvestmentResults interface {
	InvestmentResults(ctx context.Context, userID *int64, from, to *time.Time) (incomes, expenses []domain.OperationTotal, err error)
}

func (s *Service) WithInvestmentResults(source InvestmentResults) *Service {
	s.investments = source
	return s
}

func (s *Service) investmentRows(ctx context.Context, filter domain.SummaryFilter, income bool) ([]domain.OperationTotal, error) {
	if s.investments == nil {
		return nil, nil
	}
	incomes, expenses, err := s.investments.InvestmentResults(ctx, filter.UserID, filter.From, filter.To)
	if income {
		return incomes, err
	}
	return expenses, err
}

func New(repo Repository, location *time.Location) *Service {
	return &Service{repo: repo, location: location, now: time.Now}
}

func (s *Service) Atomic(ctx context.Context, run func(context.Context) error) error {
	if repo, ok := s.repo.(interface {
		Atomic(context.Context, func(context.Context) error) error
	}); ok {
		return repo.Atomic(ctx, run)
	}
	return run(ctx)
}

func (s *Service) Transactional() bool {
	_, ok := s.repo.(interface {
		Atomic(context.Context, func(context.Context) error) error
	})
	return ok
}

func (s *Service) WithRates(rates Rates) *Service {
	s.rates = CacheFor(rates, func() time.Time { return s.now() }, s.today)
	return s
}

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

func ValidCurrency(code string) bool { return currencyPattern.MatchString(code) }

func (s *Service) Location() *time.Location { return s.location }

var rateNotePattern = regexp.MustCompile(`\s*\(?([0-9]+\.[0-9]{2}) ([A-Z]{3}) по курсу ЦБ [0-9.]+\)?$`)

func SplitRateNote(comment string) (string, domain.Money, string) {
	match := rateNotePattern.FindStringSubmatch(comment)
	if match == nil {
		return comment, 0, ""
	}
	amount, err := domain.ParseMoney(match[1])
	if err != nil {
		return comment, 0, ""
	}
	return strings.TrimSpace(strings.TrimSuffix(comment, match[0])), amount, match[2]
}

func foreignOriginal(source *domain.OperationSource, comment string) (domain.Money, string) {
	if source != nil {
		if source.Currency != "" && source.Currency != "RUB" && source.Amount.Valid() {
			return source.Amount, source.Currency
		}
		return 0, ""
	}
	_, amount, currency := SplitRateNote(comment)
	return amount, currency
}

func (s *Service) toRubles(ctx context.Context, amount domain.Money, currency string, date time.Time) (domain.Money, string, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" || currency == "RUB" {
		return amount, "", nil
	}
	if !currencyPattern.MatchString(currency) {
		return 0, "", fmt.Errorf("%w: код валюты должен состоять из трёх латинских букв, например USD", domain.ErrValidation)
	}
	if s.rates == nil {
		return 0, "", fmt.Errorf("%w: суммы в валюте не поддерживаются, укажите сумму в рублях", domain.ErrValidation)
	}
	rate, err := s.rates.Rate(ctx, currency, date)
	if err != nil {
		return 0, "", fmt.Errorf("%w: не удалось получить курс %s на %s, укажите сумму в рублях", domain.ErrValidation, currency, date.Format("2006-01-02"))
	}
	rubles := domain.ConvertAt(amount, rate)
	if !rubles.Valid() {
		return 0, "", fmt.Errorf("%w: сумма в рублях получилась нулевой", domain.ErrValidation)
	}
	return rubles, fmt.Sprintf("%s %s по курсу ЦБ %s", amount, currency, rate), nil
}

func (s *Service) convertUpdate(ctx context.Context, amount domain.Money, currency string, date time.Time, current string, requested *string) (domain.Money, *string, error) {
	rubles, note, err := s.toRubles(ctx, amount, currency, date)
	if err != nil {
		return 0, nil, err
	}
	comment := current
	if requested != nil {
		comment = *requested
	}
	updated := WithNote(strings.TrimSpace(rateNotePattern.ReplaceAllString(comment, "")), note)
	if requested == nil && updated == current {
		return rubles, nil, nil
	}
	return rubles, &updated, nil
}

func WithNote(comment, note string) string {
	if note == "" {
		return comment
	}
	if strings.TrimSpace(comment) == "" {
		return note
	}
	return comment + " (" + note + ")"
}

func (s *Service) operationSource(ctx context.Context, amount domain.Money, currency string, date time.Time) (*domain.OperationSource, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" {
		currency = "RUB"
	}
	rate := domain.Price(100000000)
	if currency != "RUB" {
		if s.rates == nil {
			return nil, fmt.Errorf("%w: курс валюты недоступен", domain.ErrValidation)
		}
		var err error
		rate, err = s.rates.Rate(ctx, currency, date)
		if err != nil {
			return nil, err
		}
	}
	return &domain.OperationSource{Amount: amount, Currency: currency, Rate: rate, Date: domain.Date{Time: date}}, nil
}

func originalAmount(source *domain.OperationSource) domain.Money {
	if source != nil {
		return source.Amount
	}
	return 0
}

func (s *Service) UpsertUser(ctx context.Context, id int64, name string) error {
	if id <= 0 {
		return fmt.Errorf("%w: требуется ID пользователя", domain.ErrValidation)
	}
	return s.repo.UpsertUser(ctx, id, strings.TrimSpace(name))
}

func (s *Service) Create(ctx context.Context, in domain.CreateExpense) (domain.Expense, error) {
	if in.UserID <= 0 {
		return domain.Expense{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if !in.Amount.Valid() {
		return domain.Expense{}, fmt.Errorf("%w: сумма должна быть больше нуля", domain.ErrValidation)
	}
	if !in.Category.Valid() {
		return domain.Expense{}, fmt.Errorf("%w: недопустимая категория", domain.ErrValidation)
	}
	if in.SpentAt.IsZero() {
		in.SpentAt = s.today()
	}
	if !ValidDate(in.SpentAt) {
		return domain.Expense{}, fmt.Errorf("%w: дата траты должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.SpentAt = DateOnly(in.SpentAt, s.location)
	amount, note, err := s.toRubles(ctx, in.Amount, in.Currency, in.SpentAt)
	if err != nil {
		return domain.Expense{}, err
	}
	if in.AccountID, in.AccountAmount, err = s.placeOperation(ctx, in.UserID, in.AccountID, in.Amount, in.Currency, amount, in.SpentAt); err != nil {
		return domain.Expense{}, err
	}
	in.Source, err = s.operationSource(ctx, in.Amount, in.Currency, in.SpentAt)
	if err != nil {
		return domain.Expense{}, err
	}
	in.Amount, in.Comment = amount, WithNote(in.Comment, note)
	if !in.AllowDuplicate {
		recent, err := s.repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &in.UserID, Category: &in.Category, From: &in.SpentAt, To: &in.SpentAt, Order: "by_added", Limit: 20})
		if err != nil {
			return domain.Expense{}, err
		}
		for _, e := range recent.Items {
			if e.Amount == in.Amount && s.justCreated(e.CreatedAt) {
				return domain.Expense{}, fmt.Errorf("%w: расход %s ₽ «%s» за %s", domain.ErrDuplicate, e.Amount, e.Category, e.SpentAt.Format("2006-01-02"))
			}
		}
	}
	return s.repo.CreateExpense(ctx, in)
}

func (s *Service) Get(ctx context.Context, id int64, userID *int64) (domain.Expense, error) {
	if id <= 0 {
		return domain.Expense{}, fmt.Errorf("%w: некорректный ID расхода", domain.ErrValidation)
	}
	return s.repo.GetExpense(ctx, id, userID)
}

func (s *Service) List(ctx context.Context, f domain.ExpenseFilter) (domain.ExpenseList, error) {
	if f.Category != nil && !f.Category.Valid() && *f.Category != domain.AssetLoss {
		return domain.ExpenseList{}, fmt.Errorf("%w: недопустимая категория", domain.ErrValidation)
	}
	if f.From != nil && !ValidDate(*f.From) || f.To != nil && !ValidDate(*f.To) {
		return domain.ExpenseList{}, fmt.Errorf("%w: даты должны быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	if f.From != nil && f.To != nil && f.From.After(*f.To) {
		return domain.ExpenseList{}, fmt.Errorf("%w: начальная дата не должна быть позже конечной", domain.ErrValidation)
	}
	if f.Order != "" && f.Order != "by_date" && f.Order != "by_added" {
		return domain.ExpenseList{}, fmt.Errorf("%w: недопустимый порядок сортировки", domain.ErrValidation)
	}
	if f.Limit < 0 || f.Offset < 0 {
		return domain.ExpenseList{}, fmt.Errorf("%w: limit и offset не могут быть отрицательными", domain.ErrValidation)
	}
	currency, err := displayCurrency(f.DisplayCurrency)
	if err != nil {
		return domain.ExpenseList{}, err
	}
	list, err := s.repo.ListExpenses(ctx, f)
	if err != nil || f.DisplayCurrency == "" {
		return list, err
	}
	filter := domain.OperationFilter{SummaryFilter: domain.SummaryFilter{UserID: f.UserID, From: f.From, To: f.To}, Query: f.Query}
	if f.Category != nil {
		filter.Category = string(*f.Category)
	}
	display, values, err := s.listDisplay(ctx, filter, false, currency)
	if err != nil {
		return domain.ExpenseList{}, err
	}
	for i := range list.Items {
		value, ok := values[list.Items[i].ID]
		if !ok {
			return domain.ExpenseList{}, fmt.Errorf("%w: операции изменились, обновите список", domain.ErrValidation)
		}
		list.Items[i].Display = &value
	}
	list.Display = display
	return list, nil
}

func (s *Service) Update(ctx context.Context, id int64, userID *int64, in domain.UpdateExpense) (domain.Expense, error) {
	if id <= 0 {
		return domain.Expense{}, fmt.Errorf("%w: некорректный ID расхода", domain.ErrValidation)
	}
	if in.Amount == nil && in.Category == nil && in.SpentAt == nil && in.Comment == nil && in.AccountID == nil && strings.TrimSpace(in.Currency) == "" {
		return domain.Expense{}, fmt.Errorf("%w: нужно указать хотя бы одно поле для изменения", domain.ErrValidation)
	}
	if in.Amount != nil && !in.Amount.Valid() {
		return domain.Expense{}, fmt.Errorf("%w: сумма должна быть больше нуля", domain.ErrValidation)
	}
	if in.Category != nil && !in.Category.Valid() {
		return domain.Expense{}, fmt.Errorf("%w: недопустимая категория", domain.ErrValidation)
	}
	if in.SpentAt != nil {
		if !ValidDate(*in.SpentAt) {
			return domain.Expense{}, fmt.Errorf("%w: дата траты должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		date := DateOnly(*in.SpentAt, s.location)
		in.SpentAt = &date
	}
	current, err := s.repo.GetExpense(ctx, id, userID)
	if err != nil {
		return domain.Expense{}, err
	}
	if current.TransferID != nil {
		return domain.Expense{}, errTransferLinked
	}
	if in.Amount == nil && in.SpentAt != nil && strings.TrimSpace(in.Currency) == "" {
		if amount, currency := foreignOriginal(current.Source, current.Comment); currency != "" {
			in.Amount, in.Currency = &amount, currency
		}
	}
	if in.Amount == nil && strings.TrimSpace(in.Currency) != "" {
		amount := originalAmount(current.Source)
		if !amount.Valid() {
			return domain.Expense{}, fmt.Errorf("%w: укажите исходную сумму для исправления валюты", domain.ErrValidation)
		}
		in.Amount = &amount
	}
	date, rubles, original := current.SpentAt.Time, current.Amount, in.Amount
	if in.SpentAt != nil {
		date = *in.SpentAt
	}
	if in.Amount != nil && in.AccountID == nil && strings.TrimSpace(in.Currency) == "" {
		if in.Currency, err = s.accountCurrency(ctx, current.UserID, current.AccountID); err != nil {
			return domain.Expense{}, err
		}
	}
	if in.Amount != nil {
		amount, comment, err := s.convertUpdate(ctx, *in.Amount, in.Currency, date, current.Comment, in.Comment)
		if err != nil {
			return domain.Expense{}, err
		}
		in.Source, err = s.operationSource(ctx, *in.Amount, in.Currency, date)
		if err != nil {
			return domain.Expense{}, err
		}
		in.Amount, in.Comment, rubles = &amount, comment, amount
	}
	if in.Amount != nil || in.AccountID != nil {
		source := current.Source
		if in.Source != nil {
			source = in.Source
		}
		if in.AccountID, in.AccountAmount, err = s.movedOperation(ctx, current.UserID, current.AccountID, in.AccountID, original, in.Currency, rubles, source, date); err != nil {
			return domain.Expense{}, err
		}
	}
	return s.repo.UpdateExpense(ctx, id, userID, in)
}

func (s *Service) Delete(ctx context.Context, id int64, userID *int64) (domain.Expense, error) {
	if id <= 0 {
		return domain.Expense{}, fmt.Errorf("%w: некорректный ID расхода", domain.ErrValidation)
	}
	current, err := s.repo.GetExpense(ctx, id, userID)
	if err != nil {
		return domain.Expense{}, err
	}
	if current.TransferID != nil {
		return domain.Expense{}, errTransferLinked
	}
	return s.repo.DeleteExpense(ctx, id, userID)
}

func (s *Service) CreateIncome(ctx context.Context, in domain.CreateIncome) (domain.Income, error) {
	if in.UserID <= 0 {
		return domain.Income{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if !in.Amount.Valid() {
		return domain.Income{}, fmt.Errorf("%w: сумма должна быть больше нуля", domain.ErrValidation)
	}
	if !in.Category.Valid() {
		return domain.Income{}, fmt.Errorf("%w: недопустимая категория дохода", domain.ErrValidation)
	}
	if in.ReceivedAt.IsZero() {
		in.ReceivedAt = s.today()
	}
	if !ValidDate(in.ReceivedAt) {
		return domain.Income{}, fmt.Errorf("%w: дата дохода должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.ReceivedAt = DateOnly(in.ReceivedAt, s.location)
	amount, note, err := s.toRubles(ctx, in.Amount, in.Currency, in.ReceivedAt)
	if err != nil {
		return domain.Income{}, err
	}
	if in.AccountID, in.AccountAmount, err = s.placeOperation(ctx, in.UserID, in.AccountID, in.Amount, in.Currency, amount, in.ReceivedAt); err != nil {
		return domain.Income{}, err
	}
	in.Source, err = s.operationSource(ctx, in.Amount, in.Currency, in.ReceivedAt)
	if err != nil {
		return domain.Income{}, err
	}
	in.Amount, in.Comment = amount, WithNote(in.Comment, note)
	if !in.AllowDuplicate {
		recent, err := s.repo.ListIncomes(ctx, domain.IncomeFilter{UserID: &in.UserID, Category: &in.Category, From: &in.ReceivedAt, To: &in.ReceivedAt, Order: "by_added", Limit: 20})
		if err != nil {
			return domain.Income{}, err
		}
		for _, income := range recent.Items {
			if income.Amount == in.Amount && s.justCreated(income.CreatedAt) {
				return domain.Income{}, fmt.Errorf("%w: доход %s ₽ «%s» за %s", domain.ErrDuplicate, income.Amount, income.Category, income.ReceivedAt.Format("2006-01-02"))
			}
		}
	}
	return s.repo.CreateIncome(ctx, in)
}

func (s *Service) GetIncome(ctx context.Context, id int64, userID *int64) (domain.Income, error) {
	if id <= 0 {
		return domain.Income{}, fmt.Errorf("%w: некорректный ID дохода", domain.ErrValidation)
	}
	return s.repo.GetIncome(ctx, id, userID)
}

func (s *Service) ListIncomes(ctx context.Context, f domain.IncomeFilter) (domain.IncomeList, error) {
	if f.Category != nil && !f.Category.Valid() && *f.Category != domain.AssetProfit {
		return domain.IncomeList{}, fmt.Errorf("%w: недопустимая категория дохода", domain.ErrValidation)
	}
	if f.From != nil && !ValidDate(*f.From) || f.To != nil && !ValidDate(*f.To) {
		return domain.IncomeList{}, fmt.Errorf("%w: даты должны быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	if f.From != nil && f.To != nil && f.From.After(*f.To) {
		return domain.IncomeList{}, fmt.Errorf("%w: начальная дата не должна быть позже конечной", domain.ErrValidation)
	}
	if f.Order != "" && f.Order != "by_date" && f.Order != "by_added" {
		return domain.IncomeList{}, fmt.Errorf("%w: недопустимый порядок сортировки", domain.ErrValidation)
	}
	if f.Limit < 0 || f.Offset < 0 {
		return domain.IncomeList{}, fmt.Errorf("%w: limit и offset не могут быть отрицательными", domain.ErrValidation)
	}
	currency, err := displayCurrency(f.DisplayCurrency)
	if err != nil {
		return domain.IncomeList{}, err
	}
	list, err := s.repo.ListIncomes(ctx, f)
	if err != nil || f.DisplayCurrency == "" {
		return list, err
	}
	filter := domain.OperationFilter{SummaryFilter: domain.SummaryFilter{UserID: f.UserID, From: f.From, To: f.To}, Query: f.Query}
	if f.Category != nil {
		filter.Category = string(*f.Category)
	}
	display, values, err := s.listDisplay(ctx, filter, true, currency)
	if err != nil {
		return domain.IncomeList{}, err
	}
	for i := range list.Items {
		value, ok := values[list.Items[i].ID]
		if !ok {
			return domain.IncomeList{}, fmt.Errorf("%w: операции изменились, обновите список", domain.ErrValidation)
		}
		list.Items[i].Display = &value
	}
	list.Display = display
	return list, nil
}

func (s *Service) UpdateIncome(ctx context.Context, id int64, userID *int64, in domain.UpdateIncome) (domain.Income, error) {
	if id <= 0 {
		return domain.Income{}, fmt.Errorf("%w: некорректный ID дохода", domain.ErrValidation)
	}
	if in.Amount == nil && in.Category == nil && in.ReceivedAt == nil && in.Comment == nil && in.AccountID == nil && strings.TrimSpace(in.Currency) == "" {
		return domain.Income{}, fmt.Errorf("%w: нужно указать хотя бы одно поле для изменения", domain.ErrValidation)
	}
	if in.Amount != nil && !in.Amount.Valid() {
		return domain.Income{}, fmt.Errorf("%w: сумма должна быть больше нуля", domain.ErrValidation)
	}
	if in.Category != nil && !in.Category.Valid() {
		return domain.Income{}, fmt.Errorf("%w: недопустимая категория дохода", domain.ErrValidation)
	}
	if in.ReceivedAt != nil {
		if !ValidDate(*in.ReceivedAt) {
			return domain.Income{}, fmt.Errorf("%w: дата дохода должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		date := DateOnly(*in.ReceivedAt, s.location)
		in.ReceivedAt = &date
	}
	current, err := s.repo.GetIncome(ctx, id, userID)
	if err != nil {
		return domain.Income{}, err
	}
	if current.TransferID != nil {
		return domain.Income{}, errTransferLinked
	}
	if in.Amount == nil && in.ReceivedAt != nil && strings.TrimSpace(in.Currency) == "" {
		if amount, currency := foreignOriginal(current.Source, current.Comment); currency != "" {
			in.Amount, in.Currency = &amount, currency
		}
	}
	if in.Amount == nil && strings.TrimSpace(in.Currency) != "" {
		amount := originalAmount(current.Source)
		if !amount.Valid() {
			return domain.Income{}, fmt.Errorf("%w: укажите исходную сумму для исправления валюты", domain.ErrValidation)
		}
		in.Amount = &amount
	}
	date, rubles, original := current.ReceivedAt.Time, current.Amount, in.Amount
	if in.ReceivedAt != nil {
		date = *in.ReceivedAt
	}
	if in.Amount != nil && in.AccountID == nil && strings.TrimSpace(in.Currency) == "" {
		if in.Currency, err = s.accountCurrency(ctx, current.UserID, current.AccountID); err != nil {
			return domain.Income{}, err
		}
	}
	if in.Amount != nil {
		amount, comment, err := s.convertUpdate(ctx, *in.Amount, in.Currency, date, current.Comment, in.Comment)
		if err != nil {
			return domain.Income{}, err
		}
		in.Source, err = s.operationSource(ctx, *in.Amount, in.Currency, date)
		if err != nil {
			return domain.Income{}, err
		}
		in.Amount, in.Comment, rubles = &amount, comment, amount
	}
	if in.Amount != nil || in.AccountID != nil {
		source := current.Source
		if in.Source != nil {
			source = in.Source
		}
		if in.AccountID, in.AccountAmount, err = s.movedOperation(ctx, current.UserID, current.AccountID, in.AccountID, original, in.Currency, rubles, source, date); err != nil {
			return domain.Income{}, err
		}
	}
	return s.repo.UpdateIncome(ctx, id, userID, in)
}

func (s *Service) DeleteIncome(ctx context.Context, id int64, userID *int64) (domain.Income, error) {
	if id <= 0 {
		return domain.Income{}, fmt.Errorf("%w: некорректный ID дохода", domain.ErrValidation)
	}
	current, err := s.repo.GetIncome(ctx, id, userID)
	if err != nil {
		return domain.Income{}, err
	}
	if current.TransferID != nil {
		return domain.Income{}, errTransferLinked
	}
	return s.repo.DeleteIncome(ctx, id, userID)
}

func (s *Service) Summary(ctx context.Context, f domain.SummaryFilter) (domain.Summary, error) {
	if err := validateSummaryFilter(f); err != nil {
		return domain.Summary{}, err
	}
	return s.repo.Summary(ctx, f)
}

func validateSummaryFilter(f domain.SummaryFilter) error {
	if f.UserID != nil && *f.UserID <= 0 {
		return fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	if f.From != nil && !ValidDate(*f.From) || f.To != nil && !ValidDate(*f.To) {
		return fmt.Errorf("%w: даты должны быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	if f.From != nil && f.To != nil && f.From.After(*f.To) {
		return fmt.Errorf("%w: начальная дата не должна быть позже конечной", domain.ErrValidation)
	}
	return nil
}

const DuplicateWindow = 3 * time.Minute

func (s *Service) justCreated(createdAt time.Time) bool {
	return s.now().Sub(createdAt) < DuplicateWindow
}

func (s *Service) Users(ctx context.Context) ([]domain.User, error) { return s.repo.ListUsers(ctx) }
func (s *Service) Today() time.Time                                 { return s.today() }
func (s *Service) today() time.Time                                 { return DateOnly(s.now().In(s.location), s.location) }

func (s *Service) ParseDate(value string) (time.Time, error) {
	if len(value) != len("2006-01-02") {
		return time.Time{}, fmt.Errorf("%w: дата должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	date, err := time.ParseInLocation("2006-01-02", value, s.location)
	if err != nil || !ValidDate(date) {
		return time.Time{}, fmt.Errorf("%w: дата должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	return date, nil
}

func DateOnly(t time.Time, location *time.Location) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, location)
}
func ValidDate(t time.Time) bool {
	return t.Year() >= 2000 && t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0
}
