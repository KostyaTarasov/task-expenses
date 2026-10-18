package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Postgres struct{ pool *pgxpool.Pool }

func Open(ctx context.Context, url string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("не удалось подключиться к PostgreSQL: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("проверка подключения к PostgreSQL завершилась ошибкой: %w", err)
	}
	return &Postgres{pool: pool}, nil
}
func (p *Postgres) Close() { p.pool.Close() }

func (p *Postgres) UpsertUser(ctx context.Context, id int64, name string) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO users (telegram_id, name) VALUES ($1,$2)
		ON CONFLICT (telegram_id) DO UPDATE SET name = EXCLUDED.name`, id, name)
	return err
}

func scanExpense(row pgx.Row) (domain.Expense, error) {
	var e domain.Expense
	err := row.Scan(&e.ID, &e.UserID, &e.Amount, &e.Category, &e.SpentAt, &e.Comment, &e.CreatedAt, &e.UpdatedAt)
	return e, err
}

const expenseColumns = `id, user_id, amount, category, spent_at, comment, created_at, updated_at`

func (p *Postgres) CreateExpense(ctx context.Context, in domain.CreateExpense) (domain.Expense, error) {
	row := p.pool.QueryRow(ctx, `INSERT INTO expenses (user_id,amount,category,spent_at,comment)
		VALUES ($1,$2,$3,$4,$5) RETURNING `+expenseColumns, in.UserID, in.Amount, in.Category, in.SpentAt, in.Comment)
	return scanExpense(row)
}

func (p *Postgres) GetExpense(ctx context.Context, id int64, userID *int64) (domain.Expense, error) {
	query, args := `SELECT `+expenseColumns+` FROM expenses WHERE id=$1`, []any{id}
	if userID != nil {
		query += ` AND user_id=$2`
		args = append(args, *userID)
	}
	e, err := scanExpense(p.pool.QueryRow(ctx, query, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Expense{}, domain.ErrNotFound
	}
	return e, err
}

func (p *Postgres) ListExpenses(ctx context.Context, f domain.ExpenseFilter) (domain.ExpenseList, error) {
	where, args := buildWhere(f)
	var total domain.ExpenseList
	if err := p.pool.QueryRow(ctx, `SELECT count(*), coalesce(sum(amount),0) FROM expenses`+where, args...).Scan(&total.TotalCount, &total.TotalAmount); err != nil {
		return total, err
	}
	order := "spent_at DESC, id DESC"
	if f.Order == "by_added" {
		order = "created_at DESC, id DESC"
	}
	limit, offset := f.Limit, f.Offset
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := p.pool.Query(ctx, `SELECT `+expenseColumns+` FROM expenses`+where+` ORDER BY `+order+fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return total, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			return total, err
		}
		total.Items = append(total.Items, e)
	}
	if err := rows.Err(); err != nil {
		return total, err
	}
	if total.Items == nil {
		total.Items = []domain.Expense{}
	}
	return total, nil
}

func buildWhere(f domain.ExpenseFilter) (string, []any) {
	conditions, args := []string{}, []any{}
	add := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}
	if f.UserID != nil {
		add("user_id=$%d", *f.UserID)
	}
	if f.Category != nil {
		add("category=$%d", *f.Category)
	}
	if f.From != nil {
		add("spent_at >= $%d", *f.From)
	}
	if f.To != nil {
		add("spent_at <= $%d", *f.To)
	}
	if strings.TrimSpace(f.Query) != "" {
		add("comment ILIKE $%d", "%"+strings.TrimSpace(f.Query)+"%")
	}
	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func (p *Postgres) UpdateExpense(ctx context.Context, id int64, userID *int64, in domain.UpdateExpense) (domain.Expense, error) {
	sets, args := []string{}, []any{}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s=$%d", column, len(args)))
	}
	if in.Amount != nil {
		add("amount", *in.Amount)
	}
	if in.Category != nil {
		add("category", *in.Category)
	}
	if in.SpentAt != nil {
		add("spent_at", *in.SpentAt)
	}
	if in.Comment != nil {
		add("comment", *in.Comment)
	}
	sets = append(sets, "updated_at=now()")
	args = append(args, id)
	where := fmt.Sprintf("id=$%d", len(args))
	if userID != nil {
		args = append(args, *userID)
		where += fmt.Sprintf(" AND user_id=$%d", len(args))
	}
	e, err := scanExpense(p.pool.QueryRow(ctx, `UPDATE expenses SET `+strings.Join(sets, ", ")+` WHERE `+where+` RETURNING `+expenseColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Expense{}, domain.ErrNotFound
	}
	return e, err
}

func (p *Postgres) DeleteExpense(ctx context.Context, id int64, userID *int64) (domain.Expense, error) {
	query, args := `DELETE FROM expenses WHERE id=$1`, []any{id}
	if userID != nil {
		query += ` AND user_id=$2`
		args = append(args, *userID)
	}
	e, err := scanExpense(p.pool.QueryRow(ctx, query+` RETURNING `+expenseColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Expense{}, domain.ErrNotFound
	}
	return e, err
}

func (p *Postgres) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := p.pool.Query(ctx, `SELECT telegram_id,name,created_at FROM users ORDER BY name,telegram_id`)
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

func (p *Postgres) SeedDemo(ctx context.Context, now time.Time) error {
	if err := p.UpsertUser(ctx, 1, "Анна"); err != nil {
		return err
	}
	if err := p.UpsertUser(ctx, 2, "Иван"); err != nil {
		return err
	}
	var count int
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM expenses`).Scan(&count); err != nil || count != 0 {
		return err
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
	return nil
}
