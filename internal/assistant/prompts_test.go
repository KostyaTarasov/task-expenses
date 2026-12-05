package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestEveryPromptHasEnglishVariant(t *testing.T) {
	entries, err := promptFiles.ReadDir("prompts")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".tmpl") || strings.HasSuffix(name, ".en.tmpl") {
			continue
		}
		if _, err := promptFiles.ReadFile("prompts/" + promptName(domain.LanguageEnglish, name)); err != nil {
			t.Errorf("%s has no English variant: %v", name, err)
		}
	}
}

func TestEnglishTurnUsesEnglishPrompts(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	if err := store.UpsertUser(ctx, 7, "Test"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetLanguage(ctx, 7, domain.LanguageEnglish); err != nil {
		t.Fatal(err)
	}
	a := New(nil, budget.New(store, time.UTC).WithLanguage(store), time.UTC)
	prompt, err := a.turnPrompt(ctx, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC), 7,
		topics{deposits: true, debts: true, accounts: true}, photoMarker+"receipt")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"You are a personal finance assistant", "Reply briefly, in English", "Saturday", "Deposits:", "Debts:", "Accounts:", "block contains data from another model"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("English prompt lacks %q", want)
		}
	}
	for _, unwanted := range []string{"Вклады:", "Долги:", "Счета:"} {
		if strings.Contains(prompt, unwanted) {
			t.Errorf("English prompt contains Russian %q", unwanted)
		}
	}
}

func TestRussianTurnKeepsRussianPrompts(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	if err := store.UpsertUser(ctx, 7, "Test"); err != nil {
		t.Fatal(err)
	}
	a := New(nil, budget.New(store, time.UTC).WithLanguage(store), time.UTC)
	prompt, err := a.turnPrompt(ctx, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC), 7, topics{deposits: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "Ты — помощник по личному учёту финансов") || !strings.Contains(prompt, "Вклады:") || !strings.Contains(prompt, "суббота") {
		t.Fatalf("Russian prompt changed: %q", prompt)
	}
}

func TestEnglishPhotoPromptUsesEnglishJournal(t *testing.T) {
	if !strings.Contains(readPhotoPrompt.EN, "An exchange transaction journal") {
		t.Fatal("English photo prompt has no English trade journal section")
	}
	if strings.Contains(readPhotoPrompt.EN, "Журнал транзакций биржи") {
		t.Fatal("English photo prompt contains the Russian trade journal section")
	}
}
