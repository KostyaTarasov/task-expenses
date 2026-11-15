package memory

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (r *Repository) CreateCredit(_ context.Context, in domain.CreateCredit) (domain.Credit, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextCreditID++
	now := time.Now()
	credit := domain.Credit{ID: r.nextCreditID, UserID: in.UserID, Name: in.Name, Amount: in.Amount, DueDay: in.DueDay, Active: true, CreatedAt: now, UpdatedAt: now}
	r.credits[credit.ID] = credit
	return credit, nil
}

func (r *Repository) ListCredits(_ context.Context, userID int64, includeInactive bool) ([]domain.Credit, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	credits := []domain.Credit{}
	for _, credit := range r.credits {
		if credit.UserID == userID && (includeInactive || credit.Active) {
			credits = append(credits, credit)
		}
	}
	sort.Slice(credits, func(i, j int) bool {
		if credits[i].Active != credits[j].Active {
			return credits[i].Active
		}
		if credits[i].DueDay != credits[j].DueDay {
			return credits[i].DueDay < credits[j].DueDay
		}
		return credits[i].ID < credits[j].ID
	})
	return credits, nil
}

func (r *Repository) UpdateCredit(_ context.Context, id, userID int64, in domain.UpdateCredit) (domain.Credit, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	credit, ok := r.credits[id]
	if !ok || credit.UserID != userID {
		return domain.Credit{}, domain.ErrCreditNotFound
	}
	if in.Name != nil {
		credit.Name = *in.Name
	}
	if in.Amount != nil {
		credit.Amount = *in.Amount
	}
	if in.DueDay != nil {
		credit.DueDay = *in.DueDay
	}
	if in.Active != nil {
		credit.Active = *in.Active
	}
	credit.UpdatedAt = time.Now()
	r.credits[id] = credit
	return credit, nil
}

func (r *Repository) DeleteCredit(_ context.Context, id, userID int64) (domain.Credit, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	credit, ok := r.credits[id]
	if !ok || credit.UserID != userID {
		return domain.Credit{}, domain.ErrCreditNotFound
	}
	delete(r.credits, id)
	for paymentID, payment := range r.creditPayments {
		if payment.CreditID == id {
			delete(r.creditPayments, paymentID)
		}
	}
	return credit, nil
}

func (r *Repository) CreditRemindersDone(context.Context) (time.Time, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.creditsDone, nil
}

func (r *Repository) EnsureDueCreditPayments(_ context.Context, days []time.Time, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, payment := range r.creditPayments {
		if payment.Status == domain.CreditPaymentSending && payment.Attempts >= 3 &&
			payment.LeaseUntil != nil && !payment.LeaseUntil.After(now) {
			payment.Status = domain.CreditPaymentFailed
			payment.LeaseUntil = nil
			payment.UpdatedAt = now
			r.creditPayments[id] = payment
		}
	}
	for _, local := range days {
		day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
		if day.After(r.creditsDone) {
			r.creditsDone = day
		}
		for _, credit := range r.credits {
			r.ensureCreditPayment(credit, day, now)
		}
	}
	return nil
}

func (r *Repository) ensureCreditPayment(credit domain.Credit, day, now time.Time) {
	lastDay := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if !credit.Active || day.Day() != min(credit.DueDay, lastDay) {
		return
	}
	period := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	key := creditPaymentKey(credit.ID, period)
	if _, ok := r.creditPaymentKey[key]; ok {
		return
	}
	r.nextCreditPayID++
	payment := domain.CreditPayment{
		ID: r.nextCreditPayID, CreditID: credit.ID, UserID: credit.UserID, CreditName: credit.Name,
		Amount: credit.Amount, DueAt: domain.Date{Time: day}, Period: domain.Date{Time: period},
		Status: domain.CreditPaymentPending, CreatedAt: now, UpdatedAt: now, NextAttemptAt: now,
	}
	r.creditPayments[payment.ID] = payment
	r.creditPaymentKey[key] = payment.ID
}

func (r *Repository) PrepareCreditPayments(_ context.Context, userID int64, today, now time.Time) ([]domain.CreditPayment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	for _, credit := range r.credits {
		if credit.UserID == userID {
			r.ensureCreditPayment(credit, day, now)
		}
	}
	var payments []domain.CreditPayment
	for _, payment := range r.creditPayments {
		if payment.UserID == userID && r.credits[payment.CreditID].Active && payment.Status != domain.CreditPaymentPaid &&
			payment.Period.Year() == day.Year() && payment.Period.Month() == day.Month() && !payment.DueAt.After(day) {
			payments = append(payments, payment)
		}
	}
	sort.Slice(payments, func(i, j int) bool {
		if payments[i].DueAt.Equal(payments[j].DueAt.Time) {
			return payments[i].ID < payments[j].ID
		}
		return payments[i].DueAt.Before(payments[j].DueAt.Time)
	})
	return payments, nil
}

