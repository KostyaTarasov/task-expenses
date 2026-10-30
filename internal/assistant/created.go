package assistant

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
)

type createdEntriesKey struct{}

type CreatedEntries struct {
	mu       sync.Mutex
	expenses []int64
	incomes  []int64
}

func WithCreatedEntries(ctx context.Context) (context.Context, *CreatedEntries) {
	created := &CreatedEntries{}
	return context.WithValue(ctx, createdEntriesKey{}, created), created
}

func (c *CreatedEntries) IDs() ([]int64, []int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]int64(nil), c.expenses...), append([]int64(nil), c.incomes...)
}

func recordCreatedEntries(ctx context.Context, calls []llm.ToolCall, results []llm.Message) {
	created, ok := ctx.Value(createdEntriesKey{}).(*CreatedEntries)
	if !ok {
		return
	}
	created.mu.Lock()
	defer created.mu.Unlock()
	for i, call := range calls {
		if i >= len(results) {
			break
		}
		var result struct {
			ID      int64  `json:"id"`
			Error   string `json:"error"`
			Expense struct {
				ID int64 `json:"id"`
			} `json:"expense"`
		}
		if json.Unmarshal([]byte(results[i].Content), &result) != nil || result.Error != "" {
			continue
		}
		switch {
		case call.Function.Name == "add_expense" && result.ID > 0:
			created.expenses = append(created.expenses, result.ID)
		case call.Function.Name == "add_income" && result.ID > 0:
			created.incomes = append(created.incomes, result.ID)
		case call.Function.Name == "split_bill" && result.Expense.ID > 0:
			created.expenses = append(created.expenses, result.Expense.ID)
		}
	}
}
