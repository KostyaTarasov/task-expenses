package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) SaveStatementDraft(ctx context.Context, owner int64, draft domain.StatementDraft) (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("создать черновик выписки: %w", err)
	}
	token := hex.EncodeToString(nonce[:])
	rows, err := json.Marshal(draft.Rows)
	if err != nil {
		return "", fmt.Errorf("закодировать черновик выписки: %w", err)
	}
	if _, err := p.db(ctx).Exec(ctx, `WITH expired AS (DELETE FROM statement_drafts WHERE expires_at<=now())
		INSERT INTO statement_drafts (token,user_id,rows,skipped,expires_at) VALUES ($1,$2,$3,$4,now()+interval '24 hours')`, token, owner, rows, draft.Skipped); err != nil {
		return "", fmt.Errorf("сохранить черновик выписки: %w", err)
	}
	return token, nil
}

func (p *Store) GetStatementDraft(ctx context.Context, token string, owner int64, lock bool) (domain.StatementDraft, error) {
	query := "SELECT rows,skipped,saved FROM statement_drafts WHERE token=$1 AND user_id=$2 AND expires_at>now()"
	if lock {
		query += " FOR UPDATE"
	}
	var rows []byte
	var draft domain.StatementDraft
	err := p.db(ctx).QueryRow(ctx, query, token, owner).Scan(&rows, &draft.Skipped, &draft.Saved)
	if errors.Is(err, pgx.ErrNoRows) {
		return draft, domain.ErrReceiptNotFound
	}
	if err != nil {
		return draft, fmt.Errorf("прочитать черновик выписки: %w", err)
	}
	if err := json.Unmarshal(rows, &draft.Rows); err != nil {
		return draft, fmt.Errorf("декодировать черновик выписки: %w", err)
	}
	return draft, nil
}

func (p *Store) CompleteStatementDraft(ctx context.Context, token string, owner int64) error {
	tag, err := p.db(ctx).Exec(ctx, "UPDATE statement_drafts SET saved=true, rows='[]'::jsonb WHERE token=$1 AND user_id=$2 AND NOT saved", token, owner)
	if err != nil {
		return fmt.Errorf("закрыть черновик выписки: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrReceiptNotFound
	}
	return nil
}
