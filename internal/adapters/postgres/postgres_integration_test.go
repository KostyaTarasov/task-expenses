//go:build integration

package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAtomicRollsBackExpenseAndDebt(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	p, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	user := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, user, "atomic test"); err != nil {
		t.Fatal(err)
	}
	var expenseID int64
	stop := errors.New("rollback")
	err = p.Atomic(ctx, func(txCtx context.Context) error {
		expense, err := p.CreateExpense(txCtx, domain.CreateExpense{UserID: user, Amount: 100, Category: domain.Food, SpentAt: time.Now()})
		if err != nil {
			return err
		}
		expenseID = expense.ID
		_, err = p.CreateDebt(txCtx, domain.CreateDebt{UserID: user, Direction: domain.OwedToMe, Counterparty: "test", Amount: 100, LentAt: time.Now()})
		if err != nil {
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("transaction err = %v", err)
	}
	if _, err := p.GetExpense(ctx, expenseID, &user); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expense survived rollback: %v", err)
	}
	debts, err := p.ListDebts(ctx, domain.DebtFilter{UserID: user, IncludeClosed: true})
	if err != nil || len(debts) != 0 {
		t.Fatalf("debts survived rollback: %+v, err = %v", debts, err)
	}
}

func TestPostgresCRUDAndIsolation(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	p, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	stamp := time.Now().UnixNano()
	first, second := stamp, stamp+1
	if err := p.UpsertUser(context.Background(), first, "first"); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertUser(context.Background(), second, "second"); err != nil {
		t.Fatal(err)
	}
	e, err := p.CreateExpense(context.Background(), domain.CreateExpense{UserID: first, Amount: 100, Category: domain.Food, SpentAt: time.Now(), Comment: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.GetExpense(context.Background(), e.ID, &second); err != domain.ErrNotFound {
		t.Fatalf("other user can read: %v", err)
	}
	list, err := p.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: &first})
	if err != nil || list.TotalCount < 1 || list.TotalAmount < 100 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if _, err := p.DeleteExpense(context.Background(), e.ID, &first); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresGroceryCategoryStoresAndFiltersSeparately(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	userID := time.Now().UnixNano()
	if err = p.UpsertUser(ctx, userID, "Категории"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := p.pool.Exec(ctx, `DELETE FROM expenses WHERE user_id=$1`, userID); err != nil {
			t.Error(err)
		}
		if _, err := p.pool.Exec(ctx, `DELETE FROM users WHERE telegram_id=$1`, userID); err != nil {
			t.Error(err)
		}
	}()
	for _, category := range []domain.Category{domain.Food, domain.Housing, domain.Shopping} {
		if _, err = p.CreateExpense(ctx, domain.CreateExpense{UserID: userID, Amount: 10000, Category: category, SpentAt: time.Now(), Comment: "Проверка"}); err != nil {
			t.Fatal(err)
		}
	}
	category := domain.Food
	result, err := p.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID, Category: &category})
	if err != nil || result.TotalCount != 1 || result.TotalAmount != 10000 || result.Items[0].Category != domain.Food {
		t.Fatalf("grocery filter=%+v err=%v", result, err)
	}
	all, err := p.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || all.TotalCount != 3 || all.TotalAmount != 30000 {
		t.Fatalf("other categories changed: %+v err=%v", all, err)
	}
}

