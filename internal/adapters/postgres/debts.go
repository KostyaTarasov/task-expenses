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

const debtSelect = `SELECT d.id, d.created_by, d.creditor_id, d.debtor_id, d.counterparty, d.amount, COALESCE(p.repaid, 0)::bigint,
	d.lent_at, d.due_at, d.comment, d.created_at, d.updated_at
	FROM debts d LEFT JOIN LATERAL (SELECT sum(amount) AS repaid FROM debt_payments WHERE debt_id = d.id) p ON true`

const debtPaymentColumns = `id, debt_id, created_by, amount, paid_at, comment, created_at`

func scanDebt(row pgx.Row) (domain.Debt, error) {
	var d domain.Debt
	var due *time.Time
	if err := row.Scan(&d.ID, &d.CreatedBy, &d.CreditorID, &d.DebtorID, &d.Counterparty, &d.Amount, &d.Repaid, &d.LentAt, &due, &d.Comment, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return domain.Debt{}, err
	}
	if due != nil {
		d.DueAt = &domain.Date{Time: *due}
	}
	return d, nil
}

func scanDebtPayment(row pgx.Row) (domain.DebtPayment, error) {
	var payment domain.DebtPayment
	err := row.Scan(&payment.ID, &payment.DebtID, &payment.CreatedBy, &payment.Amount, &payment.PaidAt, &payment.Comment, &payment.CreatedAt)
	return payment, err
}

func (p *Store) CreateDebt(ctx context.Context, in domain.CreateDebt) (domain.Debt, error) {
	creditor, debtor := domain.DebtParties(in.UserID, in.Direction)
	var id int64
	err := p.pool.QueryRow(ctx, `INSERT INTO debts (created_by,creditor_id,debtor_id,counterparty,amount,lent_at,due_at,comment)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, in.UserID, creditor, debtor, in.Counterparty, in.Amount, in.LentAt, in.DueAt, in.Comment).Scan(&id)
	if err != nil {
		return domain.Debt{}, err
	}
	return p.GetDebt(ctx, id, in.UserID)
}

func (p *Store) GetDebt(ctx context.Context, id, userID int64) (domain.Debt, error) {
	d, err := scanDebt(p.pool.QueryRow(ctx, debtSelect+` WHERE d.id=$1 AND (d.creditor_id=$2 OR d.debtor_id=$2)`, id, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Debt{}, domain.ErrDebtNotFound
	}
	if err != nil {
		return domain.Debt{}, err
	}
	debts := []domain.Debt{d}
	if err := p.attachPayments(ctx, debts); err != nil {
		return domain.Debt{}, err
	}
	return debts[0], nil
}

func (p *Store) ListDebts(ctx context.Context, f domain.DebtFilter) ([]domain.Debt, error) {
	query := debtSelect + ` WHERE (d.creditor_id=$1 OR d.debtor_id=$1)`
	if !f.IncludeClosed {
		query += ` AND d.amount > COALESCE(p.repaid, 0)`
	}
	rows, err := p.pool.Query(ctx, query+` ORDER BY d.lent_at, d.id`, f.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	debts := []domain.Debt{}
	for rows.Next() {
		d, err := scanDebt(rows)
		if err != nil {
			return nil, err
		}
		debts = append(debts, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := p.attachPayments(ctx, debts); err != nil {
		return nil, err
	}
	return debts, nil
}

func (p *Store) attachPayments(ctx context.Context, debts []domain.Debt) error {
	if len(debts) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(debts))
	index := make(map[int64]int, len(debts))
	for i, d := range debts {
		ids = append(ids, d.ID)
		index[d.ID] = i
		debts[i].Payments = []domain.DebtPayment{}
	}
	rows, err := p.pool.Query(ctx, `SELECT `+debtPaymentColumns+` FROM debt_payments WHERE debt_id = ANY($1) ORDER BY paid_at, id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		payment, err := scanDebtPayment(rows)
		if err != nil {
			return err
		}
		i := index[payment.DebtID]
		debts[i].Payments = append(debts[i].Payments, payment)
	}
	return rows.Err()
}

func (p *Store) UpdateDebt(ctx context.Context, id, userID int64, in domain.UpdateDebt) (domain.Debt, error) {
	sets, args := []string{}, []any{}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s=$%d", column, len(args)))
	}
	if in.Counterparty != nil {
		add("counterparty", *in.Counterparty)
	}
	if in.Amount != nil {
		add("amount", *in.Amount)
	}
	if in.LentAt != nil {
		add("lent_at", *in.LentAt)
	}
	if in.DueAt != nil {
		add("due_at", *in.DueAt)
	}
	if in.Comment != nil {
		add("comment", *in.Comment)
	}
	sets = append(sets, "updated_at=now()")
	args = append(args, id, userID)
	where := fmt.Sprintf("id=$%d AND (creditor_id=$%d OR debtor_id=$%d)", len(args)-1, len(args), len(args))
	var updated int64
	err := p.pool.QueryRow(ctx, `UPDATE debts SET `+strings.Join(sets, ", ")+` WHERE `+where+` RETURNING id`, args...).Scan(&updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Debt{}, domain.ErrDebtNotFound
	}
	if err != nil {
		return domain.Debt{}, err
	}
	return p.GetDebt(ctx, updated, userID)
}

func (p *Store) DeleteDebt(ctx context.Context, id, userID int64) (domain.Debt, error) {
	d, err := p.GetDebt(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	tag, err := p.pool.Exec(ctx, `DELETE FROM debts WHERE id=$1 AND (creditor_id=$2 OR debtor_id=$2)`, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.Debt{}, domain.ErrDebtNotFound
	}
	return d, nil
}

func (p *Store) AddDebtPayment(ctx context.Context, in domain.CreateDebtPayment) (domain.DebtPayment, error) {
	payment, err := scanDebtPayment(p.pool.QueryRow(ctx, `INSERT INTO debt_payments (debt_id,created_by,amount,paid_at,comment)
		SELECT id, $2, $3, $4, $5 FROM debts WHERE id=$1 AND (creditor_id=$2 OR debtor_id=$2)
		RETURNING `+debtPaymentColumns, in.DebtID, in.UserID, in.Amount, in.PaidAt, in.Comment))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DebtPayment{}, domain.ErrDebtNotFound
	}
	return payment, err
}

func (p *Store) DeleteDebtPayment(ctx context.Context, id, userID int64) (domain.DebtPayment, error) {
	payment, err := scanDebtPayment(p.pool.QueryRow(ctx, `DELETE FROM debt_payments dp USING debts d
		WHERE dp.id=$1 AND d.id=dp.debt_id AND (d.creditor_id=$2 OR d.debtor_id=$2)
		RETURNING dp.id, dp.debt_id, dp.created_by, dp.amount, dp.paid_at, dp.comment, dp.created_at`, id, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DebtPayment{}, domain.ErrPaymentNotFound
	}
	return payment, err
}
