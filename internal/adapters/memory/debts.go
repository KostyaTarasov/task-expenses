package memory

import (
	"context"
	"sort"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (r *Repository) CreateDebt(_ context.Context, in domain.CreateDebt) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.nextDebtID++
	now := time.Now()
	creditor, debtor := domain.DebtParties(in.UserID, in.Direction)
	d := domain.Debt{
		ID:           r.nextDebtID,
		CreatedBy:    in.UserID,
		CreditorID:   creditor,
		DebtorID:     debtor,
		Status:       domain.DebtPersonal,
		Counterparty: in.Counterparty,
		Currency:     in.Currency,
		Amount:       in.Amount,
		LentAt:       domain.Date{Time: in.LentAt},
		Comment:      in.Comment,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if d.Currency == "" {
		d.Currency = "RUB"
	}
	if in.DueAt != nil {
		d.DueAt = &domain.Date{Time: *in.DueAt}
	}
	account, _ := placement(in.AccountID, 0)
	if in.Direction == domain.IOwe {
		d.DebtorAccountID = account
	} else {
		d.CreditorAccountID = account
	}
	r.debts[d.ID] = d
	return r.full(d), nil
}

func (r *Repository) GetDebt(_ context.Context, id, userID int64) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.getDebt(id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	return r.full(d), nil
}

func (r *Repository) ListDebts(_ context.Context, f domain.DebtFilter) ([]domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	debts := []domain.Debt{}
	for _, d := range r.debts {
		if !party(d, f.UserID) || d.Status == domain.DebtDeclined {
			continue
		}
		d = r.full(d)
		if !f.IncludeClosed && d.ViewedBy(f.UserID).Remaining <= 0 {
			continue
		}
		debts = append(debts, d)
	}
	sort.Slice(debts, func(i, j int) bool {
		if !debts[i].LentAt.Equal(debts[j].LentAt.Time) {
			return debts[i].LentAt.Before(debts[j].LentAt.Time)
		}
		return debts[i].ID < debts[j].ID
	})
	return debts, nil
}

func (r *Repository) UpdateDebt(_ context.Context, id, userID int64, in domain.UpdateDebt) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	d, err := r.getDebt(id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if in.Expected != nil && !domain.SameDebtInviteState(r.full(d).ViewedBy(userID), *in.Expected) {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	if in.Currency != "" && in.Currency != d.Currency && len(r.full(d).Payments) > 0 {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	if in.Status != "" && d.Status != in.Status {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	if in.CancelInvite {
		if d.CreatedBy != userID || d.Status != domain.DebtPending {
			return domain.Debt{}, domain.ErrDebtChanged
		}
		d.Status, d.InviteeID, d.InviteUntil = domain.DebtPersonal, nil, nil
		delete(r.inviteHashes, id)
	}
	if in.Counterparty != nil {
		d.Counterparty = *in.Counterparty
	}
	if in.PartnerLabel != nil {
		d.PartnerLabel = *in.PartnerLabel
	}
	if in.Amount != nil {
		paid := domain.Money(0)
		for _, payment := range r.full(d).Payments {
			paid += payment.Amount
		}
		if *in.Amount < paid {
			return domain.Debt{}, domain.ErrDebtBelowRepaid
		}
		d.Amount = *in.Amount
	}
	if in.Currency != "" {
		d.Currency = in.Currency
	}
	if in.LentAt != nil {
		d.LentAt = domain.Date{Time: *in.LentAt}
	}
	if in.DueAt != nil {
		d.DueAt = &domain.Date{Time: *in.DueAt}
	}
	if in.Comment != nil {
		d.Comment = *in.Comment
	}
	if in.AccountID != nil {
		account, _ := placement(in.AccountID, 0)
		if d.Creditor(userID) {
			d.CreditorAccountID = account
		}
		if d.Debtor(userID) {
			d.DebtorAccountID = account
		}
	}
	d.UpdatedAt = time.Now()
	r.debts[id] = d
	return r.full(d), nil
}

func (r *Repository) DeleteDebt(_ context.Context, id, userID int64, status domain.DebtStatus) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	d, err := r.getDebt(id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if status != "" && d.Status != status {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	d = r.full(d)
	for _, payment := range d.Payments {
		delete(r.payments, payment.ID)
	}
	delete(r.debts, id)
	delete(r.inviteHashes, id)
	return d, nil
}

func (r *Repository) AddDebtPayment(_ context.Context, in domain.CreateDebtPayment) (domain.DebtPayment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	d, err := r.getDebt(in.DebtID, in.UserID)
	if err != nil {
		return domain.DebtPayment{}, err
	}
	if in.Status != "" && d.Status != in.Status {
		return domain.DebtPayment{}, domain.ErrDebtChanged
	}
	paid := domain.Money(0)
	for _, payment := range r.full(d).Payments {
		paid += payment.Amount
	}
	if paid+in.Amount > d.Amount {
		return domain.DebtPayment{}, domain.ErrDebtOverpaid
	}
	r.nextPaymentID++
	payment := domain.DebtPayment{
		ID:        r.nextPaymentID,
		DebtID:    in.DebtID,
		CreatedBy: in.UserID,
		Amount:    in.Amount,
		Confirmed: in.Confirmed,
		PaidAt:    domain.Date{Time: in.PaidAt},
		Comment:   in.Comment,
		CreatedAt: time.Now(),
	}
	r.payments[payment.ID] = payment
	return payment, nil
}

func (r *Repository) GetDebtPayment(_ context.Context, id, userID int64) (domain.DebtPayment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.getPayment(id, userID)
}

func (r *Repository) ConfirmDebtPayment(_ context.Context, id, userID int64) (domain.DebtPayment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	payment, err := r.getPayment(id, userID)
	if err != nil {
		return domain.DebtPayment{}, err
	}
	payment.Confirmed = true
	r.payments[id] = payment
	return payment, nil
}

func (r *Repository) DeleteDebtPayment(_ context.Context, id, userID int64, status domain.DebtStatus) (domain.DebtPayment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	payment, err := r.getPayment(id, userID)
	if err != nil {
		return domain.DebtPayment{}, err
	}
	if status != "" && r.debts[payment.DebtID].Status != status {
		return domain.DebtPayment{}, domain.ErrDebtChanged
	}
	delete(r.payments, id)
	return payment, nil
}

func (r *Repository) SetDebtInvite(_ context.Context, id, creatorID int64, invite domain.DebtInvite) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	d, ok := r.debts[id]
	if !ok || d.CreatedBy != creatorID || d.Status == domain.DebtConfirmed {
		return domain.Debt{}, domain.ErrDebtNotFound
	}
	if invite.Expected != nil && !domain.SameDebtInviteState(r.full(d), *invite.Expected) {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	if d.Status == domain.DebtPending && d.InviteeID != nil && invite.InviteeID != nil && *d.InviteeID != *invite.InviteeID {
		return domain.Debt{}, domain.ErrInviteRecipientLocked
	}
	if invite.Fresh && d.Status == domain.DebtPending && d.InviteeID != nil && invite.InviteeID != nil && *d.InviteeID == *invite.InviteeID {
		return domain.Debt{}, domain.ErrAlreadyInvited
	}
	d.InviteeID, d.Status = invite.InviteeID, domain.DebtPersonal
	if invite.InviteeID != nil {
		d.Status = domain.DebtPending
	}
	d.InviteUntil = nil
	delete(r.inviteHashes, id)
	if invite.Hash != "" {
		until := invite.ExpiresAt
		d.InviteUntil = &until
		r.inviteHashes[id] = invite.Hash
	}
	d.UpdatedAt = time.Now()
	r.debts[id] = d
	return r.full(d), nil
}

func (r *Repository) FindDebtInvite(_ context.Context, hash string) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for id, stored := range r.inviteHashes {
		if stored == hash {
			return r.full(r.debts[id]), nil
		}
	}
	return domain.Debt{}, domain.ErrInviteNotFound
}

func (r *Repository) ListDebtInvites(_ context.Context, inviteeID int64) ([]domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	debts := []domain.Debt{}
	for _, d := range r.debts {
		if d.Status == domain.DebtPending && d.InviteeID != nil && *d.InviteeID == inviteeID {
			debts = append(debts, r.full(d))
		}
	}
	sort.Slice(debts, func(i, j int) bool { return debts[i].ID < debts[j].ID })
	return debts, nil
}

func (r *Repository) AcceptDebtInvite(_ context.Context, id, inviteeID int64, paidFor bool) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	d, err := r.pendingFor(id, inviteeID)
	if err != nil {
		return domain.Debt{}, err
	}
	invitee := inviteeID
	d.DebtorPaidFor = paidFor && d.DebtorID == nil
	if d.CreditorID == nil {
		d.CreditorID = &invitee
	} else {
		d.DebtorID = &invitee
	}
	d.Status, d.InviteeID, d.InviteUntil = domain.DebtConfirmed, nil, nil
	delete(r.inviteHashes, id)
	d.UpdatedAt = time.Now()
	r.debts[id] = d
	return r.full(d), nil
}

func (r *Repository) RejectDebtInvite(_ context.Context, id, inviteeID int64) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	d, err := r.pendingFor(id, inviteeID)
	if err != nil {
		return domain.Debt{}, err
	}
	d.Status, d.InviteeID, d.InviteUntil = domain.DebtDeclined, nil, nil
	delete(r.inviteHashes, id)
	d.UpdatedAt = time.Now()
	r.debts[id] = d
	return r.full(d), nil
}

func (r *Repository) CreateDebtSettlement(_ context.Context, request domain.DebtSettlementRequest) (domain.DebtSettlementRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if request.CreatorID <= 0 || request.CounterpartyID <= 0 || request.CreatorID == request.CounterpartyID ||
		len(request.Items) == 0 || request.Kind != "" && request.Kind != "net" && request.Kind != "balance" ||
		request.Kind == "balance" && (request.AdditionalAmount <= 0 || request.Currency == "" ||
			request.AdditionalDirection != domain.OwedToMe && request.AdditionalDirection != domain.IOwe ||
			request.ResidualCurrency == "" || request.ResidualDirection != domain.OwedToMe && request.ResidualDirection != domain.IOwe) {
		return domain.DebtSettlementRequest{}, domain.ErrValidation
	}
	for _, existing := range r.settlements {
		if existing.Status == "pending" &&
			(existing.CreatorID == request.CreatorID && existing.CounterpartyID == request.CounterpartyID ||
				existing.CreatorID == request.CounterpartyID && existing.CounterpartyID == request.CreatorID) {
			return domain.DebtSettlementRequest{}, domain.ErrSettlementPending
		}
	}
	items := make(map[int64]domain.DebtSettlementItem, len(request.Items))
	for _, item := range request.Items {
		d, ok := r.debts[item.DebtID]
		if !ok || !sameDebtPair(d, request.CreatorID, request.CounterpartyID) || d.Status != domain.DebtConfirmed {
			return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
		}
		if item.OffsetAmount != item.RemainingSnapshot || memoryDebtRemaining(r.full(d)) != item.RemainingSnapshot || memoryDebtUnconfirmed(r.full(d)) != 0 {
			return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
		}
		items[item.DebtID] = item
	}
	for id, d := range r.debts {
		if d.Status == domain.DebtPending && d.InviteeID != nil &&
			(d.CreatedBy == request.CreatorID && *d.InviteeID == request.CounterpartyID ||
				d.CreatedBy == request.CounterpartyID && *d.InviteeID == request.CreatorID) {
			return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
		}
		if sameDebtPair(d, request.CreatorID, request.CounterpartyID) && d.Status == domain.DebtConfirmed && memoryDebtRemaining(r.full(d)) > 0 {
			if _, ok := items[id]; !ok {
				return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
			}
		}
	}
	r.nextSettlementID++
	request.ID = r.nextSettlementID
	request.Status = "pending"
	if request.Kind == "" {
		request.Kind = "net"
	}
	request.CreatedAt = time.Now()
	request.Items = append([]domain.DebtSettlementItem(nil), request.Items...)
	r.settlements[request.ID] = request
	return request, nil
}

func (r *Repository) CreateDebtIncreaseRequest(_ context.Context, request domain.DebtSettlementRequest) (domain.DebtSettlementRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if request.CreatorID <= 0 || request.CounterpartyID <= 0 || request.CreatorID == request.CounterpartyID ||
		request.TargetDebtID <= 0 || request.AdditionalAmount <= 0 || request.Currency == "" {
		return domain.DebtSettlementRequest{}, domain.ErrValidation
	}
	for _, existing := range r.settlements {
		if existing.Status == "pending" &&
			(existing.CreatorID == request.CreatorID && existing.CounterpartyID == request.CounterpartyID ||
				existing.CreatorID == request.CounterpartyID && existing.CounterpartyID == request.CreatorID) {
			return domain.DebtSettlementRequest{}, domain.ErrSettlementPending
		}
	}
	debt, ok := r.debts[request.TargetDebtID]
	if !ok || !sameDebtPair(debt, request.CreatorID, request.CounterpartyID) {
		return domain.DebtSettlementRequest{}, domain.ErrDebtNotFound
	}
	if debt.Status != domain.DebtConfirmed || debt.Amount != request.DebtAmountSnapshot || debt.Currency != request.Currency {
		return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
	}
	request.ID = r.nextSettlementID + 1
	r.nextSettlementID = request.ID
	request.Kind, request.Status, request.CreatedAt, request.DebtCount = "increase", "pending", time.Now(), 1
	r.settlements[request.ID] = request
	return request, nil
}

func (r *Repository) ListDebtSettlements(_ context.Context, userID int64) ([]domain.DebtSettlementRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	requests := make([]domain.DebtSettlementRequest, 0)
	for _, request := range r.settlements {
		if request.Status != "pending" || request.CreatorID != userID && request.CounterpartyID != userID {
			continue
		}
		if request.Kind == "increase" {
			request.DebtCount = 1
		}
		if request.Kind == "" {
			request.Kind = "net"
		}
		request.Items = append([]domain.DebtSettlementItem(nil), request.Items...)
		requests = append(requests, request)
	}
	sort.Slice(requests, func(i, j int) bool { return requests[i].CreatedAt.Before(requests[j].CreatedAt) })
	return requests, nil
}

func (r *Repository) RespondDebtSettlement(_ context.Context, id, userID int64, accept bool) (domain.DebtSettlementRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	request, ok := r.settlements[id]
	if !ok || request.Status != "pending" || request.CounterpartyID != userID {
		return domain.DebtSettlementRequest{}, domain.ErrSettlementNotFound
	}
	if !accept {
		request.Status = "rejected"
		r.settlements[id] = request
		return request, nil
	}
	if request.Kind == "increase" {
		d, exists := r.debts[request.TargetDebtID]
		if !exists || d.Status != domain.DebtConfirmed || !sameDebtPair(d, request.CreatorID, request.CounterpartyID) ||
			d.Amount != request.DebtAmountSnapshot || d.Currency != request.Currency {
			request.Status = "stale"
			r.settlements[id] = request
			return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
		}
		d.Amount += request.AdditionalAmount
		d.Comment = domain.AppendComment(d.Comment, domain.IncreaseNote(request.AdditionalAmount, request.Currency, request.Comment))
		d.UpdatedAt = time.Now()
		r.debts[d.ID] = d
		request.Status = "accepted"
		r.settlements[id] = request
		return request, nil
	}
	items := make(map[int64]domain.DebtSettlementItem, len(request.Items))
	for _, item := range request.Items {
		items[item.DebtID] = item
	}
	for debtID, d := range r.debts {
		if !sameDebtPair(d, request.CreatorID, request.CounterpartyID) &&
			!(d.Status == domain.DebtPending && d.InviteeID != nil &&
				(d.CreatedBy == request.CreatorID && *d.InviteeID == request.CounterpartyID ||
					d.CreatedBy == request.CounterpartyID && *d.InviteeID == request.CreatorID)) {
			continue
		}
		if d.Status != domain.DebtConfirmed {
			if d.Status == domain.DebtPending {
				request.Status = "stale"
				r.settlements[id] = request
				return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
			}
			continue
		}
		view := r.full(d).ViewedBy(request.CreatorID)
		item, included := items[debtID]
		if memoryDebtUnconfirmed(r.full(d)) != 0 || (view.Remaining > 0) != included || included && item.RemainingSnapshot != view.Remaining {
			request.Status = "stale"
			r.settlements[id] = request
			return domain.DebtSettlementRequest{}, domain.ErrSettlementStale
		}
	}
	for _, item := range request.Items {
		if item.OffsetAmount <= 0 {
			continue
		}
		r.nextPaymentID++
		r.payments[r.nextPaymentID] = domain.DebtPayment{
			ID: r.nextPaymentID, DebtID: item.DebtID, CreatedBy: userID, Amount: item.OffsetAmount,
			Confirmed: true, PaidAt: domain.Date{Time: request.RateDate.Time}, Comment: "Объединение долгов",
			CreatedAt: time.Now(), SettlementID: &request.ID,
		}
	}
	createResidual := request.Kind == "balance" && request.ResidualAmount != 0 ||
		request.Kind == "net" && (request.ResidualCurrency != "" && request.ResidualAmount != 0 ||
			request.ResidualCurrency == "" && request.NetRUB != 0)
	if createResidual {
		r.nextDebtID++
		creditor, debtor := request.CreatorID, request.CounterpartyID
		amount, currency := request.NetRUB, "RUB"
		if request.Kind == "balance" {
			amount, currency = request.ResidualAmount, request.ResidualCurrency
			if request.ResidualDirection == domain.IOwe {
				creditor, debtor = debtor, creditor
			}
		} else if request.ResidualCurrency != "" {
			amount, currency = request.ResidualAmount, request.ResidualCurrency
			if request.ResidualDirection == domain.IOwe {
				creditor, debtor = debtor, creditor
			}
		} else if request.NetRUB < 0 {
			creditor, debtor = debtor, creditor
			amount = -amount
		}
		creator, partner := request.CreatorID, request.CounterpartyID
		d := domain.Debt{
			ID: r.nextDebtID, CreatedBy: creator, CreatorName: r.names[creator], PartnerName: r.names[partner],
			CreditorID: &creditor, DebtorID: &debtor, Status: domain.DebtConfirmed,
			Counterparty: request.CounterpartyName, PartnerLabel: request.CreatorName,
			SettlementID: &request.ID,
			Currency:     currency, Amount: amount, LentAt: request.RateDate,
			Comment:   r.residualComment(request, creditor),
			CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		r.debts[d.ID] = d
	}
	request.Status = "accepted"
	r.settlements[id] = request
	return request, nil
}

func sameDebtPair(d domain.Debt, first, second int64) bool {
	return d.CreditorID != nil && d.DebtorID != nil &&
		(*d.CreditorID == first && *d.DebtorID == second || *d.CreditorID == second && *d.DebtorID == first)
}

func memoryDebtRemaining(d domain.Debt) domain.Money { return d.ViewedBy(d.CreatedBy).Remaining }

func memoryDebtUnconfirmed(d domain.Debt) domain.Money { return d.ViewedBy(d.CreatedBy).Unconfirmed }

func (r *Repository) pendingFor(id, inviteeID int64) (domain.Debt, error) {
	d, ok := r.debts[id]
	if !ok || d.Status != domain.DebtPending || d.InviteeID == nil || *d.InviteeID != inviteeID {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	return d, nil
}

func (r *Repository) getDebt(id, userID int64) (domain.Debt, error) {
	d, ok := r.debts[id]
	if !ok || !party(d, userID) {
		return domain.Debt{}, domain.ErrDebtNotFound
	}
	return d, nil
}

func (r *Repository) getPayment(id, userID int64) (domain.DebtPayment, error) {
	payment, ok := r.payments[id]
	if !ok {
		return domain.DebtPayment{}, domain.ErrPaymentNotFound
	}
	if _, err := r.getDebt(payment.DebtID, userID); err != nil {
		return domain.DebtPayment{}, domain.ErrPaymentNotFound
	}
	return payment, nil
}

func (r *Repository) full(d domain.Debt) domain.Debt {
	d.CreatorName = r.names[d.CreatedBy]
	d.PartnerName, d.InviteeName = "", ""
	if d.CreditorID != nil && d.DebtorID != nil {
		partner := *d.CreditorID
		if partner == d.CreatedBy {
			partner = *d.DebtorID
		}
		d.PartnerName = r.names[partner]
	}
	if d.InviteeID != nil {
		d.InviteeName = r.names[*d.InviteeID]
	}
	d.Payments = []domain.DebtPayment{}
	for _, payment := range r.payments {
		if payment.DebtID == d.ID {
			d.Payments = append(d.Payments, payment)
		}
	}
	sort.Slice(d.Payments, func(i, j int) bool { return d.Payments[i].ID < d.Payments[j].ID })
	return d
}

func party(d domain.Debt, userID int64) bool {
	return d.CreditorID != nil && *d.CreditorID == userID || d.DebtorID != nil && *d.DebtorID == userID
}

func (r *Repository) AddDebtInviteEvent(_ context.Context, creatorID, inviteeID int64, event domain.InviteEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inviteEvents = append(r.inviteEvents, inviteEvent{creator: creatorID, invitee: inviteeID, event: event, at: time.Now()})
	return nil
}

func (r *Repository) AddDebtReminder(_ context.Context, debtID, creatorID, inviteeID int64, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inviteEvents = append(r.inviteEvents, inviteEvent{creator: creatorID, invitee: inviteeID, event: domain.InviteReminded, at: at, debt: debtID})
	return nil
}

func (r *Repository) LastDebtReminder(_ context.Context, debtID int64) (time.Time, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var last time.Time
	found := false
	for _, e := range r.inviteEvents {
		if e.debt == debtID && e.event == domain.InviteReminded && (!found || e.at.After(last)) {
			last, found = e.at, true
		}
	}
	return last, found, nil
}

func (r *Repository) CountDebtInviteEvents(_ context.Context, f domain.InviteEventFilter) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, e := range r.inviteEvents {
		if e.creator == f.CreatorID && e.event == f.Event && !e.at.Before(f.Since) && (f.InviteeID == nil || e.invitee == *f.InviteeID) {
			count++
		}
	}
	return count, nil
}

func (r *Repository) DueDebts(_ context.Context, today time.Time) ([]domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	day := today.Format(domain.DateLayout)
	debts := []domain.Debt{}
	for _, d := range r.debts {
		if d.Status == domain.DebtDeclined || d.DueAt == nil || d.DueAt.Format(domain.DateLayout) > day {
			continue
		}
		d = r.full(d)
		repaid := domain.Money(0)
		for _, payment := range d.Payments {
			if payment.Confirmed {
				repaid += payment.Amount
			}
		}
		if repaid < d.Amount {
			debts = append(debts, d)
		}
	}
	sort.Slice(debts, func(i, j int) bool { return debts[i].ID < debts[j].ID })
	return debts, nil
}

func (r *Repository) RemindedUsers(_ context.Context, day time.Time) ([]int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	users := []int64{}
	for user := range r.reminded[day.Format(domain.DateLayout)] {
		users = append(users, user)
	}
	return users, nil
}

func (r *Repository) MarkUserReminded(_ context.Context, userID int64, day time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := day.Format(domain.DateLayout)
	if r.reminded[key] == nil {
		r.reminded[key] = map[int64]bool{}
	}
	r.reminded[key][userID] = true
	return nil
}

func (r *Repository) ListDebtPartners(_ context.Context, userID int64) ([]domain.DebtPartner, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	byUser := map[int64]*domain.DebtPartner{}
	uses := map[int64]map[string]int{}
	labelAt := map[int64]map[string]time.Time{}
	for _, d := range r.debts {
		if d.Status != domain.DebtConfirmed || !party(d, userID) {
			continue
		}
		other := d.Other(userID)
		if other == 0 || other == userID {
			continue
		}
		partner := byUser[other]
		if partner == nil {
			partner = &domain.DebtPartner{UserID: other, Name: r.names[other]}
			byUser[other] = partner
		}
		at := d.UpdatedAt
		for _, payment := range r.payments {
			if payment.DebtID == d.ID && payment.CreatedAt.After(at) {
				at = payment.CreatedAt
			}
		}
		if at.After(partner.LastAt) {
			partner.LastAt = at
		}
		label := d.PartnerLabel
		if d.CreatedBy == userID {
			label = d.Counterparty
		}
		if label != "" {
			if uses[other] == nil {
				uses[other] = map[string]int{}
			}
			uses[other][label]++
			if at.After(labelAt[other][label]) {
				if labelAt[other] == nil {
					labelAt[other] = map[string]time.Time{}
				}
				labelAt[other][label] = at
			}
		}
	}
	partners := make([]domain.DebtPartner, 0, len(byUser))
	for other, partner := range byUser {
		for label, count := range uses[other] {
			best := uses[other][partner.Label]
			if count > best || count == best && labelAt[other][label].After(labelAt[other][partner.Label]) {
				partner.Label = label
			}
		}
		partners = append(partners, *partner)
	}
	return partners, nil
}

func (r *Repository) residualComment(request domain.DebtSettlementRequest, creditor int64) string {
	parts := make([]domain.SettlementPart, 0, len(request.Items)+1)
	for _, item := range request.Items {
		d := r.debts[item.DebtID]
		parts = append(parts, domain.SettlementPart{Amount: item.RemainingSnapshot, Currency: d.Currency, Comment: d.Comment, Plus: d.CreditorID != nil && *d.CreditorID == creditor})
	}
	if request.Kind == "balance" && request.AdditionalAmount > 0 {
		newCreditor := request.CreatorID
		if request.AdditionalDirection == domain.IOwe {
			newCreditor = request.CounterpartyID
		}
		parts = append(parts, domain.SettlementPart{Amount: request.AdditionalAmount, Currency: request.Currency, Comment: "новый долг", Plus: newCreditor == creditor})
	}
	return domain.SettlementComment(parts)
}
