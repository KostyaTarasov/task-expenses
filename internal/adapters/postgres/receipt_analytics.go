package postgres

import (
	"context"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (p *Store) RecordReceiptEvent(ctx context.Context, event domain.ReceiptEvent) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO receipt_analytics_events(receipt_id,owner_id,user_id,kind,occurred_at)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, event.ReceiptID, event.OwnerID, event.UserID, event.Kind, event.At)
	return err
}