func creditPaymentKey(creditID int64, period time.Time) string {
	return fmt.Sprintf("%d:%s", creditID, period.Format(domain.DateLayout))
}

func (r *Repository) ClaimDueCreditPayments(_ context.Context, from, today, now time.Time, limit int) ([]domain.CreditPayment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	ids := make([]int64, 0, len(r.creditPayments))
	for id, payment := range r.creditPayments {
		ready := payment.Status == domain.CreditPaymentPending && !payment.NextAttemptAt.After(now)
		expired := payment.Status == domain.CreditPaymentSending && payment.LeaseUntil != nil && !payment.LeaseUntil.After(now) && payment.Attempts < 3
		due := payment.DueAt.Format(domain.DateLayout)
		if r.digestEnabled[payment.UserID] && (ready || expired) && due >= from.Format(domain.DateLayout) && due <= today.Format(domain.DateLayout) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	payments := make([]domain.CreditPayment, 0, min(len(ids), limit))
	for _, id := range ids[:min(len(ids), limit)] {
		payment := r.creditPayments[id]
		payment.Status = domain.CreditPaymentSending
		payment.Attempts++
		leaseUntil := now.Add(15 * time.Minute)
		payment.LeaseUntil = &leaseUntil
		payment.UpdatedAt = now
		r.creditPayments[id] = payment
		payments = append(payments, payment)
	}
	return payments, nil
}

func (r *Repository) MarkCreditPaymentSent(_ context.Context, id, userID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	payment, ok := r.creditPayments[id]
	if !ok || payment.UserID != userID || payment.Status != domain.CreditPaymentSending && payment.Status != domain.CreditPaymentPaid {
		return domain.ErrCreditPaymentNotFound
	}
	if payment.Status == domain.CreditPaymentSending {
		payment.Status = domain.CreditPaymentSent
		payment.LeaseUntil = nil
	}
	payment.UpdatedAt = time.Now()
	r.creditPayments[id] = payment
	return nil
}

func (r *Repository) RetryCreditPaymentReminder(_ context.Context, id, userID int64, retryAt time.Time, failed bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	payment, ok := r.creditPayments[id]
	if !ok || payment.UserID != userID {
		return domain.ErrCreditPaymentNotFound
	}
	if payment.Status == domain.CreditPaymentPaid {
		return nil
	}
	if payment.Status != domain.CreditPaymentSending {
		return domain.ErrCreditPaymentNotFound
	}
	payment.Status = domain.CreditPaymentPending
	payment.NextAttemptAt = retryAt
	payment.LeaseUntil = nil
	if failed {
		payment.Status = domain.CreditPaymentFailed
	}
	payment.UpdatedAt = time.Now()
	r.creditPayments[id] = payment
	return nil
}

func (r *Repository) ConfirmCreditPayment(_ context.Context, id, userID int64, manualToday *time.Time) (domain.CreditPayment, domain.Expense, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	payment, ok := r.creditPayments[id]
	if !ok || payment.UserID != userID {
		return domain.CreditPayment{}, domain.Expense{}, domain.ErrCreditPaymentNotFound
	}
	if manualToday != nil && (payment.DueAt.String() > manualToday.Format(domain.DateLayout) ||
		!r.credits[payment.CreditID].Active && payment.Status != domain.CreditPaymentPaid) {
		return domain.CreditPayment{}, domain.Expense{}, domain.ErrCreditPaymentNotFound
	}
	if payment.Status == domain.CreditPaymentPaid && payment.ExpenseID != nil {
		expense, ok := r.expenses[*payment.ExpenseID]
		if !ok || expense.UserID != userID {
			return domain.CreditPayment{}, domain.Expense{}, domain.ErrNotFound
		}
		return payment, expense, nil
	}
	if manualToday == nil && payment.Status != domain.CreditPaymentSending && payment.Status != domain.CreditPaymentSent {
		return domain.CreditPayment{}, domain.Expense{}, domain.ErrCreditPaymentNotFound
	}
	r.nextID++
	now := time.Now()
	expense := domain.Expense{
		ID: r.nextID, UserID: userID, Amount: payment.Amount, Category: domain.CreditCategory,
		SpentAt: payment.DueAt, Comment: "Платёж по кредиту: " + payment.CreditName, CreatedAt: now, UpdatedAt: now,
	}
	r.expenses[expense.ID] = expense
	payment.ExpenseID = &expense.ID
	payment.Status = domain.CreditPaymentPaid
	payment.UpdatedAt = now
	r.creditPayments[id] = payment
	credit := r.credits[payment.CreditID]
	if payment.Period.After(credit.LastPaidPeriod) {
		credit.LastPaidPeriod = payment.Period.Time
		r.credits[credit.ID] = credit
	}
	return payment, expense, nil
}
