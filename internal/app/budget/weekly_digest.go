package budget

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const weeklyDigestHour = 18

type WeeklyDigestStore interface {
	NotificationsEnabled(ctx context.Context, userID int64) (bool, error)
	NotificationZone(ctx context.Context, userID int64) (string, error)
	RememberNotificationZone(ctx context.Context, userID int64, zone string) error
	SetNotificationZone(ctx context.Context, userID int64, zone string) error
	WeeklyDigestRecipients(ctx context.Context, day time.Time) ([]int64, error)
	MarkWeeklyDigestSent(ctx context.Context, userID int64, day time.Time) error
	EntryReminderRecipients(ctx context.Context) ([]domain.EntryReminderRecipient, error)
	ClaimEntryReminder(ctx context.Context, userID int64, zone string, day, from, to time.Time) (bool, error)
	ReleaseEntryReminder(ctx context.Context, userID int64, day, previousDay time.Time) error
}

type WeeklyDigestNotifier interface {
	NotifyWeeklyDigest(ctx context.Context, digest domain.WeeklyDigest) error
	NotifyEntryReminder(ctx context.Context, userID int64) error
}

type WeeklyDigestReceiptSource interface {
	ListCollaborations(ctx context.Context, userID int64) ([]domain.ReceiptCollaborationView, error)
}

type WeeklyDigestCreditSource interface {
	List(ctx context.Context, userID int64, includeInactive bool) ([]domain.Credit, error)
}

func (s *Service) WithWeeklyDigest(store WeeklyDigestStore, notifier WeeklyDigestNotifier, receipts WeeklyDigestReceiptSource, credits WeeklyDigestCreditSource) *Service {
	s.digestStore = store
	s.digestNotifier = notifier
	s.digestReceipts = receipts
	s.digestCredits = credits
	return s
}

func (s *Service) NotificationsEnabled(ctx context.Context, userID int64) (bool, error) {
	if userID <= 0 {
		return false, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if s.digestStore == nil {
		return false, nil
	}
	return s.digestStore.NotificationsEnabled(ctx, userID)
}

func (s *Service) NotificationZone(ctx context.Context, userID int64) (string, error) {
	if userID <= 0 {
		return "", fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if s.digestStore == nil {
		return "", nil
	}
	return s.digestStore.NotificationZone(ctx, userID)
}

func (s *Service) EffectiveNotificationZone(ctx context.Context, userID int64) (string, error) {
	zone, err := s.NotificationZone(ctx, userID)
	if err != nil {
		return "", err
	}
	if zone != "" {
		return zone, nil
	}
	if s.location != nil && s.location != time.Local && s.location.String() != "" {
		return s.location.String(), nil
	}
	return "UTC", nil
}

func (s *Service) RememberNotificationZone(ctx context.Context, userID int64, zone string) error {
	if userID <= 0 {
		return fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if s.digestStore == nil {
		return nil
	}
	canonical, _, err := domain.ParseTimeZone(zone)
	if err != nil {
		return err
	}
	if err := s.digestStore.RememberNotificationZone(ctx, userID, canonical); err != nil {
		return fmt.Errorf("запомнить часовой пояс уведомлений: %w", err)
	}
	return nil
}

func (s *Service) SetNotificationZone(ctx context.Context, userID int64, zone string) error {
	if userID <= 0 {
		return fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if s.digestStore == nil {
		return fmt.Errorf("%w: еженедельная сводка не настроена", domain.ErrValidation)
	}
	if zone != "" {
		canonical, _, err := domain.ParseTimeZone(zone)
		if err != nil {
			return err
		}
		zone = canonical
	}
	if err := s.digestStore.SetNotificationZone(ctx, userID, zone); err != nil {
		return fmt.Errorf("сохранить настройки уведомлений: %w", err)
	}
	return nil
}

func (s *Service) WeeklyDigest(ctx context.Context, userID int64) (domain.WeeklyDigest, bool, error) {
	if userID <= 0 {
		return domain.WeeklyDigest{}, false, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	enabled, err := s.NotificationsEnabled(ctx, userID)
	if err != nil {
		return domain.WeeklyDigest{}, false, err
	}
	zone, err := s.NotificationZone(ctx, userID)
	if err != nil {
		return domain.WeeklyDigest{}, false, err
	}
	to := s.today()
	from := to.AddDate(0, 0, -6)
	base := domain.WeeklyDigest{
		UserID:  userID,
		From:    domain.Date{Time: from},
		To:      domain.Date{Time: to},
		Enabled: enabled,
		Zone:    zone,
	}
	if s.repo == nil {
		return base, false, nil
	}
	current, err := s.repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID, From: &from, To: &to, Limit: 500})
	if err != nil {
		return domain.WeeklyDigest{}, false, err
	}
	byCategory := make(map[domain.Category]domain.Money)
	for _, e := range current.Items {
		if !ownSpending(e, userID) {
			continue
		}
		base.Spent += e.Amount
		base.ExpenseCount++
		byCategory[e.Category] += e.Amount
	}
	if base.ExpenseCount == 0 || base.Spent <= 0 {
		return base, false, nil
	}
	base.DailyAverage = base.Spent / 7
	base.Categories = make([]domain.CategoryAmount, 0, len(byCategory))
	for cat, amount := range byCategory {
		base.Categories = append(base.Categories, domain.CategoryAmount{Category: string(cat), Amount: amount})
	}
	slices.SortFunc(base.Categories, func(a, b domain.CategoryAmount) int {
		if c := cmp.Compare(b.Amount, a.Amount); c != 0 {
			return c
		}
		return cmp.Compare(a.Category, b.Category)
	})
	if len(base.Categories) > 0 {
		base.TopCategory = domain.Category(base.Categories[0].Category)
		base.TopAmount = base.Categories[0].Amount
	}
	prevTo := from.AddDate(0, 0, -1)
	prevFrom := prevTo.AddDate(0, 0, -6)
	if prev, err := s.repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID, From: &prevFrom, To: &prevTo, Limit: 500}); err == nil {
		for _, e := range prev.Items {
			if ownSpending(e, userID) {
				base.PrevWeekSpent += e.Amount
			}
		}
	}
	monthStart := time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, s.location)
	subCat := domain.Subscriptions
	if subs, err := s.repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID, Category: &subCat, From: &monthStart, To: &to, Limit: 500}); err == nil {
		for _, e := range subs.Items {
			if e.UserID == userID && e.Amount.Valid() {
				base.SubscriptionsSpent += e.Amount
				base.SubscriptionsCount++
			}
		}
	}
	base.ActionKind, base.ActionReceiptID, base.ActionText = s.weeklyDigestAction(ctx, userID, to)
	return base, true, nil
}

