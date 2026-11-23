package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func scanReceipt(row pgx.Row) (domain.ReceiptDraft, error) {
	var d domain.ReceiptDraft
	var input, result, collaboration []byte
	err := row.Scan(&d.ID, &d.UserID, &input, &d.Revision, &d.Status, &d.ExpiresAt, &result, &collaboration)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, domain.ErrReceiptNotFound
	}
	if err != nil {
		return d, err
	}
	if err = json.Unmarshal(input, &d.Input); err != nil {
		return d, err
	}
	if len(collaboration) > 0 {
		d.Collaboration = &domain.ReceiptCollaboration{}
		if err = json.Unmarshal(collaboration, d.Collaboration); err != nil {
			return d, err
		}
	}
	if len(result) > 0 {
		d.Result = &domain.ReceiptResult{}
		if err = json.Unmarshal(result, d.Result); err != nil {
			return d, err
		}
	}
	return d, nil
}

const receiptColumns = `id,user_id,input,revision,status,expires_at,result,collaboration`

func (p *Store) CreateReceipt(ctx context.Context, d domain.ReceiptDraft, limit int) (domain.ReceiptDraft, error) {
	input, err := json.Marshal(d.Input)
	if err != nil {
		return d, err
	}
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return d, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('receipt:' || $1::bigint::text,0))`, d.UserID); err != nil {
		return d, err
	}
	var active, recent int
	if err = tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE status='draft' AND expires_at>$2 AND (COALESCE(input->>'total','0') !~ '^0(\.0+)?$' OR (jsonb_typeof(input->'items')='array' AND jsonb_array_length(input->'items')>0) OR (jsonb_typeof(input->'shares')='array' AND jsonb_array_length(input->'shares')>0))),count(*) FILTER(WHERE created_at>=$3) FROM receipt_drafts WHERE user_id=$1`, d.UserID, d.CreatedAt, d.CreatedAt.Add(-time.Hour)).Scan(&active, &recent); err != nil {
		return d, err
	}
	if active >= limit || recent >= limit {
		return domain.ReceiptDraft{}, domain.ErrReceiptLimit
	}
	if _, err = tx.Exec(ctx, `INSERT INTO receipt_drafts(id,user_id,input,expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$5)`, d.ID, d.UserID, input, d.ExpiresAt, d.CreatedAt); err != nil {
		return d, err
	}
	if err = tx.Commit(ctx); err != nil {
		return d, err
	}
	return d, nil
}
func (p *Store) GetReceipt(ctx context.Context, id string, userID int64) (domain.ReceiptDraft, error) {
	return scanReceipt(p.db(ctx).QueryRow(ctx, `SELECT `+receiptColumns+` FROM receipt_drafts WHERE id=$1 AND user_id=$2`, id, userID))
}
func (p *Store) UpdateReceipt(ctx context.Context, id string, userID, revision int64, in domain.ReceiptInput, now time.Time) (domain.ReceiptDraft, error) {
	input, err := json.Marshal(in)
	if err != nil {
		return domain.ReceiptDraft{}, err
	}
	d, err := scanReceipt(p.db(ctx).QueryRow(ctx, `UPDATE receipt_drafts SET input=$4,revision=revision+1,updated_at=$5 WHERE id=$1 AND user_id=$2 AND revision=$3 AND status='draft' AND expires_at>$5 AND (collaboration IS NULL OR collaboration->>'state'='setup') RETURNING `+receiptColumns, id, userID, revision, input, now))
	if errors.Is(err, domain.ErrReceiptNotFound) {
		current, getErr := p.GetReceipt(ctx, id, userID)
		if getErr != nil {
			return d, getErr
		}
		if !now.Before(current.ExpiresAt) {
			return d, domain.ErrReceiptExpired
		}
		return d, domain.ErrReceiptStale
	}
	return d, err
}
func (p *Store) DeleteReceipt(ctx context.Context, id string, userID, revision int64) error {
	tag, err := p.db(ctx).Exec(ctx, `DELETE FROM receipt_drafts WHERE id=$1 AND user_id=$2 AND revision=$3 AND status='draft' AND (collaboration IS NULL OR collaboration->>'state'='setup')`, id, userID, revision)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrReceiptNotFound
	}
	return nil
}
func (p *Store) CommitReceipt(ctx context.Context, id string, userID, revision int64, writes domain.ReceiptWrites, now time.Time) (domain.ReceiptResult, error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.ReceiptResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := scanReceipt(tx.QueryRow(ctx, `SELECT `+receiptColumns+` FROM receipt_drafts WHERE id=$1 AND user_id=$2 FOR UPDATE`, id, userID))
	if err != nil {
		return domain.ReceiptResult{}, err
	}
	if d.Status == domain.ReceiptStatusCommitted && d.Result != nil {
		return *d.Result, nil
	}
	if d.Revision != revision || d.Collaboration != nil && d.Collaboration.State != domain.ReceiptStateReview {
		return domain.ReceiptResult{}, domain.ErrReceiptStale
	}
	if d.Collaboration == nil && !now.Before(d.ExpiresAt) {
		return domain.ReceiptResult{}, domain.ErrReceiptExpired
	}
	result := domain.ReceiptResult{Debts: []domain.Debt{}}
	if in := writes.Expense; in != nil {
		account, amount := placement(in.AccountID, in.AccountAmount)
		var e domain.Expense
		e, err = scanExpense(tx.QueryRow(ctx, `INSERT INTO expenses(user_id,amount,category,spent_at,comment,account_id,account_amount,source) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+expenseColumns, userID, in.Amount, in.Category, in.SpentAt, in.Comment, account, amount, in.Source))
		if err != nil {
			return result, err
		}
		result.Expense = &e
	}
	for _, in := range writes.Debts {
		creditor, debtor := domain.DebtParties(userID, in.Direction)
		var debtID int64
		err = tx.QueryRow(ctx, `INSERT INTO debts(created_by,creditor_id,debtor_id,counterparty,currency,amount,lent_at,comment,creditor_account_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, userID, creditor, debtor, in.Counterparty, in.Currency, in.Amount, in.LentAt, in.Comment, accountRef(in.AccountID)).Scan(&debtID)
		if err != nil {
			return result, err
		}
		debt, err := scanDebt(tx.QueryRow(ctx, debtSelect+` WHERE d.id=$1 AND `+debtParty, debtID, userID))
		if err != nil {
			return result, err
		}
		result.Debts = append(result.Debts, debt.ViewedBy(userID))
	}
	for _, id := range writes.Existing {
		debt, err := scanDebt(tx.QueryRow(ctx, debtSelect+` WHERE d.id=$1 AND d.creditor_id=$2`, id, userID))
		if errors.Is(err, pgx.ErrNoRows) {
			return result, domain.ErrDebtNotFound
		}
		if err != nil {
			return result, err
		}
		result.Debts = append(result.Debts, debt.ViewedBy(userID))
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	if _, err = tx.Exec(ctx, `UPDATE receipt_drafts SET status='committed',result=$3,updated_at=$4 WHERE id=$1 AND user_id=$2`, id, userID, encoded, now); err != nil {
		return result, err
	}
	if err = tx.Commit(ctx); err != nil {
		return result, err
	}
	return result, nil
}

func (p *Store) UpdateReceiptOwnerMessage(ctx context.Context, id string, owner int64, render func(context.Context, int) (int, error)) error {
	return p.withReconcileTransaction(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('receipt-card:' || $1, 0))`, id)
		return err
	}, func(ctx context.Context) error {
		var current int
		err := p.db(ctx).QueryRow(ctx, `SELECT COALESCE(owner_message_id, 0) FROM receipt_drafts WHERE id=$1 AND user_id=$2`, id, owner).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrReceiptNotFound
		}
		if err != nil {
			return fmt.Errorf("найти сообщение чека: %w", err)
		}
		next, err := render(ctx, current)
		if err != nil || next == current {
			return err
		}
		_, err = p.db(ctx).Exec(ctx, `UPDATE receipt_drafts SET owner_message_id=$3 WHERE id=$1 AND user_id=$2`, id, owner, next)
		if err != nil {
			return fmt.Errorf("сохранить сообщение чека: %w", err)
		}
		return nil
	})
}
