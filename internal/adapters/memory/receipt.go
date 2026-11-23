package memory

import (
	"context"
	"encoding/json"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func copyReceipt(d domain.ReceiptDraft) (domain.ReceiptDraft, error) {
	data, err := json.Marshal(d)
	if err != nil {
		return domain.ReceiptDraft{}, err
	}
	var copy domain.ReceiptDraft
	if err = json.Unmarshal(data, &copy); err != nil {
		return copy, err
	}
	if d.Collaboration != nil {
		encoded, err := json.Marshal(d.Collaboration)
		if err != nil {
			return copy, err
		}
		copy.Collaboration = &domain.ReceiptCollaboration{}
		if err := json.Unmarshal(encoded, copy.Collaboration); err != nil {
			return copy, err
		}
	}
	copy.UserID = d.UserID
	copy.CreatedAt = d.CreatedAt
	return copy, nil
}
func (r *Repository) CreateReceipt(_ context.Context, d domain.ReceiptDraft, limit int) (domain.ReceiptDraft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	active, recent := 0, 0
	for _, old := range r.receipts {
		if old.UserID != d.UserID {
			continue
		}
		if old.Status == domain.ReceiptStatusDraft && d.CreatedAt.Before(old.ExpiresAt) && (old.Input.Total != 0 || len(old.Input.Items) > 0 || len(old.Input.Shares) > 0) {
			active++
		}
		if !old.CreatedAt.Before(d.CreatedAt.Add(-time.Hour)) {
			recent++
		}
	}
	if active >= limit || recent >= limit {
		return domain.ReceiptDraft{}, domain.ErrReceiptLimit
	}
	copy, err := copyReceipt(d)
	if err != nil {
		return copy, err
	}
	if r.receipts == nil {
		r.receipts = make(map[string]domain.ReceiptDraft)
	}
	r.receipts[d.ID] = copy
	return copyReceipt(copy)
}
func (r *Repository) GetReceipt(_ context.Context, id string, userID int64) (domain.ReceiptDraft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.receipts[id]
	if !ok || d.UserID != userID {
		return domain.ReceiptDraft{}, domain.ErrReceiptNotFound
	}
	return copyReceipt(d)
}
func (r *Repository) UpdateReceipt(_ context.Context, id string, userID, revision int64, in domain.ReceiptInput, now time.Time) (domain.ReceiptDraft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.receipts[id]
	if !ok || d.UserID != userID {
		return domain.ReceiptDraft{}, domain.ErrReceiptNotFound
	}
	if d.Status != domain.ReceiptStatusDraft || d.Revision != revision || d.Collaboration != nil && d.Collaboration.State != domain.ReceiptStateSetup {
		return domain.ReceiptDraft{}, domain.ErrReceiptStale
	}
	if !now.Before(d.ExpiresAt) {
		return domain.ReceiptDraft{}, domain.ErrReceiptExpired
	}
	d.Input = in
	d.Revision++
	copy, err := copyReceipt(d)
	if err != nil {
		return copy, err
	}
	r.receipts[id] = copy
	return copyReceipt(copy)
}
func (r *Repository) DeleteReceipt(_ context.Context, id string, userID, revision int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.receipts[id]
	if !ok || d.UserID != userID {
		return domain.ErrReceiptNotFound
	}
	if d.Status != domain.ReceiptStatusDraft || d.Revision != revision || d.Collaboration != nil && d.Collaboration.State != domain.ReceiptStateSetup {
		return domain.ErrReceiptStale
	}
	delete(r.receipts, id)
	return nil
}
func (r *Repository) CommitReceipt(_ context.Context, id string, userID, revision int64, writes domain.ReceiptWrites, now time.Time) (domain.ReceiptResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.receipts[id]
	if !ok || d.UserID != userID {
		return domain.ReceiptResult{}, domain.ErrReceiptNotFound
	}
	if d.Status == domain.ReceiptStatusCommitted && d.Result != nil {
		return *d.Result, nil
	}
	if d.Revision != revision || d.Collaboration != nil && d.Collaboration.State != domain.ReceiptStateReview {
		return domain.ReceiptResult{}, domain.ErrReceiptStale
	}
	if d.Collaboration == nil && !now.Before(d.ExpiresAt) {
		return domain.ReceiptResult{}, domain.ErrReceiptExpired
	}
	result := domain.ReceiptResult{Debts: []domain.Debt{}}
	if in := writes.Expense; in != nil {
		r.nextID++
		e := domain.Expense{Source: in.Source, ID: r.nextID, UserID: userID, Amount: in.Amount, Category: in.Category, SpentAt: domain.Date{Time: in.SpentAt}, Comment: in.Comment, CreatedAt: now, UpdatedAt: now}
		e.AccountID, e.AccountAmount = placement(in.AccountID, in.AccountAmount)
		r.expenses[e.ID] = e
		result.Expense = &e
	}
	for _, in := range writes.Debts {
		r.nextDebtID++
		creditor, debtor := domain.DebtParties(userID, in.Direction)
		debt := domain.Debt{ID: r.nextDebtID, CreatedBy: userID, CreditorID: creditor, DebtorID: debtor, Status: domain.DebtPersonal, Direction: domain.OwedToMe, Counterparty: in.Counterparty, Currency: in.Currency, Amount: in.Amount, LentAt: domain.Date{Time: in.LentAt}, Comment: in.Comment, CreatedAt: now, UpdatedAt: now}
		debt.CreditorAccountID, _ = placement(in.AccountID, 0)
		r.debts[debt.ID] = debt
		result.Debts = append(result.Debts, debt.ViewedBy(userID))
	}
	for _, id := range writes.Existing {
		debt, ok := r.debts[id]
		if !ok || debt.CreatedBy != userID {
			return result, domain.ErrDebtNotFound
		}
		debt.CreatorName, debt.PartnerName = r.names[debt.CreatedBy], r.names[debt.Other(userID)]
		result.Debts = append(result.Debts, debt.ViewedBy(userID))
	}
	d.Status = domain.ReceiptStatusCommitted
	d.Result = &result
	stored, err := copyReceipt(d)
	if err != nil {
		return result, err
	}
	r.receipts[id] = stored
	returned, err := copyReceipt(stored)
	if err != nil {
		return result, err
	}
	return *returned.Result, nil
}
