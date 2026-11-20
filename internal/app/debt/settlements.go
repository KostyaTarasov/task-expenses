package debt

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) RequestSettlement(ctx context.Context, anchorID, userID int64) (domain.DebtSettlementRequest, error) {
	draft, debts, _, err := s.prepareSettlement(ctx, anchorID, userID)
	if err != nil {
		return domain.DebtSettlementRequest{}, err
	}
	request, err := s.repo.CreateDebtSettlement(ctx, draft)
	if err != nil {
		return domain.DebtSettlementRequest{}, err
	}
	otherID := request.CounterpartyID
	request = request.ViewedBy(userID)
	proposal := request.ViewedBy(otherID)
	proposal.Debts = s.viewAll(ctx, debts, otherID)
	if err := s.notifySettlement(ctx, proposal, otherID, domain.SettlementProposed); err != nil {
		return domain.DebtSettlementRequest{}, savedButUndelivered(err)
	}
	return request, nil
}

func (s *Service) MergeConfirmedPairs(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return nil
	}
	debts, err := s.repo.ListDebts(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, raw := range debts {
		otherID := raw.Other(userID)
		if raw.Status != domain.DebtConfirmed || otherID <= 0 || seen[otherID] {
			continue
		}
		if s.view(ctx, raw, userID).Remaining <= 0 {
			continue
		}
		seen[otherID] = true
		if err := s.autoSettle(ctx, raw.ID, userID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) autoSettleWith(ctx context.Context, userID, otherID int64) error {
	if userID <= 0 || otherID <= 0 {
		return nil
	}
	debts, err := s.repo.ListDebts(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		return err
	}
	for _, raw := range debts {
		d := s.view(ctx, raw, userID)
		if d.Status == domain.DebtConfirmed && d.Remaining > 0 && d.Other(userID) == otherID {
			return s.autoSettle(ctx, d.ID, userID)
		}
	}
	return nil
}

func (s *Service) autoSettle(ctx context.Context, anchorID, userID int64) error {
	draft, _, _, err := s.prepareSettlement(ctx, anchorID, userID)
	if errors.Is(err, domain.ErrValidation) {
		return nil
	}
	if err != nil {
		return err
	}
	if draft.ResidualAmount != 0 {
		return nil
	}
	request, err := s.repo.CreateDebtSettlement(ctx, draft)
	if errors.Is(err, domain.ErrSettlementPending) || errors.Is(err, domain.ErrSettlementStale) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := s.repo.RespondDebtSettlement(ctx, request.ID, request.CounterpartyID, true); err != nil && !errors.Is(err, domain.ErrSettlementStale) {
		return err
	}
	return nil
}

func (s *Service) prepareSettlement(ctx context.Context, anchorID, userID int64) (domain.DebtSettlementRequest, []domain.Debt, bool, error) {
	if anchorID <= 0 || userID <= 0 {
		return domain.DebtSettlementRequest{}, nil, false, fmt.Errorf("%w: некорректный долг или пользователь", domain.ErrValidation)
	}
	raw, err := s.repo.GetDebt(ctx, anchorID, userID)
	if err != nil {
		return domain.DebtSettlementRequest{}, nil, false, err
	}
	anchor := s.view(ctx, raw, userID)
	otherID := anchor.Other(userID)
	if anchor.Status != domain.DebtConfirmed || anchor.Remaining <= 0 || otherID <= 0 {
		return domain.DebtSettlementRequest{}, nil, false, fmt.Errorf("%w: взаимозачёт доступен только по подтверждённым долгам между пользователями", domain.ErrValidation)
	}
	debts, err := s.repo.ListDebts(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		return domain.DebtSettlementRequest{}, nil, false, err
	}
	invites, err := s.repo.ListDebtInvites(ctx, userID)
	if err != nil {
		return domain.DebtSettlementRequest{}, nil, false, err
	}
	for _, invite := range invites {
		if invite.CreatedBy == otherID && invite.Status == domain.DebtPending {
			return domain.DebtSettlementRequest{}, nil, false, fmt.Errorf("%w: сначала подтверди или отклони приглашение в долг от этого человека", domain.ErrValidation)
		}
	}
	var owed, owe []domain.Debt
	for _, raw := range debts {
		d := s.view(ctx, raw, userID)
		related := d.Other(userID) == otherID ||
			d.Status == domain.DebtPending && d.CreatedBy == userID && d.InviteeID != nil && *d.InviteeID == otherID
		if !related || d.Remaining <= 0 {
			continue
		}
		if d.Status != domain.DebtConfirmed || d.Unconfirmed != 0 {
			return domain.DebtSettlementRequest{}, nil, false, fmt.Errorf("%w: сначала дождись подтверждения всех долгов и возвратов с этим человеком", domain.ErrValidation)
		}
		if d.RemainingRUB == nil {
			return domain.DebtSettlementRequest{}, nil, false, fmt.Errorf("%w: для взаимозачёта не хватает курса %s", domain.ErrValidation, d.Currency)
		}
		if d.Direction == domain.OwedToMe {
			owed = append(owed, d)
		} else {
			owe = append(owe, d)
		}
	}
	if len(owed) == 0 || len(owe) == 0 {
		return domain.DebtSettlementRequest{}, nil, false, fmt.Errorf("%w: нет подтверждённых встречных долгов для взаимозачёта", domain.ErrValidation)
	}
	items := make([]domain.DebtSettlementItem, 0, len(owed)+len(owe))
	sameCurrency := true
	var settlementCurrency string
	var netNative domain.Money
	for _, d := range append(append([]domain.Debt(nil), owed...), owe...) {
		items = append(items, domain.DebtSettlementItem{
			DebtID: d.ID, RemainingSnapshot: d.Remaining, OffsetAmount: d.Remaining,
		})
		if settlementCurrency == "" {
			settlementCurrency = d.Currency
		} else if settlementCurrency != d.Currency {
			sameCurrency = false
		}
		if d.Direction == domain.OwedToMe {
			netNative += d.Remaining
		} else {
			netNative -= d.Remaining
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].DebtID < items[j].DebtID })
	netRUB := sumDebtRubles(owed) - sumDebtRubles(owe)
	residualAmount, residualCurrency, residualDirection := absDebtMoney(netRUB), "RUB", domain.OwedToMe
	residualSigned := netRUB
	if sameCurrency {
		residualAmount, residualCurrency, residualSigned = absDebtMoney(netNative), settlementCurrency, netNative
	}
	if residualSigned < 0 {
		residualDirection = domain.IOwe
	}
	creatorView := raw.ViewedBy(userID)
	otherView := raw.ViewedBy(otherID)
	return domain.DebtSettlementRequest{
		CreatorID: userID, CounterpartyID: otherID, CreatorName: otherView.Counterparty,
		CounterpartyName: creatorView.Counterparty, NetRUB: netRUB,
		ResidualAmount: residualAmount, ResidualCurrency: residualCurrency, ResidualDirection: residualDirection,
		DebtCount: len(items), RateDate: domain.Date{Time: s.today()}, Items: items,
	}, append(append([]domain.Debt(nil), owed...), owe...), sameCurrency, nil
}

func (s *Service) viewAll(ctx context.Context, debts []domain.Debt, userID int64) []domain.Debt {
	viewed := make([]domain.Debt, 0, len(debts))
	for _, d := range debts {
		viewed = append(viewed, s.view(ctx, d, userID))
	}
	return viewed
}

func (s *Service) RespondSettlement(ctx context.Context, id, userID int64, accept bool) (domain.DebtSettlementRequest, error) {
	if id <= 0 || userID <= 0 {
		return domain.DebtSettlementRequest{}, domain.ErrSettlementNotFound
	}
	request, err := s.repo.RespondDebtSettlement(ctx, id, userID, accept)
	if err != nil {
		return domain.DebtSettlementRequest{}, err
	}
	kind := domain.SettlementRejected
	if accept {
		kind = domain.SettlementAccepted
	}
	viewer := request.ViewedBy(userID)
	recipient := request.CreatorID
	if err := s.notifySettlement(ctx, request.ViewedBy(recipient), recipient, kind); err != nil {
		return domain.DebtSettlementRequest{}, savedButUndelivered(err)
	}
	return viewer, nil
}

func (s *Service) notifySettlement(ctx context.Context, request domain.DebtSettlementRequest, recipient int64, kind domain.DebtEventKind) error {
	if s.notifier == nil || recipient <= 0 {
		return nil
	}
	return domain.AfterCommit(ctx, func() error {
		return s.notifier.NotifyDebt(ctx, recipient, domain.DebtEvent{Kind: kind, Settlement: &request})
	})
}
