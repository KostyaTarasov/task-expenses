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

const creditColumns = `id, user_id, name, amount, due_day, active, created_at, updated_at`
const creditLastPaidPeriod = `(SELECT max(period) FROM credit_payments WHERE credit_id = credits.id AND status = 'paid')`

func scanCredit(row pgx.Row) (domain.Credit, error) {
	var credit domain.Credit
	var paidPeriod *time.Time
	err := row.Scan(&credit.ID, &credit.UserID, &credit.Name, &credit.Amount, &credit.DueDay, &credit.Active, &credit.CreatedAt, &credit.UpdatedAt, &paidPeriod)
	if paidPeriod != nil {
		credit.LastPaidPeriod = *paidPeriod
	}
	return credit, err
}

func (p *Store) CreateCredit(ctx context.Context, in domain.CreateCredit) (domain.Credit, error) {
	return scanCredit(p.db(ctx).QueryRow(ctx, `INSERT INTO credits (user_id,name,amount,due_day)
		VALUES ($1,$2,$3,$4) RETURNING `+creditColumns+`, NULL::date`, in.UserID, in.Name, in.Amount, in.DueDay))
}

func (p *Store) ListCredits(ctx context.Context, userID int64, includeInactive bool) ([]domain.Credit, error) {
	query := `SELECT ` + creditColumns + `, ` + creditLastPaidPeriod + ` FROM credits WHERE user_id=$1`
	if !includeInactive {
		query += ` AND active`
	}
	query += ` ORDER BY active DESC, due_day, id`
	rows, err := p.db(ctx).Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	credits := []domain.Credit{}
	for rows.Next() {
		credit, err := scanCredit(rows)
		if err != nil {
			return nil, err
		}
		credits = append(credits, credit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return credits, nil
}

func (p *Store) UpdateCredit(ctx context.Context, id, userID int64, in domain.UpdateCredit) (domain.Credit, error) {
	sets, args := []string{}, []any{}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s=$%d", column, len(args)))
	}
	if in.Name != nil {
		add("name", *in.Name)
	}
	if in.Amount != nil {
		add("amount", *in.Amount)
	}
	if in.DueDay != nil {
		add("due_day", *in.DueDay)
	}
	if in.Active != nil {
		add("active", *in.Active)
	}
	sets = append(sets, "updated_at=now()")
	args = append(args, id, userID)
	credit, err := scanCredit(p.db(ctx).QueryRow(ctx, `UPDATE credits SET `+strings.Join(sets, ", ")+
		fmt.Sprintf(" WHERE id=$%d AND user_id=$%d RETURNING ", len(args)-1, len(args))+creditColumns+`, `+creditLastPaidPeriod, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Credit{}, domain.ErrCreditNotFound
	}
	return credit, err
}

// DeleteCredit удаляет график вместе с напоминаниями; записанные по нему расходы остаются.
func (p *Store) DeleteCredit(ctx context.Context, id, userID int64) (domain.Credit, error) {
	credit, err := scanCredit(p.db(ctx).QueryRow(ctx, `DELETE FROM credits WHERE id=$1 AND user_id=$2 RETURNING `+creditColumns+`, NULL::date`, id, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Credit{}, domain.ErrCreditNotFound
	}
	return credit, err
}

// CreditRemindersDone — последний день, за который уже заведены платежи; нулевое время, если ещё ни одного.
func (p *Store) CreditRemindersDone(ctx context.Context) (time.Time, error) {
	var day time.Time
	err := p.db(ctx).QueryRow(ctx, `SELECT last_day FROM credit_reminder_state`).Scan(&day)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return day, err
}

func (p *Store) EnsureDueCreditPayments(ctx context.Context, days []time.Time, now time.Time) (err error) {
	if len(days) == 0 {
		return nil
	}
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, fmt.Errorf("отменить создание напоминаний по кредитам: %w", rollbackErr))
		}
	}()
	_, err = tx.Exec(ctx, `UPDATE credit_payments SET status='failed', lease_until=NULL, updated_at=$1
		WHERE status='sending' AND attempts>=3 AND lease_until < $1`, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, insertCreditPayments, days, now, nil)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO credit_reminder_state (id, last_day) VALUES (true, $1::date)
		ON CONFLICT (id) DO UPDATE SET last_day = GREATEST(credit_reminder_state.last_day, EXCLUDED.last_day)`, days[len(days)-1])
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const insertCreditPayments = `INSERT INTO credit_payments (credit_id,period,due_at,credit_name,amount,status,next_attempt_at)
	SELECT c.id, date_trunc('month',d.day)::date, d.day, c.name, c.amount, 'pending', $2
	FROM credits c, unnest($1::date[]) AS d(day)
	WHERE c.active AND ($3::bigint IS NULL OR c.user_id=$3)
	  AND date_trunc('month',d.day)::date
	    + LEAST(c.due_day, EXTRACT(DAY FROM (date_trunc('month',d.day) + interval '1 month - 1 day'))::int) - 1
	    = d.day
	ON CONFLICT (credit_id,period) DO NOTHING`

func (p *Store) PrepareCreditPayments(ctx context.Context, userID int64, today, now time.Time) ([]domain.CreditPayment, error) {
	if _, err := p.db(ctx).Exec(ctx, insertCreditPayments, []time.Time{today}, now, userID); err != nil {
		return nil, fmt.Errorf("создать платежи на сегодня: %w", err)
	}
	rows, err := p.db(ctx).Query(ctx, `SELECT cp.id, cp.credit_id, c.user_id, cp.credit_name, cp.amount, cp.due_at, cp.period, cp.status
		FROM credit_payments cp JOIN credits c ON c.id=cp.credit_id
		WHERE c.user_id=$1 AND c.active AND cp.status<>'paid'
		  AND cp.period=date_trunc('month',$2::date)::date AND cp.due_at<=$2
		ORDER BY cp.due_at, cp.id`, userID, today)
	if err != nil {
		return nil, fmt.Errorf("выбрать платежи текущего месяца: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.CreditPayment, error) {
		var payment domain.CreditPayment
		err := row.Scan(&payment.ID, &payment.CreditID, &payment.UserID, &payment.CreditName, &payment.Amount, &payment.DueAt, &payment.Period, &payment.Status)
		return payment, err
	})
}

func (p *Store) ClaimDueCreditPayments(ctx context.Context, from, today, now time.Time, limit int) ([]domain.CreditPayment, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := p.db(ctx).Query(ctx, `WITH due AS (
		SELECT cp.id
		FROM credit_payments cp JOIN credits c ON c.id=cp.credit_id
		JOIN users u ON u.telegram_id=c.user_id
		WHERE u.weekly_digest_enabled AND cp.due_at BETWEEN $4::date AND $1::date
		  AND c.active
		  AND cp.attempts < 3
		  AND ((cp.status='pending' AND cp.next_attempt_at <= $2)
		    OR (cp.status='sending' AND cp.lease_until < $2))
		ORDER BY cp.id
		LIMIT $3
		FOR UPDATE OF cp SKIP LOCKED
	)
	UPDATE credit_payments cp
	SET status='sending', attempts=cp.attempts+1, lease_until=$2+interval '15 minutes', updated_at=$2
	FROM due, credits c
	WHERE cp.id=due.id AND c.id=cp.credit_id
	RETURNING cp.id, cp.credit_id, c.user_id, cp.credit_name, cp.amount, cp.due_at, cp.period,
		cp.status, cp.attempts, cp.expense_id, cp.next_attempt_at, cp.lease_until, cp.created_at, cp.updated_at`, today, now, limit, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	payments := []domain.CreditPayment{}
	for rows.Next() {
		var payment domain.CreditPayment
		if err := rows.Scan(&payment.ID, &payment.CreditID, &payment.UserID, &payment.CreditName, &payment.Amount,
			&payment.DueAt, &payment.Period, &payment.Status, &payment.Attempts, &payment.ExpenseID, &payment.NextAttemptAt,
			&payment.LeaseUntil, &payment.CreatedAt, &payment.UpdatedAt); err != nil {
			return nil, err
		}
		payments = append(payments, payment)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return payments, nil
}

func (p *Store) MarkCreditPaymentSent(ctx context.Context, id, userID int64) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE credit_payments cp
		SET status=CASE WHEN cp.status='sending' THEN 'sent' ELSE cp.status END,
		    lease_until=NULL, updated_at=now()
		FROM credits c
		WHERE cp.id=$1 AND cp.credit_id=c.id AND c.user_id=$2 AND cp.status IN ('sending','paid')`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrCreditPaymentNotFound
	}
	return nil
}

