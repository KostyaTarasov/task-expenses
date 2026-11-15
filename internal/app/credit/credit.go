package credit

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	maxName       = 80
	reminderBatch = 25
	maxAttempts   = 3
	reminderHour  = 10
	// catchUpDays — сколько прошедших дней напоминания ещё досылаются, если бот не работал в день платежа.
	catchUpDays = 3
)

type Repository interface {
	CreateCredit(context.Context, domain.CreateCredit) (domain.Credit, error)
	ListCredits(context.Context, int64, bool) ([]domain.Credit, error)
	UpdateCredit(context.Context, int64, int64, domain.UpdateCredit) (domain.Credit, error)
	DeleteCredit(context.Context, int64, int64) (domain.Credit, error)
	CreditRemindersDone(ctx context.Context) (time.Time, error)
	EnsureDueCreditPayments(ctx context.Context, days []time.Time, now time.Time) error
	ClaimDueCreditPayments(ctx context.Context, from, today, now time.Time, limit int) ([]domain.CreditPayment, error)
	MarkCreditPaymentSent(context.Context, int64, int64) error
	RetryCreditPaymentReminder(context.Context, int64, int64, time.Time, bool) error
	PrepareCreditPayments(ctx context.Context, userID int64, today, now time.Time) ([]domain.CreditPayment, error)
	ConfirmCreditPayment(ctx context.Context, id, userID int64, manualToday *time.Time) (domain.CreditPayment, domain.Expense, error)
}

type Notifier interface {
	NotifyCreditReminders(context.Context, int64, []domain.CreditPayment) error
}

type Service struct {
	repo     Repository
	notifier Notifier
	now      func() time.Time
	location *time.Location
}

func New(repo Repository, location *time.Location) *Service {
	if location == nil {
		location = time.UTC
	}
	return &Service{repo: repo, location: location, now: time.Now}
}

func (s *Service) WithNotifier(notifier Notifier) *Service {
	s.notifier = notifier
	return s
}

