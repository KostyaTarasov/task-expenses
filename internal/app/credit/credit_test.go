package credit

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type recordingNotifier struct {
	payments []domain.CreditPayment
	fail     error
	batches  int
}

func (n *recordingNotifier) NotifyCreditReminders(_ context.Context, _ int64, payments []domain.CreditPayment) error {
	n.batches++
	if n.fail != nil {
		return n.fail
	}
	n.payments = append(n.payments, payments...)
	return nil
}

func TestSameDayPaymentsAreGroupedPerUser(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	if err := repo.SetNotificationZone(ctx, 8, "UTC"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetNotificationZone(ctx, 7, "UTC"); err != nil {
		t.Fatal(err)
	}
	notifier := &recordingNotifier{}
	s := New(repo, time.UTC).WithNotifier(notifier)
	s.now = func() time.Time { return time.Date(2027, 2, 28, 10, 0, 0, 0, time.UTC) }
	for _, userID := range []int64{7, 7, 8} {
		if _, err := s.Create(ctx, domain.CreateCredit{UserID: userID, Name: "Кредит", Amount: 10000, DueDay: 31}); err != nil {
			t.Fatal(err)
		}
	}
	if sent, err := s.SendReminders(ctx); err != nil || sent != 3 || notifier.batches != 2 {
		t.Fatalf("sent=%d batches=%d err=%v", sent, notifier.batches, err)
	}
}

func TestPaymentReminderAndConfirmationAreIdempotent(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	notifier := &recordingNotifier{}
	s := New(repo, time.UTC).WithNotifier(notifier)
	now := time.Date(2027, time.February, 28, 9, 59, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	credit, err := s.Create(ctx, domain.CreateCredit{UserID: 7, Name: "Ипотека", Amount: 3500000, DueDay: 31})
	if err != nil {
		t.Fatal(err)
	}
	if sent, err := s.SendReminders(ctx); err != nil || sent != 0 || len(notifier.payments) != 0 {
		t.Fatalf("early reminder sent=%d payments=%d err=%v", sent, len(notifier.payments), err)
	}
	now = now.Add(time.Minute)
	if sent, err := s.SendReminders(ctx); err != nil || sent != 0 || len(notifier.payments) != 0 {
		t.Fatalf("opted out: sent=%d payments=%d err=%v", sent, len(notifier.payments), err)
	}
	if err := repo.SetNotificationZone(ctx, 7, "UTC"); err != nil {
		t.Fatal(err)
	}
	if sent, err := s.SendReminders(ctx); err != nil || sent != 1 || len(notifier.payments) != 1 {
		t.Fatalf("first reminder sent=%d payments=%d err=%v", sent, len(notifier.payments), err)
	}
	if got := notifier.payments[0].DueAt.Format(domain.DateLayout); got != "2027-02-28" {
		t.Fatalf("due date = %s; want month end", got)
	}
	if sent, err := s.SendReminders(ctx); err != nil || sent != 0 || len(notifier.payments) != 1 {
		t.Fatalf("duplicate reminder sent=%d payments=%d err=%v", sent, len(notifier.payments), err)
	}
	if _, err := s.Update(ctx, credit.ID, 7, domain.UpdateCredit{Amount: moneyPtr(4000000)}); err != nil {
		t.Fatal(err)
	}
	paymentID := notifier.payments[0].ID
	if _, _, err := s.ConfirmPayment(ctx, paymentID, 8); !errors.Is(err, domain.ErrCreditPaymentNotFound) {
		t.Fatalf("other user confirmed payment: %v", err)
	}
	first, expense, err := s.ConfirmPayment(ctx, paymentID, 7)
	if err != nil {
		t.Fatal(err)
	}
	second, duplicateExpense, err := s.ConfirmPayment(ctx, paymentID, 7)
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != domain.CreditPaymentPaid || second.ExpenseID == nil || *second.ExpenseID != expense.ID || duplicateExpense.ID != expense.ID {
		t.Fatalf("confirmation not idempotent: first=%+v second=%+v expenses=%+v/%+v", first, second, expense, duplicateExpense)
	}
	if expense.UserID != 7 || expense.Amount != credit.Amount || expense.Category != domain.CreditCategory ||
		expense.SpentAt.Format(domain.DateLayout) != "2027-02-28" || expense.Comment != "Платёж по кредиту: Ипотека" {
		t.Fatalf("expense = %+v", expense)
	}
	list, err := repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &credit.UserID})
	if err != nil || list.TotalCount != 1 {
		t.Fatalf("expenses = %+v err=%v", list, err)
	}
}

func TestReminderRetriesAreBoundedAndDelayed(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	if err := repo.SetNotificationZone(ctx, 9, "UTC"); err != nil {
		t.Fatal(err)
	}
	notifier := &recordingNotifier{fail: errors.New("Telegram is unavailable")}
	s := New(repo, time.UTC).WithNotifier(notifier)
	now := time.Date(2026, time.April, 30, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if _, err := s.Create(ctx, domain.CreateCredit{UserID: 9, Name: "Автокредит", Amount: 1200000, DueDay: 31}); err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			now = now.Add(reminderRetry(attempt - 1))
		}
		if sent, err := s.SendReminders(ctx); sent != 0 || err == nil {
			t.Fatalf("attempt %d: sent=%d err=%v", attempt, sent, err)
		}
	}
	now = now.Add(time.Hour)
	if sent, err := s.SendReminders(ctx); sent != 0 || err != nil {
		t.Fatalf("attempts exceeded limit: sent=%d err=%v", sent, err)
	}
}

