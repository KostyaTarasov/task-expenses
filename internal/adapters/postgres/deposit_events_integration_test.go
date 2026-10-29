//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestDeletingDepositEventKeepsNonnegativeBalance(t *testing.T) {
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
	user := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, user, "deposit deletion"); err != nil {
		t.Fatal(err)
	}
	opened := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	deposit, err := p.CreateDeposit(ctx, domain.CreateDeposit{UserID: user, Bank: "Т-Банк", Principal: 10000, Currency: "RUB", RateBP: 100, OpenedAt: opened, Payout: domain.PayoutMonthly})
	if err != nil {
		t.Fatal(err)
	}
	s := invest.New(p, nil, time.Minute, time.UTC)
	topUp, err := s.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: user, DepositID: deposit.ID, Kind: domain.DepositTopUp, Amount: 5000, HappenedAt: opened.AddDate(0, 0, 5)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: user, DepositID: deposit.ID, Kind: domain.DepositWithdrawal, Amount: 12000, HappenedAt: opened.AddDate(0, 0, 6)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteDepositEvent(ctx, topUp.Events[0].ID, &user); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("top-up deletion err = %v", err)
	}
	deposits, err := p.ListDeposits(ctx, &user)
	if err != nil || len(deposits) != 1 || len(deposits[0].Events) != 2 {
		t.Fatalf("events after rejected deletion = %+v, err = %v", deposits, err)
	}
}

func TestDepositEvents(t *testing.T) {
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
	user, other := time.Now().UnixNano(), time.Now().UnixNano()+1
	for _, id := range []int64{user, other} {
		if err := p.UpsertUser(ctx, id, "deposits"); err != nil {
			t.Fatal(err)
		}
	}
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	deposit, err := p.CreateDeposit(ctx, domain.CreateDeposit{UserID: user, Bank: "Т-Банк", Principal: 10000000, Currency: "RUB", RateBP: 1200, OpenedAt: day(1), Payout: domain.PayoutMonthly})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: other, DepositID: deposit.ID, Kind: domain.DepositTopUp, Amount: 100, HappenedAt: day(5)}); !errors.Is(err, domain.ErrDepositNotFound) {
		t.Fatalf("other user adds operation: %v", err)
	}
	if _, err := p.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: user, DepositID: deposit.ID, Kind: domain.DepositTopUp, HappenedAt: day(5)}); err == nil {
		t.Fatal("zero top-up accepted")
	}
	rate, err := p.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: user, DepositID: deposit.ID, Kind: domain.DepositRateChange, RateBP: 1900, HappenedAt: day(10)})
	if err != nil || rate.RateBP != 1900 || rate.DepositID != deposit.ID || !rate.HappenedAt.Equal(day(10)) {
		t.Fatalf("rate = %+v, err = %v", rate, err)
	}
	if _, err := p.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: user, DepositID: deposit.ID, Kind: domain.DepositTopUp, Amount: 5000000, HappenedAt: day(5)}); err != nil {
		t.Fatal(err)
	}
	correction, err := p.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: user, DepositID: deposit.ID, Kind: domain.DepositCorrection, Amount: -1500, HappenedAt: day(12)})
	if err != nil || correction.Amount != -1500 {
		t.Fatalf("correction = %+v, err = %v", correction, err)
	}
	deposits, err := p.ListDeposits(ctx, &user)
	if err != nil || len(deposits) != 1 {
		t.Fatalf("deposits = %+v, err = %v", deposits, err)
	}
	events := deposits[0].Events
	if len(events) != 3 || events[0].Kind != domain.DepositTopUp || events[1].Kind != domain.DepositRateChange || events[2].Kind != domain.DepositCorrection {
		t.Fatalf("events = %+v; want sorted by date", events)
	}
	if state := deposits[0].StateAt(day(12)); state.Balance != 14998500 || state.Deposited != 15000000 {
		t.Fatalf("state = %+v", state)
	}
	if _, err := p.DeleteDepositEvent(ctx, correction.ID, &other); !errors.Is(err, domain.ErrDepositNotFound) {
		t.Fatalf("other user deletes operation: %v", err)
	}
	if deleted, err := p.DeleteDepositEvent(ctx, correction.ID, &user); err != nil || deleted.ID != correction.ID {
		t.Fatalf("deleted = %+v, err = %v", deleted, err)
	}
	bank := "Альфа"
	updated, err := p.UpdateDeposit(ctx, deposit.ID, &user, domain.UpdateDeposit{Bank: &bank})
	if err != nil || len(updated.Events) != 2 {
		t.Fatalf("updated = %+v, err = %v", updated, err)
	}
	closed, err := p.CloseDeposit(ctx, deposit.ID, &user, day(20))
	if err != nil || len(closed.Events) != 2 {
		t.Fatalf("closed = %+v, err = %v; want operations kept", closed, err)
	}
	if _, err := p.pool.Exec(ctx, `DELETE FROM deposits WHERE id = $1`, deposit.ID); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM deposit_events WHERE deposit_id = $1`, deposit.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("operations left after deposit removal: %d, %v", left, err)
	}
}
