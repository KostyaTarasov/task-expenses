package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestRepositoryScopesExpenseOperationsByUser(t *testing.T) {
	repo := New()
	ctx := context.Background()
	expense, err := repo.CreateExpense(ctx, domain.CreateExpense{
		UserID:   10,
		Amount:   1250,
		Category: domain.Food,
		SpentAt:  time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	otherUserID := int64(11)

	if _, err := repo.GetExpense(ctx, expense.ID, &otherUserID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetExpense error = %v, want not found for another user", err)
	}
	if _, err := repo.UpdateExpense(ctx, expense.ID, &otherUserID, domain.UpdateExpense{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("UpdateExpense error = %v, want not found for another user", err)
	}
	if _, err := repo.DeleteExpense(ctx, expense.ID, &otherUserID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("DeleteExpense error = %v, want not found for another user", err)
	}

	list, err := repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &otherUserID})
	if err != nil {
		t.Fatal(err)
	}
	if list.TotalCount != 0 || list.TotalAmount != 0 {
		t.Fatalf("other user's list = %+v, want empty result", list)
	}
}

func TestCreateOperationEditSessionRemovesOnlyExpired(t *testing.T) {
	repo := New()
	ctx := context.Background()
	now := time.Now()
	expired, err := repo.CreateOperationEditSession(ctx, 10, nil, nil, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	active, err := repo.CreateOperationEditSession(ctx, 11, nil, nil, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	repo.mu.Lock()
	_, expiredExists := repo.editSessions[expired]
	_, activeExists := repo.editSessions[active]
	repo.mu.Unlock()
	if expiredExists || !activeExists {
		t.Fatalf("expired session exists=%v, active session exists=%v", expiredExists, activeExists)
	}
}
