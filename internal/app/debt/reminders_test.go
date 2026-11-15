package debt

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func remindersFixture(t *testing.T) (*Service, *recordingNotifier) {
	t.Helper()
	ctx := context.Background()
	s, notifier := linkedService(t)
	lent := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	day := func(d int) *time.Time {
		date := time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC)
		return &date
	}
	var debts []domain.Debt
	for _, due := range []int{15, 14, 12, 7} {
		d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Петя", Amount: domain.Money(100000 + due), LentAt: lent, DueAt: day(due)})
		if err != nil {
			t.Fatal(err)
		}
		debts = append(debts, d)
	}
	repaid, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Тамара", Amount: 5000, LentAt: lent, DueAt: day(15)})
	if err != nil {
		t.Fatal(err)
	}
	share(t, s, stranger, append(debts, repaid)...)
	notifier.unreachable[stranger] = true
	// Неотправленный долг не напоминает о себе.
	if _, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Оля", Amount: 7000, LentAt: lent, DueAt: day(15)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: repaid.ID}); err != nil {
		t.Fatal(err)
	}
	shared := confirmedDebt(t, s)
	if _, err := s.Update(ctx, shared.ID, borrower, domain.UpdateDebt{DueAt: day(15)}); err != nil {
		t.Fatal(err)
	}
	for _, user := range []int64{lender, borrower, stranger} {
		if err := s.repo.(*memory.Repository).SetNotificationZone(ctx, user, "UTC"); err != nil {
			t.Fatal(err)
		}
	}
	notifier.sent = nil
	return s, notifier
}

func at(s *Service, day, hour int) {
	s.now = func() time.Time { return time.Date(2026, 11, day, hour, 0, 0, 0, time.UTC) }
}

func received(n *recordingNotifier) map[int64][][]domain.DebtEventKind {
	got := map[int64][][]domain.DebtEventKind{}
	for _, d := range n.digests {
		var kinds []domain.DebtEventKind
		for _, e := range d.events {
			kinds = append(kinds, e.Kind)
		}
		got[d.to] = append(got[d.to], kinds)
	}
	return got
}

func TestRemindersComeAsOneDigestPerUserPerDay(t *testing.T) {
	ctx := context.Background()
	s, notifier := remindersFixture(t)
	at(s, 15, 9)
	if sent, err := s.SendReminders(ctx); err != nil || sent != 0 || len(notifier.digests) != 0 {
		t.Fatalf("before 10:00 sent = %d, err = %v", sent, err)
	}
	at(s, 15, 10)
	sent, err := s.SendReminders(ctx)
	if err != nil || sent != 2 {
		t.Fatalf("sent = %d, err = %v", sent, err)
	}
	got := received(notifier)
	if len(got[lender]) != 1 || len(got[lender][0]) != 4 || len(got[borrower]) != 1 || len(got[borrower][0]) != 1 || got[borrower][0][0] != domain.DebtDue {
		t.Fatalf("digests = %v", got)
	}
	due, overdue := 0, 0
	for _, kind := range got[lender][0] {
		if kind == domain.DebtDue {
			due++
		} else {
			overdue++
		}
	}
	if due != 2 || overdue != 2 || notifier.digests[1].events[0].Debt.Direction != domain.IOwe {
		t.Fatalf("lender digest = %v", got[lender])
	}
	if sent, err := s.SendReminders(ctx); err != nil || sent != 0 || len(notifier.digests) != 2 {
		t.Fatalf("second run same day sent = %d, err = %v", sent, err)
	}
	at(s, 16, 10)
	notifier.digests = nil
	if sent, err := s.SendReminders(ctx); err != nil || sent != 2 {
		t.Fatalf("day after due sent = %d, err = %v", sent, err)
	}
	at(s, 22, 10)
	notifier.digests = nil
	if sent, err := s.SendReminders(ctx); err != nil || sent != 1 || len(received(notifier)[lender][0]) != 2 {
		t.Fatalf("week later sent = %d, err = %v, digests = %v", sent, err, received(notifier))
	}
}

