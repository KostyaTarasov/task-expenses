package memory

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (r *Repository) GetCollaborationReceipt(_ context.Context, id string, userID int64) (domain.ReceiptDraft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.receipts[id]
	if !ok || d.Collaboration == nil {
		return domain.ReceiptDraft{}, domain.ErrReceiptNotFound
	}
	allowed := d.UserID == userID
	for _, member := range d.Collaboration.Members {
		allowed = allowed || member.UserID == userID
	}
	if !allowed {
		return domain.ReceiptDraft{}, domain.ErrReceiptNotFound
	}
	return copyReceipt(d)
}
func (r *Repository) SaveCollaborationReceipt(_ context.Context, d domain.ReceiptDraft, revision int64, now time.Time) (domain.ReceiptDraft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	old, ok := r.receipts[d.ID]
	if !ok || old.UserID != d.UserID {
		return domain.ReceiptDraft{}, domain.ErrReceiptNotFound
	}
	resolving := old.HasUnfinishedCollection() && (d.Collaboration == nil || d.Collaboration.State == domain.ReceiptStateReview)
	if old.Status != domain.ReceiptStatusDraft || old.Revision != revision || !now.Before(old.ExpiresAt) && !resolving {
		return domain.ReceiptDraft{}, domain.ErrReceiptStale
	}
	if d.Collaboration != nil {
		for id, other := range r.receipts {
			if id != d.ID && other.UserID == d.UserID && other.Collaboration != nil && other.Collaboration.RequestID == d.Collaboration.RequestID {
				return domain.ReceiptDraft{}, domain.ErrReceiptStale
			}
		}
	}
	d.Revision = revision + 1
	stored, err := copyReceipt(d)
	if err != nil {
		return d, err
	}
	r.receipts[d.ID] = stored
	return copyReceipt(stored)
}
func (r *Repository) SetReceiptMemberExpense(_ context.Context, id string, slot int, userID, expenseID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.receipts[id]
	if !ok || d.Collaboration == nil || slot < 0 || slot >= len(d.Collaboration.Members) || d.Collaboration.Members[slot].UserID != userID {
		return domain.ErrReceiptNotFound
	}
	d.Collaboration.Members[slot].ExpenseID = expenseID
	return nil
}
func (r *Repository) SetReceiptDebtUndelivered(_ context.Context, id string, owner int64, slot int, participant, until int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.receipts[id]
	if !ok || d.UserID != owner || d.Status != domain.ReceiptStatusCommitted || d.Collaboration == nil || d.Collaboration.Mode != domain.ReceiptModeManual || slot <= 0 || slot >= len(d.Collaboration.Members) || d.Collaboration.Members[slot].UserID != participant {
		return domain.ErrReceiptNotFound
	}
	d.Collaboration.Members[slot].UndeliveredUntil = until
	return nil
}

func (r *Repository) ReceiptByContactRequest(_ context.Context, owner int64, requestID int32) (domain.ReceiptDraft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.receipts {
		if d.UserID == owner && d.Collaboration != nil && d.Collaboration.RequestID == requestID {
			return copyReceipt(d)
		}
	}
	return domain.ReceiptDraft{}, domain.ErrReceiptNotFound
}
func (r *Repository) ListCollaborationReceipts(_ context.Context, userID int64, now time.Time, limit int) ([]domain.ReceiptDraft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []domain.ReceiptDraft{}
	for _, d := range r.receipts {
		canResolve := d.UserID == userID && d.HasUnfinishedCollection()
		if d.Status != domain.ReceiptStatusDraft || d.Collaboration == nil || !now.Before(d.ExpiresAt) && !canResolve {
			continue
		}
		allowed := d.UserID == userID
		if d.Collaboration.State != domain.ReceiptStateSetup {
			for _, member := range d.Collaboration.Members {
				allowed = allowed || member.UserID == userID
			}
		}
		if !allowed {
			continue
		}
		copy, err := copyReceipt(d)
		if err != nil {
			return nil, err
		}
		out = append(out, copy)
	}
	slices.SortFunc(out, func(a, b domain.ReceiptDraft) int {
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return strings.Compare(a.ID, b.ID)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
func (r *Repository) ReceiptUserName(_ context.Context, userID int64) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.names[userID], nil
}

func (r *Repository) EnsureReceiptUser(_ context.Context, userID int64, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.names[userID]; !exists {
		r.names[userID] = name
	}
	return nil
}

type receiptImage struct {
	mime      string
	data      []byte
	createdAt time.Time
}

func (r *Repository) SaveReceiptImage(_ context.Context, id string, owner int64, mime string, data []byte, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.receipts[id]
	if !ok || d.UserID != owner {
		return domain.ErrReceiptNotFound
	}
	if r.receiptImages == nil {
		r.receiptImages = map[string]receiptImage{}
	}
	r.receiptImages[id] = receiptImage{mime: mime, data: append([]byte(nil), data...), createdAt: now}
	return nil
}

func (r *Repository) ReceiptImage(_ context.Context, id string, viewer int64, now, cutoff time.Time) (string, []byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.receipts[id]
	image, saved := r.receiptImages[id]
	if !ok || !saved || !image.createdAt.After(cutoff) || d.Status != domain.ReceiptStatusCommitted && !now.Before(d.ExpiresAt) {
		return "", nil, domain.ErrReceiptNotFound
	}
	allowed := d.UserID == viewer
	if d.Collaboration != nil && d.Collaboration.State != domain.ReceiptStateSetup {
		for _, member := range d.Collaboration.Members {
			allowed = allowed || member.UserID == viewer
		}
	}
	if !allowed {
		return "", nil, domain.ErrReceiptNotFound
	}
	return image.mime, append([]byte(nil), image.data...), nil
}

func (r *Repository) PurgeReceiptImages(_ context.Context, cutoff time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, image := range r.receiptImages {
		if !image.createdAt.After(cutoff) {
			delete(r.receiptImages, id)
		}
	}
	return nil
}

func (r *Repository) ListClosedReceipts(_ context.Context, userID int64, limit int) ([]domain.ReceiptDraft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []domain.ReceiptDraft{}
	for _, d := range r.receipts {
		if d.Status != domain.ReceiptStatusCommitted {
			continue
		}
		allowed := d.UserID == userID
		if d.Collaboration != nil && d.Collaboration.State != domain.ReceiptStateSetup {
			for _, member := range d.Collaboration.Members {
				allowed = allowed || member.UserID == userID
			}
		}
		if !allowed {
			continue
		}
		copy, err := copyReceipt(d)
		if err != nil {
			return nil, err
		}
		out = append(out, copy)
	}
	slices.SortFunc(out, func(a, b domain.ReceiptDraft) int { return b.CreatedAt.Compare(a.CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