func TestAuditEffectTransactionsReplayAndRollback(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	user := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, user, "audit effects"); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	committedError := func(err error) string {
		if err == nil {
			return "saved: pending"
		}
		return "saved: " + err.Error()
	}
	run := func(ctx context.Context) string {
		calls.Add(1)
		record, err := p.CreateExpense(ctx, domain.CreateExpense{UserID: user, Amount: 500, Category: domain.Food, SpentAt: time.Now()})
		if err != nil {
			t.Error(err)
			return "error"
		}
		raw, err := json.Marshal(record)
		if err != nil {
			t.Error(err)
		}
		return string(raw)
	}
	results := make(chan string, 2)
	var workers sync.WaitGroup
	for i := 0; i < 2; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			result, err := p.ExecuteEffect(ctx, user, "same-update", 0, "same-command", run, committedError)
			if err != nil {
				t.Error(err)
			}
			results <- result
		}()
	}
	workers.Wait()
	close(results)
	previous := ""
	for result := range results {
		if previous != "" && result != previous {
			t.Fatal("replay result changed")
		}
		previous = result
	}
	if calls.Load() != 1 {
		t.Fatal("effect executed twice")
	}
	if _, err := p.ExecuteEffect(ctx, user, "same-update", 0, "different-command", run, committedError); err == nil {
		t.Fatal("changed replay executed")
	}
	notified := false
	_, err = p.ExecuteEffect(ctx, user, "rollback", 0, "command", func(ctx context.Context) string {
		if _, err := p.CreateExpense(ctx, domain.CreateExpense{UserID: user, Amount: 700, Category: domain.Food, SpentAt: time.Now()}); err != nil {
			t.Error(err)
		}
		if err := domain.AfterCommit(ctx, func() error { notified = true; return nil }); err != nil {
			t.Error(err)
		}
		if _, err := p.db(ctx).Exec(ctx, `SELECT 1/0`); err == nil {
			t.Error("expected database error")
		}
		return "failed"
	}, committedError)
	if err == nil || notified {
		t.Fatal("rolled-back command notified user")
	}
	deliveryFailure := errors.New("delivery failed")
	failureResult, err := p.ExecuteEffect(ctx, user, "notification", 0, "command", func(ctx context.Context) string {
		if err := domain.AfterCommit(ctx, func() error { return deliveryFailure }); err != nil {
			t.Error(err)
		}
		return "saved"
	}, committedError)
	if err != nil || failureResult != "saved: delivery failed" {
		t.Fatalf("failed notification result = %q, err = %v", failureResult, err)
	}
	replayed, err := p.ExecuteEffect(ctx, user, "notification", 0, "command", func(context.Context) string {
		t.Fatal("notification effect ran again")
		return ""
	}, committedError)
	if err != nil || replayed != failureResult {
		t.Fatalf("replayed notification result = %q, err = %v", replayed, err)
	}
	list, err := p.ListExpenses(ctx, domain.ExpenseFilter{UserID: &user})
	if err != nil || list.TotalCount != 1 || list.TotalAmount != 500 {
		t.Fatalf("partial effect committed: %+v %v", list, err)
	}
}

func TestAuditSourcePersistsAsExactMoney(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	user := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, user, "source"); err != nil {
		t.Fatal(err)
	}
	source := &domain.OperationSource{Amount: 500, Currency: "GEL", Rate: 3000000000, Date: domain.Date{Time: time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)}}
	record, err := p.CreateExpense(ctx, domain.CreateExpense{UserID: user, Amount: 15000, Category: domain.Food, SpentAt: source.Date.Time, Source: source})
	if err != nil || record.Source == nil || record.Source.Amount != 500 || record.Source.Rate != source.Rate {
		t.Fatalf("source=%+v error=%v", record.Source, err)
	}
	comment := "changed"
	if _, err := p.UpdateExpense(ctx, record.ID, &user, domain.UpdateExpense{Comment: &comment}); err != nil {
		t.Fatal(err)
	}
	record, err = p.GetExpense(ctx, record.ID, &user)
	if err != nil || record.Source == nil || record.Source.Amount != 500 {
		t.Fatal("source changed with comment", err)
	}
}

func TestAuditInboxSurvivesRestartAndSerializesEachUser(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	botID := time.Now().UnixNano()
	updates := []domain.TelegramUpdate{{ID: 1, UserID: 7, Payload: []byte(`{"update_id":1}`)}, {ID: 2, UserID: 7, Payload: []byte(`{"update_id":2}`)}, {ID: 3, UserID: 7, Priority: 1, Payload: []byte(`{"update_id":3}`)}, {ID: 4, UserID: 8, Payload: []byte(`{"update_id":4}`)}}
	if err := p.QueueUpdates(ctx, botID, updates, 5); err != nil {
		t.Fatal(err)
	}
	if err := p.QueueUpdates(ctx, botID, updates, 5); err != nil {
		t.Fatal(err)
	}
	if offset, err := p.PollOffset(ctx, botID); err != nil || offset != 5 {
		t.Fatal(offset, err)
	}
	first, ok, err := p.ClaimUpdate(ctx, botID, 0)
	if err != nil || !ok || first.ID != 1 {
		t.Fatal(first, err)
	}
	second, ok, err := p.ClaimUpdate(ctx, botID, 0)
	if err != nil || !ok || second.ID != 4 {
		t.Fatal("same user processed concurrently", second, err)
	}
	fast, ok, err := p.ClaimUpdate(ctx, botID, 1)
	if err != nil || !ok || fast.ID != 3 {
		t.Fatal("menu blocked by AI", fast, err)
	}
	if err := p.RecoverUpdates(ctx, botID); err != nil {
		t.Fatal(err)
	}
	replay, ok, err := p.ClaimUpdate(ctx, botID, 0)
	if err != nil || !ok || replay.ID != 1 {
		t.Fatal("pending update lost", replay, err)
	}
	if err := p.FinishUpdate(ctx, botID, 1); err != nil {
		t.Fatal(err)
	}
	next, ok, err := p.ClaimUpdate(ctx, botID, 0)
	if err != nil || !ok || next.ID != 2 {
		t.Fatal(next, err)
	}
}