func TestDebtReminderUsesEachPartysPreference(t *testing.T) {
	ctx := t.Context()
	s, notifier := remindersFixture(t)
	repo := s.repo.(*memory.Repository)
	at(s, 15, 10)
	if err := repo.SetNotificationZone(ctx, borrower, ""); err != nil {
		t.Fatal(err)
	}
	if sent, err := s.SendReminders(ctx); err != nil || sent != 1 || len(received(notifier)[borrower]) != 0 {
		t.Fatalf("before opt-in: sent = %d, recipients = %v, err = %v", sent, received(notifier), err)
	}
	if err := repo.SetNotificationZone(ctx, borrower, "UTC"); err != nil {
		t.Fatal(err)
	}
	if sent, err := s.SendReminders(ctx); err != nil || sent != 1 || len(received(notifier)[borrower]) != 1 {
		t.Fatalf("after opt-in: sent = %d, recipients = %v, err = %v", sent, received(notifier), err)
	}
}

func TestFailedDeliveryIsRetriedOnlyForThoseWhoMissedIt(t *testing.T) {
	ctx := context.Background()
	s, notifier := remindersFixture(t)
	at(s, 16, 10)
	notifier.fail[borrower] = true
	sent, err := s.SendReminders(ctx)
	if err == nil || sent != 1 || len(received(notifier)[lender]) != 1 {
		t.Fatalf("partial failure sent = %d, err = %v", sent, err)
	}
	notifier.fail[borrower] = false
	if sent, err := s.SendReminders(ctx); err != nil || sent != 1 {
		t.Fatalf("retry sent = %d, err = %v", sent, err)
	}
	got := received(notifier)
	if len(got[lender]) != 1 || len(got[borrower]) != 1 {
		t.Fatalf("after retry digests = %v", got)
	}
}

func TestBlockedUserIsNotRetried(t *testing.T) {
	ctx := context.Background()
	s, notifier := remindersFixture(t)
	at(s, 15, 10)
	notifier.unreachable[lender] = true
	if sent, err := s.SendReminders(ctx); err != nil || sent != 1 {
		t.Fatalf("sent = %d, err = %v", sent, err)
	}
	notifier.unreachable[lender] = false
	if sent, err := s.SendReminders(ctx); err != nil || sent != 0 || len(received(notifier)[lender]) != 0 {
		t.Fatalf("blocked user retried: sent = %d, err = %v", sent, err)
	}
}

func TestLongOutageEndsWithSingleDigest(t *testing.T) {
	ctx := context.Background()
	s, notifier := remindersFixture(t)
	notifier.fail[lender], notifier.fail[borrower] = true, true
	for _, day := range []int{15, 16} {
		for _, hour := range []int{10, 11, 13, 17} {
			at(s, day, hour)
			if _, err := s.SendReminders(ctx); err == nil {
				t.Fatalf("day %d %d:00: outage not reported", day, hour)
			}
		}
	}
	notifier.fail[lender], notifier.fail[borrower] = false, false
	at(s, 17, 18)
	if sent, err := s.SendReminders(ctx); err != nil || sent != 0 {
		t.Fatalf("nothing is due on the 17th: sent = %d, err = %v", sent, err)
	}
	at(s, 22, 10)
	if sent, err := s.SendReminders(ctx); err != nil || sent != 1 {
		t.Fatalf("sent = %d, err = %v", sent, err)
	}
	if _, err := s.SendReminders(ctx); err != nil {
		t.Fatal(err)
	}
	if got := received(notifier); len(got[lender]) != 1 || len(got[borrower]) != 0 {
		t.Fatalf("after outage digests = %v", got)
	}
}

func TestNextReminderIsTenOClockLocalTime(t *testing.T) {
	moscow, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := linkedService(t)
	s.location = moscow
	for now, want := range map[time.Time]time.Time{
		time.Date(2026, 11, 15, 9, 30, 0, 0, moscow):   time.Date(2026, 11, 15, 10, 0, 0, 0, moscow),
		time.Date(2026, 11, 15, 10, 0, 0, 0, moscow):   time.Date(2026, 11, 16, 10, 0, 0, 0, moscow),
		time.Date(2026, 11, 15, 23, 59, 0, 0, moscow):  time.Date(2026, 11, 16, 10, 0, 0, 0, moscow),
		time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC): time.Date(2027, 1, 1, 10, 0, 0, 0, moscow),
	} {
		s.now = func() time.Time { return now }
		if got := s.NextReminder(); !got.Equal(want) {
			t.Fatalf("now %v: next = %v, want %v", now, got, want)
		}
	}
}
