package memory

import (
	"context"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type memoryStatementBatch struct {
	batch   domain.StatementPhotoBatch
	outcome string
}

func (r *Repository) QueueStatementPhotoBatch(_ context.Context, batch domain.StatementPhotoBatch, _ time.Time, limit int) error {
	if len(batch.Photos) == 0 || len(r.statementBatches) >= limit {
		return domain.ErrReceiptLimit
	}
	r.statementBatches[batch.ID] = memoryStatementBatch{batch: batch}
	return nil
}

func (r *Repository) ClaimStatementPhotoBatch(_ context.Context, now time.Time) (domain.StatementPhotoBatch, error) {
	for id, record := range r.statementBatches {
		if record.outcome != "" || !record.batch.ClaimedAt.IsZero() {
			continue
		}
		record.batch.ClaimedAt = now
		r.statementBatches[id] = record
		return record.batch, nil
	}
	return domain.StatementPhotoBatch{}, domain.ErrReceiptNotFound
}

func (r *Repository) FinishStatementPhotoBatch(_ context.Context, batch domain.StatementPhotoBatch, outcome string) error {
	record, ok := r.statementBatches[batch.ID]
	if !ok || record.outcome != "" || !record.batch.ClaimedAt.Equal(batch.ClaimedAt) {
		return domain.ErrReceiptStale
	}
	record.outcome = outcome
	record.batch.Photos = nil
	r.statementBatches[batch.ID] = record
	return nil
}