func TestOperationSourceMigrationDoesNotTrustMalformedComments(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE expenses(id bigint,amount bigint,spent_at date,comment text); CREATE TEMP TABLE incomes(id bigint,amount bigint,received_at date,comment text);
 INSERT INTO expenses VALUES(1,15000,'2026-10-28','кофе (5.00 GEL по курсу ЦБ 30)'),(2,15000,'2026-10-28','кофе (5.00 GEL по курсу ЦБ 20)'),(3,15000,'2026-10-28','без исходной суммы'),(4,15000,'2026-10-28','кофе (5.00 GEL по курсу ЦБ 30..)');`); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../../migrations/032_operation_source.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, string(migration)); err != nil {
		t.Fatal("unsafe migration", err)
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM expenses WHERE source IS NOT NULL`).Scan(&count); err != nil || count != 1 {
		t.Fatal("guessed original amounts", count, err)
	}
	var source domain.OperationSource
	if err := tx.QueryRow(ctx, `SELECT source FROM expenses WHERE id=1`).Scan(&source); err != nil || source.Amount != 500 || source.Currency != "GEL" || source.Rate != 3000000000 {
		t.Fatalf("source=%+v error=%v", source, err)
	}
}

func TestReceiptDebtExpenseMigrationPreservesUnlinkedBalance(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := t.Context()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Rollback(ctx); err != nil {
			t.Error(err)
		}
	}()
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE expenses(id bigint PRIMARY KEY, user_id bigint, spent_at date, comment text);
		CREATE TEMP TABLE debts(id bigint PRIMARY KEY, creditor_id bigint, debtor_id bigint, lent_at date, status text, comment text, debtor_paid_for boolean);
		CREATE TEMP TABLE receipt_drafts(id text, user_id bigint, collaboration jsonb);
		INSERT INTO expenses VALUES (21,2,'2026-11-10','Первый расход'), (31,3,'2026-11-10','Исправленный комментарий');
		INSERT INTO debts VALUES (20,1,2,'2026-11-10','confirmed','',false),
			(30,1,3,'2026-11-10','confirmed','',false), (40,1,4,'2026-11-10','confirmed','',false);
		INSERT INTO receipt_drafts VALUES ('00000000000000000000000000000001',1,
			'{"members":[{"user_id":2,"debt_id":20,"expense_id":21},{"user_id":3,"debt_id":30},{"user_id":4,"debt_id":40,"expense_id":41}]}');
	`); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../../migrations/068_receipt_debt_expense.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		debtID, expenseID int64
		paidFor           bool
	}{
		{20, 21, true},
		{30, 0, false},
		{40, 0, true},
	} {
		var link int64
		var paidFor bool
		if err := tx.QueryRow(ctx, `SELECT COALESCE(receipt_expense_id,0), debtor_paid_for FROM debts WHERE id=$1`, tc.debtID).Scan(&link, &paidFor); err != nil {
			t.Fatal(err)
		}
		if link != tc.expenseID || paidFor != tc.paidFor {
			t.Fatalf("debt %d: expense = %d, paid for = %v", tc.debtID, link, paidFor)
		}
	}
}

func TestEffectAllowsParallelCapitalReadsOnOneTransaction(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	user := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, user, "parallel effect"); err != nil {
		t.Fatal(err)
	}
	expenses := budget.New(p, time.UTC).WithAccounts(p)
	investments := invest.New(p, nil, time.Minute, time.UTC).WithAccounts(expenses)
	result, err := p.ExecuteEffect(ctx, user, "parallel-capital", 0, "capital", func(ctx context.Context) string {
		if _, _, err := investments.CapitalForUser(ctx, user, expenses); err != nil {
			t.Error(err)
			return "failed"
		}
		return "ok"
	}, func(err error) string { return err.Error() })
	if err != nil || result != "ok" {
		t.Fatalf("parallel transaction failed: %s %v", result, err)
	}
}

func TestRuntimeRoleHasDataAccessWithoutOwnership(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var exists bool
	if err := p.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_roles WHERE rolname='app_runtime')`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Skip("runtime role has not been provisioned")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.User = "app_runtime"
	cfg.ConnConfig.Password = "ci-only-runtime"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	runtime := &Store{pool: pool}
	user := time.Now().UnixNano()
	if err := runtime.UpsertUser(ctx, user, "runtime role"); err != nil {
		t.Fatal(err)
	}
	var super, createRole, createDB bool
	if err := pool.QueryRow(ctx, `SELECT rolsuper,rolcreaterole,rolcreatedb FROM pg_roles WHERE rolname=current_user`).Scan(&super, &createRole, &createDB); err != nil || super || createRole || createDB {
		t.Fatal("excessive runtime privileges", err)
	}
	if _, err := runtime.CreateExpense(ctx, domain.CreateExpense{UserID: user, Amount: 500, Category: domain.Food, SpentAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE public.audit_unexpected_table(id bigint)`); err == nil {
		t.Fatal("runtime can create tables")
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE expenses ADD COLUMN audit_unexpected_column text`); err == nil {
		t.Fatal("runtime owns application tables")
	}
}

