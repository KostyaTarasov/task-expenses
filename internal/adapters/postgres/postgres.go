package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ pool *pgxpool.Pool }

func (p *Store) Atomic(ctx context.Context, run func(context.Context) error) (err error) {
	if _, ok := ctx.Value(transactionKey{}).(*serialTransaction); ok {
		return run(ctx)
	}
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	callbacks := []func() error{}
	txCtx := domain.WithCommitCallbacks(context.WithValue(ctx, transactionKey{}, &serialTransaction{tx: tx}), &callbacks)
	if err := run(txCtx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	for _, callback := range callbacks {
		err = errors.Join(err, callback())
	}
	return err
}

func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("не удалось подключиться к PostgreSQL: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("проверка подключения к PostgreSQL завершилась ошибкой: %w", err)
	}
	return &Store{pool: pool}, nil
}
func (p *Store) Close() { p.pool.Close() }

func (p *Store) UpsertUser(ctx context.Context, id int64, name string) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO users (telegram_id, name) VALUES ($1,$2)
		ON CONFLICT (telegram_id) DO UPDATE SET name = EXCLUDED.name`, id, name)
	return err
}

func scanExpense(row pgx.Row) (domain.Expense, error) {
	var e domain.Expense
	err := row.Scan(&e.ID, &e.UserID, &e.Amount, &e.Category, &e.SpentAt, &e.Comment, &e.AccountID, &e.AccountAmount, &e.TransferID, &e.CreatedAt, &e.UpdatedAt, &e.Source)
	return e, err
}

const expenseColumns = `id, user_id, amount, category, spent_at, comment, account_id, account_amount, transfer_id, created_at, updated_at, source`

func scanIncome(row pgx.Row) (domain.Income, error) {
	var income domain.Income
	err := row.Scan(&income.ID, &income.UserID, &income.Amount, &income.Category, &income.ReceivedAt, &income.Comment, &income.AccountID, &income.AccountAmount, &income.TransferID, &income.CreatedAt, &income.UpdatedAt, &income.Source)
	return income, err
}

const incomeColumns = `id, user_id, amount, category, received_at, comment, account_id, account_amount, transfer_id, created_at, updated_at, source`

// placement — счёт операции и сумма в его валюте для INSERT; основной счёт хранится как NULL.
func placement(accountID *int64, amount domain.Money) (*int64, *domain.Money) {
	if accountID == nil || *accountID == 0 {
		return nil, nil
	}
	return accountID, &amount
}

// addPlacement добавляет в UPDATE перенос операции на другой счёт или новую сумму в валюте счёта.
func addPlacement(add func(string, any), accountID *int64, amount *domain.Money) {
	switch {
	case accountID != nil && *accountID == 0:
		add("account_id", nil)
		add("account_amount", nil)
	case accountID != nil:
		add("account_id", *accountID)
		add("account_amount", amount)
	case amount != nil:
		add("account_amount", *amount)
	}
}

func (p *Store) CreateExpense(ctx context.Context, in domain.CreateExpense) (domain.Expense, error) {
	accountID, accountAmount := placement(in.AccountID, in.AccountAmount)
	row := p.db(ctx).QueryRow(ctx, `INSERT INTO expenses (user_id,amount,category,spent_at,comment,account_id,account_amount,source)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+expenseColumns, in.UserID, in.Amount, in.Category, in.SpentAt, in.Comment, accountID, accountAmount, in.Source)
	return scanExpense(row)
}

func (p *Store) GetExpense(ctx context.Context, id int64, userID *int64) (domain.Expense, error) {
	return operationRow(ctx, p, `SELECT `+expenseColumns+` FROM expenses WHERE id=$1`, "", id, userID, scanExpense, domain.ErrNotFound)
}

func (p *Store) ListExpenses(ctx context.Context, f domain.ExpenseFilter) (domain.ExpenseList, error) {
	where, args := buildWhere(f)
	list := domain.ExpenseList{}
	var err error
	list.Items, list.TotalCount, list.TotalAmount, err = listOperations(ctx, p, "expenses", expenseColumns, "spent_at", where, args, f.Order, f.Limit, f.Offset, scanExpense)
	return list, err
}

func buildWhere(f domain.ExpenseFilter) (string, []any) {
	return operationWhere("spent_at", f.UserID, f.Category, f.From, f.To, f.Query)
}

func escapeSearch(query string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(query))
}

func (p *Store) UpdateExpense(ctx context.Context, id int64, userID *int64, in domain.UpdateExpense) (domain.Expense, error) {
	change := operationChange[domain.Category]{Amount: in.Amount, Category: in.Category, Date: in.SpentAt, Comment: in.Comment, Source: in.Source, AccountID: in.AccountID, AccountAmount: in.AccountAmount}
	return updateOperation(ctx, p, "expenses", expenseColumns, "spent_at", id, userID, change, scanExpense, domain.ErrNotFound)
}

