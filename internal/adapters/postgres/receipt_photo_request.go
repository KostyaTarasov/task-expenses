package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) OfferReceiptPhoto(ctx context.Context, job domain.ReceiptPhotoRequest, expires time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO receipt_photo_requests (id,user_id,file_id,mime,expires_at) VALUES ($1,$2,$3,$4,$5)`, job.ID, job.Owner, job.FileID, job.MIME, expires)
	if err != nil {
		return fmt.Errorf("создать запрос распознавания чека: %w", err)
	}
	return nil
}

func (p *Store) RequestReceiptPhoto(ctx context.Context, id string, owner int64, now time.Time) (string, error) {
	var outcome string
	err := p.db(ctx).QueryRow(ctx, `UPDATE receipt_photo_requests
		SET requested_at=COALESCE(requested_at,$3), expires_at=CASE WHEN requested_at IS NULL THEN $4 ELSE expires_at END
		WHERE id=$1 AND user_id=$2 AND expires_at>$3 RETURNING outcome`, id, owner, now, now.Add(24*time.Hour)).Scan(&outcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrReceiptNotFound
	}
	if err != nil {
		return "", fmt.Errorf("запустить распознавание чека: %w", err)
	}
	return outcome, nil
}

func (p *Store) DismissReceiptPhoto(ctx context.Context, id string, owner int64) (bool, error) {
	var dismissed bool
	err := p.db(ctx).QueryRow(ctx, `UPDATE receipt_photo_requests
		SET expires_at=CASE WHEN requested_at IS NULL THEN now() ELSE expires_at END
		WHERE id=$1 AND user_id=$2 RETURNING requested_at IS NULL`, id, owner).Scan(&dismissed)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("отменить предложение распознавания чека: %w", err)
	}
	return dismissed, nil
}

func (p *Store) ClaimReceiptPhoto(ctx context.Context, now time.Time) (domain.ReceiptPhotoRequest, error) {
	var job domain.ReceiptPhotoRequest
	err := p.db(ctx).QueryRow(ctx, `WITH expired AS (
		DELETE FROM receipt_photo_requests WHERE expires_at<=$1
	), next AS (
		SELECT id FROM receipt_photo_requests
		WHERE expires_at>$1 AND requested_at IS NOT NULL AND outcome='' AND (claimed_at IS NULL OR claimed_at<$2)
		ORDER BY requested_at LIMIT 1 FOR UPDATE SKIP LOCKED
	) UPDATE receipt_photo_requests r SET claimed_at=$1 FROM next WHERE r.id=next.id RETURNING r.id,r.user_id,r.file_id,r.mime,r.claimed_at`,
		now, now.Add(-3*time.Minute)).Scan(&job.ID, &job.Owner, &job.FileID, &job.MIME, &job.ClaimedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return job, domain.ErrReceiptNotFound
	}
	if err != nil {
		return job, fmt.Errorf("взять запрос распознавания чека: %w", err)
	}
	return job, nil
}

func (p *Store) FinishReceiptPhoto(ctx context.Context, job domain.ReceiptPhotoRequest, outcome string) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE receipt_photo_requests SET outcome=$4,file_id=''
		WHERE id=$1 AND user_id=$2 AND claimed_at=$3 AND outcome=''`, job.ID, job.Owner, job.ClaimedAt, outcome)
	if err != nil {
		return fmt.Errorf("завершить распознавание чека: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrReceiptStale
	}
	return nil
}
