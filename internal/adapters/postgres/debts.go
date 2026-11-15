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

const debtSelect = `SELECT d.id, d.created_by, COALESCE(u.name, ''), COALESCE(pu.name, ''), COALESCE(iu.name, ''),
	d.creditor_id, d.debtor_id, d.creditor_account_id, d.debtor_account_id, d.invitee_id, d.invite_expires_at,
	d.status, d.counterparty, d.partner_label, d.settlement_id, d.currency, d.amount, d.lent_at, d.due_at, d.comment, d.created_at, d.updated_at,
	d.debtor_paid_for AND d.receipt_expense_id IS NULL, d.anonymized_settlement, COALESCE(d.receipt_expense_id, 0)
	FROM debts d LEFT JOIN users u ON u.telegram_id = d.created_by
	LEFT JOIN users pu ON pu.telegram_id = CASE WHEN d.creditor_id = d.created_by THEN d.debtor_id ELSE d.creditor_id END
	LEFT JOIN users iu ON iu.telegram_id = d.invitee_id`

const debtParty = `(d.creditor_id=$2 OR d.debtor_id=$2)`

const debtPaymentColumns = `dp.id, dp.debt_id, dp.created_by, dp.amount, dp.confirmed, dp.paid_at, dp.comment, dp.created_at, dp.settlement_id, dp.anonymized_settlement`

func scanDebt(row pgx.Row) (domain.Debt, error) {
	var d domain.Debt
	var due *time.Time
	if err := row.Scan(&d.ID, &d.CreatedBy, &d.CreatorName, &d.PartnerName, &d.InviteeName, &d.CreditorID, &d.DebtorID, &d.CreditorAccountID, &d.DebtorAccountID, &d.InviteeID, &d.InviteUntil,
		&d.Status, &d.Counterparty, &d.PartnerLabel, &d.SettlementID, &d.Currency, &d.Amount, &d.LentAt, &due, &d.Comment, &d.CreatedAt, &d.UpdatedAt, &d.DebtorPaidFor, &d.AnonymizedSettlement, &d.ReceiptExpenseID); err != nil {
		return domain.Debt{}, err
	}
	if due != nil {
		d.DueAt = &domain.Date{Time: *due}
	}
	return d, nil
}

func scanDebtPayment(row pgx.Row) (domain.DebtPayment, error) {
	var payment domain.DebtPayment
	err := row.Scan(&payment.ID, &payment.DebtID, &payment.CreatedBy, &payment.Amount, &payment.Confirmed, &payment.PaidAt, &payment.Comment, &payment.CreatedAt, &payment.SettlementID, &payment.AnonymizedSettlement)
	return payment, err
}

func (p *Store) CreateDebt(ctx context.Context, in domain.CreateDebt) (domain.Debt, error) {
	creditor, debtor := domain.DebtParties(in.UserID, in.Direction)
	creditorAccount, debtorAccount := accountRef(in.AccountID), (*int64)(nil)
	if in.Direction == domain.IOwe {
		creditorAccount, debtorAccount = nil, accountRef(in.AccountID)
	}
	var id int64
	err := p.db(ctx).QueryRow(ctx, `INSERT INTO debts (created_by,creditor_id,debtor_id,counterparty,currency,amount,lent_at,due_at,comment,creditor_account_id,debtor_account_id)
		VALUES ($1,$2,$3,$4,COALESCE(NULLIF($5,''),'RUB'),$6,$7,$8,$9,$10,$11) RETURNING id`, in.UserID, creditor, debtor, in.Counterparty, in.Currency, in.Amount, in.LentAt, in.DueAt, in.Comment, creditorAccount, debtorAccount).Scan(&id)
	if err != nil {
		return domain.Debt{}, err
	}
	return p.GetDebt(ctx, id, in.UserID)
}

func (p *Store) GetDebt(ctx context.Context, id, userID int64) (domain.Debt, error) {
	return p.oneDebt(ctx, domain.ErrDebtNotFound, debtSelect+` WHERE d.id=$1 AND `+debtParty, id, userID)
}

