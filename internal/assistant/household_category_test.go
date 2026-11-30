package assistant

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestHouseholdPurchasesDoNotBecomeUtilityBills(t *testing.T) {
	for _, tc := range []struct {
		text, comment  string
		category, want domain.Category
	}{
		{"купил туалетную бумагу 100", "Туалетная бумага", domain.Housing, domain.Food},
		{"бумажные полотенца 150", "Бумажные полотенца", domain.Housing, domain.Food},
		{"губки для посуды 60", "Губки для посуды", domain.Housing, domain.Food},
		{"бытовая химия 250", "Бытовая химия", domain.Shopping, domain.Food},
		{"средство для мытья посуды 180", "Средство для мытья посуды", domain.Other, domain.Food},
		{"22.41 лари на чистящее средство", "Чистящее средство", domain.Housing, domain.Food},
		{"туалетную бумагу запиши в личное", "Туалетная бумага", domain.Personal, domain.Personal},
		{"туалетную бумагу запиши в покупки и хотелки", "Туалетная бумага", domain.Shopping, domain.Shopping},
		{"туалетную бумагу запиши в продукты", "Туалетная бумага", domain.Food, domain.Food},
		{"туалетную бумагу отнеси в ЖКХ", "Туалетная бумага", domain.Housing, domain.Housing},
		{"водоснабжение 300", "Оплата счёта за воду", domain.Housing, domain.Housing},
		{"аренда 30000", "Туалетная бумага", domain.Housing, domain.Housing},
		{"чехол для телефона 500", "Чехол для телефона", domain.Shopping, domain.Shopping},
		{"Потратил 67.42 лари за газ", "Газ", domain.Car, domain.Housing},
		{"оплата за газ 1200", "Оплата за газ", domain.Other, domain.Housing},
		{"за газ 500", "", domain.Car, domain.Housing},
		{"заправил газ на азс 800", "Газ", domain.Car, domain.Car},
		{"газ для машины 900", "Газ для машины", domain.Car, domain.Car},
		{"потратил 500 за газ в автомобиль", "Газ", domain.Car, domain.Car},
		{"купил газ в баллоне 300", "Газ в баллоне", domain.Other, domain.Other},
		{"газировка 100", "Газировка", domain.Food, domain.Food},
	} {
		if got := householdCategory(withUserText(context.Background(), tc.text), tc.category, tc.comment); got != tc.want {
			t.Fatalf("%q got=%s want=%s", tc.text, got, tc.want)
		}
	}
}

func TestTelecomOperatorsMapToTelecom(t *testing.T) {
	for _, comment := range []string{
		"МТС", "МТС 900", "Мегафон", "МегаФон", "Beeline", "Билайн", "Tele2", "Yota", "Йота", "Ростелеком", "Дом.ру", "Акадо",
		"MTS", "MegaFon", "rostelecom", "dom.ru", "Т-Мобайл", "СберМобайл",
		"Geocell", "Magti", "MagtiCom", "Cellfie", "Silknet", "Citycom", "Kvartal", "джиоселл", "магти", "целфи", "силкнет",
	} {
		if got := householdCategory(withUserText(context.Background(), "Запиши операции из выписки по фото."), domain.Other, comment); got != domain.Telecom {
			t.Fatalf("%q got=%s want=%s", comment, got, domain.Telecom)
		}
	}
}

func TestWrongModelCategoryIsCorrectedWithoutAnotherModelCall(t *testing.T) {
	repo := &memoryRepo{}
	model := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":100,"category":"жильё и ЖКХ","comment":"Туалетная бумага"}`}}}},
		{Role: "assistant", Content: "Записал."},
	}}
	agent := New(model, budget.New(repo, time.UTC), time.UTC)
	if _, err := agent.Handle(context.Background(), 7, "купил туалетную бумагу 100"); err != nil {
		t.Fatal(err)
	}
	if len(repo.entries) != 1 || repo.entries[1].Category != domain.Food || repo.entries[1].Amount != 10000 {
		t.Fatalf("wrong saved expense: %+v", repo.entries)
	}
	if len(model.seen) != 1 {
		t.Fatalf("extra model requests: %d", len(model.seen))
	}
}

