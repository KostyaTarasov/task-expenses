package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (p *Store) GetCollaborationReceipt(ctx context.Context, id string, userID int64) (domain.ReceiptDraft, error) {
	query := `SELECT ` + receiptColumns + ` FROM receipt_drafts WHERE id=$1 AND collaboration IS NOT NULL AND (user_id=$2 OR collaboration @> jsonb_build_object('members', jsonb_build_array(jsonb_build_object('user_id', $2::bigint))))`
	if _, ok := ctx.Value(transactionKey{}).(*serialTransaction); ok {
		query += ` FOR UPDATE`
	}
	draft, err := scanReceipt(p.db(ctx).QueryRow(ctx, query, id, userID))
	return draft, receiptCollaborationError(err)
}
func (p *Store) SaveCollaborationReceipt(ctx context.Context, d domain.ReceiptDraft, revision int64, now time.Time) (domain.ReceiptDraft, error) {
	input, err := json.Marshal(d.Input)
	if err != nil {
		return d, err
	}
	var collaboration []byte
	if d.Collaboration != nil {
		collaboration, err = json.Marshal(d.Collaboration)
		if err != nil {
			return d, err
		}
	}
	updated, err := scanReceipt(p.db(ctx).QueryRow(ctx, `UPDATE receipt_drafts SET input=$4,collaboration=$5,expires_at=$6,revision=revision+1,updated_at=$7
		WHERE id=$1 AND user_id=$2 AND revision=$3 AND status='draft'
		AND (expires_at>$7 OR collaboration->>'state' IN ('collecting','review') AND ($5::jsonb IS NULL OR $5->>'state'='review'))
		RETURNING `+receiptColumns, d.ID, d.UserID, revision, input, collaboration, d.ExpiresAt, now))
	if errors.Is(err, domain.ErrReceiptNotFound) {
		return updated, domain.ErrReceiptStale
	}
	return updated, receiptCollaborationError(err)
}

func receiptCollaborationError(err error) error {
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "40001" {
		return fmt.Errorf("%w: %w", domain.ErrReceiptStale, err)
	}
	return err
}
func (p *Store) SetReceiptMemberExpense(ctx context.Context, id string, slot int, userID, expenseID int64) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE receipt_drafts
		SET collaboration=jsonb_set(collaboration, ARRAY['members', $2::int::text, 'expense_id'], to_jsonb($4::bigint))
		WHERE id=$1 AND (collaboration->'members'->($2::int)->>'user_id')::bigint=$3`, id, slot, userID, expenseID)
	if err != nil {
		return fmt.Errorf("сохранить расход участника чека: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrReceiptNotFound
	}
	return nil
}
func (p *Store) SetReceiptDebtUndelivered(ctx context.Context, id string, owner int64, slot int, participant, until int64) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE receipt_drafts
		SET collaboration=jsonb_set(collaboration, ARRAY['members', $3::int::text, 'undelivered_until'], to_jsonb($5::bigint))
		WHERE id=$1 AND user_id=$2 AND status='committed' AND collaboration->>'mode'='manual'
		AND (collaboration->'members'->($3::int)->>'user_id')::bigint=$4`, id, owner, slot, participant, until)
	if err != nil {
		return fmt.Errorf("сохранить недоставленное приглашение по чеку: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrReceiptNotFound
	}
	return nil
}

func (p *Store) ReceiptByContactRequest(ctx context.Context, owner int64, requestID int32) (domain.ReceiptDraft, error) {
	return scanReceipt(p.db(ctx).QueryRow(ctx, `SELECT `+receiptColumns+` FROM receipt_drafts WHERE user_id=$1 AND collaboration->>'request_id'=$2::int::text`, owner, requestID))
}
func (p *Store) ListCollaborationReceipts(ctx context.Context, userID int64, now time.Time, limit int) ([]domain.ReceiptDraft, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT `+receiptColumns+` FROM receipt_drafts WHERE status='draft' AND collaboration IS NOT NULL
		AND (user_id=$1 AND (expires_at>$2 OR collaboration->>'state' IN ('collecting','review'))
			OR expires_at>$2 AND collaboration->>'state'<>'setup' AND collaboration @> jsonb_build_object('members', jsonb_build_array(jsonb_build_object('user_id', $1::bigint))))
		ORDER BY updated_at DESC,id LIMIT $3`, userID, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ReceiptDraft{}
	for rows.Next() {
		d, err := scanReceipt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (p *Store) ReceiptUserName(ctx context.Context, userID int64) (string, error) {
	var name string
	err := p.db(ctx).QueryRow(ctx, `SELECT COALESCE((SELECT name FROM users WHERE telegram_id=$1),'')`, userID).Scan(&name)
	return name, err
}

func (p *Store) EnsureReceiptUser(ctx context.Context, userID int64, name string) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO users(telegram_id,name) VALUES($1,$2) ON CONFLICT(telegram_id) DO NOTHING`, userID, name)
	return err
}

func (p *Store) SaveReceiptImage(ctx context.Context, id string, owner int64, mime string, data []byte, now time.Time) error {
	tag, err := p.db(ctx).Exec(ctx, `INSERT INTO receipt_images (receipt_id, mime, data, created_at) SELECT id, $3, $4, $5 FROM receipt_drafts WHERE id=$1 AND user_id=$2
		ON CONFLICT (receipt_id) DO UPDATE SET mime=EXCLUDED.mime, data=EXCLUDED.data, created_at=EXCLUDED.created_at`, id, owner, mime, data, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrReceiptNotFound
	}
	return nil
}

func (p *Store) ReceiptImage(ctx context.Context, id string, viewer int64, now, cutoff time.Time) (string, []byte, error) {
	var mime string
	var data []byte
	err := p.db(ctx).QueryRow(ctx, `SELECT i.mime, i.data FROM receipt_images i JOIN receipt_drafts d ON d.id = i.receipt_id
		WHERE i.receipt_id=$1 AND (d.status='committed' OR d.expires_at>$3) AND i.created_at>$4
		AND (d.user_id=$2 OR d.collaboration->>'state' <> 'setup' AND d.collaboration @> jsonb_build_object('members', jsonb_build_array(jsonb_build_object('user_id', $2::bigint))))`, id, viewer, now, cutoff).Scan(&mime, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, domain.ErrReceiptNotFound
	}
	return mime, data, err
}

func (p *Store) PurgeReceiptImages(ctx context.Context, cutoff time.Time) error {
	if _, err := p.db(ctx).Exec(ctx, `DELETE FROM receipt_images WHERE created_at<=$1`, cutoff); err != nil {
		return fmt.Errorf("удалить старые фото чеков: %w", err)
	}
	return nil
}

func (p *Store) ListClosedReceipts(ctx context.Context, userID int64, limit int) ([]domain.ReceiptDraft, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT `+receiptColumns+` FROM receipt_drafts WHERE status='committed' AND (user_id=$1 OR collaboration->>'state' <> 'setup' AND collaboration @> jsonb_build_object('members', jsonb_build_array(jsonb_build_object('user_id', $1::bigint)))) ORDER BY updated_at DESC, id LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ReceiptDraft{}
	for rows.Next() {
		d, err := scanReceipt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