func TestConfirmListedPaymentWithoutNotifications(t *testing.T) {
	ctx := t.Context()
	repo := memory.New()
	notifier := &recordingNotifier{}
	location := time.FixedZone("GMT+4", 4*60*60)
	s := New(repo, location).WithNotifier(notifier)
	now := time.Date(2027, time.February, 27, 19, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	for _, userID := range []int64{7, 8} {
		if _, err := s.Create(ctx, domain.CreateCredit{UserID: userID, Name: "Кредит", Amount: 10000, DueDay: 31}); err != nil {
			t.Fatal(err)
		}
	}
	if payments, err := s.PaymentsToConfirm(ctx, 7); err != nil || len(payments) != 0 {
		t.Fatalf("before due date: payments=%+v err=%v", payments, err)
	}
	now = now.Add(time.Hour)
	payments, err := s.PaymentsToConfirm(ctx, 7)
	if err != nil || len(payments) != 1 || payments[0].DueAt.String() != "2027-02-28" {
		t.Fatalf("on the due date: payments=%+v err=%v", payments, err)
	}
	payment := payments[0]
	if done, err := repo.CreditRemindersDone(ctx); err != nil || !done.IsZero() {
		t.Fatalf("opening credits moved reminder state: day=%v err=%v", done, err)
	}
	if _, _, err := s.ConfirmListedPayment(ctx, payment.ID, 8); !errors.Is(err, domain.ErrCreditPaymentNotFound) {
		t.Fatalf("foreign confirmation: %v", err)
	}
	if _, _, err := s.ConfirmPayment(ctx, payment.ID, 7); !errors.Is(err, domain.ErrCreditPaymentNotFound) {
		t.Fatalf("unsent reminder confirmed outside the list: %v", err)
	}
	amount := domain.Money(20000)
	if _, err := s.Update(ctx, payment.CreditID, 7, domain.UpdateCredit{Active: new(bool), Amount: &amount}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ConfirmListedPayment(ctx, payment.ID, 7); !errors.Is(err, domain.ErrCreditPaymentNotFound) {
		t.Fatalf("paused credit confirmed: %v", err)
	}
	active := true
	if _, err := s.Update(ctx, payment.CreditID, 7, domain.UpdateCredit{Active: &active}); err != nil {
		t.Fatal(err)
	}
	later, err := s.PaymentsToConfirm(ctx, 7)
	if err != nil || len(later) != 1 || later[0].ID != payment.ID || later[0].Amount != payment.Amount {
		t.Fatalf("existing payment lost its amount: payments=%+v err=%v", later, err)
	}
	_, expense, err := s.ConfirmListedPayment(ctx, payment.ID, 7)
	if err != nil || expense.Amount != 10000 || expense.SpentAt.String() != "2027-02-28" {
		t.Fatalf("confirmation: expense=%+v err=%v", expense, err)
	}
	_, duplicate, err := s.ConfirmListedPayment(ctx, payment.ID, 7)
	if err != nil || duplicate.ID != expense.ID {
		t.Fatalf("repeated confirmation: expense=%+v err=%v", duplicate, err)
	}
	if payments, err := s.PaymentsToConfirm(ctx, 7); err != nil || len(payments) != 0 {
		t.Fatalf("paid payment still listed: payments=%+v err=%v", payments, err)
	}
	now = now.Add(12 * time.Hour)
	if sent, err := s.SendReminders(ctx); err != nil || sent != 0 || len(notifier.payments) != 0 {
		t.Fatalf("manual confirmation enabled reminders: sent=%d err=%v", sent, err)
	}
}

func TestCreditValidationAndIsolation(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	for _, in := range []domain.CreateCredit{
		{UserID: 1, Name: " ", Amount: 100, DueDay: 1},
		{UserID: 1, Name: "Loan", Amount: 0, DueDay: 1},
		{UserID: 1, Name: "Loan", Amount: 100, DueDay: 32},
	} {
		if _, err := s.Create(ctx, in); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("invalid credit %+v: %v", in, err)
		}
	}
	credit, err := s.Create(ctx, domain.CreateCredit{UserID: 1, Name: "  Авто   кредит ", Amount: 100, DueDay: 12})
	if err != nil || credit.Name != "Авто кредит" {
		t.Fatalf("credit=%+v err=%v", credit, err)
	}
	if _, err := s.Update(ctx, credit.ID, 2, domain.UpdateCredit{Active: boolPtr(false)}); !errors.Is(err, domain.ErrCreditNotFound) {
		t.Fatalf("other user updated credit: %v", err)
	}
}

func boolPtr(value bool) *bool { return &value }

func moneyPtr(value domain.Money) *domain.Money { return &value }

func TestDeleteRemovesScheduleButKeepsPaidExpenses(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	if err := repo.SetNotificationZone(ctx, 7, "UTC"); err != nil {
		t.Fatal(err)
	}
	notifier := &recordingNotifier{}
	s := New(repo, time.UTC).WithNotifier(notifier)
	s.now = func() time.Time { return time.Date(2027, time.February, 15, 10, 0, 0, 0, time.UTC) }
	paid, err := s.Create(ctx, domain.CreateCredit{UserID: 7, Name: "Телевизор", Amount: 1000, DueDay: 15})
	if err != nil {
		t.Fatal(err)
	}
	unpaid, err := s.Create(ctx, domain.CreateCredit{UserID: 7, Name: "Ипотека", Amount: 3500000, DueDay: 15})
	if err != nil {
		t.Fatal(err)
	}
	if sent, err := s.SendReminders(ctx); err != nil || sent != 2 {
		t.Fatalf("sent=%d err=%v", sent, err)
	}
	reminders := map[int64]int64{}
	for _, payment := range notifier.payments {
		reminders[payment.CreditID] = payment.ID
	}
	if _, _, err := s.ConfirmPayment(ctx, reminders[paid.ID], 7); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(ctx, paid.ID, 8); !errors.Is(err, domain.ErrCreditNotFound) {
		t.Fatalf("other user deleted credit: %v", err)
	}
	for _, id := range []int64{paid.ID, unpaid.ID} {
		if _, err := s.Delete(ctx, id, 7); err != nil {
			t.Fatal(err)
		}
	}
	if credits, err := s.List(ctx, 7, true); err != nil || len(credits) != 0 {
		t.Fatalf("credits=%+v err=%v", credits, err)
	}
	if _, _, err := s.ConfirmPayment(ctx, reminders[unpaid.ID], 7); !errors.Is(err, domain.ErrCreditPaymentNotFound) {
		t.Fatalf("old reminder of deleted credit confirmed: %v", err)
	}
	userID := int64(7)
	if list, err := repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID}); err != nil || list.TotalCount != 1 {
		t.Fatalf("paid expense lost: %+v err=%v", list, err)
	}
	if _, err := s.Delete(ctx, paid.ID, 7); !errors.Is(err, domain.ErrCreditNotFound) {
		t.Fatalf("second delete err = %v", err)
	}
}

