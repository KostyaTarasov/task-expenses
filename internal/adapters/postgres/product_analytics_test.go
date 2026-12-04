package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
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
		if _, err := p.RecordProductStart(ctx, owner, "Пользователь", source); err != nil {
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

func TestRecordPhotoIntentStatement(t *testing.T) {
	p := analyticsDatabase(t)
	ctx := context.Background()
	key := fmt.Sprintf("statement-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		if _, err := p.pool.Exec(ctx, `DELETE FROM anonymous_product_events WHERE event_key=$1`, key); err != nil {
			t.Error(err)
		}
	})
	if err := p.RecordPhotoIntent(ctx, key, "statement", domain.Date{Time: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	var choice string
	if err := p.pool.QueryRow(ctx, `SELECT choice FROM anonymous_product_events WHERE event_key=$1 AND kind='photo_intent'`, key).Scan(&choice); err != nil || choice != "statement" {
		t.Fatalf("choice=%q err=%v", choice, err)
	}
}

func TestStatementPhotoIntentMigrationDownWithRecordedEvent(t *testing.T) {
	p := analyticsDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		rollbackCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := tx.Rollback(rollbackCtx); err != nil {
			t.Error(err)
		}
	}()

	key := fmt.Sprintf("statement-down-%d", time.Now().UnixNano())
	if _, err := tx.Exec(ctx, `INSERT INTO anonymous_product_events (event_key,kind,choice,occurred_on)
		VALUES ($1,'photo_intent','statement',$2::date)`, key, time.Now().UTC().Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile("../../../migrations/081_statement_photo_intent.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, string(down)); err != nil {
		t.Fatalf("откат миграции после события statement: %v", err)
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM anonymous_product_events WHERE event_key=$1 AND kind='photo_intent')`, key).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("событие statement осталось после отката миграции")
	}
}

func TestAnonymousProductEventsAreDeduplicated(t *testing.T) {
	p := analyticsDatabase(t)
	users := analyticsUsers(t, p, 2)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	day := domain.Date{Time: now}
	key := fmt.Sprint(users[0])
	t.Cleanup(func() {
		if _, err := p.pool.Exec(ctx, `DELETE FROM anonymous_product_events WHERE event_key=$1 OR event_key IN (
			SELECT md5('receipt-expiry:' || id) FROM receipt_drafts WHERE user_id=$2)`, key, users[0]); err != nil {
			t.Error(err)
		}
	})
	s := receipt.New(p)
	create := func() domain.ReceiptCollaborationView {
		t.Helper()
		draft, err := s.Create(ctx, users[0], domain.ReceiptInput{Currency: "RUB", Total: 100, Participants: []string{"Я"}})
		if err != nil {
			t.Fatal(err)
		}
		view, err := s.StartCollaboration(ctx, draft.ID, users[0], draft.Revision, "equal")
		if err != nil {
			t.Fatal(err)
		}
		view, err = s.AddCollaborationParticipant(ctx, draft.ID, users[0], view.Revision, users[1], "Гость")
		if err != nil {
			t.Fatal(err)
		}
		view, err = s.PublishCollaboration(ctx, draft.ID, users[0], view.Revision)
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	active, completed := create(), create()
	if _, err := p.pool.Exec(ctx, `UPDATE receipt_drafts SET status='committed', result='{}'::jsonb WHERE id=$1 AND user_id=$2`, completed.ReceiptID, users[0]); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := p.RecordPhotoIntent(ctx, key, "split", day); err != nil {
			t.Fatal(err)
		}
		if err := p.RecordExpiredReceipts(ctx, active.ExpiresAt.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM anonymous_product_events
		WHERE event_key IN ($1,md5('receipt-expiry:' || $2),md5('receipt-expiry:' || $3))`,
		key, active.ReceiptID, completed.ReceiptID).Scan(&count); err != nil || count != 2 {
		t.Fatalf("expected one photo choice and one expiry, got %d, err=%v", count, err)
	}
}
