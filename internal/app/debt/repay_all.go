package debt

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// maxBatchPayments — сколько возвратов самое большее подтверждается или отклоняется одной кнопкой.
const maxBatchPayments = 20

func (s *Service) RepayAll(ctx context.Context, in domain.RepayAll) (domain.RepayAllResult, error) {
	anchor, err := s.Get(ctx, in.DebtID, in.UserID)
	if err != nil {
		return domain.RepayAllResult{}, err
	}
	// Только подтверждённые долги видны обоим и в списке, поэтому гасить сразу можно только их.
	if anchor.Status != domain.DebtConfirmed {
		return domain.RepayAllResult{}, fmt.Errorf("%w: сразу по нескольким долгам возврат отмечается только для подтверждённых долгов — отметьте его по одному долгу", domain.ErrValidation)
	}
	if code := strings.ToUpper(strings.TrimSpace(in.Currency)); code != "" && code != anchor.Currency {
		return domain.RepayAllResult{}, fmt.Errorf("%w: возврат указывается в валюте долгов %s; уточните сумму в %s", domain.ErrValidation, anchor.Currency, anchor.Currency)
	}
	all, err := s.repo.ListDebts(ctx, domain.DebtFilter{UserID: in.UserID})
	if err != nil {
		return domain.RepayAllResult{}, err
	}
	key := personKey(anchor, in.UserID)
	var debts []domain.Debt
	var total domain.Money
	for _, raw := range all {
		d := s.view(ctx, raw, in.UserID)
		if d.Status != domain.DebtConfirmed || d.Direction != anchor.Direction ||
			d.Currency != anchor.Currency || personKey(d, in.UserID) != key || hasSettlementPayment(d.Payments) || d.Remaining-d.Unconfirmed <= 0 {
			continue
		}
		debts = append(debts, d)
		total += d.Remaining - d.Unconfirmed
	}
	if total <= 0 {
		return domain.RepayAllResult{}, fmt.Errorf("%w: по долгам «%s» нечего возвращать: они возвращены или возвраты ждут подтверждения", domain.ErrValidation, anchor.Counterparty)
	}
	sort.Slice(debts, func(i, j int) bool {
		if !debts[i].LentAt.Equal(debts[j].LentAt.Time) {
			return debts[i].LentAt.Before(debts[j].LentAt.Time)
		}
		return debts[i].ID < debts[j].ID
	})
	amount := in.Amount
	if amount == 0 {
		amount = total
	}
	if !amount.Valid() {
		return domain.RepayAllResult{}, fmt.Errorf("%w: сумма возврата должна быть больше нуля", domain.ErrValidation)
	}
	if amount > total {
		return domain.RepayAllResult{}, fmt.Errorf("%w: возврат %s %s больше, чем всего осталось по долгам «%s»: %s %s", domain.ErrValidation, amount, anchor.Currency, anchor.Counterparty, total, anchor.Currency)
	}
	if in.PaidAt.IsZero() {
		in.PaidAt = s.today()
	}
	if in.PaidAt, err = s.date(in.PaidAt, "дата возврата"); err != nil {
		return domain.RepayAllResult{}, err
	}
	if in.Comment, err = note(in.Comment); err != nil {
		return domain.RepayAllResult{}, err
	}
	var parts []domain.CreateDebtPayment
	left := amount
	for _, d := range debts {
		if left == 0 {
			break
		}
		part := min(left, d.Remaining-d.Unconfirmed)
		left -= part
		payment := domain.CreateDebtPayment{
			UserID: in.UserID, DebtID: d.ID, Amount: part, PaidAt: in.PaidAt, Comment: in.Comment, AllowDuplicate: in.AllowDuplicate,
			Confirmed: d.Creditor(in.UserID), Status: d.Status,
		}
		if err := s.checkDuplicatePayment(d, payment); err != nil {
			return domain.RepayAllResult{}, err
		}
		parts = append(parts, payment)
	}
	result := domain.RepayAllResult{Counterparty: anchor.Counterparty, Amount: amount, Currency: anchor.Currency, Left: total - amount}
	var created []domain.DebtPayment
	var notices []domain.DebtEvent
	recipient := anchor.Other(in.UserID)
	err = s.atomic(ctx, func(txCtx context.Context) error {
		for _, part := range parts {
			payment, err := s.repo.AddDebtPayment(txCtx, part)
			if err != nil {
				return err
			}
			payment.Currency = anchor.Currency
			created = append(created, payment)
		}
		for _, payment := range created {
			updated, err := s.repo.GetDebt(txCtx, payment.DebtID, in.UserID)
			if err != nil {
				return err
			}
			result.Payments = append(result.Payments, payment)
			result.Debts = append(result.Debts, s.view(txCtx, updated, in.UserID))
			result.AwaitingConfirmation = result.AwaitingConfirmation || !payment.Confirmed
			if recipient != 0 {
				payment := payment
				notices = append(notices, domain.DebtEvent{Debt: s.view(txCtx, updated, recipient), Payment: &payment})
			}
		}
		return nil
	})
	if err != nil {
		if _, transactional := s.repo.(interface {
			Atomic(context.Context, func(context.Context) error) error
		}); !transactional {
			for i, payment := range created {
				if _, undoErr := s.repo.DeleteDebtPayment(context.WithoutCancel(ctx), payment.ID, in.UserID, parts[i].Status); undoErr != nil {
					err = errors.Join(err, fmt.Errorf("не удалось отменить возврат %d: %w", payment.ID, undoErr))
				}
			}
		}
		return domain.RepayAllResult{}, err
	}
	if len(notices) > 0 {
		kind := domain.PaymentAdded
		if result.AwaitingConfirmation {
			kind = domain.PaymentProposed
		}
		if err := s.notifyParts(ctx, recipient, kind, notices); err != nil {
			return domain.RepayAllResult{}, savedButUndelivered(err)
		}
	}
	return result, nil
}

