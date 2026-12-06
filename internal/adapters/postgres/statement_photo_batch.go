package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) QueueStatementPhotoBatch(ctx context.Context, batch domain.StatementPhotoBatch, now time.Time, limit int) (err error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return fmt.Errorf("начать загрузку выписки: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, fmt.Errorf("отменить загрузку выписки: %w", rollbackErr))
		}
	}()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('receipt-upload:' || $1::bigint::text,0))`, batch.Owner); err != nil {
		return fmt.Errorf("заблокировать очередь фото пользователя: %w", err)
	}
	var active int
	if err := tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM receipt_photo_requests WHERE user_id=$1 AND uploaded_at IS NOT NULL AND expires_at>$2 AND (uploaded_at>$3 OR image IS NOT NULL)) +
		(SELECT COALESCE(sum(photo_count),0) FROM statement_photo_batches WHERE user_id=$1 AND expires_at>$2 AND outcome='')`,
		batch.Owner, now, now.Add(-time.Hour)).Scan(&active); err != nil {
		return fmt.Errorf("проверить очередь скриншотов: %w", err)
	}
	if len(batch.Photos) == 0 || active+len(batch.Photos) > limit {
		return domain.ErrReceiptLimit
	}
	if _, err := tx.Exec(ctx, `INSERT INTO statement_photo_batches(id,user_id,photo_count,account_id,uploaded_at,expires_at) VALUES($1,$2,$3,$4,$5,$6)`,
		batch.ID, batch.Owner, len(batch.Photos), batch.AccountID, now, now.Add(24*time.Hour)); err != nil {
		return fmt.Errorf("поставить выписку в очередь: %w", err)
	}
	for i, photo := range batch.Photos {
		if _, err := tx.Exec(ctx, `INSERT INTO statement_photo_batch_images(batch_id,position,mime,image) VALUES($1,$2,$3,$4)`, batch.ID, i+1, photo.MIME, photo.Image); err != nil {
			return fmt.Errorf("сохранить скриншот %d выписки: %w", i+1, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("сохранить выписку: %w", err)
	}
	return nil
}

func (p *Store) ClaimStatementPhotoBatch(ctx context.Context, now time.Time) (batch domain.StatementPhotoBatch, err error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return batch, fmt.Errorf("начать обработку выписки: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, fmt.Errorf("отменить обработку выписки: %w", rollbackErr))
		}
	}()
	err = tx.QueryRow(ctx, `WITH expired AS (
		DELETE FROM statement_photo_batches WHERE expires_at<=$1
	), expired_drafts AS (
		DELETE FROM statement_drafts WHERE expires_at<=$1
	), next AS (
		SELECT id FROM statement_photo_batches
		WHERE expires_at>$1 AND outcome='' AND (claimed_at IS NULL OR claimed_at<$2)
		ORDER BY uploaded_at LIMIT 1 FOR UPDATE SKIP LOCKED
	) UPDATE statement_photo_batches b SET claimed_at=$1 FROM next WHERE b.id=next.id
	RETURNING b.id,b.user_id,b.account_id,b.uploaded_at,b.claimed_at`, now, now.Add(-5*time.Minute)).Scan(&batch.ID, &batch.Owner, &batch.AccountID, &batch.UploadedAt, &batch.ClaimedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(ctx); err != nil {
			return batch, fmt.Errorf("очистить просроченные выписки: %w", err)
		}
		return batch, domain.ErrReceiptNotFound
	}
	if err != nil {
		return batch, fmt.Errorf("взять выписку из очереди: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT mime,image FROM statement_photo_batch_images WHERE batch_id=$1 ORDER BY position`, batch.ID)
	if err != nil {
		return batch, fmt.Errorf("прочитать скриншоты выписки: %w", err)
	}
	for rows.Next() {
		var photo domain.StatementPhoto
		if err := rows.Scan(&photo.MIME, &photo.Image); err != nil {
			rows.Close()
			return batch, fmt.Errorf("прочитать скриншот выписки: %w", err)
		}
		batch.Photos = append(batch.Photos, photo)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return batch, fmt.Errorf("перебрать скриншоты выписки: %w", err)
	}
	rows.Close()
	if len(batch.Photos) == 0 {
		return batch, errors.New("в очереди выписки нет изображений")
	}
	if err := tx.Commit(ctx); err != nil {
		return batch, fmt.Errorf("зафиксировать обработку выписки: %w", err)
	}
	return batch, nil
}

func (p *Store) SaveStatementPhotoResult(ctx context.Context, id string, owner int64, result, editToken, currency string) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE statement_photo_batches SET result=$3,edit_token=$4,currency=$5 WHERE id=$1 AND user_id=$2`, id, owner, result, editToken, currency)
	if err != nil {
		return fmt.Errorf("сохранить результат выписки: %w", err)
	}
	return nil
}

func (p *Store) StatementPhotoResult(ctx context.Context, id string, owner int64) (domain.PhotoUploadResult, error) {
	var out domain.PhotoUploadResult
	err := p.db(ctx).QueryRow(ctx, `SELECT id,
		CASE WHEN outcome<>'' THEN outcome WHEN claimed_at IS NOT NULL THEN 'processing' ELSE 'queued' END,
		result,edit_token,COALESCE(currency,'')
		FROM statement_photo_batches WHERE id=$1 AND user_id=$2`, id, owner).Scan(&out.ID, &out.Status, &out.Result, &out.EditToken, &out.Currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, domain.ErrReceiptNotFound
	}
	if err != nil {
		return out, fmt.Errorf("прочитать результат выписки: %w", err)
	}
	return out, nil
}

func (p *Store) FinishStatementPhotoBatch(ctx context.Context, batch domain.StatementPhotoBatch, outcome string) error {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return fmt.Errorf("начать завершение выписки: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `UPDATE statement_photo_batches SET outcome=$4 WHERE id=$1 AND user_id=$2 AND claimed_at=$3 AND outcome=''`, batch.ID, batch.Owner, batch.ClaimedAt, outcome)
	if err != nil {
		return fmt.Errorf("завершить выписку: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrReceiptStale
	}
	if _, err := tx.Exec(ctx, `DELETE FROM statement_photo_batch_images WHERE batch_id=$1`, batch.ID); err != nil {
		return fmt.Errorf("удалить обработанные скриншоты: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("сохранить результат выписки: %w", err)
	}
	return nil
}
