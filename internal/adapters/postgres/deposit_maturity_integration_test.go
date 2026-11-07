//go:build integration

package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestProlongDepositAndMaturityReminderColumns(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	userID := time.Now().UnixNano() % 1000000000
	if err := p.UpsertUser(ctx, userID, "Вкладчик"); err != nil {
		t.Fatal(err)
	}
	days := 14
	deposit, err := p.CreateDeposit(ctx, domain.CreateDeposit{UserID: userID, Bank: "Яндекс Банк", Principal: 10000000, RateBP: 1400, OpenedAt: time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC), TermDays: &days, Payout: domain.PayoutAtEnd, Currency: "RUB"})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.MarkDepositReminded(ctx, deposit.ID, userID, time.Date(2021, 1, 15, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if err := p.SnoozeDepositReminder(ctx, deposit.ID, userID+1); err != domain.ErrDepositNotFound {
		t.Fatalf("foreign snooze err = %v", err)
	}
	if err := p.SnoozeDepositReminder(ctx, deposit.ID, userID); err != nil {
		t.Fatal(err)
	}
	service := invest.New(p, nil, time.Hour, time.UTC)
	created, err := service.ProlongDeposit(ctx, deposit.ID, &userID, domain.ProlongDeposit{RateBP: 1500})
	if err != nil {
		t.Fatal(err)
	}
	deposits, err := p.ListDeposits(ctx, &userID)
	if err != nil || len(deposits) != 2 {
		t.Fatalf("deposits = %+v, err = %v", deposits, err)
	}
	old := deposits[0]
	if old.ClosedAt == nil || old.ClosedAt.Format(domain.DateLayout) != "2021-01-15" || old.RemindedOn == nil || old.RemindedOn.Format(domain.DateLayout) != "2021-01-15" || !old.Snoozed {
		t.Fatalf("old deposit = %+v", old)
	}
	if created.Principal != 10053698 || created.OpenedAt.Format(domain.DateLayout) != "2021-01-15" || deposits[1].RemindedOn != nil {
		t.Fatalf("new deposit = %+v", created.Deposit)
	}
	if _, err := service.ProlongDeposit(ctx, deposit.ID, &userID, domain.ProlongDeposit{RateBP: 1500}); err == nil {
		t.Fatal("closed deposit was prolonged twice")
	}
}
