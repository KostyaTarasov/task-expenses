//go:build integration

package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func limitNotificationStore(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	root, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("limit_notifications_%d", time.Now().UnixNano())
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := root.pool.Exec(ctx, `CREATE SCHEMA `+identifier); err != nil {
		root.Close()
		t.Fatal(err)
	}
	config := root.pool.Config().Copy()
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	store := &Store{pool: pool}
	t.Cleanup(func() {
		store.Close()
		if _, err := root.pool.Exec(context.Background(), `DROP SCHEMA `+identifier+` CASCADE`); err != nil {
			t.Error(err)
		}
		root.Close()
	})
	_, err = pool.Exec(ctx, `CREATE TABLE users (telegram_id BIGINT PRIMARY KEY,name TEXT NOT NULL,created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		weekly_digest_enabled BOOLEAN NOT NULL DEFAULT FALSE,entry_reminder_zone TEXT);
		CREATE TABLE expenses (id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,user_id BIGINT NOT NULL REFERENCES users(telegram_id),
		amount BIGINT NOT NULL,category TEXT NOT NULL,spent_at DATE NOT NULL,comment TEXT NOT NULL DEFAULT '',
		account_id BIGINT,account_amount BIGINT,transfer_id BIGINT,created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),source JSONB);`)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../../../migrations/041_category_limits.up.sql", "../../../migrations/042_category_limit_notifications.up.sql", "../../../migrations/073_category_limit_currency.up.sql"} {
		migration, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(migration)); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	return store
}

type limitNotificationSink struct {
	messages chan domain.CategoryLimitNotification
	release  chan struct{}
}