func TestInboxFloodDoesNotBlockOtherPeopleOrHelp(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	botID := time.Now().UnixNano()
	updates := []domain.TelegramUpdate{}
	for i := int64(1); i <= 20; i++ {
		updates = append(updates, domain.TelegramUpdate{ID: i, UserID: 7, Payload: []byte(`{"update_id":1}`)})
	}
	updates = append(updates, domain.TelegramUpdate{ID: 21, UserID: 8, Payload: []byte(`{}`)}, domain.TelegramUpdate{ID: 22, UserID: 7, Priority: 2, Payload: []byte(`{}`)})
	if err := p.QueueUpdates(ctx, botID, updates, 23); err != nil {
		t.Fatal(err)
	}
	var admitted, notices int
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE user_id=7 AND priority=0 AND NOT rejected),count(*) FILTER(WHERE rejected AND state='pending') FROM telegram_inbox WHERE bot_id=$1`, botID).Scan(&admitted, &notices); err != nil || admitted != 5 || notices != 1 {
		t.Fatal("unbounded user queue", admitted, notices, err)
	}
	first, ok, err := p.ClaimUpdate(ctx, botID, 0)
	if err != nil || !ok || first.UserID != 7 {
		t.Fatal(first, err)
	}
	other, ok, err := p.ClaimUpdate(ctx, botID, 0)
	if err != nil || !ok || other.UserID != 8 {
		t.Fatal("other user blocked", other, err)
	}
	help, ok, err := p.ClaimUpdate(ctx, botID, 2)
	if err != nil || !ok || help.ID != 22 {
		t.Fatal("help blocked", help, err)
	}
}

func TestAcquireBotAcceptsNumericIDAndReleasesExclusiveLock(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	first, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	const botID int64 = 8965042426
	release, _, err := first.AcquireBot(ctx, botID)
	if err != nil {
		t.Fatalf("numeric bot ID rejected: %v", err)
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	if unexpected, _, err := second.AcquireBot(ctx, botID); err == nil {
		unexpected()
		t.Fatal("second instance acquired the same bot lock")
	}
	other, _, err := second.AcquireBot(ctx, botID+1)
	if err != nil {
		t.Fatal(err)
	}
	other()
	release()
	release = nil
	next, _, err := second.AcquireBot(ctx, botID)
	if err != nil {
		t.Fatalf("released lock remains held: %v", err)
	}
	next()
}

func TestHoldingSalesStoreScopeAndKeepAccount(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	p, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	user, other := time.Now().UnixNano(), time.Now().UnixNano()+1
	for _, id := range []int64{user, other} {
		if err := p.UpsertUser(ctx, id, "sales"); err != nil {
			t.Fatal(err)
		}
	}
	account, err := p.CreateAccount(ctx, domain.CreateAccount{UserID: user, Name: "Биржа", Currency: "USD", OpenedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	sale, err := p.CreateHoldingSale(ctx, domain.CreateHoldingSale{UserID: user, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 10000000, Proceeds: 30000, Currency: domain.USD, SoldAt: day, AccountID: &account.ID})
	if err != nil || sale.ID == 0 || sale.AccountID == nil || *sale.AccountID != account.ID || !sale.SoldAt.Equal(day) {
		t.Fatalf("sale=%+v err=%v", sale, err)
	}
	if mine, err := p.ListHoldingSales(ctx, &user); err != nil || len(mine) != 1 || mine[0].Proceeds != 30000 {
		t.Fatalf("own sales=%+v err=%v", mine, err)
	}
	if theirs, err := p.ListHoldingSales(ctx, &other); err != nil || len(theirs) != 0 {
		t.Fatalf("other user sees sales=%+v err=%v", theirs, err)
	}
	if _, err := p.DeleteAccount(ctx, account.ID, &user); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("account with a sale must not be deleted: %v", err)
	}
	if _, err := p.DeleteHoldingSale(ctx, sale.ID, &other); !errors.Is(err, domain.ErrSaleNotFound) {
		t.Fatalf("other user deleted a sale: %v", err)
	}
	if _, err := p.DeleteHoldingSale(ctx, sale.ID, &user); err != nil {
		t.Fatal(err)
	}
	if _, err := p.DeleteHoldingSale(ctx, sale.ID, &user); !errors.Is(err, domain.ErrSaleNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestOperationTotalsAndLimitsMatchSummaryAndScope(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	p, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	user, other := time.Now().UnixNano(), time.Now().UnixNano()+1
	for _, id := range []int64{user, other} {
		if err := p.UpsertUser(ctx, id, "totals test"); err != nil {
			t.Fatal(err)
		}
	}
	day := func(month time.Month, d int) time.Time { return time.Date(2025, month, d, 0, 0, 0, 0, time.UTC) }
	for _, e := range []domain.CreateExpense{
		{UserID: user, Amount: 10050, Category: domain.Food, SpentAt: day(time.January, 31), Comment: "Пятёрочка"},
		{UserID: user, Amount: 5000, Category: domain.Food, SpentAt: day(time.January, 31), Comment: "Пятёрочка"},
		{UserID: user, Amount: 20000, Category: domain.Transport, SpentAt: day(time.February, 1)},
		{UserID: user, Amount: 777, Category: domain.Food, SpentAt: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)},
		{UserID: other, Amount: 99900, Category: domain.Food, SpentAt: day(time.February, 1)},
	} {
		if _, err := p.CreateExpense(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.CreateIncome(ctx, domain.CreateIncome{UserID: user, Amount: 1500000, Category: domain.Salary, ReceivedAt: day(time.February, 10)}); err != nil {
		t.Fatal(err)
	}
	from, to := day(time.January, 1), day(time.December, 31)
	filter := domain.SummaryFilter{UserID: &user, From: &from, To: &to}
	expenses, err := p.OperationTotals(ctx, filter, false)
	if err != nil {
		t.Fatal(err)
	}
	var expense domain.Money
	for _, total := range expenses {
		expense += total.Amount
	}
	if len(expenses) != 2 || expense != 35050 {
		t.Fatalf("expenses = %+v", expenses)
	}
	for _, total := range expenses {
		if total.Category == string(domain.Food) && (total.Amount != 15050 || total.Comment != "Пятёрочка" || !total.Date.Equal(day(time.January, 31))) {
			t.Fatalf("food = %+v", total)
		}
	}
	incomes, err := p.OperationTotals(ctx, filter, true)
	if err != nil || len(incomes) != 1 || incomes[0].Amount != 1500000 {
		t.Fatalf("incomes = %+v, err = %v", incomes, err)
	}
	summary, err := p.Summary(ctx, filter)
	if err != nil || summary.IncomeAmount != incomes[0].Amount || summary.ExpenseAmount != expense {
		t.Fatalf("summary = %+v, expense %s, err = %v", summary, expense, err)
	}
	for _, limit := range []domain.CategoryLimit{{UserID: user, Category: domain.Food, Amount: 30000}, {UserID: user, Category: domain.Food, Amount: 40000}, {UserID: other, Category: domain.Food, Amount: 50000}} {
		if err := p.SetCategoryLimit(ctx, limit); err != nil {
			t.Fatal(err)
		}
	}
	if limits, err := p.CategoryLimits(ctx, &user); err != nil || len(limits) != 1 || limits[0] != (domain.CategoryLimit{UserID: user, Category: domain.Food, Amount: 40000, Currency: "RUB"}) {
		t.Fatalf("own limits = %+v, err = %v", limits, err)
	}
	gel := domain.CategoryLimit{UserID: user, Category: domain.Food, Amount: 1200, Currency: "GEL"}
	if err := p.SetCategoryLimitAndQueue(ctx, gel, time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if limits, err := p.CategoryLimits(ctx, &user); err != nil || len(limits) != 1 || limits[0] != gel {
		t.Fatalf("GEL limits = %+v, err = %v", limits, err)
	}
	if err := p.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: user, Category: domain.Food}); err != nil {
		t.Fatal(err)
	}
	if limits, err := p.CategoryLimits(ctx, &user); err != nil || len(limits) != 0 {
		t.Fatalf("limits after reset = %+v, err = %v", limits, err)
	}
	if limits, err := p.CategoryLimits(ctx, &other); err != nil || len(limits) != 1 {
		t.Fatalf("other limits = %+v, err = %v", limits, err)
	}
}

func TestPhotoUploadResultCurrency(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	owner := time.Now().UnixNano()
	if err := store.UpsertUser(ctx, owner, "synthetic photo status"); err != nil {
		t.Fatal(err)
	}
	usd := "USD"
	for i, tc := range []struct {
		name       string
		status     string
		outcome    string
		processing bool
		currency   *string
		want       string
	}{
		{"queued", "queued", "", false, nil, ""},
		{"processing", "processing", "", true, nil, ""},
		{"ready-without-currency", "ready", "ready", false, nil, ""},
		{"ready-with-currency", "ready", "ready", false, &usd, "USD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := fmt.Sprintf("%016x%016x", owner, i)
			var claimedAt *time.Time
			if tc.processing {
				now := time.Now()
				claimedAt = &now
			}
			if _, err := store.db(ctx).Exec(ctx, "INSERT INTO receipt_photo_requests (id,user_id,file_id,mime,intent,expires_at,outcome,claimed_at,currency) VALUES ($1,$2,'','image/jpeg','investments',now()+interval '1 hour',$3,$4,$5)", id, owner, tc.outcome, claimedAt, tc.currency); err != nil {
				t.Fatal(err)
			}
			if _, err := store.db(ctx).Exec(ctx, "INSERT INTO statement_photo_batches (id,user_id,photo_count,uploaded_at,expires_at,outcome,claimed_at,currency) VALUES ($1,$2,1,now(),now()+interval '1 hour',$3,$4,$5)", id, owner, tc.outcome, claimedAt, tc.currency); err != nil {
				t.Fatal(err)
			}
			for _, read := range []struct {
				name string
				get  func(context.Context, string, int64) (domain.PhotoUploadResult, error)
			}{{"investment", store.ReceiptPhotoResult}, {"statement", store.StatementPhotoResult}} {
				got, err := read.get(ctx, id, owner)
				if err != nil || got.Status != tc.status || got.Currency != tc.want {
					t.Errorf("%s: status=%q currency=%q err=%v", read.name, got.Status, got.Currency, err)
				}
				if _, err := read.get(ctx, id, owner+1); !errors.Is(err, domain.ErrReceiptNotFound) {
					t.Errorf("%s: unexpected result for another owner: %v", read.name, err)
				}
			}
		})
	}
}

func TestStatementDraftWritesOnlyOnConfirmation(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := budget.New(store, time.UTC)
	owner := time.Now().UnixNano()
	if err := svc.UpsertUser(ctx, owner, "synthetic statement"); err != nil {
		t.Fatal(err)
	}
	date := time.Now().UTC().Format("2006-01-02")
	rows := []domain.StatementDraftRow{
		{Kind: "expense", Amount: 12345, Currency: "RUB", Category: string(domain.Food), Date: date, Comment: "synthetic debit"},
		{Kind: "income", Amount: 12345, Currency: "RUB", Category: string(domain.Salary), Date: date, Comment: "synthetic credit"},
	}
	token, err := svc.SaveStatementDraft(ctx, owner, domain.StatementDraft{Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		expenses, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &owner})
		if err != nil || len(expenses.Items) != want {
			t.Fatalf("expenses=%d err=%v want=%d", len(expenses.Items), err, want)
		}
		incomes, err := store.ListIncomes(ctx, domain.IncomeFilter{UserID: &owner})
		if err != nil || len(incomes.Items) != want {
			t.Fatalf("incomes=%d err=%v want=%d", len(incomes.Items), err, want)
		}
	}
	check(0)
	if _, err := svc.GetStatementDraft(ctx, token, owner+1); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("another user could read: %v", err)
	}
	if err := svc.ConfirmStatementDraft(ctx, token, owner+1, rows, nil); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("another user could confirm: %v", err)
	}
	broken := append([]domain.StatementDraftRow(nil), rows...)
	broken[1].Amount = 0
	if err := svc.ConfirmStatementDraft(ctx, token, owner, broken, nil); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("invalid operation not rejected: %v", err)
	}
	check(0)
	rows[0].Amount = 32100
	outcomes := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { outcomes <- svc.ConfirmStatementDraft(ctx, token, owner, rows, nil) }()
	}
	for i := 0; i < 2; i++ {
		if err := <-outcomes; err != nil {
			t.Fatal(err)
		}
	}
	check(1)
	proof, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &owner})
	if err != nil || proof.Items[0].Amount != rows[0].Amount {
		t.Fatalf("edited amount was not saved: %+v %v", proof.Items, err)
	}
	read, err := svc.GetStatementDraft(ctx, token, owner)
	if err != nil || !read.Saved || len(read.Rows) != 0 {
		t.Fatalf("confirmation not stored or snapshot not cleared: %+v %v", read, err)
	}
	expired, err := svc.SaveStatementDraft(ctx, owner, domain.StatementDraft{Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db(ctx).Exec(ctx, "UPDATE statement_drafts SET expires_at=now()-interval '1 minute' WHERE token=$1", expired); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetStatementDraft(ctx, expired, owner); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("expired draft can be read: %v", err)
	}
	if err := svc.ConfirmStatementDraft(ctx, expired, owner, rows, nil); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("expired draft can be confirmed: %v", err)
	}
	check(1)
	subset := []domain.StatementDraftRow{rows[0], rows[1], rows[0]}
	review, err := svc.SaveStatementDraft(ctx, owner, domain.StatementDraft{Rows: subset})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		rows     []domain.StatementDraftRow
		excluded []int
	}{
		{rows[:1], []int{0, 0}},
		{rows, []int{3}},
		{rows, []int{-1}},
		{nil, []int{0, 1, 2}},
		{[]domain.StatementDraftRow{rows[1], rows[0]}, []int{1}},
		{rows, nil},
	} {
		if err := svc.ConfirmStatementDraft(ctx, review, owner, tc.rows, tc.excluded); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("excluded=%v: expected invalid selection, got %v", tc.excluded, err)
		}
	}
	check(1)
	for range 2 {
		if err := svc.ConfirmStatementDraft(ctx, review, owner, rows[1:], []int{2, 0}); err != nil {
			t.Fatal(err)
		}
	}
	debits, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &owner})
	if err != nil || len(debits.Items) != 1 {
		t.Fatalf("excluded debits were written: %v", err)
	}
	credits, err := store.ListIncomes(ctx, domain.IncomeFilter{UserID: &owner})
	if err != nil || len(credits.Items) != 2 {
		t.Fatalf("included credit was not saved exactly once: %v", err)
	}
}

func TestWebInvestmentPhotoRequiresOwnAccountAndSavesExactlyOnce(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	owner := time.Now().UnixNano()
	for _, user := range []int64{owner, owner + 1} {
		if err := store.UpsertUser(ctx, user, "synthetic investment photo"); err != nil {
			t.Fatal(err)
		}
	}
	budgetService := budget.New(store, time.UTC).WithAccounts(store)
	service := invest.New(store, nil, time.Minute, time.UTC).WithAccounts(budgetService)
	one, err := store.CreateAccount(ctx, domain.CreateAccount{UserID: owner, Name: "Test USD one", Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAccount(ctx, domain.CreateAccount{UserID: owner, Name: "Test USD two", Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateAccount(ctx, domain.CreateAccount{UserID: owner + 1, Name: "Foreign account", Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	id := fmt.Sprintf("%032x", owner)
	job := domain.ReceiptPhotoRequest{ID: id, Owner: owner, ClaimedAt: now}
	if _, err := store.db(ctx).Exec(ctx, `INSERT INTO receipt_photo_requests
		(id,user_id,file_id,mime,intent,expires_at,claimed_at) VALUES($1,$2,'','image/png','investments',now()+interval '1 hour',$3)`, id, owner, now); err != nil {
		t.Fatal(err)
	}
	fields := domain.InvestmentPhotoFields{Ticker: "SOL", Quantity: "0.1234", Amount: "152.00", Date: now.Format(domain.DateLayout)}
	draft := domain.InvestmentPhotoDraft{InvestmentPhotoFields: fields, Kind: "buy", Currency: domain.USD, AccountCurrency: "USD"}
	if err := store.FinishInvestmentPhoto(ctx, job, "ready", "preview", &draft); err != nil {
		t.Fatal(err)
	}
	got, candidates, err := service.InvestmentPhotoReview(ctx, id, owner)
	if err != nil || got.InvestmentPhotoFields != fields || len(candidates) != 2 {
		t.Fatalf("draft=%+v candidates=%+v err=%v", got, candidates, err)
	}
	if err := service.ConfirmInvestmentPhoto(ctx, id, owner+1, fields); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("другой пользователь: %v", err)
	}
	if err := service.ConfirmInvestmentPhoto(ctx, id, owner, fields); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("без счёта: %v", err)
	}
	fields.AccountID = &other.ID
	if err := service.ConfirmInvestmentPhoto(ctx, id, owner, fields); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("чужой счёт: %v", err)
	}
	if lots, err := store.ListHoldings(ctx, &owner); err != nil || len(lots) != 0 {
		t.Fatalf("запись до сохранения: %v %v", lots, err)
	}
	fields.AccountID = &one.ID
	outcomes := make(chan error, 2)
	for range 2 {
		go func() { outcomes <- service.ConfirmInvestmentPhoto(ctx, id, owner, fields) }()
	}
	for range 2 {
		if err := <-outcomes; err != nil {
			t.Fatalf("подтверждение: %v", err)
		}
	}
	if lots, err := store.ListHoldings(ctx, &owner); err != nil || len(lots) != 1 || lots[0].AccountID == nil || *lots[0].AccountID != one.ID {
		t.Fatalf("сохранённая сделка: %v %v", lots, err)
	}
	if result, err := store.ReceiptPhotoResult(ctx, id, owner); err != nil || result.EditToken != "investment-saved" {
		t.Fatalf("результат сохранения: %v %v", result, err)
	}
	if err := service.DeleteInvestmentPhoto(ctx, id, owner); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("корзина не должна удалять сохранённую сделку: %v", err)
	}
	deleted := fmt.Sprintf("%032x", owner+1)
	job.ID = deleted
	if _, err := store.db(ctx).Exec(ctx, `INSERT INTO receipt_photo_requests
		(id,user_id,file_id,mime,intent,expires_at,claimed_at) VALUES($1,$2,'','image/png','investments',now()+interval '1 hour',$3)`, deleted, owner, now); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishInvestmentPhoto(ctx, job, "ready", "preview", &draft); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteInvestmentPhoto(ctx, deleted, owner+1); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("чужой черновик: %v", err)
	}
	for range 2 {
		if err := service.DeleteInvestmentPhoto(ctx, deleted, owner); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := store.ReceiptPhotoResult(ctx, deleted, owner); err != nil || result.EditToken != "investment-deleted" || result.Result != "" || result.Currency != "" {
		t.Fatalf("удалённый результат: %v %v", result, err)
	}
	if err := service.ConfirmInvestmentPhoto(ctx, deleted, owner, fields); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("удалённый черновик не должен сохраняться: %v", err)
	}
	if lots, err := store.ListHoldings(ctx, &owner); err != nil || len(lots) != 1 {
		t.Fatalf("корзина изменила сохранённые сделки: %v %v", lots, err)
	}
}