func (p *Store) DeleteExpense(ctx context.Context, id int64, userID *int64) (domain.Expense, error) {
	return operationRow(ctx, p, `DELETE FROM expenses WHERE id=$1`, ` RETURNING `+expenseColumns, id, userID, scanExpense, domain.ErrNotFound)
}

func (p *Store) CreateIncome(ctx context.Context, in domain.CreateIncome) (domain.Income, error) {
	accountID, accountAmount := placement(in.AccountID, in.AccountAmount)
	row := p.db(ctx).QueryRow(ctx, `INSERT INTO incomes (user_id,amount,category,received_at,comment,account_id,account_amount,source)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+incomeColumns, in.UserID, in.Amount, in.Category, in.ReceivedAt, in.Comment, accountID, accountAmount, in.Source)
	return scanIncome(row)
}

func (p *Store) GetIncome(ctx context.Context, id int64, userID *int64) (domain.Income, error) {
	return operationRow(ctx, p, `SELECT `+incomeColumns+` FROM incomes WHERE id=$1`, "", id, userID, scanIncome, domain.ErrIncomeNotFound)
}

func (p *Store) ListIncomes(ctx context.Context, f domain.IncomeFilter) (domain.IncomeList, error) {
	where, args := buildIncomeWhere(f)
	list := domain.IncomeList{}
	var err error
	list.Items, list.TotalCount, list.TotalAmount, err = listOperations(ctx, p, "incomes", incomeColumns, "received_at", where, args, f.Order, f.Limit, f.Offset, scanIncome)
	return list, err
}

func buildIncomeWhere(f domain.IncomeFilter) (string, []any) {
	return operationWhere("received_at", f.UserID, f.Category, f.From, f.To, f.Query)
}

func (p *Store) UpdateIncome(ctx context.Context, id int64, userID *int64, in domain.UpdateIncome) (domain.Income, error) {
	change := operationChange[domain.IncomeCategory]{Amount: in.Amount, Category: in.Category, Date: in.ReceivedAt, Comment: in.Comment, Source: in.Source, AccountID: in.AccountID, AccountAmount: in.AccountAmount}
	return updateOperation(ctx, p, "incomes", incomeColumns, "received_at", id, userID, change, scanIncome, domain.ErrIncomeNotFound)
}

func (p *Store) DeleteIncome(ctx context.Context, id int64, userID *int64) (domain.Income, error) {
	return operationRow(ctx, p, `DELETE FROM incomes WHERE id=$1`, ` RETURNING `+incomeColumns, id, userID, scanIncome, domain.ErrIncomeNotFound)
}

func (p *Store) Summary(ctx context.Context, f domain.SummaryFilter) (domain.Summary, error) {
	incomeWhere, incomeArgs := buildSummaryWhere(f, "received_at", 0)
	expenseWhere, expenseArgs := buildSummaryWhere(f, "spent_at", len(incomeArgs))
	args := append(incomeArgs, expenseArgs...)
	var summary domain.Summary
	err := p.db(ctx).QueryRow(ctx, `SELECT
		COALESCE((SELECT sum(amount) FROM incomes`+incomeWhere+`), 0),
		COALESCE((SELECT sum(amount) FROM expenses`+expenseWhere+`), 0)`, args...).Scan(&summary.IncomeAmount, &summary.ExpenseAmount)
	if err != nil {
		return summary, err
	}
	summary.Balance = summary.IncomeAmount - summary.ExpenseAmount
	return summary, nil
}

func (p *Store) OperationTotals(ctx context.Context, f domain.SummaryFilter, income bool) ([]domain.OperationTotal, error) {
	table, column := "expenses", "spent_at"
	if income {
		table, column = "incomes", "received_at"
	}
	where, args := buildSummaryWhere(f, column, 0)
	rows, err := p.db(ctx).Query(ctx, `SELECT `+column+`, category, comment, sum(amount) FROM `+table+where+` GROUP BY 1, 2, 3`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	totals := []domain.OperationTotal{}
	for rows.Next() {
		var total domain.OperationTotal
		if err := rows.Scan(&total.Date, &total.Category, &total.Comment, &total.Amount); err != nil {
			return nil, err
		}
		totals = append(totals, total)
	}
	return totals, rows.Err()
}

func (p *Store) CategoryLimits(ctx context.Context, userID *int64) ([]domain.CategoryLimit, error) {
	query, args := `SELECT user_id, category, amount, currency FROM category_limits`, []any{}
	if userID != nil {
		query, args = query+` WHERE user_id=$1`, append(args, *userID)
	}
	rows, err := p.db(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	limits := []domain.CategoryLimit{}
	for rows.Next() {
		var limit domain.CategoryLimit
		if err := rows.Scan(&limit.UserID, &limit.Category, &limit.Amount, &limit.Currency); err != nil {
			return nil, err
		}
		limits = append(limits, limit)
	}
	return limits, rows.Err()
}

func (p *Store) SetCategoryLimit(ctx context.Context, limit domain.CategoryLimit) error {
	if limit.Amount == 0 {
		_, err := p.db(ctx).Exec(ctx, `DELETE FROM category_limits WHERE user_id=$1 AND category=$2`, limit.UserID, limit.Category)
		return err
	}
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO category_limits (user_id, category, amount, currency) VALUES ($1, $2, $3, COALESCE(NULLIF($4, ''), 'RUB'))
		ON CONFLICT (user_id, category) DO UPDATE SET amount=EXCLUDED.amount, currency=EXCLUDED.currency, updated_at=now()`, limit.UserID, limit.Category, limit.Amount, limit.Currency)
	return err
}

