package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type dayDepositRepo struct {
	agentInvestRepo
	created domain.CreateDeposit
	updated domain.UpdateDeposit
}

func (r *dayDepositRepo) CreateDeposit(_ context.Context, in domain.CreateDeposit) (domain.Deposit, error) {
	r.created = in
	d := domain.Deposit{ID: 1, UserID: in.UserID, Bank: in.Bank, Principal: in.Principal, RateBP: in.RateBP, OpenedAt: domain.Date{Time: in.OpenedAt}, TermMonths: in.TermMonths, TermDays: in.TermDays, Payout: in.Payout, Capitalization: in.Capitalization, Currency: in.Currency}
	r.deposits = []domain.Deposit{d}
	return d, nil
}

func (r *dayDepositRepo) UpdateDeposit(_ context.Context, id int64, userID *int64, in domain.UpdateDeposit) (domain.Deposit, error) {
	if len(r.deposits) != 1 || r.deposits[0].ID != id || userID == nil || r.deposits[0].UserID != *userID {
		return domain.Deposit{}, domain.ErrDepositNotFound
	}
	r.updated = in
	r.deposits[0].TermMonths, r.deposits[0].TermDays = in.TermMonths, in.TermDays
	if in.Payout != nil {
		r.deposits[0].Payout = *in.Payout
	}
	if in.Bank != nil {
		r.deposits[0].Bank = *in.Bank
	}
	return r.deposits[0], nil
}

func TestAddDepositAsksForPayoutBeforeCreating(t *testing.T) {
	if !strings.Contains(depositsPrompt, "обязательно уточни текстом") || !strings.Contains(depositsPrompt, "Не создавай вклад") {
		t.Fatal("deposit prompt must ask for payout before creation")
	}
	repo := &dayDepositRepo{}
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithInvestments(invest.New(repo, usdQuotes{}, time.Hour, time.UTC))
	result := a.addDeposit(context.Background(), 7, `{"amount":1000,"rate":14}`)
	if !strings.Contains(result, `"clarification_required"`) || !strings.Contains(result, "ежемесячно") || !strings.Contains(result, "в конце срока") || repo.created.Principal != 0 {
		t.Fatalf("created=%+v result=%s", repo.created, result)
	}
	result = a.addDeposit(context.Background(), 7, `{"amount":1000,"rate":14,"payout":"end"}`)
	if !strings.Contains(result, `"clarification_required"`) || !strings.Contains(result, "срок вклада") || repo.created.Principal != 0 {
		t.Fatalf("created=%+v result=%s", repo.created, result)
	}
}

func TestDepositOperationWithoutUserDateUsesTodayInsteadOfModelDate(t *testing.T) {
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	repo := &dayDepositRepo{agentInvestRepo: agentInvestRepo{deposits: []domain.Deposit{{
		ID: 7, UserID: 42, Principal: 1000000, RateBP: 1350,
		OpenedAt: domain.Date{Time: today}, Payout: domain.PayoutMonthly,
	}}}}
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).
		WithInvestments(invest.New(repo, usdQuotes{}, time.Hour, time.UTC))
	ctx := withUserText(context.Background(), "Пополнил вклад который под 13.5 процентов на 10000 рублей")

	result := a.depositOperation(ctx, 42, `{"id":7,"kind":"topup","amount":10000,"date":"2000-01-01"}`)

	if strings.Contains(result, `"error"`) || len(repo.deposits[0].Events) != 1 ||
		!repo.deposits[0].Events[0].HappenedAt.Equal(today) {
		t.Fatalf("events=%+v result=%s; expected one top-up dated today", repo.deposits[0].Events, result)
	}
}