func (n *limitNotificationSink) NotifyCategoryLimit(ctx context.Context, message domain.CategoryLimitNotification) error {
	select {
	case n.messages <- message:
	case <-ctx.Done():
		return ctx.Err()
	}
	if message.Level == 80 && message.Category == domain.Food && n.release != nil {
		select {
		case <-n.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func TestLimitEventsWakeOnlyAfterExpenseCommitAndKeepRecipientsIsolated(t *testing.T) {
	store := limitNotificationStore(t)
	ctx := context.Background()
	for _, id := range []int64{1, 2, 3} {
		if err := store.UpsertUser(ctx, id, "limit test"); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetNotificationZone(ctx, 1, "UTC"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetNotificationZone(ctx, 2, "UTC"); err != nil {
		t.Fatal(err)
	}
	sink := &limitNotificationSink{messages: make(chan domain.CategoryLimitNotification, 10), release: make(chan struct{})}
	service := budget.New(store, time.UTC).WithLimitNotifications(store, sink)
	for _, limit := range []domain.CategoryLimit{{UserID: 1, Category: domain.Food, Amount: 100000}, {UserID: 2, Category: domain.Food, Amount: 100000000}} {
		if err := service.SetCategoryLimit(ctx, limit); err != nil {
			t.Fatal(err)
		}
	}
	start := func() func() {
		workCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		var workErr error
		go func() { workErr = service.RunLimitNotifications(workCtx); close(done) }()
		var once sync.Once
		stop := func() {
			once.Do(func() {
				cancel()
				select {
				case <-done:
					if workErr != nil && !errors.Is(workErr, context.Canceled) {
						t.Error(workErr)
					}
				case <-time.After(5 * time.Second):
					t.Error("worker did not stop")
				}
			})
		}
		t.Cleanup(stop)
		return stop
	}
	stop, stopOther := start(), start()
	waitEmpty := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			var count int
			if err := store.pool.QueryRow(ctx, `SELECT count(*) FROM category_limit_events`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count == 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("events did not drain")
	}
	receive := func(level int, category domain.Category, spent domain.Money) {
		t.Helper()
		select {
		case message := <-sink.messages:
			if message.UserID != 1 || message.Level != level || message.Category != category || message.Spent != spent {
				t.Fatalf("wrong recipient or amount: %+v", message)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no notification after committed expense")
		}
	}
	add := func(user int64, amount domain.Money) domain.Expense {
		t.Helper()
		entry, err := store.CreateExpense(ctx, domain.CreateExpense{UserID: user, Amount: amount, Category: domain.Food, SpentAt: time.Now().UTC()})
		if err != nil {
			t.Fatal(err)
		}
		return entry
	}
	waitEmpty()
	add(2, 9999999)
	add(3, 9999999)
	waitEmpty()
	rollback := errors.New("rollback")
	if err := store.Atomic(ctx, func(txCtx context.Context) error {
		if _, err := store.CreateExpense(txCtx, domain.CreateExpense{UserID: 1, Amount: 80000, Category: domain.Food, SpentAt: time.Now().UTC()}); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	waitEmpty()
	first := add(1, 80000)
	receive(80, domain.Food, 80000)
	add(1, 20000)
	close(sink.release)
	receive(100, domain.Food, 100000)
	waitEmpty()
	stop()
	stopOther()
	stop = start()
	add(1, 1)
	waitEmpty()
	if err := service.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 1, Category: domain.Transport, Amount: 100000}); err != nil {
		t.Fatal(err)
	}
	transport, user := domain.Transport, int64(1)
	if _, err := store.UpdateExpense(ctx, first.ID, &user, domain.UpdateExpense{Category: &transport}); err != nil {
		t.Fatal(err)
	}
	receive(80, domain.Transport, 80000)
	waitEmpty()
	stop()
	if _, err := store.pool.Exec(ctx, `SELECT queue_category_limit_event($1,$2,$3)`, user, transport, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := service.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 1, Category: transport, Amount: 0}); err != nil {
		t.Fatal(err)
	}
	stop = start()
	waitEmpty()
	stop()
	select {
	case message := <-sink.messages:
		t.Fatalf("unexpected or duplicate notification: %+v", message)
	default:
	}
	for _, path := range []string{"../../../migrations/042_category_limit_notifications.down.sql", "../../../migrations/042_category_limit_notifications.up.sql"} {
		migration, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.pool.Exec(ctx, string(migration)); err != nil {
			t.Fatalf("migration %s: %v", path, err)
		}
	}
}

func TestLimitEventLeaseAndRetryWakeWithoutNewExpenses(t *testing.T) {
	store := limitNotificationStore(t)
	ctx := context.Background()
	if err := store.UpsertUser(ctx, 1, "retry test"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 1, Category: domain.Food, Amount: 100000}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateExpense(ctx, domain.CreateExpense{UserID: 1, Amount: 80000, Category: domain.Food, SpentAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	event, ok, err := store.ClaimLimitEvent(ctx, "first", now, now.Add(100*time.Millisecond))
	if err != nil || !ok {
		t.Fatalf("claim=%+v %t %v", event, ok, err)
	}
	if err := store.FinishLimitEvent(ctx, event, "wrong", 100, time.Time{}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("wrong token=%v", err)
	}
	if _, ok, err := store.ClaimLimitEvent(ctx, "duplicate", now, now.Add(time.Minute)); err != nil || ok {
		t.Fatalf("duplicate=%t %v", ok, err)
	}
	work, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	attempts := 0
	go func() {
		done <- store.WatchLimitEvents(work, func(ctx context.Context) error {
			now := time.Now()
			event, ok, err := store.ClaimLimitEvent(ctx, "resumed", now, now.Add(time.Minute))
			if err != nil || !ok {
				return err
			}
			attempts++
			if attempts == 1 {
				return store.FinishLimitEvent(ctx, event, "resumed", 0, now.Add(100*time.Millisecond))
			}
			if err := store.FinishLimitEvent(ctx, event, "resumed", 80, time.Time{}); err != nil {
				return err
			}
			cancel()
			return nil
		})
	}()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("watch=%v", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts=%d", attempts)
	}
	level, err := store.SentLimitLevel(ctx, event)
	if err != nil || level != 80 {
		t.Fatalf("level=%d %v", level, err)
	}
}
