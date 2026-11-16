package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) CreateFeedback(ctx context.Context, in domain.CreateFeedback, maxPerHour int) (domain.Feedback, error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return domain.Feedback{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('feedback:' || $1::bigint::text,0))`, in.UserID); err != nil {
		return domain.Feedback{}, err
	}
	if in.MessageID > 0 {
		var id int64
		err = tx.QueryRow(ctx, `SELECT id FROM feedback WHERE user_id=$1 AND source_message_id=$2`, in.UserID, in.MessageID).Scan(&id)
		if err == nil {
			if err = tx.Commit(ctx); err != nil {
				return domain.Feedback{}, err
			}
			return p.GetFeedback(ctx, id)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return domain.Feedback{}, err
		}
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM feedback WHERE user_id=$1 AND created_at >= $2`, in.UserID, in.CreatedAt.Add(-time.Hour)).Scan(&count); err != nil {
		return domain.Feedback{}, err
	}
	if count >= maxPerHour {
		return domain.Feedback{}, domain.ErrFeedbackRateLimit
	}
	var messageID *int64
	if in.MessageID > 0 {
		messageID = &in.MessageID
	}
	var id int64
	if err = tx.QueryRow(ctx, `INSERT INTO feedback(user_id,source_message_id,text,created_at,updated_at) VALUES($1,$2,$3,$4,$4) RETURNING id`, in.UserID, messageID, in.Text, in.CreatedAt).Scan(&id); err != nil {
		return domain.Feedback{}, err
	}
	for _, img := range in.Images {
		if _, err = tx.Exec(ctx, `INSERT INTO feedback_attachments(feedback_id,content_type,data) VALUES($1,$2,$3)`, id, img.ContentType, img.Data); err != nil {
			return domain.Feedback{}, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return domain.Feedback{}, err
	}
	return p.GetFeedback(ctx, id)
}

func (p *Store) GetFeedback(ctx context.Context, id int64) (domain.Feedback, error) {
	var item domain.Feedback
	err := p.db(ctx).QueryRow(ctx, `SELECT f.id,f.user_id,COALESCE(u.name,''),f.text,f.status,f.created_at,f.updated_at FROM feedback f JOIN users u ON u.telegram_id=f.user_id WHERE f.id=$1`, id).
		Scan(&item.ID, &item.UserID, &item.UserName, &item.Text, &item.Status, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Feedback{}, domain.ErrFeedbackNotFound
	}
	if err != nil {
		return domain.Feedback{}, err
	}
	items := []domain.Feedback{item}
	if err = p.attachFeedback(ctx, items); err != nil {
		return domain.Feedback{}, err
	}
	return items[0], nil
}

func (p *Store) attachFeedback(ctx context.Context, items []domain.Feedback) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(items))
	indexes := make(map[int64]int, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
		indexes[items[i].ID] = i
		items[i].Attachments = []domain.FeedbackAttachment{}
	}
	rows, err := p.db(ctx).Query(ctx, `SELECT id,feedback_id,content_type,octet_length(data) FROM feedback_attachments WHERE feedback_id=ANY($1) ORDER BY id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var img domain.FeedbackAttachment
		var parent int64
		if err = rows.Scan(&img.ID, &parent, &img.ContentType, &img.Size); err != nil {
			return err
		}
		i := indexes[parent]
		items[i].Attachments = append(items[i].Attachments, img)
	}
	return rows.Err()
}

func (p *Store) ListFeedback(ctx context.Context, limit, offset int, status string) (domain.FeedbackList, error) {
	list := domain.FeedbackList{Items: []domain.Feedback{}}
	if err := p.db(ctx).QueryRow(ctx, `SELECT count(*) FROM feedback WHERE ($1='' OR status=$1)`, status).Scan(&list.TotalCount); err != nil {
		return list, err
	}
	rows, err := p.db(ctx).Query(ctx, `SELECT f.id,f.user_id,COALESCE(u.name,''),f.text,f.status,f.created_at,f.updated_at FROM feedback f JOIN users u ON u.telegram_id=f.user_id WHERE ($1='' OR f.status=$1) ORDER BY f.created_at DESC,f.id DESC LIMIT $2 OFFSET $3`, status, limit, offset)
	if err != nil {
		return list, err
	}
	defer rows.Close()
	for rows.Next() {
		var item domain.Feedback
		if err = rows.Scan(&item.ID, &item.UserID, &item.UserName, &item.Text, &item.Status, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return list, err
		}
		list.Items = append(list.Items, item)
	}
	if err = rows.Err(); err != nil {
		return list, err
	}
	rows.Close()
	if err = p.attachFeedback(ctx, list.Items); err != nil {
		return list, err
	}
	return list, nil
}

func (p *Store) CountNewFeedback(ctx context.Context) (int64, error) {
	var count int64
	err := p.db(ctx).QueryRow(ctx, `SELECT count(*) FROM feedback WHERE status='new'`).Scan(&count)
	return count, err
}

func (p *Store) SetFeedbackStatus(ctx context.Context, id int64, status string) error {
	result, err := p.db(ctx).Exec(ctx, `UPDATE feedback SET status=$2,updated_at=now() WHERE id=$1`, id, status)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return domain.ErrFeedbackNotFound
	}
	return nil
}

func (p *Store) FeedbackImage(ctx context.Context, feedbackID, imageID int64) (domain.FeedbackImage, error) {
	var img domain.FeedbackImage
	err := p.db(ctx).QueryRow(ctx, `SELECT data,content_type FROM feedback_attachments WHERE feedback_id=$1 AND id=$2`, feedbackID, imageID).Scan(&img.Data, &img.ContentType)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.FeedbackImage{}, domain.ErrFeedbackNotFound
	}
	return img, err
}

func (p *Store) FeedbackIntake(ctx context.Context, userID int64) (domain.FeedbackIntake, error) {
	var state domain.FeedbackIntake
	err := p.db(ctx).QueryRow(ctx, `SELECT active,CASE WHEN updated_at>now()-interval '1 day' THEN boundary_message_id ELSE 0 END FROM feedback_intake WHERE user_id=$1`, userID).Scan(&state.Active, &state.BoundaryID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.FeedbackIntake{}, nil
	}
	return state, err
}

func (p *Store) SetFeedbackIntake(ctx context.Context, userID int64, active bool, messageID int64) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO feedback_intake(user_id,active,boundary_message_id) VALUES($1,$2,$3)
 ON CONFLICT(user_id) DO UPDATE SET
 active=CASE WHEN EXCLUDED.boundary_message_id>=CASE WHEN feedback_intake.updated_at>now()-interval '1 day' THEN feedback_intake.boundary_message_id ELSE 0 END THEN EXCLUDED.active ELSE feedback_intake.active END,
 boundary_message_id=GREATEST(CASE WHEN feedback_intake.updated_at>now()-interval '1 day' THEN feedback_intake.boundary_message_id ELSE 0 END,EXCLUDED.boundary_message_id),updated_at=now()`, userID, active, messageID)
	return err
}