func (p *Store) RetryCreditPaymentReminder(ctx context.Context, id, userID int64, retryAt time.Time, failed bool) error {
	status := string(domain.CreditPaymentPending)
	if failed {
		status = string(domain.CreditPaymentFailed)
	}
	tag, err := p.db(ctx).Exec(ctx, `UPDATE credit_payments cp
		SET status=$3, next_attempt_at=$4, lease_until=NULL, updated_at=now()
		FROM credits c
		WHERE cp.id=$1 AND cp.credit_id=c.id AND c.user_id=$2 AND cp.status='sending'`, id, userID, status, retryAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var paid bool
		if err := p.db(ctx).QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM credit_payments cp JOIN credits c ON c.id=cp.credit_id
			WHERE cp.id=$1 AND c.user_id=$2 AND cp.status='paid')`, id, userID).Scan(&paid); err != nil {
			return err
		}
		if !paid {
			return domain.ErrCreditPaymentNotFound
		}
	}
	return nil
}

func (p *Store) ConfirmCreditPayment(ctx context.Context, id, userID int64, manualToday *time.Time) (payment domain.CreditPayment, expense domain.Expense, err error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.CreditPayment{}, domain.Expense{}, err
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, fmt.Errorf("отменить подтверждение платежа по кредиту: %w", rollbackErr))
		}
	}()

	err = tx.QueryRow(ctx, `SELECT cp.id, cp.credit_id, c.user_id, cp.credit_name, cp.amount, cp.due_at, cp.period,
		cp.status, cp.attempts, cp.expense_id, cp.created_at, cp.updated_at
		FROM credit_payments cp JOIN credits c ON c.id=cp.credit_id
		WHERE cp.id=$1 AND c.user_id=$2
		  AND ($3::date IS NULL OR cp.due_at<=$3 AND (c.active OR cp.status='paid'))
		FOR UPDATE OF cp`, id, userID, manualToday).Scan(
		&payment.ID, &payment.CreditID, &payment.UserID, &payment.CreditName, &payment.Amount, &payment.DueAt,
		&payment.Period, &payment.Status, &payment.Attempts, &payment.ExpenseID, &payment.CreatedAt, &payment.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CreditPayment{}, domain.Expense{}, domain.ErrCreditPaymentNotFound
	}
	if err != nil {
		return domain.CreditPayment{}, domain.Expense{}, err
	}
	if payment.Status == domain.CreditPaymentPaid && payment.ExpenseID != nil {
		expense, err := scanExpense(tx.QueryRow(ctx, `SELECT `+expenseColumns+` FROM expenses WHERE id=$1 AND user_id=$2`, *payment.ExpenseID, userID))
		if err != nil {
			return domain.CreditPayment{}, domain.Expense{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.CreditPayment{}, domain.Expense{}, err
		}
		return payment, expense, nil
	}
	if manualToday == nil && payment.Status != domain.CreditPaymentSending && payment.Status != domain.CreditPaymentSent {
		return domain.CreditPayment{}, domain.Expense{}, domain.ErrCreditPaymentNotFound
	}
	comment := "Платёж по кредиту: " + payment.CreditName
	expense, err = scanExpense(tx.QueryRow(ctx, `INSERT INTO expenses (user_id,amount,category,spent_at,comment)
		VALUES ($1,$2,$3,$4,$5) RETURNING `+expenseColumns,
		userID, payment.Amount, domain.CreditCategory, payment.DueAt, comment))
	if err != nil {
		return domain.CreditPayment{}, domain.Expense{}, err
	}
	payment.ExpenseID = &expense.ID
	payment.Status = domain.CreditPaymentPaid
	err = tx.QueryRow(ctx, `UPDATE credit_payments SET status='paid', expense_id=$2, lease_until=NULL, updated_at=now()
		WHERE id=$1 RETURNING updated_at`, id, expense.ID).Scan(&payment.UpdatedAt)
	if err != nil {
		return domain.CreditPayment{}, domain.Expense{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CreditPayment{}, domain.Expense{}, err
	}
	return payment, expense, nil
}