func (p *Store) ListDebts(ctx context.Context, f domain.DebtFilter) ([]domain.Debt, error) {
	query := debtSelect + ` WHERE (d.creditor_id=$1 OR d.debtor_id=$1) AND d.status <> 'rejected'`
	if !f.IncludeClosed {
		query += ` AND d.amount > COALESCE((SELECT sum(amount) FROM debt_payments WHERE debt_id = d.id AND confirmed), 0)`
	}
	return p.debts(ctx, query+` ORDER BY d.lent_at, d.id`, f.UserID)
}

func (p *Store) oneDebt(ctx context.Context, missing error, query string, args ...any) (domain.Debt, error) {
	d, err := scanDebt(p.db(ctx).QueryRow(ctx, query, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Debt{}, missing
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

func (p *Store) debts(ctx context.Context, query string, args ...any) ([]domain.Debt, error) {
	rows, err := p.db(ctx).Query(ctx, query, args...)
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
	rows, err := p.db(ctx).Query(ctx, `SELECT `+debtPaymentColumns+` FROM debt_payments dp WHERE dp.debt_id = ANY($1) ORDER BY dp.paid_at, dp.id`, ids)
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
	if in.PartnerLabel != nil {
		add("partner_label", *in.PartnerLabel)
	}
	if in.Amount != nil {
		add("amount", *in.Amount)
	}
	if in.Currency != "" {
		add("currency", in.Currency)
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
	if in.ReceiptExpenseID > 0 {
		add("receipt_expense_id", in.ReceiptExpenseID)
		add("debtor_paid_for", true)
	}
	if in.AccountID != nil {
		args = append(args, accountRef(in.AccountID), userID)
		account, user := len(args)-1, len(args)
		sets = append(sets,
			fmt.Sprintf("creditor_account_id=CASE WHEN creditor_id=$%d THEN $%d::bigint ELSE creditor_account_id END", user, account),
			fmt.Sprintf("debtor_account_id=CASE WHEN debtor_id=$%d THEN $%d::bigint ELSE debtor_account_id END", user, account))
	}
	sets = append(sets, "updated_at=now()")
	args = append(args, id, userID)
	where := fmt.Sprintf("id=$%d AND (creditor_id=$%d OR debtor_id=$%d)", len(args)-1, len(args), len(args))
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.Debt{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	current, err := lockedDebt(ctx, tx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if in.Expected != nil && !domain.SameDebtInviteState(current.ViewedBy(userID), *in.Expected) {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	if in.Status != "" && current.Status != in.Status {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	if in.Currency != "" && in.Currency != current.Currency && len(current.Payments) > 0 {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	if in.CancelInvite {
		if current.CreatedBy != userID || current.Status != domain.DebtPending {
			return domain.Debt{}, domain.ErrDebtChanged
		}
		sets = append(sets, "status='personal'", "invitee_id=NULL", "invite_hash=NULL", "invite_expires_at=NULL")
	}
	if in.Amount != nil {
		var paid domain.Money
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::bigint FROM debt_payments WHERE debt_id=$1`, id).Scan(&paid); err != nil {
			return domain.Debt{}, err
		}
		if *in.Amount < paid {
			return domain.Debt{}, domain.ErrDebtBelowRepaid
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE debts SET `+strings.Join(sets, ", ")+` WHERE `+where, args...); err != nil {
		return domain.Debt{}, err
	}
	updated, err := lockedDebt(ctx, tx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Debt{}, err
	}
	return updated, nil
}

// DeleteDebt удаляет долг, только пока у него статус status (пустой — любой): иначе ErrDebtChanged.
func (p *Store) DeleteDebt(ctx context.Context, id, userID int64, status domain.DebtStatus) (domain.Debt, error) {
	d, err := p.GetDebt(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	tag, err := p.db(ctx).Exec(ctx, `DELETE FROM debts WHERE id=$1 AND (creditor_id=$2 OR debtor_id=$2) AND ($3 = '' OR status=$3)`, id, userID, status)
	if err != nil {
		return domain.Debt{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	return d, nil
}

func (p *Store) AddDebtPayment(ctx context.Context, in domain.CreateDebtPayment) (domain.DebtPayment, error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.DebtPayment{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var amount, paid domain.Money
	var status domain.DebtStatus
	err = tx.QueryRow(ctx, `SELECT d.amount, d.status FROM debts d WHERE d.id=$1 AND `+debtParty+` FOR UPDATE`, in.DebtID, in.UserID).Scan(&amount, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DebtPayment{}, domain.ErrDebtNotFound
	}
	if err != nil {
		return domain.DebtPayment{}, err
	}
	if in.Status != "" && status != in.Status {
		return domain.DebtPayment{}, domain.ErrDebtChanged
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::bigint FROM debt_payments WHERE debt_id=$1`, in.DebtID).Scan(&paid); err != nil {
		return domain.DebtPayment{}, err
	}
	if paid+in.Amount > amount {
		return domain.DebtPayment{}, domain.ErrDebtOverpaid
	}
	payment, err := scanDebtPayment(tx.QueryRow(ctx, `INSERT INTO debt_payments AS dp (debt_id,created_by,amount,confirmed,paid_at,comment)
		SELECT d.id,$2,$3,$4 OR d.status='confirmed' AND (d.creditor_id IS NULL OR d.debtor_id IS NULL),$5,$6
		FROM debts d WHERE d.id=$1 AND `+debtParty+` RETURNING `+debtPaymentColumns, in.DebtID, in.UserID, in.Amount, in.Confirmed, in.PaidAt, in.Comment))
	if err != nil {
		return domain.DebtPayment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.DebtPayment{}, err
	}
	return payment, nil
}

func (p *Store) GetDebtPayment(ctx context.Context, id, userID int64) (domain.DebtPayment, error) {
	payment, err := scanDebtPayment(p.db(ctx).QueryRow(ctx, `SELECT `+debtPaymentColumns+` FROM debt_payments dp
		JOIN debts d ON d.id=dp.debt_id WHERE dp.id=$1 AND `+debtParty, id, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DebtPayment{}, domain.ErrPaymentNotFound
	}
	return payment, err
}

func (p *Store) ConfirmDebtPayment(ctx context.Context, id, userID int64) (domain.DebtPayment, error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.DebtPayment{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var debtID int64
	err = tx.QueryRow(ctx, `SELECT d.id FROM debts d JOIN debt_payments dp ON dp.debt_id=d.id
		WHERE dp.id=$1 AND (d.creditor_id=$2 OR d.debtor_id=$2) FOR UPDATE OF d`, id, userID).Scan(&debtID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DebtPayment{}, domain.ErrPaymentNotFound
	}
	if err != nil {
		return domain.DebtPayment{}, err
	}
	payment, err := scanDebtPayment(tx.QueryRow(ctx, `UPDATE debt_payments dp SET confirmed=true
		WHERE dp.id=$1 RETURNING `+debtPaymentColumns, id))
	if err != nil {
		return domain.DebtPayment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.DebtPayment{}, err
	}
	return payment, nil
}

func (p *Store) DeleteDebtPayment(ctx context.Context, id, userID int64, status domain.DebtStatus) (domain.DebtPayment, error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.DebtPayment{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var current domain.DebtStatus
	err = tx.QueryRow(ctx, `SELECT d.status FROM debts d JOIN debt_payments dp ON dp.debt_id=d.id
		WHERE dp.id=$1 AND (d.creditor_id=$2 OR d.debtor_id=$2) FOR UPDATE OF d`, id, userID).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DebtPayment{}, domain.ErrPaymentNotFound
	}
	if err != nil {
		return domain.DebtPayment{}, err
	}
	if status != "" && current != status {
		return domain.DebtPayment{}, domain.ErrDebtChanged
	}
	payment, err := scanDebtPayment(tx.QueryRow(ctx, `DELETE FROM debt_payments dp WHERE dp.id=$1 RETURNING `+debtPaymentColumns, id))
	if err != nil {
		return domain.DebtPayment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.DebtPayment{}, err
	}
	return payment, nil
}

func (p *Store) SetDebtInvite(ctx context.Context, id, creatorID int64, invite domain.DebtInvite) (domain.Debt, error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.Debt{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	current, err := scanDebt(tx.QueryRow(ctx, debtSelect+` WHERE d.id=$1 AND d.created_by=$2 AND (d.creditor_id=$2 OR d.debtor_id=$2) FOR UPDATE OF d`, id, creatorID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Debt{}, domain.ErrDebtNotFound
	}
	if err != nil {
		return domain.Debt{}, err
	}
	rows, err := tx.Query(ctx, `SELECT `+debtPaymentColumns+` FROM debt_payments dp WHERE dp.debt_id=$1 ORDER BY dp.paid_at,dp.id`, id)
	if err != nil {
		return domain.Debt{}, err
	}
	payments := []domain.DebtPayment{}
	for rows.Next() {
		payment, scanErr := scanDebtPayment(rows)
		if scanErr != nil {
			rows.Close()
			return domain.Debt{}, scanErr
		}
		payments = append(payments, payment)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return domain.Debt{}, err
	}
	current.Payments = payments
	if invite.Expected != nil && !domain.SameDebtInviteState(current, *invite.Expected) {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	if current.Status == domain.DebtConfirmed {
		return domain.Debt{}, domain.ErrDebtNotFound
	}
	if current.Status == domain.DebtPending && current.InviteeID != nil && invite.InviteeID != nil {
		if *current.InviteeID != *invite.InviteeID {
			return domain.Debt{}, domain.ErrInviteRecipientLocked
		}
		if invite.Fresh {
			return domain.Debt{}, domain.ErrAlreadyInvited
		}
	}
	var expires *time.Time
	if invite.Hash != "" {
		expires = &invite.ExpiresAt
	}
	if _, err = tx.Exec(ctx, `UPDATE debts SET invitee_id=$3,status=CASE WHEN $3::bigint IS NULL THEN 'personal' ELSE 'pending' END,invite_hash=NULLIF($4,''),invite_expires_at=$5,updated_at=clock_timestamp() WHERE id=$1 AND created_by=$2`, id, creatorID, invite.InviteeID, invite.Hash, expires); err != nil {
		return domain.Debt{}, err
	}
	updated, err := scanDebt(tx.QueryRow(ctx, debtSelect+` WHERE d.id=$1 AND d.created_by=$2`, id, creatorID))
	if err != nil {
		return domain.Debt{}, err
	}
	updated.Payments = payments
	if err = tx.Commit(ctx); err != nil {
		return domain.Debt{}, err
	}
	return updated, nil
}

func (p *Store) FindDebtInvite(ctx context.Context, hash string) (domain.Debt, error) {
	return p.oneDebt(ctx, domain.ErrInviteNotFound, debtSelect+` WHERE d.invite_hash=$1`, hash)
}

func (p *Store) ListDebtInvites(ctx context.Context, inviteeID int64) ([]domain.Debt, error) {
	return p.debts(ctx, debtSelect+` WHERE d.invitee_id=$1 AND d.status='pending' ORDER BY d.created_at, d.id`, inviteeID)
}

func (p *Store) AcceptDebtInvite(ctx context.Context, id, inviteeID int64, paidFor bool) (domain.Debt, error) {
	var accepted int64
	err := p.db(ctx).QueryRow(ctx, `UPDATE debts SET creditor_id=COALESCE(creditor_id, $2), debtor_id=COALESCE(debtor_id, $2),
		debtor_paid_for=($3 AND debtor_id IS NULL),
		status='confirmed', invitee_id=NULL, invite_hash=NULL, invite_expires_at=NULL, updated_at=now()
		WHERE id=$1 AND invitee_id=$2 AND status='pending' RETURNING id`, id, inviteeID, paidFor).Scan(&accepted)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	if err != nil {
		return domain.Debt{}, err
	}
	return p.GetDebt(ctx, accepted, inviteeID)
}

func (p *Store) RejectDebtInvite(ctx context.Context, id, inviteeID int64) (domain.Debt, error) {
	var creator int64
	err := p.db(ctx).QueryRow(ctx, `UPDATE debts SET status='rejected', invitee_id=NULL, invite_hash=NULL, invite_expires_at=NULL, updated_at=now()
		WHERE id=$1 AND invitee_id=$2 AND status='pending' RETURNING created_by`, id, inviteeID).Scan(&creator)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	if err != nil {
		return domain.Debt{}, err
	}
	return p.GetDebt(ctx, id, creator)
}

func (p *Store) AddDebtInviteEvent(ctx context.Context, creatorID, inviteeID int64, event domain.InviteEvent) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO debt_invite_events (creator_id, invitee_id, event) VALUES ($1,$2,$3)`, creatorID, inviteeID, event)
	return err
}

func (p *Store) AddDebtReminder(ctx context.Context, debtID, creatorID, inviteeID int64, at time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO debt_invite_events (creator_id, invitee_id, event, debt_id, created_at) VALUES ($1,$2,'reminded',$3,$4)`, creatorID, inviteeID, debtID, at)
	return err
}

func (p *Store) LastDebtReminder(ctx context.Context, debtID int64) (time.Time, bool, error) {
	var at *time.Time
	if err := p.db(ctx).QueryRow(ctx, `SELECT max(created_at) FROM debt_invite_events WHERE debt_id=$1 AND event='reminded'`, debtID).Scan(&at); err != nil {
		return time.Time{}, false, err
	}
	if at == nil {
		return time.Time{}, false, nil
	}
	return *at, true, nil
}

func (p *Store) CountDebtInviteEvents(ctx context.Context, f domain.InviteEventFilter) (int, error) {
	var count int
	err := p.db(ctx).QueryRow(ctx, `SELECT count(*) FROM debt_invite_events
		WHERE creator_id=$1 AND event=$2 AND created_at >= $3 AND ($4::bigint IS NULL OR invitee_id=$4)`,
		f.CreatorID, f.Event, f.Since, f.InviteeID).Scan(&count)
	return count, err
}

func (p *Store) DueDebts(ctx context.Context, today time.Time) ([]domain.Debt, error) {
	return p.debts(ctx, debtSelect+` WHERE d.due_at <= $1
		AND d.status <> 'rejected'
		AND d.amount > COALESCE((SELECT sum(amount) FROM debt_payments WHERE debt_id = d.id AND confirmed), 0)
		ORDER BY d.due_at, d.id`, today)
}

func (p *Store) RemindedUsers(ctx context.Context, day time.Time) ([]int64, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT user_id FROM debt_reminders WHERE day=$1`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []int64{}
	for rows.Next() {
		var user int64
		if err := rows.Scan(&user); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (p *Store) MarkUserReminded(ctx context.Context, userID int64, day time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO debt_reminders (user_id, day) VALUES ($1,$2) ON CONFLICT DO NOTHING`, userID, day)
	return err
}

func (p *Store) ListDebtPartners(ctx context.Context, userID int64) ([]domain.DebtPartner, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT x.other_id, COALESCE(u.name, ''), max(x.at),
		COALESCE((array_agg(x.label ORDER BY x.uses DESC, x.at DESC, x.id DESC) FILTER (WHERE x.label <> ''))[1], '')
		FROM (
			SELECT y.*, count(*) OVER (PARTITION BY y.other_id, y.label) AS uses FROM (
			SELECT d.id,
				GREATEST(d.updated_at, COALESCE((SELECT max(dp.created_at) FROM debt_payments dp WHERE dp.debt_id = d.id), d.updated_at)) AS at,
				CASE WHEN d.creditor_id = $1 THEN d.debtor_id ELSE d.creditor_id END AS other_id,
				CASE WHEN d.created_by = $1 THEN d.counterparty ELSE d.partner_label END AS label
			FROM debts d
			WHERE (d.creditor_id = $1 OR d.debtor_id = $1) AND d.status = 'confirmed'
			) y
		) x
		JOIN users u ON u.telegram_id = x.other_id
		WHERE x.other_id <> $1
		GROUP BY x.other_id, u.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	partners := []domain.DebtPartner{}
	for rows.Next() {
		var partner domain.DebtPartner
		if err := rows.Scan(&partner.UserID, &partner.Name, &partner.LastAt, &partner.Label); err != nil {
			return nil, err
		}
		partners = append(partners, partner)
	}
	return partners, rows.Err()
}

func lockedDebt(ctx context.Context, tx pgx.Tx, id, userID int64) (domain.Debt, error) {
	d, err := scanDebt(tx.QueryRow(ctx, debtSelect+` WHERE d.id=$1 AND `+debtParty+` FOR UPDATE OF d`, id, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Debt{}, domain.ErrDebtNotFound
	}
	if err != nil {
		return domain.Debt{}, err
	}
	rows, err := tx.Query(ctx, `SELECT `+debtPaymentColumns+` FROM debt_payments dp WHERE dp.debt_id=$1 ORDER BY dp.paid_at,dp.id`, id)
	if err != nil {
		return domain.Debt{}, err
	}
	defer rows.Close()
	for rows.Next() {
		payment, err := scanDebtPayment(rows)
		if err != nil {
			return domain.Debt{}, err
		}
		d.Payments = append(d.Payments, payment)
	}
	return d, rows.Err()
}
