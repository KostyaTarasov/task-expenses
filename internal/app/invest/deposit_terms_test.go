package invest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestShortDepositTermsAndExplicitEndDate(t *testing.T) {
	s, _, _, _ := newTestInvestments()
	opened := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	maturity := opened.AddDate(0, 0, 14)
	days := 14
	for _, input := range []domain.CreateDeposit{
		{OpenedAt: opened, TermDays: &days},
		{OpenedAt: opened, MaturityAt: &maturity},
		{TermDays: &days, MaturityAt: &maturity},
	} {
		input.UserID, input.Principal, input.RateBP, input.Payout = 1, 10000000, 1400, domain.PayoutAtEnd
		view, err := s.CreateDeposit(context.Background(), input)
		if err != nil || view.TermDays == nil || *view.TermDays != 14 || view.TermMonths != nil || view.State.MaturityAt == nil || !view.State.MaturityAt.Equal(maturity) || !view.OpenedAt.Equal(opened) {
			t.Fatalf("input=%+v view=%+v err=%v", input, view, err)
		}
	}
	zero, tooLong, months := 0, 3661, 1
	before, mismatch := opened.AddDate(0, 0, -1), maturity.AddDate(0, 0, 1)
	for _, input := range []domain.CreateDeposit{
		{TermDays: &zero}, {TermDays: &tooLong}, {TermDays: &days, TermMonths: &months},
		{OpenedAt: opened, MaturityAt: &before}, {OpenedAt: opened, TermDays: &days, MaturityAt: &mismatch}, {},
	} {
		input.UserID, input.Principal, input.RateBP, input.Payout = 1, 10000000, 1400, domain.PayoutAtEnd
		if _, err := s.CreateDeposit(context.Background(), input); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("invalid input=%+v err=%v", input, err)
		}
	}
}

func TestCorrectDepositEndDateKeepsOwnerAndOtherFields(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	user, other, months := int64(1), int64(2), 1
	opened := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	maturity := opened.AddDate(0, 0, 14)
	repo.deposits = []domain.Deposit{{ID: 7, UserID: user, Bank: "Яндекс Банк", Principal: 10000000, RateBP: 1400, Currency: "RUB", OpenedAt: domain.Date{Time: opened}, TermMonths: &months, Payout: domain.PayoutMonthly}}
	if _, err := s.UpdateDeposit(context.Background(), 7, &other, domain.UpdateDeposit{MaturityAt: &maturity}); !errors.Is(err, domain.ErrDepositNotFound) {
		t.Fatalf("other user changed end date: %v", err)
	}
	view, err := s.UpdateDeposit(context.Background(), 7, &user, domain.UpdateDeposit{MaturityAt: &maturity})
	if err != nil || view.TermDays == nil || *view.TermDays != 14 || view.TermMonths != nil || view.State.MaturityAt == nil || !view.State.MaturityAt.Equal(maturity) || view.Principal != 10000000 || view.Currency != "RUB" || view.Bank != "Яндекс Банк" {
		t.Fatalf("view=%+v err=%v", view, err)
	}
	bank, payout := "Мой вклад", domain.PayoutAtEnd
	view, err = s.UpdateDeposit(context.Background(), 7, &user, domain.UpdateDeposit{Bank: &bank, Payout: &payout})
	if err != nil || view.Bank != bank || view.Payout != payout {
		t.Fatalf("renamed/end-of-term view=%+v err=%v", view, err)
	}
	view, err = s.UpdateDeposit(context.Background(), 7, &user, domain.UpdateDeposit{TermMonths: &months})
	if err != nil || view.TermDays != nil || view.TermMonths == nil || *view.TermMonths != 1 {
		t.Fatalf("month term did not replace days: view=%+v err=%v", view, err)
	}
}

func TestDepositEndDateAcrossDaylightSavingChange(t *testing.T) {
	s, _, _, _ := newTestInvestments()
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	s.location = zone
	opened := time.Date(2026, 3, 28, 0, 0, 0, 0, zone)
	maturity := time.Date(2026, 4, 11, 0, 0, 0, 0, zone)
	view, err := s.CreateDeposit(context.Background(), domain.CreateDeposit{UserID: 1, Principal: 10000000, RateBP: 1400, Payout: domain.PayoutAtEnd, OpenedAt: opened, MaturityAt: &maturity})
	if err != nil || view.TermDays == nil || *view.TermDays != 14 || view.State.MaturityAt == nil || !view.State.MaturityAt.Equal(maturity) {
		t.Fatalf("view=%+v err=%v", view, err)
	}
}
