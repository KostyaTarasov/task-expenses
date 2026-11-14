package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) AcquireBot(ctx context.Context, botID int64) (func(), <-chan error, error) {
	conn, err := p.pool.Acquire(ctx)
	if err != nil {
		return nil, nil, err
	}
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended('telegram-bot:'||$1::bigint::text,0))`, botID).Scan(&locked); err != nil {
		conn.Release()
		return nil, nil, err
	}
	if !locked {
		conn.Release()
		return nil, nil, fmt.Errorf("другой экземпляр бота ещё работает")
	}
	leaseCtx, cancel := context.WithCancel(ctx)
	lost := make(chan error, 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-leaseCtx.Done():
				return
			case <-ticker.C:
				pingCtx, stop := context.WithTimeout(leaseCtx, 3*time.Second)
				err := conn.Ping(pingCtx)
				stop()
				if err != nil && leaseCtx.Err() == nil {
					lost <- fmt.Errorf("потеряно соединение блокировки бота")
					return
				}
			}
		}
	}()
	return func() {
		cancel()
		<-stopped
		closeCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_ = conn.Conn().Close(closeCtx)
		conn.Release()
	}, lost, nil
}

func (p *Store) RecoverUpdates(ctx context.Context, botID int64) error {
	_, err := p.pool.Exec(ctx, `UPDATE telegram_inbox SET
 state=CASE WHEN payload @> '{"profile_deleted":true}'::jsonb THEN 'done' ELSE 'pending' END,
 user_id=CASE WHEN payload @> '{"profile_deleted":true}'::jsonb THEN 0 ELSE user_id END,
 payload=CASE WHEN payload @> '{"profile_deleted":true}'::jsonb THEN '{}'::jsonb ELSE payload END
 WHERE bot_id=$1 AND state='running'`, botID)
	return err
}
func (p *Store) PollOffset(ctx context.Context, botID int64) (int64, error) {
	var offset int64
	err := p.pool.QueryRow(ctx, `SELECT CASE WHEN touched_at < now()-interval '7 days' THEN 0 ELSE next_offset END FROM telegram_poll_state WHERE bot_id=$1`, botID).Scan(&offset)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return offset, err
}
func (p *Store) QueueUpdates(ctx context.Context, botID int64, updates []domain.TelegramUpdate, offset int64) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var pending int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM telegram_inbox WHERE bot_id=$1 AND state <> 'done' AND NOT rejected`, botID).Scan(&pending); err != nil {
		return err
	}
	for _, update := range updates {
		var waiting int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM telegram_inbox WHERE bot_id=$1 AND user_id=$2 AND priority=$3 AND state <> 'done' AND NOT rejected`, botID, update.UserID, update.Priority).Scan(&waiting); err != nil {
			return err
		}
		limit := 5
		if update.Priority == 2 {
			limit = 2
		}
		rejected := waiting >= limit || pending >= 10000 && update.Priority != 2
		priority, state, payload := update.Priority, "pending", update.Payload
		if rejected {
			priority = 1
			var alreadyNotified bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM telegram_inbox WHERE bot_id=$1 AND user_id=$2 AND rejected AND created_at>now()-interval '1 minute')`, botID, update.UserID).Scan(&alreadyNotified); err != nil {
				return err
			}
			if alreadyNotified {
				state, payload = "done", []byte(`{}`)
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO telegram_inbox(bot_id,update_id,user_id,priority,payload,rejected,state) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, botID, update.ID, update.UserID, priority, payload, rejected, state)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 && !rejected {
			pending++
		}
	}

	if _, err := tx.Exec(ctx, `INSERT INTO telegram_poll_state(bot_id,next_offset) VALUES($1,$2) ON CONFLICT(bot_id) DO UPDATE SET next_offset=EXCLUDED.next_offset,touched_at=clock_timestamp()`, botID, offset); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (p *Store) ClaimUpdate(ctx context.Context, botID int64, priority int) (domain.TelegramUpdate, bool, error) {
	var update domain.TelegramUpdate
	update.BotID = botID
	err := p.pool.QueryRow(ctx, `WITH candidate AS (
 SELECT i.update_id FROM telegram_inbox i
 WHERE i.bot_id=$1 AND i.priority=$2 AND i.state='pending'
 AND NOT EXISTS(
  SELECT 1 FROM telegram_inbox earlier
  WHERE earlier.bot_id=i.bot_id AND earlier.user_id=i.user_id AND earlier.update_id <> i.update_id AND earlier.state <> 'done'
  AND (earlier.priority=i.priority
       OR earlier.payload->'callback_query'->>'data' LIKE 'profile:delete:%'
       OR earlier.payload @> '{"profile_deleted":true}'::jsonb
       OR i.payload->'callback_query'->>'data' LIKE 'profile:delete:%')
  AND (earlier.state='running' OR earlier.update_id<i.update_id)
 )
 ORDER BY i.update_id FOR UPDATE SKIP LOCKED LIMIT 1
 ) UPDATE telegram_inbox i SET state='running' FROM candidate c WHERE i.bot_id=$1 AND i.update_id=c.update_id RETURNING i.update_id,i.user_id,i.priority,i.payload,i.rejected`, botID, priority).Scan(&update.ID, &update.UserID, &update.Priority, &update.Payload, &update.Rejected)
	if errors.Is(err, pgx.ErrNoRows) {
		return update, false, nil
	}
	return update, err == nil, err
}
func (p *Store) FinishUpdate(ctx context.Context, botID, id int64) error {
	_, err := p.pool.Exec(ctx, `UPDATE telegram_inbox SET state='done',payload='{}'::jsonb,
 user_id=CASE WHEN payload @> '{"profile_deleted":true}'::jsonb THEN 0 ELSE user_id END
 WHERE bot_id=$1 AND update_id=$2`, botID, id)
	return err
}
func (p *Store) PruneUpdates(ctx context.Context, botID int64) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM telegram_inbox WHERE bot_id=$1 AND state='done' AND created_at < now()-interval '7 days'`, botID)
	return err
}