func ownSpending(e domain.Expense, userID int64) bool {
	return e.UserID == userID && e.Amount.Valid() && e.Category.Valid() && e.Category != domain.TransferFees && e.Category != domain.BalanceCorrection
}

func (s *Service) weeklyDigestAction(ctx context.Context, userID int64, today time.Time) (string, string, string) {
	if s.digestReceipts != nil {
		if views, err := s.digestReceipts.ListCollaborations(ctx, userID); err == nil {
			var fallback *domain.ReceiptCollaborationView
			for i := range views {
				v := &views[i]
				if v.State != domain.ReceiptStateCollecting && v.State != domain.ReceiptStateReview {
					continue
				}
				if !v.Owner && v.SelfSlot >= 0 && v.SelfSlot < len(v.Participants) && v.Participants[v.SelfSlot].Status != domain.ReceiptParticipantSubmitted {
					short := v.ReceiptID
					if len(short) > 6 {
						short = short[len(short)-6:]
					}
					return "receipt", v.ReceiptID, fmt.Sprintf("Открыт общий чек №%s — отметь свои позиции.", short)
				}
				if fallback == nil {
					fallback = v
				}
			}
			if fallback != nil {
				short := fallback.ReceiptID
				if len(short) > 6 {
					short = short[len(short)-6:]
				}
				return "receipt", fallback.ReceiptID, fmt.Sprintf("Открыт общий чек №%s — можно проверить состояние расчёта.", short)
			}
		}
	}
	if s.digestCredits != nil {
		if credits, err := s.digestCredits.List(ctx, userID, false); err == nil {
			var best *domain.Credit
			var bestDue time.Time
			for i := range credits {
				c := &credits[i]
				if !c.Active || c.UserID != userID || !c.Amount.Valid() || c.DueDay < 1 || c.DueDay > 31 {
					continue
				}
				due := nextCreditDueDate(today, c.DueDay, s.location)
				if best == nil || due.Before(bestDue) {
					best = c
					bestDue = due
				}
			}
			if best != nil {
				daysUntil := int(bestDue.Sub(today) / (24 * time.Hour))
				switch {
				case daysUntil == 0:
					return "credit", "", fmt.Sprintf("Сегодня платёж по кредиту «%s» — %s ₽.", best.Name, best.Amount)
				case daysUntil > 0 && daysUntil <= 3:
					return "credit", "", fmt.Sprintf("Скоро платёж по кредиту «%s» — %s ₽ (%s, через %d дн.).", best.Name, best.Amount, bestDue.Format("02.01"), daysUntil)
				default:
					return "credit", "", fmt.Sprintf("Ближайший платёж по кредиту «%s» — %s ₽ (до %s).", best.Name, best.Amount, bestDue.Format("02.01"))
				}
			}
		}
	}
	return "", "", ""
}

func nextCreditDueDate(today time.Time, dueDay int, loc *time.Location) time.Time {
	year, month, _ := today.Date()
	candidate := clampedMonthDay(year, month, dueDay, loc)
	if candidate.Before(today) {
		nextMonth := time.Date(year, month+1, 1, 0, 0, 0, 0, loc)
		candidate = clampedMonthDay(nextMonth.Year(), nextMonth.Month(), dueDay, loc)
	}
	return candidate
}

func clampedMonthDay(year int, month time.Month, dueDay int, loc *time.Location) time.Time {
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
	day := min(dueDay, lastDay)
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

func (s *Service) SendWeeklyDigests(ctx context.Context) (int, error) {
	if s.digestStore == nil || s.digestNotifier == nil {
		return 0, nil
	}
	now := s.now().In(s.location)
	if now.Weekday() != time.Sunday || now.Hour() < weeklyDigestHour {
		return 0, nil
	}
	today := s.today()
	recipients, err := s.digestStore.WeeklyDigestRecipients(ctx, today)
	if err != nil {
		return 0, err
	}
	sent := 0
	var failed error
	for _, userID := range recipients {
		digest, ok, err := s.WeeklyDigest(ctx, userID)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		if !ok || !digest.Enabled {
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = s.digestNotifier.NotifyWeeklyDigest(sendCtx, digest)
		cancel()
		if err != nil && !errors.Is(err, domain.ErrUnreachable) {
			failed = errors.Join(failed, err)
			continue
		}
		if markErr := s.digestStore.MarkWeeklyDigestSent(ctx, userID, today); markErr != nil {
			return sent, errors.Join(failed, markErr)
		}
		if err == nil {
			sent++
		}
	}
	return sent, failed
}
