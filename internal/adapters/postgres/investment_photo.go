package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) FinishInvestmentPhoto(ctx context.Context, job domain.ReceiptPhotoRequest, outcome, summary string, draft *domain.InvestmentPhotoDraft) error {
	var payload []byte
	var currency, token string
	if draft != nil {
		var err error
		payload, err = json.Marshal(draft)
		if err != nil {
			return fmt.Errorf("закодировать черновик сделки: %w", err)
		}
		currency, token = draft.AccountCurrency, "investment-review"
	}
	tag, err := p.db(ctx).Exec(ctx, `UPDATE receipt_photo_requests
		SET outcome=$4, result=$5, investment_draft=$6, edit_token=$7, currency=$8, image=NULL, file_id=''
		WHERE id=$1 AND user_id=$2 AND claimed_at=$3 AND outcome='' AND intent='investments'`, job.ID, job.Owner, job.ClaimedAt, outcome, summary, payload, token, currency)
	if err != nil {
		return fmt.Errorf("сохранить результат фото сделки: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrReceiptStale
	}
	return nil
}

func (p *Store) GetInvestmentPhotoDraft(ctx context.Context, id string, owner int64, lock bool) (domain.InvestmentPhotoDraft, error) {
	query := `SELECT investment_draft, edit_token FROM receipt_photo_requests
		WHERE id=$1 AND user_id=$2 AND intent='investments' AND outcome='ready' AND expires_at>now()
		AND (investment_draft IS NOT NULL OR edit_token='investment-saved')`
	if lock {
		query += " FOR UPDATE"
	}
	var raw []byte
	var status string
	var draft domain.InvestmentPhotoDraft
	err := p.db(ctx).QueryRow(ctx, query, id, owner).Scan(&raw, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return draft, domain.ErrReceiptNotFound
	}
	if err != nil {
		return draft, fmt.Errorf("прочитать черновик сделки: %w", err)
	}
	if status == "investment-saved" {
		draft.Saved = true
		return draft, nil
	}
	if err := json.Unmarshal(raw, &draft); err != nil {
		return draft, fmt.Errorf("декодировать черновик сделки: %w", err)
	}
	return draft, nil
}

func (p *Store) CompleteInvestmentPhotoDraft(ctx context.Context, id string, owner int64) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE receipt_photo_requests
		SET edit_token='investment-saved', investment_draft=NULL
		WHERE id=$1 AND user_id=$2 AND intent='investments' AND edit_token='investment-review'`, id, owner)
	if err != nil {
		return fmt.Errorf("закрыть черновик сделки: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrReceiptNotFound
	}
	return nil
}

func (p *Store) DeleteInvestmentPhotoDraft(ctx context.Context, id string, owner int64) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE receipt_photo_requests
		SET edit_token='investment-deleted', investment_draft=NULL, result='', currency=NULL
		WHERE id=$1 AND user_id=$2 AND intent='investments' AND outcome='ready' AND expires_at>now()
		AND edit_token IN ('investment-review','investment-deleted')`, id, owner)
	if err != nil {
		return fmt.Errorf("удалить черновик сделки: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrReceiptNotFound
	}
	return nil
}
