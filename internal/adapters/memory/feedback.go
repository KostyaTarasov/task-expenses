package memory

import (
	"context"
	"sort"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type memoryFeedback struct {
	item      domain.Feedback
	messageID int64
}
type memoryFeedbackImage struct {
	feedbackID int64
	image      domain.FeedbackImage
}

func cloneFeedback(f domain.Feedback) domain.Feedback {
	f.Attachments = append([]domain.FeedbackAttachment{}, f.Attachments...)
	return f
}

func (r *Repository) CreateFeedback(_ context.Context, in domain.CreateFeedback, maxPerHour int) (domain.Feedback, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, entry := range r.feedback {
		if entry.item.UserID != in.UserID {
			continue
		}
		if in.MessageID > 0 && entry.messageID == in.MessageID {
			return cloneFeedback(entry.item), nil
		}
		if !entry.item.CreatedAt.Before(in.CreatedAt.Add(-time.Hour)) {
			count++
		}
	}
	if count >= maxPerHour {
		return domain.Feedback{}, domain.ErrFeedbackRateLimit
	}
	if r.feedback == nil {
		r.feedback = make(map[int64]memoryFeedback)
	}
	if r.feedbackImages == nil {
		r.feedbackImages = make(map[int64]memoryFeedbackImage)
	}
	r.nextFeedbackID++
	item := domain.Feedback{ID: r.nextFeedbackID, UserID: in.UserID, UserName: r.names[in.UserID], Text: in.Text, Status: "new", CreatedAt: in.CreatedAt, UpdatedAt: in.CreatedAt, Attachments: []domain.FeedbackAttachment{}}
	for _, img := range in.Images {
		r.nextFeedbackImageID++
		imageID := r.nextFeedbackImageID
		r.feedbackImages[imageID] = memoryFeedbackImage{feedbackID: item.ID, image: domain.FeedbackImage{Data: append([]byte{}, img.Data...), ContentType: img.ContentType}}
		item.Attachments = append(item.Attachments, domain.FeedbackAttachment{ID: imageID, ContentType: img.ContentType, Size: len(img.Data)})
	}
	r.feedback[item.ID] = memoryFeedback{item: item, messageID: in.MessageID}
	return cloneFeedback(item), nil
}

func (r *Repository) GetFeedback(_ context.Context, id int64) (domain.Feedback, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.feedback[id]
	if !ok {
		return domain.Feedback{}, domain.ErrFeedbackNotFound
	}
	return cloneFeedback(entry.item), nil
}

func (r *Repository) ListFeedback(_ context.Context, limit, offset int, status string) (domain.FeedbackList, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := []domain.Feedback{}
	for _, entry := range r.feedback {
		if status == "" || entry.item.Status == status {
			items = append(items, cloneFeedback(entry.item))
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID > items[j].ID
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	list := domain.FeedbackList{Items: []domain.Feedback{}, TotalCount: len(items)}
	if offset >= len(items) {
		return list, nil
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	list.Items = items[offset:end]
	return list, nil
}

func (r *Repository) CountNewFeedback(_ context.Context) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var count int64
	for _, entry := range r.feedback {
		if entry.item.Status == "new" {
			count++
		}
	}
	return count, nil
}

func (r *Repository) SetFeedbackStatus(_ context.Context, id int64, status string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.feedback[id]
	if !ok {
		return domain.ErrFeedbackNotFound
	}
	entry.item.Status = status
	entry.item.UpdatedAt = time.Now().UTC()
	r.feedback[id] = entry
	return nil
}

func (r *Repository) FeedbackImage(_ context.Context, feedbackID, imageID int64) (domain.FeedbackImage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	img, ok := r.feedbackImages[imageID]
	if !ok || img.feedbackID != feedbackID {
		return domain.FeedbackImage{}, domain.ErrFeedbackNotFound
	}
	return domain.FeedbackImage{Data: append([]byte{}, img.image.Data...), ContentType: img.image.ContentType}, nil
}

func (r *Repository) FeedbackIntake(_ context.Context, userID int64) (domain.FeedbackIntake, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.feedbackIntake[userID], nil
}

func (r *Repository) SetFeedbackIntake(_ context.Context, userID int64, active bool, messageID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.feedbackIntake == nil {
		r.feedbackIntake = make(map[int64]domain.FeedbackIntake)
	}
	old := r.feedbackIntake[userID]
	if messageID >= old.BoundaryID {
		r.feedbackIntake[userID] = domain.FeedbackIntake{Active: active, BoundaryID: messageID}
	}
	return nil
}
