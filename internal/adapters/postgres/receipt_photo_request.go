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

func (p *Store) QueueReceiptUpload(ctx context.Context, job domain.ReceiptPhotoRequest, now time.Time, limit int) (err error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return fmt.Errorf("начать загрузку фото чека: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, fmt.Errorf("отменить загрузку фото чека: %w", rollbackErr))
		}
	}()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('receipt-upload:' || $1::bigint::text,0))`, job.Owner); err != nil {
		return fmt.Errorf("заблокировать очередь фото пользователя: %w", err)
	}
	tag, err := tx.Exec(ctx, `INSERT INTO receipt_photo_requests (id,user_id,file_id,mime,image,intent,account_id,uploaded_at,expires_at)
		SELECT $1,$2,'',$3,$4,$5,$6,$7,$8 WHERE (
			SELECT count(*) FROM receipt_photo_requests WHERE user_id=$2 AND uploaded_at IS NOT NULL AND expires_at>$7 AND (uploaded_at>$9 OR image IS NOT NULL)
		) < $10 ON CONFLICT (id) DO NOTHING`, job.ID, job.Owner, job.MIME, job.Image, job.Intent, job.AccountID, now, now.Add(24*time.Hour), now.Add(-time.Hour), limit)
	if err != nil {
		return fmt.Errorf("поставить фото чека в очередь: %w", err)
	}
	if tag.RowsAffected() == 0 {
		var queued bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM receipt_photo_requests WHERE id=$1 AND user_id=$2 AND uploaded_at IS NOT NULL AND expires_at>$3)`,
			job.ID, job.Owner, now).Scan(&queued); err != nil {
			return fmt.Errorf("проверить повторную загрузку фото чека: %w", err)
		}
		if !queued {
			return domain.ErrReceiptLimit
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("сохранить загрузку фото чека: %w", err)
	}
	return nil
}

func (p *Store) RequestReceiptPhoto(ctx context.Context, id string, owner int64, now time.Time) (string, error) {
	var outcome string
	err := p.db(ctx).QueryRow(ctx, `UPDATE receipt_photo_requests
		SET requested_at=CASE WHEN uploaded_at IS NULL THEN COALESCE(requested_at,$3) ELSE requested_at END,
		    expires_at=CASE WHEN uploaded_at IS NULL AND requested_at IS NULL THEN $4 ELSE expires_at END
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
		WHERE expires_at>$1 AND COALESCE(requested_at,uploaded_at) IS NOT NULL AND outcome='' AND (claimed_at IS NULL OR claimed_at<$2)
		ORDER BY COALESCE(requested_at,uploaded_at) LIMIT 1 FOR UPDATE SKIP LOCKED
	) UPDATE receipt_photo_requests r SET claimed_at=$1 FROM next WHERE r.id=next.id RETURNING r.id,r.user_id,r.file_id,r.mime,r.image,r.intent,r.account_id,r.claimed_at`,
		now, now.Add(-3*time.Minute)).Scan(&job.ID, &job.Owner, &job.FileID, &job.MIME, &job.Image, &job.Intent, &job.AccountID, &job.ClaimedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return job, domain.ErrReceiptNotFound
	}
	if err != nil {
		return job, fmt.Errorf("взять запрос распознавания чека: %w", err)
	}
	return job, nil
}

func (p *Store) SaveReceiptPhotoResult(ctx context.Context, id string, owner int64, result, editToken, currency string) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE receipt_photo_requests SET result=$3,edit_token=$4,currency=$5 WHERE id=$1 AND user_id=$2`, id, owner, result, editToken, currency)
	if err != nil {
		return fmt.Errorf("сохранить результат фото: %w", err)
	}
	return nil
}

func (p *Store) ReceiptPhotoResult(ctx context.Context, id string, owner int64) (domain.PhotoUploadResult, error) {
	var out domain.PhotoUploadResult
	err := p.db(ctx).QueryRow(ctx, `SELECT id,
		CASE WHEN outcome<>'' THEN outcome WHEN claimed_at IS NOT NULL THEN 'processing' ELSE 'queued' END,
		result,edit_token,COALESCE(currency,'')
		FROM receipt_photo_requests WHERE id=$1 AND user_id=$2 AND intent<>''`, id, owner).Scan(&out.ID, &out.Status, &out.Result, &out.EditToken, &out.Currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, domain.ErrReceiptNotFound
	}
	if err != nil {
		return out, fmt.Errorf("прочитать результат фото: %w", err)
	}
	return out, nil
}

func (p *Store) FinishReceiptPhoto(ctx context.Context, job domain.ReceiptPhotoRequest, outcome string) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE receipt_photo_requests SET outcome=$4,file_id='',image=NULL
		WHERE id=$1 AND user_id=$2 AND claimed_at=$3 AND outcome=''`, job.ID, job.Owner, job.ClaimedAt, outcome)
	if err != nil {
		return fmt.Errorf("завершить распознавание чека: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrReceiptStale
	}
	return nil
}
