package debt

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// maxBatchPayments — сколько возвратов самое большее подтверждается или отклоняется одной кнопкой.
const maxBatchPayments = 20

// RepayAll распределяет возврат по долгам человека в одну сторону и одной валюте, от старых к новым:
// «Володя вернул 54,38» закрывает его долги по очереди, «вернул 5» уменьшает самый старый. Больше
// общего остатка вернуть нельзя. Если какой-то возврат не записался, уже записанные удаляются.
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
	// Сначала раскладываем и проверяем всё, потом пишем: так ошибка в середине почти невозможна.
	var parts []domain.CreateDebtPayment
	var targets []domain.Debt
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
		parts, targets = append(parts, payment), append(targets, d)
	}
	result := domain.RepayAllResult{Counterparty: anchor.Counterparty, Amount: amount, Currency: anchor.Currency, Left: total - amount}
	var created []domain.DebtPayment
	for _, part := range parts {
		payment, err := s.repo.AddDebtPayment(ctx, part)
		if err != nil {
			s.undoPayments(ctx, created, targets, in.UserID)
			return domain.RepayAllResult{}, err
		}
		payment.Currency = anchor.Currency
		created = append(created, payment)
	}
	var notices []domain.DebtEvent
	recipient := anchor.Other(in.UserID)
	for _, payment := range created {
		updated, err := s.repo.GetDebt(ctx, payment.DebtID, in.UserID)
		if err != nil {
			return domain.RepayAllResult{}, err
		}
		result.Payments = append(result.Payments, payment)
		result.Debts = append(result.Debts, s.view(ctx, updated, in.UserID))
		result.AwaitingConfirmation = result.AwaitingConfirmation || !payment.Confirmed
		if recipient != 0 {
			payment := payment
			notices = append(notices, domain.DebtEvent{Debt: s.view(ctx, updated, recipient), Payment: &payment})
		}
	}
	if len(notices) > 0 {
		kind := domain.PaymentAdded
		if result.AwaitingConfirmation {
			kind = domain.PaymentProposed
		}
		s.notifyParts(ctx, recipient, kind, notices)
	}
	return result, nil
}

func (s *Service) undoPayments(ctx context.Context, created []domain.DebtPayment, targets []domain.Debt, userID int64) {
	for i, payment := range created {
		_, _ = s.repo.DeleteDebtPayment(ctx, payment.ID, userID, targets[i].Status)
	}
}

// notifyParts — одно сообщение о нескольких возвратах; одиночный возврат уходит обычным событием.
func (s *Service) notifyParts(ctx context.Context, recipient int64, kind domain.DebtEventKind, parts []domain.DebtEvent) {
	if s.notifier == nil || recipient == 0 || len(parts) == 0 {
		return
	}
	event := domain.DebtEvent{Kind: kind, Debt: parts[0].Debt, Payment: parts[0].Payment}
	if len(parts) > 1 {
		event.Parts = parts
	}
	domain.AfterCommit(ctx, func() { _ = s.notifier.NotifyDebt(ctx, recipient, event) })
}

// ConfirmPayments подтверждает сразу несколько возвратов одного человека; второй стороне уходит одно сообщение.
// Сначала проверяются все возвраты: если хоть один подтвердить нельзя, не подтверждается ни один.
func (s *Service) ConfirmPayments(ctx context.Context, ids []int64, userID int64) ([]domain.DebtPayment, error) {
	payments, debts, err := s.batchPayments(ctx, ids, userID, "подтвердить")
	if err != nil {
		return nil, err
	}
	var confirmed []domain.DebtPayment
	var notices []domain.DebtEvent
	for i, payment := range payments {
		done, err := s.repo.ConfirmDebtPayment(ctx, payment.ID, userID)
		if err != nil {
			return confirmed, err
		}
		done.Currency = debts[i].Currency
		confirmed = append(confirmed, done)
		if updated, err := s.repo.GetDebt(ctx, done.DebtID, userID); err == nil {
			notices = append(notices, domain.DebtEvent{Debt: s.view(ctx, updated, debts[i].Other(userID)), Payment: &confirmed[len(confirmed)-1]})
		}
	}
	s.notifyParts(ctx, debts[0].Other(userID), domain.PaymentConfirmed, notices)
	return confirmed, nil
}

// RejectPayments отклоняет сразу несколько возвратов одного человека, как ConfirmPayments.
func (s *Service) RejectPayments(ctx context.Context, ids []int64, userID int64) ([]domain.DebtPayment, error) {
	payments, debts, err := s.batchPayments(ctx, ids, userID, "отклонить")
	if err != nil {
		return nil, err
	}
	var rejected []domain.DebtPayment
	var notices []domain.DebtEvent
	for i, payment := range payments {
		removed, err := s.repo.DeleteDebtPayment(ctx, payment.ID, userID, debts[i].Status)
		if err != nil {
			return rejected, err
		}
		removed.Currency = debts[i].Currency
		rejected = append(rejected, removed)
		if updated, err := s.repo.GetDebt(ctx, removed.DebtID, userID); err == nil {
			notices = append(notices, domain.DebtEvent{Debt: s.view(ctx, updated, debts[i].Other(userID)), Payment: &rejected[len(rejected)-1]})
		}
	}
	s.notifyParts(ctx, debts[0].Other(userID), domain.PaymentRejected, notices)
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