func TestMissedReminderIsSentAfterDowntime(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	if err := repo.SetNotificationZone(ctx, 7, "UTC"); err != nil {
		t.Fatal(err)
	}
	notifier := &recordingNotifier{}
	s := New(repo, time.UTC).WithNotifier(notifier)
	at := func(day int) {
		s.now = func() time.Time { return time.Date(2027, time.March, day, 10, 0, 0, 0, time.UTC) }
	}
	at(9)
	if _, err := s.SendReminders(ctx); err != nil {
		t.Fatal(err)
	}
	for _, due := range []int{10, 15} {
		if _, err := s.Create(ctx, domain.CreateCredit{UserID: 7, Name: fmt.Sprintf("Кредит %d", due), Amount: 1000, DueDay: due}); err != nil {
			t.Fatal(err)
		}
	}
	// Бот не работал с 10-го по 15-е: платёж 15-го ещё в окне досылки, 10-го — уже нет.
	at(16)
	if sent, err := s.SendReminders(ctx); err != nil || sent != 1 || notifier.payments[0].DueAt.Day() != 15 {
		t.Fatalf("sent=%d payments=%+v err=%v", sent, notifier.payments, err)
	}
	if sent, err := s.SendReminders(ctx); err != nil || sent != 0 {
		t.Fatalf("repeated catch-up sent=%d err=%v", sent, err)
	}
}

func TestCreditAddedAfterDueDayDoesNotRemindBackdated(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	if err := repo.SetNotificationZone(ctx, 7, "UTC"); err != nil {
		t.Fatal(err)
	}
	notifier := &recordingNotifier{}
	s := New(repo, time.UTC).WithNotifier(notifier)
	at := func(day int) {
		s.now = func() time.Time { return time.Date(2027, time.March, day, 10, 0, 0, 0, time.UTC) }
	}
	at(15)
	if _, err := s.SendReminders(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, domain.CreateCredit{UserID: 7, Name: "Ипотека", Amount: 1000, DueDay: 15}); err != nil {
		t.Fatal(err)
	}
	at(16)
	if sent, err := s.SendReminders(ctx); err != nil || sent != 0 {
		t.Fatalf("backdated reminder sent=%d err=%v", sent, err)
	}
	if _, err := s.Create(ctx, domain.CreateCredit{UserID: 7, Name: "Телевизор", Amount: 1000, DueDay: 16}); err != nil {
		t.Fatal(err)
	}
	if sent, err := s.SendReminders(ctx); err != nil || sent != 1 || notifier.payments[0].CreditName != "Телевизор" {
		t.Fatalf("credit added on its due day: sent=%d payments=%+v err=%v", sent, notifier.payments, err)
	}
}