func buildSummaryWhere(f domain.SummaryFilter, dateColumn string, offset int) (string, []any) {
	conditions, args := []string{}, []any{}
	add := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(condition, offset+len(args)))
	}
	if f.UserID != nil {
		add("user_id=$%d", *f.UserID)
	}
	if f.From != nil {
		add(dateColumn+" >= $%d", *f.From)
	}
	if f.To != nil {
		add(dateColumn+" <= $%d", *f.To)
	}
	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func (p *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT telegram_id,name,created_at FROM users ORDER BY name,telegram_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []domain.User{}
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(&u.TelegramID, &u.Name, &u.CreatedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (p *Store) CreateOperationEditSession(ctx context.Context, userID int64, expenseIDs, incomeIDs []int64, expiresAt time.Time) (string, error) {
	token, err := newEditToken()
	if err != nil {
		return "", err
	}
	if expenseIDs == nil {
		expenseIDs = []int64{}
	}
	if incomeIDs == nil {
		incomeIDs = []int64{}
	}
	if _, err = p.db(ctx).Exec(ctx, `DELETE FROM operation_edit_sessions WHERE expires_at <= now()`); err != nil {
		return "", err
	}
	_, err = p.db(ctx).Exec(ctx, `INSERT INTO operation_edit_sessions (id, user_id, expense_ids, income_ids, expires_at)
		VALUES ($1,$2,$3,$4,$5)`, token, userID, expenseIDs, incomeIDs, expiresAt)
	return token, err
}

func (p *Store) GetOperationEditSession(ctx context.Context, token string, userID int64) ([]int64, []int64, error) {
	var expenseIDs, incomeIDs []int64
	err := p.db(ctx).QueryRow(ctx, `SELECT expense_ids, income_ids FROM operation_edit_sessions
		WHERE id=$1 AND user_id=$2 AND expires_at > now()`, token, userID).
		Scan(&expenseIDs, &incomeIDs)
	if err != nil {
		return nil, nil, errEditSessionNotFound
	}
	return expenseIDs, incomeIDs, nil
}

func (p *Store) DeleteOperationEditSession(ctx context.Context, token string, userID int64) error {
	_, err := p.db(ctx).Exec(ctx, `DELETE FROM operation_edit_sessions WHERE id=$1 AND user_id=$2`, token, userID)
	return err
}

var errEditSessionNotFound = fmt.Errorf("%w: сессия редактирования не найдена или истекла", domain.ErrNotFound)

func (p *Store) SeedDemo(ctx context.Context, now time.Time) error {
	if err := p.UpsertUser(ctx, 1, "Анна"); err != nil {
		return err
	}
	if err := p.UpsertUser(ctx, 2, "Иван"); err != nil {
		return err
	}
	var expenseCount, incomeCount int
	if err := p.db(ctx).QueryRow(ctx, `SELECT count(*) FROM expenses`).Scan(&expenseCount); err != nil {
		return err
	}
	if err := p.db(ctx).QueryRow(ctx, `SELECT count(*) FROM incomes`).Scan(&incomeCount); err != nil {
		return err
	}
	if expenseCount != 0 || incomeCount != 0 {
		return nil
	}
	for _, e := range []domain.CreateExpense{
		{UserID: 1, Amount: 143050, Category: domain.Food, SpentAt: now, Comment: "Продукты"},
		{UserID: 1, Amount: 89000, Category: domain.Transport, SpentAt: now.AddDate(0, 0, -1), Comment: "Такси"},
		{UserID: 2, Amount: 320000, Category: domain.Housing, SpentAt: now.AddDate(0, 0, -2), Comment: "Коммунальные услуги"},
	} {
		if _, err := p.CreateExpense(ctx, e); err != nil {
			return err
		}
	}
	for _, income := range []domain.CreateIncome{
		{UserID: 1, Amount: 25000000, Category: domain.Salary, ReceivedAt: now, Comment: "Зарплата"},
		{UserID: 2, Amount: 18000000, Category: domain.Freelance, ReceivedAt: now.AddDate(0, 0, -3), Comment: "Проект"},
	} {
		if _, err := p.CreateIncome(ctx, income); err != nil {
			return err
		}
	}
	return nil
}

func newEditToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
