package assistant

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestDecimalExpenseConfirmationUsesSavedAmountAndOmitsToday(t *testing.T) {
	for _, amount := range []string{"27.05", "27,05", "0.05", "2.7"} {
		t.Run(amount, func(t *testing.T) {
			store := memory.New()
			expenses := budget.New(store, time.UTC).WithRates(followupRates{})
			model := &scriptedLLM{messages: []llm.Message{
				{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "expense", Function: llm.Function{Name: "add_expense", Arguments: fmt.Sprintf(`{"amount":%s,"currency":"GEL","category":"продукты"}`, strings.ReplaceAll(amount, ",", "."))}}}},
				{Role: "assistant", Content: "Записано: 27 ₾ на продукты 27.05 мая."},
			}}
			a := New(model, expenses, time.UTC)
			reply, err := a.Handle(context.Background(), 7, "Расход "+amount+" лари на продукты")
			want, parseErr := domain.ParseMoney(amount)
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			booked := domain.ConvertAt(want, 3_000_000_000)
			wantReply := "<b>−" + domain.MoneyText(want, "GEL") + " (" + domain.MoneyText(booked, "RUB") + " по курсу ЦБ на «Основном») на продукты</b>\n( Продукты )"
			if err != nil || reply != wantReply {
				t.Fatalf("reply=%q err=%v", reply, err)
			}
			user := int64(7)
			list, err := expenses.List(context.Background(), domain.ExpenseFilter{UserID: &user})
			if err != nil || list.TotalCount != 1 || list.Items[0].Source.Amount != want || list.Items[0].SpentAt.Format("2006-01-02") != expenses.Today().Format("2006-01-02") {
				t.Fatalf("expense=%+v err=%v", list, err)
			}
			if len(model.seen) != 1 {
				t.Fatalf("unnecessary model calls: %d", len(model.seen))
			}
			if target, id, _ := correctionTarget(a.histories[7].messages); target != "update_expense" || id != list.Items[0].ID {
				t.Fatal("confirmation lost the currency correction target")
			}
		})
	}
}

func TestEntryReplyKeepsUserPhrase(t *testing.T) {
	for _, tc := range []struct {
		text, tool, toolName, want, category, phrase string
	}{
		{"11.7 лари за такси", `{"amount":11.7,"currency":"GEL","category":"транспорт"}`, "add_expense", "<b>−11,70 ₾ (351 ₽ по курсу ЦБ на «Основном») за такси</b>\n( Транспорт )", "транспорт", "за такси"},
		{"получил 100 лари за работу", `{"amount":100,"currency":"GEL","category":"подработка"}`, "add_income", "<b>+100 ₾ (3 000 ₽ по курсу ЦБ на «Основном») за работу</b>\n( Подработка )", "подработка", "за работу"},
		{"0.75 вода", `{"amount":0.75,"currency":"GEL","category":"продукты"}`, "add_expense", "<b>−0,75 ₾ (22,50 ₽ по курсу ЦБ на «Основном») вода</b>\n( Продукты )", "продукты", "вода"},
	} {
		t.Run(tc.text, func(t *testing.T) {
			store := memory.New()
			model := &scriptedLLM{messages: []llm.Message{{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: tc.toolName, Arguments: tc.tool}}}}}}
			a := New(model, budget.New(store, time.UTC).WithRates(followupRates{}), time.UTC)
			reply, err := a.Handle(context.Background(), 7, tc.text)
			if err != nil || reply != tc.want {
				t.Fatalf("reply=%q err=%v", reply, err)
			}
			user := int64(7)
			if tc.toolName == "add_expense" {
				list, err := a.expenses.List(context.Background(), domain.ExpenseFilter{UserID: &user})
				if err != nil || len(list.Items) != 1 || !strings.HasPrefix(list.Items[0].Comment, tc.phrase) || string(list.Items[0].Category) != tc.category {
					t.Fatalf("expense=%+v err=%v", list.Items, err)
				}
			} else {
				list, err := a.expenses.ListIncomes(context.Background(), domain.IncomeFilter{UserID: &user})
				if err != nil || len(list.Items) != 1 || !strings.HasPrefix(list.Items[0].Comment, tc.phrase) {
					t.Fatalf("income=%+v err=%v", list.Items, err)
				}
			}
		})
	}
}

func TestExpenseConfirmationDoesNotHideAmbiguousRequests(t *testing.T) {
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	record := domain.Expense{ID: 1, Amount: 81150, Category: domain.Food, SpentAt: domain.Date{Time: now}, Source: &domain.OperationSource{Amount: 2705, Currency: "GEL"}}
	calls := []llm.ToolCall{{Function: llm.Function{Name: "add_expense"}}}
	for _, text := range []string{
		"расход 27.05 лари на продукты и кофе 5",
		"расход 27.05 лари на продукты, сколько осталось?",
		"исправь расход 27.05 лари на продукты",
	} {
		if reply := expenseReply(text, calls, []llm.Message{{Content: encoded(record)}}, now); reply != "" {
			t.Fatalf("overrode reply for %q: %q", text, reply)
		}
	}
	for _, result := range []string{`{"error":"duplicate"}`, `{}`, `{"needs_confirmation":true}`} {
		if reply := expenseReply("расход 27.05 лари на продукты", calls, []llm.Message{{Content: result}}, now); reply != "" {
			t.Fatalf("claimed a failed write: %s", result)
		}
	}
	if reply := expenseReply("расход 27.05 лари на продукты", calls, []llm.Message{{Content: encoded(record)}}, now.AddDate(0, 0, 1)); !strings.Contains(reply, "2026-10-29") {
		t.Fatalf("не показана дата операции: %q", reply)
	}
}

func TestExpenseReplyChecksSourceAmountAgainstUserText(t *testing.T) {
	for _, tc := range []struct {
		text, toolAmount, saved string
		warn                    bool
	}{
		{"кофе 350", "3500", "3 500 ₽", true},
		{"такси 1 500 ₽", "1500", "1 500 ₽", false},
		{"продукты 1,5 тыс.", "1500", "1 500 ₽", false},
		{"покупка 1,5 млн", "1500", "1 500 ₽", true},
		{"ужин 1,5к", "1500", "1 500 ₽", false},
		{"кофе 27,05 лари", "27.05", "27,05 ₾", false},
		{"кофе 12 ноября, 250", "12", "12 ₽", true},
	} {
		t.Run(tc.text, func(t *testing.T) {
			store := memory.New()
			model := &scriptedLLM{messages: []llm.Message{securityResponse(securityCall("add_expense", fmt.Sprintf(`{"amount":%s,"category":"продукты"}`, tc.toolAmount)))}}
			a := New(model, budget.New(store, time.UTC).WithRates(followupRates{}), time.UTC)
			reply, err := a.Handle(context.Background(), 7, tc.text)
			if err != nil || !strings.Contains(reply, tc.saved) || strings.Contains(reply, replyExpenseAmountCheck) != tc.warn || len(model.seen) != 1 {
				t.Fatalf("reply=%q calls=%d err=%v", reply, len(model.seen), err)
			}
		})
	}
}
