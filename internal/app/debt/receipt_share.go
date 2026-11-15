package debt

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) SyncReceiptDebt(ctx context.Context, in domain.ReceiptShareDebt) (int64, error) {
	if in.Owner <= 0 || in.Debtor <= 0 || in.Owner == in.Debtor || in.Marker == "" || in.Amount < 0 {
		return 0, fmt.Errorf("%w: некорректная доля чека", domain.ErrValidation)
	}
	var id int64
	err := s.atomic(ctx, func(ctx context.Context) error {
		current, found, err := s.receiptDebt(ctx, in)
		if err != nil {
			return err
		}
		if found {
			locked := current.HasDeletedParty() || current.FromSettlement() || len(current.Payments) > 0
			if current.Status == domain.DebtConfirmed && current.Amount == in.Amount && (current.Comment == in.Comment || locked) {
				id = current.ID
				if in.ExpenseID > 0 && in.ExpenseID != current.ReceiptExpenseID {
					_, err := s.repo.UpdateDebt(ctx, current.ID, in.Owner, domain.UpdateDebt{ReceiptExpenseID: in.ExpenseID, Status: domain.DebtConfirmed})
					return err
				}
				return nil
			}
			if current.Status != domain.DebtConfirmed || locked {
				return fmt.Errorf("%w: %w", domain.ErrValidation, domain.ErrReceiptShareLocked)
			}
			if in.Amount == 0 {
				_, err := s.repo.DeleteDebt(ctx, current.ID, in.Owner, domain.DebtConfirmed)
				return err
			}
			id = current.ID
			update := domain.UpdateDebt{Amount: &in.Amount, Comment: &in.Comment, ReceiptExpenseID: in.ExpenseID, Status: domain.DebtConfirmed}
			_, err := s.repo.UpdateDebt(ctx, current.ID, in.Owner, update)
			return err
		}
		if in.Amount == 0 {
			return nil
		}
		account, err := s.pickAccount(ctx, in.Owner, in.AccountID, in.Currency)
		if err != nil {
			return err
		}
		name, err := counterparty(in.Name)
		if err != nil {
			return err
		}
		if users, ok := s.repo.(interface {
			EnsureReceiptUser(context.Context, int64, string) error
		}); ok {
			if err := users.EnsureReceiptUser(ctx, in.Debtor, name); err != nil {
				return err
			}
		}
		created, err := s.repo.CreateDebt(ctx, domain.CreateDebt{UserID: in.Owner, Direction: domain.OwedToMe, Counterparty: name, Amount: in.Amount, Currency: in.Currency, LentAt: in.LentAt, Comment: in.Comment, AccountID: account})
		if err != nil {
			return err
		}
		debtor := in.Debtor
		if _, err := s.repo.SetDebtInvite(ctx, created.ID, in.Owner, domain.DebtInvite{InviteeID: &debtor}); err != nil {
			return err
		}
		if _, err := s.repo.AcceptDebtInvite(ctx, created.ID, in.Debtor, true); err != nil {
			return err
		}
		if in.ExpenseID > 0 {
			if _, err := s.repo.UpdateDebt(ctx, created.ID, in.Owner, domain.UpdateDebt{ReceiptExpenseID: in.ExpenseID, Status: domain.DebtConfirmed}); err != nil {
				return fmt.Errorf("связать долг с расходом по чеку: %w", err)
			}
		}
		id = created.ID
		return nil
	})
	return id, err
}

func (s *Service) receiptDebt(ctx context.Context, in domain.ReceiptShareDebt) (domain.Debt, bool, error) {
	if in.DebtID > 0 {
		d, err := s.repo.GetDebt(ctx, in.DebtID, in.Owner)
		if err == nil {
			return d, true, nil
		}
		if !errors.Is(err, domain.ErrDebtNotFound) {
			return domain.Debt{}, false, err
		}
	}
	debts, err := s.repo.ListDebts(ctx, domain.DebtFilter{UserID: in.Owner})
	if err != nil {
		return domain.Debt{}, false, err
	}
	for _, d := range debts {
		if d.CreatedBy == in.Owner && d.DebtorID != nil && *d.DebtorID == in.Debtor && strings.HasPrefix(d.Comment, in.Marker) {
			return d, true, nil
		}
	}
	return domain.Debt{}, false, nil
}
