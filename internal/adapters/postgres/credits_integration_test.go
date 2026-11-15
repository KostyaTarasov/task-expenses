//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// keepCreditRemindersDone возвращает отметку обработанных дней после теста: тесты сдвигают её в будущее,
// а так в этой базе отключилась бы досылка пропущенных напоминаний.
func keepCreditRemindersDone(t *testing.T, store *Store) func() {
	t.Helper()
	ctx := context.Background()
	before, err := store.CreditRemindersDone(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return func() {
		if _, err := store.pool.Exec(ctx, `UPDATE credit_reminder_state SET last_day=$1::date`, before); err != nil {
			t.Error(err)
		}
	}
}

func TestPostgresCreditPaymentIsScopedAndIdempotent(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	userID := time.Now().UnixNano()
	if err := store.UpsertUser(ctx, userID, "credit integration"); err != nil {
		t.Fatal(err)
	}
	defer keepCreditRemindersDone(t, store)()
	credit, err := store.CreateCredit(ctx, domain.CreateCredit{UserID: userID, Name: "Ипотека", Amount: 3000000, DueDay: 31})
	if err != nil {
		t.Fatal(err)
	}
	if credit.ID <= 0 {
		t.Fatalf("invalid credit ID: %d", credit.ID)
	}
	today := time.Date(2027, time.February, 28, 0, 0, 0, 0, time.UTC)
	now := today.Add(10 * time.Hour)
	if err := store.EnsureDueCreditPayments(ctx, []time.Time{today}, now); err != nil {
		t.Fatal(err)
	}
	if payments, err := store.ClaimDueCreditPayments(ctx, today, today, now, 10); err != nil || len(payments) != 0 {
		t.Fatalf("opted out: payments=%+v err=%v", payments, err)
	}
	if err := store.SetNotificationZone(ctx, userID, "UTC"); err != nil {
		t.Fatal(err)
	}
	payments, err := store.ClaimDueCreditPayments(ctx, today, today, now, 10)
	if err != nil || len(payments) != 1 || payments[0].DueAt.Format(domain.DateLayout) != "2027-02-28" {
		t.Fatalf("payments=%+v err=%v", payments, err)
	}
	payment := payments[0]
	checkNextDue := func(want string) {
		t.Helper()
		credits, err := store.ListCredits(ctx, userID, true)
		if err != nil || len(credits) != 1 {
			t.Fatalf("credits=%+v err=%v", credits, err)
		}
		if got := credits[0].NextDueAt(today).Format(domain.DateLayout); got != want {
			t.Fatalf("next due date = %s, want %s", got, want)
		}
	}
	checkNextDue("2027-02-28")
	if _, _, err := store.ConfirmCreditPayment(ctx, payment.ID, userID+1, nil); !errors.Is(err, domain.ErrCreditPaymentNotFound) {
		t.Fatalf("other user confirmed payment: %v", err)
	}
	if err := store.MarkCreditPaymentSent(ctx, payment.ID, userID); err != nil {
		t.Fatal(err)
	}
	first, expense, err := store.ConfirmCreditPayment(ctx, payment.ID, userID, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkNextDue("2027-03-31")
	dueDay := 15
	updated, err := store.UpdateCredit(ctx, credit.ID, userID, domain.UpdateCredit{DueDay: &dueDay})
	if err != nil || !updated.LastPaidPeriod.Equal(payment.Period.Time) {
		t.Fatalf("updated credit must retain its paid period: %+v, %v", updated, err)
	}
	second, duplicate, err := store.ConfirmCreditPayment(ctx, payment.ID, userID, nil)
	if err != nil || first.Status != domain.CreditPaymentPaid || second.ExpenseID == nil ||
		*second.ExpenseID != expense.ID || duplicate.ID != expense.ID {
		t.Fatalf("first=%+v second=%+v expenses=%+v/%+v err=%v", first, second, expense, duplicate, err)
	}
	var count int
	if err := store.pool.QueryRow(ctx, `SELECT count(*) FROM expenses WHERE user_id=$1 AND category=$2 AND spent_at=$3`,
		userID, domain.CreditCategory, today).Scan(&count); err != nil || count != 1 {
		t.Fatalf("credit expenses=%d err=%v", count, err)
	}
	if _, err := store.DeleteCredit(ctx, credit.ID, userID+1); !errors.Is(err, domain.ErrCreditNotFound) {
		t.Fatalf("other user deleted credit: %v", err)
	}
	if _, err := store.DeleteCredit(ctx, credit.ID, userID); err != nil {
		t.Fatal(err)
	}
	if err := store.pool.QueryRow(ctx, `SELECT count(*) FROM credit_payments WHERE credit_id=$1`, credit.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("payments of deleted credit=%d err=%v", count, err)
	}
	if err := store.pool.QueryRow(ctx, `SELECT count(*) FROM expenses WHERE id=$1`, expense.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("paid expense of deleted credit=%d err=%v", count, err)
	}
}

func TestPostgresManualCreditPaymentDoesNotNeedReminder(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := t.Context()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	userID := time.Now().UnixNano()
	if err := store.UpsertUser(ctx, userID, "credit manual integration"); err != nil {
		t.Fatal(err)
	}
	today := time.Date(2027, time.February, 28, 0, 0, 0, 0, time.FixedZone("GMT+4", 4*60*60))
	for _, name := range []string{"Ипотека", "Рассрочка"} {
		if _, err := store.CreateCredit(ctx, domain.CreateCredit{UserID: userID, Name: name, Amount: 10000, DueDay: 31}); err != nil {
			t.Fatal(err)
		}
	}
	payments, err := store.PrepareCreditPayments(ctx, userID, today, today)
	if err != nil || len(payments) != 2 || payments[0].DueAt.String() != "2027-02-28" {
		t.Fatalf("payments=%+v err=%v", payments, err)
	}
	if claimed, err := store.ClaimDueCreditPayments(ctx, today, today, today, 100); err != nil || len(claimed) != 0 {
		t.Fatalf("opted-out owner: claimed=%+v err=%v", claimed, err)
	}
	yesterday := today.AddDate(0, 0, -1)
	if _, _, err := store.ConfirmCreditPayment(ctx, payments[0].ID, userID, &yesterday); !errors.Is(err, domain.ErrCreditPaymentNotFound) {
		t.Fatalf("confirmed before the due date: %v", err)
	}
	if _, _, err := store.ConfirmCreditPayment(ctx, payments[0].ID, userID+1, &today); !errors.Is(err, domain.ErrCreditPaymentNotFound) {
		t.Fatalf("another user could confirm: %v", err)
	}
	if _, _, err := store.ConfirmCreditPayment(ctx, payments[0].ID, userID, &today); err != nil {
		t.Fatal(err)
	}
	if err := store.SetNotificationZone(ctx, userID, "UTC"); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimDueCreditPayments(ctx, today, today, today, 100)
	if err != nil || len(claimed) != 1 || claimed[0].ID != payments[1].ID {
		t.Fatalf("claimed=%+v err=%v", claimed, err)
	}
	if err := store.RetryCreditPaymentReminder(ctx, payments[1].ID, userID, today, true); err != nil {
		t.Fatal(err)
	}

	type result struct {
		expense domain.Expense
		err     error
	}
	confirmed := make(chan result, 2)
	for range 2 {
		go func() {
			_, expense, err := store.ConfirmCreditPayment(ctx, payments[1].ID, userID, &today)
			confirmed <- result{expense: expense, err: err}
		}()
	}
	first, second := <-confirmed, <-confirmed
	if first.err != nil || second.err != nil || first.expense.ID <= 0 || first.expense.ID != second.expense.ID {
		t.Fatalf("concurrent confirmations: first=%+v second=%+v", first, second)
	}
	if remaining, err := store.PrepareCreditPayments(ctx, userID, today.AddDate(0, 0, 1), today); err != nil || len(remaining) != 0 {
		t.Fatalf("paid payment appeared in the next period: remaining=%+v err=%v", remaining, err)
	}
}

func TestPostgresCreditRemindersCatchUpMissedDays(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	userID := time.Now().UnixNano()
	if err := store.UpsertUser(ctx, userID, "credit catch-up"); err != nil {
		t.Fatal(err)
	}
	credit, err := store.CreateCredit(ctx, domain.CreateCredit{UserID: userID, Name: "Телевизор", Amount: 1000, DueDay: 15})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = store.DeleteCredit(ctx, credit.ID, userID) }()
	defer keepCreditRemindersDone(t, store)()
	moscow := time.FixedZone("MSK", 3*60*60)
	day := func(d int) time.Time { return time.Date(2031, time.March, d, 0, 0, 0, 0, moscow) }
	now := day(16).Add(10 * time.Hour)
	if err := store.EnsureDueCreditPayments(ctx, []time.Time{day(14), day(15), day(16)}, now); err != nil {
		t.Fatal(err)
	}
	done, err := store.CreditRemindersDone(ctx)
	if err != nil || done.Format(domain.DateLayout) < "2031-03-16" {
		t.Fatalf("done=%v err=%v", done, err)
	}
	if err := store.SetNotificationZone(ctx, userID, "UTC"); err != nil {
		t.Fatal(err)
	}
	payments, err := store.ClaimDueCreditPayments(ctx, day(13), day(16), now, 100)
	if err != nil {
		t.Fatal(err)
	}
	var mine []domain.CreditPayment
	for _, payment := range payments {
		if payment.UserID == userID {
			mine = append(mine, payment)
		}
	}
	if len(mine) != 1 || mine[0].DueAt.Format(domain.DateLayout) != "2031-03-15" {
		t.Fatalf("payments=%+v", mine)
	}
}
