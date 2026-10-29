package assistant

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type recordedEffect struct{ fingerprint, result string }
type testEffects struct{ results map[string]recordedEffect }

func (s *testEffects) ExecuteEffect(ctx context.Context, user int64, update string, slot int, fingerprint string, run func(context.Context) string, _ func(error) string) (string, error) {
	key := fmt.Sprintf("%d:%s:%d", user, update, slot)
	if previous, ok := s.results[key]; ok {
		if previous.fingerprint != fingerprint {
			return "", fmt.Errorf("different command")
		}
		return previous.result, nil
	}
	result := run(ctx)
	s.results[key] = recordedEffect{fingerprint, result}
	return result, nil
}
func TestRepeatedUpdateDoesNotRepeatFinancialCommand(t *testing.T) {
	ctx := domain.WithUpdateKey(context.Background(), "tg:bot:update")
	store := memory.New()
	model := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":5,"category":"продукты","comment":"кофе","allow_duplicate":true}`}}}},
		{Role: "assistant", Content: "Записал"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "2", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":5,"category":"продукты","comment":"кофе","allow_duplicate":true}`}}}},
		{Role: "assistant", Content: "Записал"},
	}}
	effects := &testEffects{results: map[string]recordedEffect{}}
	service := budget.New(store, time.UTC)
	a := New(model, service, time.UTC).WithEffects(effects)
	if _, err := a.Handle(ctx, 7, "кофе 5"); err != nil {
		t.Fatal(err)
	}
	a = New(model, service, time.UTC).WithEffects(effects)
	if _, err := a.Handle(ctx, 7, "кофе 5"); err != nil {
		t.Fatal(err)
	}
	user := int64(7)
	list, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &user})
	if err != nil || list.TotalCount != 1 || list.TotalAmount != 500 {
		t.Fatalf("repeated write: %+v %v", list, err)
	}
}

func (s *testEffects) PreviousEffects(_ context.Context, user int64, update string) ([]string, error) {
	var out []string
	for slot := 0; slot < 65; slot++ {
		key := fmt.Sprintf("%d:%s:%d", user, update, slot)
		if effect, ok := s.results[key]; ok {
			out = append(out, effect.result)
		}
	}
	return out, nil
}