// notifyParts — одно сообщение о нескольких возвратах; одиночный возврат уходит обычным событием.
func (s *Service) notifyParts(ctx context.Context, recipient int64, kind domain.DebtEventKind, parts []domain.DebtEvent) error {
	if s.notifier == nil || recipient == 0 || len(parts) == 0 {
		return nil
	}
	event := domain.DebtEvent{Kind: kind, Debt: parts[0].Debt, Payment: parts[0].Payment}
	if len(parts) > 1 {
		event.Parts = parts
	}
	var notifyErr error
	domain.AfterCommit(ctx, func() { notifyErr = s.notifier.NotifyDebt(ctx, recipient, event) })
	return notifyErr
}

// ConfirmPayments подтверждает сразу несколько возвратов одного человека; второй стороне уходит одно сообщение.
// Сначала проверяются все возвраты: если хоть один подтвердить нельзя, не подтверждается ни один.
func (s *Service) ConfirmPayments(ctx context.Context, ids []int64, userID int64) ([]domain.DebtPayment, error) {
	var confirmed []domain.DebtPayment
	var notices []domain.DebtEvent
	var recipient int64
	err := s.atomic(ctx, func(txCtx context.Context) error {
		payments, debts, err := s.batchPayments(txCtx, ids, userID, "подтвердить")
		if err != nil {
			return err
		}
		recipient = debts[0].Other(userID)
		for i, payment := range payments {
			done, err := s.repo.ConfirmDebtPayment(txCtx, payment.ID, userID)
			if err != nil {
				return err
			}
			done.Currency = debts[i].Currency
			confirmed = append(confirmed, done)
			updated, err := s.repo.GetDebt(txCtx, done.DebtID, userID)
			if err != nil {
				return err
			}
			notices = append(notices, domain.DebtEvent{Debt: s.view(txCtx, updated, recipient), Payment: &confirmed[len(confirmed)-1]})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.notifyParts(ctx, recipient, domain.PaymentConfirmed, notices); err != nil {
		return nil, savedButUndelivered(err)
	}
	return confirmed, nil
}

// RejectPayments отклоняет сразу несколько возвратов одного человека, как ConfirmPayments.
func (s *Service) RejectPayments(ctx context.Context, ids []int64, userID int64) ([]domain.DebtPayment, error) {
	var rejected []domain.DebtPayment
	var notices []domain.DebtEvent
	var recipient int64
	err := s.atomic(ctx, func(txCtx context.Context) error {
		payments, debts, err := s.batchPayments(txCtx, ids, userID, "отклонить")
		if err != nil {
			return err
		}
		recipient = debts[0].Other(userID)
		for i, payment := range payments {
			removed, err := s.repo.DeleteDebtPayment(txCtx, payment.ID, userID, debts[i].Status)
			if err != nil {
				return err
			}
			removed.Currency = debts[i].Currency
			rejected = append(rejected, removed)
			updated, err := s.repo.GetDebt(txCtx, removed.DebtID, userID)
			if err != nil {
				return err
			}
			notices = append(notices, domain.DebtEvent{Debt: s.view(txCtx, updated, recipient), Payment: &rejected[len(rejected)-1]})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.notifyParts(ctx, recipient, domain.PaymentRejected, notices); err != nil {
		return nil, savedButUndelivered(err)
	}
	return rejected, nil
}

// batchPayments проверяет, что все возвраты ждут подтверждения именно этого пользователя и пришли от одного человека.
func (s *Service) batchPayments(ctx context.Context, ids []int64, userID int64, action string) ([]domain.DebtPayment, []domain.Debt, error) {
	if len(ids) == 0 || len(ids) > maxBatchPayments {
		return nil, nil, fmt.Errorf("%w: можно %s от 1 до %d возвратов сразу", domain.ErrValidation, action, maxBatchPayments)
	}
	seen := map[int64]bool{}
	var payments []domain.DebtPayment
	var debts []domain.Debt
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		payment, current, err := s.payment(ctx, id, userID)
		if err != nil {
			return nil, nil, err
		}
		if payment.Confirmed || !current.Creditor(userID) || current.Status != domain.DebtConfirmed {
			return nil, nil, fmt.Errorf("%w: %s можно только возвраты, которые ждут вашего подтверждения", domain.ErrValidation, action)
		}
		if len(debts) > 0 && current.Other(userID) != debts[0].Other(userID) {
			return nil, nil, fmt.Errorf("%w: возвраты от разных людей подтверждаются отдельно", domain.ErrValidation)
		}
		payments, debts = append(payments, payment), append(debts, current)
	}
	return payments, debts, nil
}

// personKey — человек, к которому относится долг: связанный пользователь, а если долг ни с кем не связан, имя.
func personKey(d domain.Debt, userID int64) string {
	if other := d.Other(userID); other != 0 {
		return fmt.Sprintf("user:%d", other)
	}
	name := d.Account
	if name == "" {
		name = d.Counterparty
	}
	return "name:" + normalizeName(name)
}
