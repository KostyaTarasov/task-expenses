package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestProductAnalytics(t *testing.T) {
	p := analyticsDatabase(t)
	users := analyticsUsers(t, p, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	owner, other := users[0], users[1]
	tag := fmt.Sprintf("test_%d", owner)
	for _, source := range []string{tag, "second"} {
		if err := p.RecordProductStart(ctx, owner, "Пользователь", source); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Date(2026, time.January, 1, 10, 0, 0, 0, time.UTC)
	if _, err := p.pool.Exec(ctx, "UPDATE product_events SET occurred_at=$1 WHERE user_id=$2 AND kind='start'", day, owner); err != nil {
		t.Fatal(err)
	}
	input := domain.CreateExpense{UserID: owner, Amount: 1000, Category: domain.Transport, SpentAt: day}
	first, err := p.CreateExpense(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	category := domain.Food
	for i := 0; i < 2; i++ {
		if _, err := p.UpdateExpense(ctx, first.ID, &owner, domain.UpdateExpense{Category: &category}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.UndoExpense(ctx, first.ID, other); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("чужая отмена: %v", err)
	}
	if _, err := p.UndoExpense(ctx, first.ID, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UndoExpense(ctx, first.ID, owner); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("повторная отмена: %v", err)
	}
	for _, offset := range []int{7, 29, 30} {
		expense, err := p.CreateExpense(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.pool.Exec(ctx, "UPDATE expenses SET created_at=$1 WHERE id=$2 AND user_id=$3", day.AddDate(0, 0, offset), expense.ID, owner); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.pool.Exec(ctx, "UPDATE product_events SET occurred_at=$1 WHERE user_id=$2 AND kind='first_expense'", day.Add(time.Hour), owner); err != nil {
		t.Fatal(err)
	}
	var startCount, firstCount, undoCount, fixCount int
	var sourceTag string
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind='start'),
		count(*) FILTER (WHERE kind='first_expense'), count(*) FILTER (WHERE kind='undo'),
		count(*) FILTER (WHERE kind='category_fix'), max(source_tag)
		FROM product_events WHERE user_id = $1 OR user_id = $2`, owner, other).
		Scan(&startCount, &firstCount, &undoCount, &fixCount, &sourceTag); err != nil {
		t.Fatal(err)
	}
	if startCount != 1 || firstCount != 1 || undoCount != 1 || fixCount != 1 || sourceTag != tag {
		t.Fatalf("события: старт=%d трата=%d отмена=%d категория=%d метка=%q", startCount, firstCount, undoCount, fixCount, sourceTag)
	}
	report, err := os.ReadFile("../../../deploy/product_activation.sql")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := p.pool.Query(ctx, string(report))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var source string
		var reportTag *string
		var starts, firstExpenses, fullD0, d0, fullD7, d7, fullD30, d30 int
		if err := rows.Scan(&source, &reportTag, &starts, &firstExpenses, &fullD0, &d0, &fullD7, &d7, &fullD30, &d30); err != nil {
			t.Fatal(err)
		}
		if reportTag != nil && *reportTag == tag {
			found = true
			if source != "external" || starts != 1 || firstExpenses != 1 || fullD0 != 1 || d0 != 1 || fullD7 != 1 || d7 != 1 || fullD30 != 1 || d30 != 1 {
				t.Fatalf("отчёт: %s %d %d %d/%d %d/%d %d/%d", source, starts, firstExpenses, d0, fullD0, d7, fullD7, d30, fullD30)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatalf("нет строки для метки %q", tag)
	}
}
