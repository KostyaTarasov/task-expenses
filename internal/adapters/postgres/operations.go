package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

type operationChange[C ~string] struct {
	Amount        *domain.Money
	Category      *C
	Date          *time.Time
	Comment       *string
	Source        *domain.OperationSource
	AccountID     *int64
	AccountAmount *domain.Money
}

func operationRow[T any](ctx context.Context, p *Store, query, returning string, id int64, userID *int64, scan func(pgx.Row) (T, error), notFound error) (T, error) {
	args := []any{id}
	if userID != nil {
		query += ` AND user_id=$2`
		args = append(args, *userID)
	}
	value, err := scan(p.db(ctx).QueryRow(ctx, query+returning, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		var zero T
		return zero, notFound
	}
	return value, err
}

func listOperations[T any](ctx context.Context, p *Store, table, columns, dateColumn, where string, args []any, sort string, limit, offset int, scan func(pgx.Row) (T, error)) ([]T, int, domain.Money, error) {
	items := []T{}
	var count int
	var sum domain.Money
	if err := p.db(ctx).QueryRow(ctx, `SELECT count(*), coalesce(sum(amount),0) FROM `+table+where, args...).Scan(&count, &sum); err != nil {
		return items, count, sum, err
	}
	order := dateColumn + " DESC, id DESC"
	if sort == "by_added" {
		order = "created_at DESC, id DESC"
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := p.db(ctx).Query(ctx, `SELECT `+columns+` FROM `+table+where+` ORDER BY `+order+fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return items, count, sum, err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return items, count, sum, err
		}
		items = append(items, item)
	}
	return items, count, sum, rows.Err()
}

func operationWhere[C ~string](dateColumn string, userID *int64, category *C, from, to *time.Time, query string) (string, []any) {
	conditions, args := []string{}, []any{}
	add := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}
	if userID != nil {
		add("user_id=$%d", *userID)
	}
	if category != nil {
		add("category=$%d", *category)
	}
	if from != nil {
		add(dateColumn+" >= $%d", *from)
	}
	if to != nil {
		add(dateColumn+" <= $%d", *to)
	}
	if strings.TrimSpace(query) != "" {
		add("comment ILIKE $%d", "%"+escapeSearch(query)+"%")
	}
	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func updateOperation[T any, C ~string](ctx context.Context, p *Store, table, columns, dateColumn string, id int64, userID *int64, c operationChange[C], scan func(pgx.Row) (T, error), notFound error) (T, error) {
	sets, args := []string{}, []any{}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s=$%d", column, len(args)))
	}
	if c.Amount != nil {
		add("amount", *c.Amount)
	}
	if c.Category != nil {
		add("category", *c.Category)
	}
	if c.Date != nil {
		add(dateColumn, *c.Date)
	}
	if c.Comment != nil {
		add("comment", *c.Comment)
	}
	if c.Source != nil {
		add("source", c.Source)
	}
	addPlacement(add, c.AccountID, c.AccountAmount)
	sets = append(sets, "updated_at=now()")
	args = append(args, id)
	where := fmt.Sprintf("id=$%d", len(args))
	if userID != nil {
		args = append(args, *userID)
		where += fmt.Sprintf(" AND user_id=$%d", len(args))
	}
	value, err := scan(p.db(ctx).QueryRow(ctx, `UPDATE `+table+` SET `+strings.Join(sets, ", ")+` WHERE `+where+` RETURNING `+columns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		var zero T
		return zero, notFound
	}
	return value, err
}