func TestUtilityGasExpenseIsCorrectedToHousingWithoutExtraModelCall(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	svc := budget.New(store, time.UTC).WithRates(followupRates{})
	model := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":67.42,"currency":"GEL","category":"автомобиль","comment":"Газ"}`}}}},
		{Role: "assistant", Content: "Записал."},
	}}
	agent := New(model, svc, time.UTC)
	if _, err := agent.Handle(ctx, 7, "Потратил 67.42 лари за газ"); err != nil {
		t.Fatal(err)
	}
	userID := int64(7)
	list, err := svc.List(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || len(list.Items) != 1 || list.Items[0].Category != domain.Housing || list.Items[0].Source == nil || list.Items[0].Source.Amount != 6742 || list.Items[0].Source.Currency != "GEL" {
		t.Fatalf("wrong saved expense: %+v err=%v", list.Items, err)
	}
	if len(model.seen) != 1 {
		t.Fatalf("extra model requests: %d", len(model.seen))
	}
}

func TestRememberedCategoryOverridesModelUnlessUserNamedCategoryAndIsolatesUsers(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	svc := budget.New(store, time.UTC)

	created, err := svc.Create(ctx, domain.CreateExpense{
		UserID:   7,
		Amount:   900_00,
		Category: domain.Cafes,
		Comment:  "Перекрёсток",
	})
	if err != nil {
		t.Fatal(err)
	}
	food := domain.Food
	uid7 := int64(7)
	if _, err := svc.Update(ctx, created.ID, &uid7, domain.UpdateExpense{Category: &food}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, domain.CreateExpense{
		UserID:   8,
		Amount:   3000_00,
		Category: domain.BusinessGoods,
		Comment:  "Перекрёсток",
	}); err != nil {
		t.Fatal(err)
	}

	model := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "2", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":600,"category":"подарки","comment":"Перекрёсток"}`}}}},
		{Role: "assistant", Content: "Записал в подарки."},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "3", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":700,"category":"кафе и рестораны","comment":"Перекрёсток"}`}}}},
		{Role: "assistant", Content: "Записал гостю."},
	}}
	agent := New(model, svc, time.UTC)

	if _, err := agent.Handle(ctx, 7, "Перекрёсток 450"); err != nil {
		t.Fatal(err)
	}
	if len(model.seen) != 0 {
		t.Fatal("повторная трата вызвала модель")
	}
	list7, err := svc.List(ctx, domain.ExpenseFilter{UserID: &uid7})
	if err != nil || len(list7.Items) != 2 {
		t.Fatalf("user 7 expenses: %+v err=%v", list7.Items, err)
	}
	for _, item := range list7.Items {
		if item.Amount == 450_00 && item.Category != domain.Food {
			t.Fatalf("expected remembered category Food, got %q", item.Category)
		}
	}

	if _, err := agent.Handle(ctx, 7, "Перекрёсток 600 в подарки"); err != nil {
		t.Fatal(err)
	}
	list7, err = svc.List(ctx, domain.ExpenseFilter{UserID: &uid7})
	if err != nil {
		t.Fatal(err)
	}
	var explicitFound bool
	for _, item := range list7.Items {
		if item.Amount == 600_00 {
			explicitFound = true
			if item.Category != domain.Gifts {
				t.Fatalf("explicit category in user message must be respected, got %q", item.Category)
			}
		}
	}
	if !explicitFound {
		t.Fatal("explicit gift expense not found")
	}

	uid9 := int64(9)
	if _, err := agent.Handle(ctx, 9, "Перекрёсток 700"); err != nil {
		t.Fatal(err)
	}
	list9, err := svc.List(ctx, domain.ExpenseFilter{UserID: &uid9})
	if err != nil || len(list9.Items) != 1 || list9.Items[0].Category != domain.Cafes {
		t.Fatalf("user 9 must not receive user 7 or user 8 categories: %+v err=%v", list9.Items, err)
	}
}
