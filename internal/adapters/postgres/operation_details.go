package postgres

import (
	"context"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (p *Store) OperationDetails(ctx context.Context, f domain.OperationFilter, income bool) ([]domain.OperationDetail, error) {
	table, date := "expenses", "spent_at"
	filter := domain.ExpenseFilter{UserID: f.UserID, From: f.From, To: f.To, Query: f.Query}
	if f.Category != "" {
		category := domain.Category(f.Category)
		filter.Category = &category
	}
	where, args := buildWhere(filter)
	if income {
		table, date = "incomes", "received_at"
		filter := domain.IncomeFilter{UserID: f.UserID, From: f.From, To: f.To, Query: f.Query}
		if f.Category != "" {
			category := domain.IncomeCategory(f.Category)
			filter.Category = &category
		}
		where, args = buildIncomeWhere(filter)
	}
	columns := `id, user_id, ` + date + `, category, comment, amount, source, account_id, account_amount`
	query := `SELECT o.id, o.` + date + `, o.category, o.comment, o.amount, o.source, o.account_amount, coalesce(a.currency, '')
		FROM (SELECT ` + columns + ` FROM ` + table + where + `) o
		LEFT JOIN accounts a ON a.id=o.account_id AND a.user_id=o.user_id`
	rows, err := p.db(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.OperationDetail{}
	for rows.Next() {
		var row domain.OperationDetail
		if err := rows.Scan(&row.ID, &row.Date, &row.Category, &row.Comment, &row.Amount, &row.Source, &row.AccountAmount, &row.AccountCurrency); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
