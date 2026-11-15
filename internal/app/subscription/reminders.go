package subscription

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Repository interface {
	SaveSubscriptionReminder(ctx context.Context, nameKey string, reminder domain.SubscriptionReminder) (domain.SubscriptionReminder, error)
	ListSubscriptionReminders(ctx context.Context, userID int64) ([]domain.SubscriptionReminder, error)
	DeleteSubscriptionReminder(ctx context.Context, userID, id, version int64) (bool, error)
	DueSubscriptionReminders(ctx context.Context, now time.Time) ([]domain.SubscriptionReminder, error)
	ClaimSubscriptionReminder(ctx context.Context, userID, id, version int64, now, leaseUntil time.Time) (bool, error)
	FinishSubscriptionReminder(ctx context.Context, userID, id int64, leaseUntil time.Time, done bool) error
}

type Notifier interface {
	NotifySubscriptionReminder(ctx context.Context, reminder domain.SubscriptionReminder) error
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func New(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

func (s *Service) Save(ctx context.Context, userID int64, name, date, zone string) (domain.SubscriptionReminder, error) {
	name = strings.Join(strings.Fields(name), " ")
	if userID <= 0 || name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsFunc(name, unicode.IsControl) {
		return domain.SubscriptionReminder{}, domain.ErrValidation
	}
	if zone == "" || zone == "Local" || len(zone) > 50 {
		return domain.SubscriptionReminder{}, domain.ErrValidation
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return domain.SubscriptionReminder{}, domain.ErrValidation
	}
	due, err := time.Parse(domain.DateLayout, date)
	if err != nil || due.Year() == 0 {
		return domain.SubscriptionReminder{}, domain.ErrValidation
	}
	dueLocal := time.Date(due.Year(), due.Month(), due.Day(), 0, 0, 0, 0, location)
	if !s.now().Before(dueLocal) || dueLocal.Format(domain.DateLayout) != date {
		return domain.SubscriptionReminder{}, domain.ErrValidation
	}
	previous := due.AddDate(0, 0, -1)
	when := time.Date(previous.Year(), previous.Month(), previous.Day(), 10, 0, 0, 0, location)
	if when.Format(domain.DateLayout) != previous.Format(domain.DateLayout) {
		return domain.SubscriptionReminder{}, domain.ErrValidation
	}
	reminder, err := s.repo.SaveSubscriptionReminder(ctx, strings.ToLower(name), domain.SubscriptionReminder{
		UserID: userID, Name: name, DueOn: domain.Date{Time: due}, Zone: zone, NotifyAt: when, NotifyUntil: dueLocal,
	})
	if err != nil {
		return domain.SubscriptionReminder{}, fmt.Errorf("сохранить напоминание о подписке: %w", err)
	}
	return reminder, nil
}

func (s *Service) List(ctx context.Context, userID int64) ([]domain.SubscriptionReminder, error) {
	if userID <= 0 {
		return nil, domain.ErrValidation
	}
	reminders, err := s.repo.ListSubscriptionReminders(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("найти напоминания о подписках: %w", err)
	}
	return reminders, nil
}

func (s *Service) Delete(ctx context.Context, userID, id, version int64) error {
	if userID <= 0 || id <= 0 || version <= 0 {
		return domain.ErrValidation
	}
	deleted, err := s.repo.DeleteSubscriptionReminder(ctx, userID, id, version)
	if err != nil {
		return fmt.Errorf("удалить напоминание о подписке: %w", err)
	}
	if !deleted {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Service) SendReminders(ctx context.Context, notifier Notifier) error {
	reminders, err := s.repo.DueSubscriptionReminders(ctx, s.now())
	if err != nil {
		return fmt.Errorf("найти получателей напоминаний о подписках: %w", err)
	}
	var failed error
	for _, reminder := range reminders {
		if ctx.Err() != nil {
			return errors.Join(failed, ctx.Err())
		}
		now := s.now()
		leaseUntil := now.Add(time.Minute)
		claimed, err := s.repo.ClaimSubscriptionReminder(ctx, reminder.UserID, reminder.ID, reminder.Version, now, leaseUntil)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("взять напоминание о подписке в работу: %w", err))
			continue
		}
		if !claimed {
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err = notifier.NotifySubscriptionReminder(sendCtx, reminder)
		cancel()
		done := err == nil || errors.Is(err, domain.ErrUnreachable)
		if !done {
			failed = errors.Join(failed, fmt.Errorf("отправить напоминание о подписке: %w", err))
		}
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err = s.repo.FinishSubscriptionReminder(finishCtx, reminder.UserID, reminder.ID, leaseUntil, done)
		cancel()
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("сохранить результат отправки напоминания о подписке: %w", err))
		}
	}
	return failed
}
