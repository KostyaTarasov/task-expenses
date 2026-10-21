package service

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
	ListUsers(context.Context) ([]domain.User, error)
}

type Expenses struct {
	repo     Repository
	now      func() time.Time
	location *time.Location
	rates    *rateCache
}

func New(repo Repository, location *time.Location) *Expenses {
	return &Expenses{repo: repo, location: location, now: time.Now}
}

func (s *Expenses) WithRates(rates Rates) *Expenses {
	s.rates = newRateCache(rates, func() time.Time { return s.now() }, s.today)
	return s
}

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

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

func (s *Expenses) toRubles(ctx context.Context, amount domain.Money, currency string, date time.Time) (domain.Money, string, error) {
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

func (s *Expenses) convertUpdate(ctx context.Context, amount domain.Money, currency string, date time.Time, current string, requested *string) (domain.Money, *string, error) {
	rubles, note, err := s.toRubles(ctx, amount, currency, date)
	if err != nil {
		return 0, nil, err
	}
	comment := current
	if requested != nil {
		comment = *requested
	}
	updated := withNote(strings.TrimSpace(rateNotePattern.ReplaceAllString(comment, "")), note)
	if requested == nil && updated == current {
		return rubles, nil, nil
	}
	return rubles, &updated, nil
}

func withNote(comment, note string) string {
	if note == "" {
		return comment
	}
	if strings.TrimSpace(comment) == "" {
		return note
	}
	return comment + " (" + note + ")"
}

func (s *Expenses) UpsertUser(ctx context.Context, id int64, name string) error {
	if id <= 0 {
		return fmt.Errorf("%w: требуется ID пользователя", domain.ErrValidation)
	}
	return s.repo.UpsertUser(ctx, id, strings.TrimSpace(name))
}

func (s *Expenses) Create(ctx context.Context, in domain.CreateExpense) (domain.Expense, error) {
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
	if !validDate(in.SpentAt) {
		return domain.Expense{}, fmt.Errorf("%w: дата траты должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.SpentAt = dateOnly(in.SpentAt, s.location)
	amount, note, err := s.toRubles(ctx, in.Amount, in.Currency, in.SpentAt)
	if err != nil {
		return domain.Expense{}, err
	}
	in.Amount, in.Comment = amount, withNote(in.Comment, note)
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

func (s *Expenses) Get(ctx context.Context, id int64, userID *int64) (domain.Expense, error) {
	if id <= 0 {
		return domain.Expense{}, fmt.Errorf("%w: некорректный ID расхода", domain.ErrValidation)
	}
	return s.repo.GetExpense(ctx, id, userID)
}

func (s *Expenses) List(ctx context.Context, f domain.ExpenseFilter) (domain.ExpenseList, error) {
	if f.Category != nil && !f.Category.Valid() {
		return domain.ExpenseList{}, fmt.Errorf("%w: недопустимая категория", domain.ErrValidation)
	}
	if f.From != nil && !validDate(*f.From) || f.To != nil && !validDate(*f.To) {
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
	return s.repo.ListExpenses(ctx, f)
}

func (s *Expenses) Update(ctx context.Context, id int64, userID *int64, in domain.UpdateExpense) (domain.Expense, error) {
	if id <= 0 {
		return domain.Expense{}, fmt.Errorf("%w: некорректный ID расхода", domain.ErrValidation)
	}
	if in.Amount == nil && in.Category == nil && in.SpentAt == nil && in.Comment == nil {
		return domain.Expense{}, fmt.Errorf("%w: нужно указать хотя бы одно поле для изменения", domain.ErrValidation)
	}
	if in.Amount != nil && !in.Amount.Valid() {
		return domain.Expense{}, fmt.Errorf("%w: сумма должна быть больше нуля", domain.ErrValidation)
	}
	if in.Category != nil && !in.Category.Valid() {
		return domain.Expense{}, fmt.Errorf("%w: недопустимая категория", domain.ErrValidation)
	}
	if in.SpentAt != nil {
		if !validDate(*in.SpentAt) {
			return domain.Expense{}, fmt.Errorf("%w: дата траты должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		date := dateOnly(*in.SpentAt, s.location)
		in.SpentAt = &date
	}
	if in.Amount == nil && strings.TrimSpace(in.Currency) != "" {
		return domain.Expense{}, fmt.Errorf("%w: валюту можно указать только вместе с суммой", domain.ErrValidation)
	}
	if in.Amount != nil {
		current, err := s.repo.GetExpense(ctx, id, userID)
		if err != nil {
			return domain.Expense{}, err
		}
		date := current.SpentAt
		if in.SpentAt != nil {
			date = domain.Date{Time: *in.SpentAt}
		}
		amount, comment, err := s.convertUpdate(ctx, *in.Amount, in.Currency, date.Time, current.Comment, in.Comment)
		if err != nil {
			return domain.Expense{}, err
		}
		in.Amount, in.Comment = &amount, comment
	}
	return s.repo.UpdateExpense(ctx, id, userID, in)
}

func (s *Expenses) Delete(ctx context.Context, id int64, userID *int64) (domain.Expense, error) {
	if id <= 0 {
		return domain.Expense{}, fmt.Errorf("%w: некорректный ID расхода", domain.ErrValidation)
	}
	return s.repo.DeleteExpense(ctx, id, userID)
}

func (s *Expenses) CreateIncome(ctx context.Context, in domain.CreateIncome) (domain.Income, error) {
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
	if !validDate(in.ReceivedAt) {
		return domain.Income{}, fmt.Errorf("%w: дата дохода должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.ReceivedAt = dateOnly(in.ReceivedAt, s.location)
	amount, note, err := s.toRubles(ctx, in.Amount, in.Currency, in.ReceivedAt)
	if err != nil {
		return domain.Income{}, err
	}
	in.Amount, in.Comment = amount, withNote(in.Comment, note)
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

func (s *Expenses) GetIncome(ctx context.Context, id int64, userID *int64) (domain.Income, error) {
	if id <= 0 {
		return domain.Income{}, fmt.Errorf("%w: некорректный ID дохода", domain.ErrValidation)
	}
	return s.repo.GetIncome(ctx, id, userID)
}

func (s *Expenses) ListIncomes(ctx context.Context, f domain.IncomeFilter) (domain.IncomeList, error) {
	if f.Category != nil && !f.Category.Valid() {
		return domain.IncomeList{}, fmt.Errorf("%w: недопустимая категория дохода", domain.ErrValidation)
	}
	if f.From != nil && !validDate(*f.From) || f.To != nil && !validDate(*f.To) {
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
	return s.repo.ListIncomes(ctx, f)
}

func (s *Expenses) UpdateIncome(ctx context.Context, id int64, userID *int64, in domain.UpdateIncome) (domain.Income, error) {
	if id <= 0 {
		return domain.Income{}, fmt.Errorf("%w: некорректный ID дохода", domain.ErrValidation)
	}
	if in.Amount == nil && in.Category == nil && in.ReceivedAt == nil && in.Comment == nil {
		return domain.Income{}, fmt.Errorf("%w: нужно указать хотя бы одно поле для изменения", domain.ErrValidation)
	}
	if in.Amount != nil && !in.Amount.Valid() {
		return domain.Income{}, fmt.Errorf("%w: сумма должна быть больше нуля", domain.ErrValidation)
	}
	if in.Category != nil && !in.Category.Valid() {
		return domain.Income{}, fmt.Errorf("%w: недопустимая категория дохода", domain.ErrValidation)
	}
	if in.ReceivedAt != nil {
		if !validDate(*in.ReceivedAt) {
			return domain.Income{}, fmt.Errorf("%w: дата дохода должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		date := dateOnly(*in.ReceivedAt, s.location)
		in.ReceivedAt = &date
	}
	if in.Amount == nil && strings.TrimSpace(in.Currency) != "" {
		return domain.Income{}, fmt.Errorf("%w: валюту можно указать только вместе с суммой", domain.ErrValidation)
	}
	if in.Amount != nil {
		current, err := s.repo.GetIncome(ctx, id, userID)
		if err != nil {
			return domain.Income{}, err
		}
		date := current.ReceivedAt
		if in.ReceivedAt != nil {
			date = domain.Date{Time: *in.ReceivedAt}
		}
		amount, comment, err := s.convertUpdate(ctx, *in.Amount, in.Currency, date.Time, current.Comment, in.Comment)
		if err != nil {
			return domain.Income{}, err
		}
		in.Amount, in.Comment = &amount, comment
	}
	return s.repo.UpdateIncome(ctx, id, userID, in)
}

func (s *Expenses) DeleteIncome(ctx context.Context, id int64, userID *int64) (domain.Income, error) {
	if id <= 0 {
		return domain.Income{}, fmt.Errorf("%w: некорректный ID дохода", domain.ErrValidation)
	}
	return s.repo.DeleteIncome(ctx, id, userID)
}

func (s *Expenses) Summary(ctx context.Context, f domain.SummaryFilter) (domain.Summary, error) {
	if f.UserID != nil && *f.UserID <= 0 {
		return domain.Summary{}, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	if f.From != nil && !validDate(*f.From) || f.To != nil && !validDate(*f.To) {
		return domain.Summary{}, fmt.Errorf("%w: даты должны быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	if f.From != nil && f.To != nil && f.From.After(*f.To) {
		return domain.Summary{}, fmt.Errorf("%w: начальная дата не должна быть позже конечной", domain.ErrValidation)
	}
	return s.repo.Summary(ctx, f)
}

const duplicateWindow = 3 * time.Minute

func (s *Expenses) justCreated(createdAt time.Time) bool {
	return s.now().Sub(createdAt) < duplicateWindow
}

func (s *Expenses) Users(ctx context.Context) ([]domain.User, error) { return s.repo.ListUsers(ctx) }
func (s *Expenses) Today() time.Time                                 { return s.today() }
func (s *Expenses) today() time.Time                                 { return dateOnly(s.now().In(s.location), s.location) }

func (s *Expenses) ParseDate(value string) (time.Time, error) {
	if len(value) != len("2006-01-02") {
		return time.Time{}, fmt.Errorf("%w: дата должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	date, err := time.ParseInLocation("2006-01-02", value, s.location)
	if err != nil || !validDate(date) {
		return time.Time{}, fmt.Errorf("%w: дата должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	return date, nil
}

func dateOnly(t time.Time, location *time.Location) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, location)
}
func validDate(t time.Time) bool {
	return t.Year() >= 2000 && t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0
}
