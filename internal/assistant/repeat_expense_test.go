package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestRepeatedExpenseUsesUnambiguousUserHistory(t *testing.T) {
	for _, tc := range []struct {
		name, text, secondCurrency string
		secondCategory             domain.Category
		foreignAccount             bool
		want                       string
	}{
		{name: "новая сумма", text: "кофе 350", want: "350 ₽"},
		{name: "знакомая валюта", text: "кофе 5", secondCurrency: "GEL", want: "5 ₾"},
		{name: "валюта указана", text: "кофе 5 лари", want: "5 ₾"},
		{name: "копейки", text: "кофе 12,50", want: "12,50 ₽"},
		{name: "разные валюты", text: "кофе 5", secondCurrency: "USD", want: ""},
		{name: "разные категории", text: "кофе 350", secondCategory: domain.Cafes, want: ""},
		{name: "валютный счёт", text: "кофе 5", foreignAccount: true, want: ""},
		{name: "дата", text: "вчера кофе 350", want: ""},
		{name: "чужая запись", text: "такси 350", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := memory.New()
			svc := budget.New(store, time.UTC).WithRates(followupRates{})
			if tc.foreignAccount {
				svc.WithAccounts(gelAccounts{})
			}
			originalCurrency := "RUB"
			if tc.secondCurrency == "GEL" {
				originalCurrency = "GEL"
			}
			historical := []domain.CreateExpense{
				{UserID: 7, Amount: 1000, Category: domain.Food, Currency: originalCurrency, Comment: "Кофе"},
				{UserID: 8, Amount: 1000, Category: domain.Transport, Comment: "Такси"},
			}
			if tc.secondCategory != "" || tc.secondCurrency != "" && tc.secondCurrency != originalCurrency {
				category := tc.secondCategory
				if category == "" {
					category = domain.Food
				}
				historical = append(historical, domain.CreateExpense{UserID: 7, Amount: 2000, Category: category, Currency: tc.secondCurrency, Comment: "Кофе"})
			}
			for _, expense := range historical {
				if _, err := svc.Create(ctx, expense); err != nil {
					t.Fatal(err)
				}
			}
			model := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: "Нужно уточнить."}}}
			a := New(model, svc, time.UTC)
			ctx, created := WithCreatedEntries(ctx)
			reply, err := a.Handle(ctx, 7, tc.text)
			if err != nil {
				t.Fatal(err)
			}
			ids, _ := created.IDs()
			if tc.want == "" {
				if len(model.seen) != 1 || len(ids) != 0 {
					t.Fatalf("двусмысленная трата записана: %q, %v", reply, ids)
				}
				return
			}
			if len(model.seen) != 0 || len(ids) != 1 || !strings.Contains(reply, tc.want) {
				t.Fatalf("reply=%q calls=%d ids=%v", reply, len(model.seen), ids)
			}
			target, id, _ := correctionTarget(a.histories[7].messages)
			if target != "update_expense" || id != ids[0] {
				t.Fatalf("история потеряла запись: %s %d", target, id)
			}
		})
	}
}

func TestRepeatedExpenseDoesNotWriteAgainOnRetryOrDuplicate(t *testing.T) {
	store := memory.New()
	svc := budget.New(store, time.UTC)
	effects := &testEffects{results: map[string]recordedEffect{}}
	model := &scriptedLLM{}
	ctx := domain.WithUpdateKey(context.Background(), "test:repeat")
	if _, err := svc.Create(ctx, domain.CreateExpense{UserID: 7, Amount: 1000, Category: domain.Food, Comment: "Кофе"}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := New(model, svc, time.UTC).WithEffects(effects).Handle(ctx, 7, "кофе 350"); err != nil {
			t.Fatal(err)
		}
	}
	ctx = domain.WithUpdateKey(ctx, "test:repeat:second")
	if reply, err := New(model, svc, time.UTC).WithEffects(effects).Handle(ctx, 7, "кофе 350"); err != nil || reply != replyRepeatExpenseDuplicate {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	list, err := svc.List(ctx, domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil || list.TotalCount != 2 || list.TotalAmount != 36000 || len(model.seen) != 0 {
		t.Fatalf("расходы=%+v err=%v", list, err)
	}
}