func TestDepositToolsAcceptDayTermsAndExactEndDate(t *testing.T) {
	for _, tool := range []tool{addDepositTool, updateDepositTool} {
		data, err := json.Marshal(tool.spec.Function.Parameters)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Properties map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatal(err)
		}
		if schema.Properties["term_days"] == nil || schema.Properties["maturity_at"] == nil {
			t.Fatalf("%s lost day terms or end date", tool.spec.Function.Name)
		}
	}
	repo := &dayDepositRepo{}
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithInvestments(invest.New(repo, usdQuotes{}, time.Hour, time.UTC))
	result := a.addDeposit(context.Background(), 7, `{"bank":"Яндекс Банк","amount":1000,"rate":14,"term_days":14,"payout":"end","opened_at":"2026-10-22"}`)
	if strings.Contains(result, `"error"`) || repo.created.UserID != 7 || repo.created.TermDays == nil || *repo.created.TermDays != 14 || repo.created.TermMonths != nil || !strings.Contains(result, `"maturity_at":"2026-11-05"`) {
		t.Fatalf("created=%+v result=%s", repo.created, result)
	}
	result = a.updateDeposit(context.Background(), 7, `{"id":1,"maturity_at":"2026-11-06"}`)
	if strings.Contains(result, `"error"`) || repo.updated.TermDays == nil || *repo.updated.TermDays != 15 || repo.updated.TermMonths != nil || !strings.Contains(result, `"maturity_at":"2026-11-06"`) {
		t.Fatalf("updated=%+v result=%s", repo.updated, result)
	}
	result = a.updateDeposit(context.Background(), 7, `{"id":1,"bank":"Мой вклад","payout":"end"}`)
	if strings.Contains(result, `"error"`) || repo.updated.Bank == nil || *repo.updated.Bank != "Мой вклад" || repo.updated.Payout == nil || *repo.updated.Payout != domain.PayoutAtEnd {
		t.Fatalf("updated=%+v result=%s", repo.updated, result)
	}
}

func TestListDepositsHidesClosedDeposits(t *testing.T) {
	closed := domain.Date{Time: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}
	opened := domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}
	repo := &agentInvestRepo{deposits: []domain.Deposit{
		{ID: 6, UserID: 1, Bank: "Яндекс Банк", Principal: 1500000, RateBP: 1400, Currency: "RUB", OpenedAt: opened, Payout: domain.PayoutDaily},
		{ID: 11, UserID: 1, Bank: "Яндекс Банк", Principal: 49188932, RateBP: 1400, Currency: "RUB", OpenedAt: opened, Payout: domain.PayoutAtEnd, ClosedAt: &closed},
	}}
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithInvestments(invest.New(repo, nil, time.Hour, time.UTC))
	var open struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(a.listDeposits(context.Background(), 1, "{}")), &open); err != nil || len(open.Items) != 1 || open.Items[0].ID != 6 {
		t.Fatalf("open deposits = %+v, err = %v; the closed deposit must be hidden", open, err)
	}
	if all := a.listDeposits(context.Background(), 1, `{"include_closed":true}`); !strings.Contains(all, `"id":11`) {
		t.Fatalf("with include_closed = %s; want the closed deposit too", all)
	}
}

func (r *dayDepositRepo) CloseDeposit(_ context.Context, id int64, userID *int64, closedAt time.Time) (domain.Deposit, error) {
	if len(r.deposits) != 1 || r.deposits[0].ID != id || userID == nil || r.deposits[0].UserID != *userID {
		return domain.Deposit{}, domain.ErrDepositNotFound
	}
	r.deposits[0].ClosedAt = &domain.Date{Time: closedAt}
	return r.deposits[0], nil
}

func TestProlongDepositToolStartsNewTermWithInterest(t *testing.T) {
	days := 14
	repo := &dayDepositRepo{agentInvestRepo: agentInvestRepo{deposits: []domain.Deposit{{
		ID: 4, UserID: 42, Bank: "Яндекс Банк", Principal: 10000000, RateBP: 1400, Currency: "RUB",
		OpenedAt: domain.Date{Time: time.Date(2025, 10, 5, 0, 0, 0, 0, time.UTC)}, TermDays: &days, Payout: domain.PayoutAtEnd,
	}}}}
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithInvestments(invest.New(repo, usdQuotes{}, time.Hour, time.UTC))
	if result := a.prolongDeposit(context.Background(), 7, `{"id":4,"rate":15}`); !strings.Contains(result, `"error"`) || repo.created.UserID != 0 {
		t.Fatalf("foreign user prolonged the deposit: %s", result)
	}
	result := a.prolongDeposit(context.Background(), 42, `{"id":4,"rate":15,"term_months":3}`)
	if strings.Contains(result, `"error"`) || repo.created.UserID != 42 || repo.created.RateBP != 1500 || repo.created.Principal != 10053698 ||
		repo.created.TermMonths == nil || *repo.created.TermMonths != 3 || repo.created.TermDays != nil || repo.created.OpenedAt.Format("2006-01-02") != "2025-10-19" {
		t.Fatalf("created=%+v result=%s", repo.created, result)
	}
}