func (s *Service) Create(ctx context.Context, in domain.CreateCredit) (domain.Credit, error) {
	if in.UserID <= 0 {
		return domain.Credit{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if in.Name == "" || utf8.RuneCountInString(in.Name) > maxName {
		return domain.Credit{}, fmt.Errorf("%w: название кредита должно содержать от 1 до %d символов", domain.ErrValidation, maxName)
	}
	if !in.Amount.Valid() {
		return domain.Credit{}, fmt.Errorf("%w: сумма платежа должна быть больше нуля", domain.ErrValidation)
	}
	if in.DueDay < 1 || in.DueDay > 31 {
		return domain.Credit{}, fmt.Errorf("%w: день платежа должен быть от 1 до 31", domain.ErrValidation)
	}
	return s.repo.CreateCredit(ctx, in)
}

func (s *Service) List(ctx context.Context, userID int64, includeInactive bool) ([]domain.Credit, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	return s.repo.ListCredits(ctx, userID, includeInactive)
}

func (s *Service) Update(ctx context.Context, id, userID int64, in domain.UpdateCredit) (domain.Credit, error) {
	if id <= 0 || userID <= 0 {
		return domain.Credit{}, fmt.Errorf("%w: некорректный ID кредита или пользователя", domain.ErrValidation)
	}
	if in.Name != nil {
		name := strings.Join(strings.Fields(*in.Name), " ")
		if name == "" || utf8.RuneCountInString(name) > maxName {
			return domain.Credit{}, fmt.Errorf("%w: название кредита должно содержать от 1 до %d символов", domain.ErrValidation, maxName)
		}
		in.Name = &name
	}
	if in.Amount != nil && !in.Amount.Valid() {
		return domain.Credit{}, fmt.Errorf("%w: сумма платежа должна быть больше нуля", domain.ErrValidation)
	}
	if in.DueDay != nil && (*in.DueDay < 1 || *in.DueDay > 31) {
		return domain.Credit{}, fmt.Errorf("%w: день платежа должен быть от 1 до 31", domain.ErrValidation)
	}
	if in.Name == nil && in.Amount == nil && in.DueDay == nil && in.Active == nil {
		return domain.Credit{}, fmt.Errorf("%w: укажи изменение кредита", domain.ErrValidation)
	}
	return s.repo.UpdateCredit(ctx, id, userID, in)
}

// Delete удаляет график платежей навсегда; расходы по уже оплаченным платежам остаются в бюджете.
func (s *Service) Delete(ctx context.Context, id, userID int64) (domain.Credit, error) {
	if id <= 0 || userID <= 0 {
		return domain.Credit{}, fmt.Errorf("%w: некорректный ID кредита или пользователя", domain.ErrValidation)
	}
	return s.repo.DeleteCredit(ctx, id, userID)
}

func (s *Service) SendReminders(ctx context.Context) (int, error) {
	if s.notifier == nil {
		return 0, nil
	}
	now := s.now().In(s.location)
	if now.Hour() < reminderHour {
		return 0, nil
	}
	today := dateOnly(now, s.location)
	from := today.AddDate(0, 0, -catchUpDays)
	done, err := s.repo.CreditRemindersDone(ctx)
	if err != nil {
		return 0, err
	}
	if err := s.repo.EnsureDueCreditPayments(ctx, reminderDays(from, today, done), now); err != nil {
		return 0, err
	}
	payments, err := s.repo.ClaimDueCreditPayments(ctx, from, today, now, reminderBatch)
	if err != nil {
		return 0, err
	}
	sent := 0
	var failed error
	digests := make(map[int64][]domain.CreditPayment)
	for _, payment := range payments {
		digests[payment.UserID] = append(digests[payment.UserID], payment)
	}
	recipients := make([]int64, 0, len(digests))
	for userID := range digests {
		recipients = append(recipients, userID)
	}
	sort.Slice(recipients, func(i, j int) bool { return recipients[i] < recipients[j] })
	for _, userID := range recipients {
		group := digests[userID]
		if err := s.notifier.NotifyCreditReminders(ctx, userID, group); err != nil {
			failed = errors.Join(failed, err)
			for _, payment := range group {
				retryAt := now.Add(reminderRetry(payment.Attempts))
				permanent := payment.Attempts >= maxAttempts || errors.Is(err, domain.ErrUnreachable)
				if markErr := s.repo.RetryCreditPaymentReminder(ctx, payment.ID, userID, retryAt, permanent); markErr != nil {
					return sent, markErr
				}
			}
			continue
		}
		for _, payment := range group {
			if markErr := s.repo.MarkCreditPaymentSent(ctx, payment.ID, userID); markErr != nil {
				return sent, markErr
			}
			sent++
		}
	}
	return sent, failed
}

// reminderDays — дни, за которые заводятся платежи. Сегодняшний — при каждом запуске: кредит могли завести
// днём. Прошедшие дни окна — только если бот их ещё не обработал, то есть не работал в тот день; так кредит,
// заведённый или возобновлённый после дня платежа, не напоминает о нём задним числом.
func reminderDays(from, today, done time.Time) []time.Time {
	var days []time.Time
	for day := from; day.Before(today); day = day.AddDate(0, 0, 1) {
		if done.IsZero() || day.Format(domain.DateLayout) > done.Format(domain.DateLayout) {
			days = append(days, day)
		}
	}
	return append(days, today)
}

func reminderRetry(attempt int) time.Duration {
	switch attempt {
	case 1:
		return 10 * time.Minute
	case 2:
		return 30 * time.Minute
	default:
		return time.Hour
	}
}

func (s *Service) ConfirmPayment(ctx context.Context, id, userID int64) (domain.CreditPayment, domain.Expense, error) {
	return s.confirmPayment(ctx, id, userID, nil)
}

func (s *Service) ConfirmListedPayment(ctx context.Context, id, userID int64) (domain.CreditPayment, domain.Expense, error) {
	today := dateOnly(s.now(), s.location)
	return s.confirmPayment(ctx, id, userID, &today)
}

func (s *Service) confirmPayment(ctx context.Context, id, userID int64, manualToday *time.Time) (domain.CreditPayment, domain.Expense, error) {
	if id <= 0 || userID <= 0 {
		return domain.CreditPayment{}, domain.Expense{}, fmt.Errorf("%w: некорректный ID платежа или пользователя", domain.ErrValidation)
	}
	payment, expense, err := s.repo.ConfirmCreditPayment(ctx, id, userID, manualToday)
	if err != nil {
		return domain.CreditPayment{}, domain.Expense{}, fmt.Errorf("подтвердить платёж по кредиту: %w", err)
	}
	return payment, expense, nil
}

func (s *Service) PaymentsToConfirm(ctx context.Context, userID int64) ([]domain.CreditPayment, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	now := s.now()
	payments, err := s.repo.PrepareCreditPayments(ctx, userID, dateOnly(now, s.location), now)
	if err != nil {
		return nil, fmt.Errorf("найти платежи по кредитам: %w", err)
	}
	return payments, nil
}

func dateOnly(value time.Time, location *time.Location) time.Time {
	local := value.In(location)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location)
}
