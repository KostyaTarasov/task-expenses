package debt

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Repository interface {
	CreateDebt(context.Context, domain.CreateDebt) (domain.Debt, error)
	GetDebt(context.Context, int64, int64) (domain.Debt, error)
	ListDebts(context.Context, domain.DebtFilter) ([]domain.Debt, error)
	UpdateDebt(context.Context, int64, int64, domain.UpdateDebt) (domain.Debt, error)
	DeleteDebt(ctx context.Context, id, userID int64, status domain.DebtStatus) (domain.Debt, error)
	AddDebtPayment(context.Context, domain.CreateDebtPayment) (domain.DebtPayment, error)
	GetDebtPayment(context.Context, int64, int64) (domain.DebtPayment, error)
	ConfirmDebtPayment(context.Context, int64, int64) (domain.DebtPayment, error)
	DeleteDebtPayment(ctx context.Context, id, userID int64, status domain.DebtStatus) (domain.DebtPayment, error)
	SetDebtInvite(context.Context, int64, int64, domain.DebtInvite) (domain.Debt, error)
	ListDebtPartners(context.Context, int64) ([]domain.DebtPartner, error)
	FindDebtInvite(context.Context, string) (domain.Debt, error)
	ListDebtInvites(context.Context, int64) ([]domain.Debt, error)
	AcceptDebtInvite(context.Context, int64, int64, bool) (domain.Debt, error)
	RejectDebtInvite(context.Context, int64, int64) (domain.Debt, error)
	CreateDebtSettlement(context.Context, domain.DebtSettlementRequest) (domain.DebtSettlementRequest, error)
	CreateDebtIncreaseRequest(context.Context, domain.DebtSettlementRequest) (domain.DebtSettlementRequest, error)
	ListDebtSettlements(context.Context, int64) ([]domain.DebtSettlementRequest, error)
	RespondDebtSettlement(context.Context, int64, int64, bool) (domain.DebtSettlementRequest, error)
	AddDebtInviteEvent(context.Context, int64, int64, domain.InviteEvent) error
	CountDebtInviteEvents(context.Context, domain.InviteEventFilter) (int, error)
	DueDebts(context.Context, time.Time) ([]domain.Debt, error)
	RemindedUsers(context.Context, time.Time) ([]int64, error)
	MarkUserReminded(context.Context, int64, time.Time) error
}

type Notifier interface {
	NotifyDebt(context.Context, int64, domain.DebtEvent) error
	NotifyReminders(context.Context, int64, []domain.DebtEvent) error
}

type Service struct {
	repo     Repository
	now      func() time.Time
	location *time.Location
	rates    *budget.RateCache
	notifier Notifier
	accounts AccountPicker
}

// AccountPicker выбирает счёт, через который прошли деньги: явно указанный (0 — основной), иначе
// единственный счёт в валюте суммы, иначе основной (nil).
type AccountPicker interface {
	PickAccount(ctx context.Context, userID int64, requested *int64, currency string) (*int64, error)
}

// WithAccounts включает привязку долгов к счетам.
func (s *Service) WithAccounts(accounts AccountPicker) *Service {
	s.accounts = accounts
	return s
}

func (s *Service) pickAccount(ctx context.Context, userID int64, requested *int64, currency string) (*int64, error) {
	if s.accounts == nil {
		if requested != nil && *requested != 0 {
			return nil, fmt.Errorf("%w: счета не подключены", domain.ErrValidation)
		}
		return nil, nil
	}
	return s.accounts.PickAccount(ctx, userID, requested, currency)
}

// moveAccount переносит долг на другой счёт стороны пользователя; 0 — на основной. Это касается только
// его денег, поэтому разрешено и для подтверждённых, и для закрытых взаимозачётом долгов.
func (s *Service) moveAccount(ctx context.Context, current domain.Debt, userID int64, requested int64) (domain.Debt, error) {
	picked, err := s.pickAccount(ctx, userID, &requested, current.Currency)
	if err != nil {
		return domain.Debt{}, err
	}
	main := int64(0)
	if picked == nil {
		picked = &main
	}
	updated, err := s.repo.UpdateDebt(ctx, current.ID, userID, domain.UpdateDebt{AccountID: picked})
	if err != nil {
		return domain.Debt{}, err
	}
	return s.view(ctx, updated, userID), nil
}

const (
	maxCounterparty = 64
	maxComment      = domain.MaxDebtComment
)

func New(repo Repository, location *time.Location) *Service {
	return &Service{repo: repo, location: location, now: time.Now}
}

func (s *Service) WithRates(rates budget.Rates) *Service {
	s.rates = budget.NewRateCache(rates, func() time.Time { return s.now() }, s.today)
	return s
}

func (s *Service) WithNotifier(notifier Notifier) *Service {
	s.notifier = notifier
	return s
}

func (s *Service) today() time.Time { return budget.DateOnly(s.now().In(s.location), s.location) }

func (s *Service) Create(ctx context.Context, in domain.CreateDebt) (domain.Debt, error) {
	if in.UserID <= 0 {
		return domain.Debt{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if !in.Direction.Valid() {
		return domain.Debt{}, fmt.Errorf("%w: укажите, кто кому должен: owed_to_me или i_owe", domain.ErrValidation)
	}
	name, err := counterparty(in.Counterparty)
	if err != nil {
		return domain.Debt{}, err
	}
	in.Counterparty = name
	if !in.Amount.Valid() {
		return domain.Debt{}, fmt.Errorf("%w: сумма долга должна быть больше нуля", domain.ErrValidation)
	}
	if in.Currency, err = s.currency(ctx, in.Currency); err != nil {
		return domain.Debt{}, err
	}
	if in.LentAt.IsZero() {
		in.LentAt = s.today()
	}
	if in.LentAt, err = s.date(in.LentAt, "дата долга"); err != nil {
		return domain.Debt{}, err
	}
	if in.DueAt != nil {
		due, err := s.date(*in.DueAt, "срок возврата")
		if err != nil {
			return domain.Debt{}, err
		}
		if due.Before(in.LentAt) {
			return domain.Debt{}, fmt.Errorf("%w: срок возврата не может быть раньше даты долга", domain.ErrValidation)
		}
		in.DueAt = &due
	}
	if in.Comment, err = note(in.Comment); err != nil {
		return domain.Debt{}, err
	}
	existing, err := s.repo.ListDebts(ctx, domain.DebtFilter{UserID: in.UserID, IncludeClosed: true})
	if err != nil {
		return domain.Debt{}, err
	}
	var linkedUserID int64
	var matched domain.Debt
	for _, raw := range existing {
		d := s.view(ctx, raw, in.UserID)
		otherID := d.Other(in.UserID)
		if d.Status != domain.DebtConfirmed || d.Remaining <= 0 || otherID == 0 ||
			!sameCounterpartyName(d, in.Counterparty) {
			continue
		}
		if linkedUserID != 0 && linkedUserID != otherID {
			return domain.Debt{}, fmt.Errorf("%w: найдено несколько подтверждённых долгов с таким именем; укажите имя из связанного долга", domain.ErrValidation)
		}
		linkedUserID, matched = otherID, d
	}
	if linkedUserID != 0 && in.SamePerson == nil {
		return domain.Debt{}, &domain.PersonMatchError{Counterparty: matched.Counterparty, Account: matched.Account}
	}
	if linkedUserID != 0 && *in.SamePerson {
		var active []domain.Debt
		var mergeTarget *domain.Debt
		hasOppositeDirection := false
		for _, raw := range existing {
			d := s.view(ctx, raw, in.UserID)
			if d.Status == domain.DebtPending && d.InviteeID != nil &&
				(d.CreatedBy == in.UserID && *d.InviteeID == linkedUserID ||
					d.CreatedBy == linkedUserID && *d.InviteeID == in.UserID) {
				return domain.Debt{}, fmt.Errorf("%w: сначала подтвердите или отклоните приглашение в долг", domain.ErrValidation)
			}
			if d.Other(in.UserID) != linkedUserID || d.Remaining <= 0 {
				continue
			}
			if d.Status != domain.DebtConfirmed || d.Unconfirmed > 0 {
				return domain.Debt{}, fmt.Errorf("%w: сначала подтвердите или отклоните ожидающие изменения долгов с этим человеком", domain.ErrValidation)
			}
			active = append(active, d)
			if d.Direction != in.Direction {
				hasOppositeDirection = true
				continue
			}
			if mergeTarget == nil || d.Currency == in.Currency && mergeTarget.Currency != in.Currency {
				target := d
				mergeTarget = &target
			}
		}
		if hasOppositeDirection {
			return s.createDebtBalanceRequest(ctx, in, active)
		}
		if mergeTarget != nil {
			target := *mergeTarget
			additionalAmount, err := s.convertAmount(ctx, in.Amount, in.Currency, target.Currency)
			if err != nil {
				return domain.Debt{}, err
			}
			otherID := target.Other(in.UserID)
			creatorView, otherView := target.ViewedBy(in.UserID), target.ViewedBy(otherID)
			request, err := s.repo.CreateDebtIncreaseRequest(ctx, domain.DebtSettlementRequest{
				Kind: "increase", CreatorID: in.UserID, CounterpartyID: otherID,
				CreatorName: otherView.Counterparty, CounterpartyName: creatorView.Counterparty,
				TargetDebtID: target.ID, DebtAmountSnapshot: target.Amount,
				AdditionalAmount: additionalAmount, Currency: target.Currency, RateDate: domain.Date{Time: s.today()}, Comment: in.Comment,
			})
			if err != nil {
				return domain.Debt{}, err
			}
			request = request.ViewedBy(in.UserID)
			target.SettlementRequest = &request
			s.notifySettlement(ctx, request.ViewedBy(otherID), otherID, domain.SettlementProposed)
			return target, nil
		}
	}
	if in.AccountID, err = s.pickAccount(ctx, in.UserID, in.AccountID, in.Currency); err != nil {
		return domain.Debt{}, err
	}
	if !in.AllowDuplicate {
		for _, d := range existing {
			d = d.ViewedBy(in.UserID)
			if d.Status != domain.DebtConfirmed && !d.Awaiting(s.now()) {
				continue
			}
			if d.Direction == in.Direction && d.Amount == in.Amount && d.Currency == in.Currency && strings.EqualFold(d.Counterparty, in.Counterparty) && s.now().Sub(d.CreatedAt) < budget.DuplicateWindow {
				return domain.Debt{}, fmt.Errorf("%w: долг %s %s «%s»", domain.ErrDuplicate, d.Amount, d.Currency, d.Counterparty)
			}
		}
	}
	created, err := s.repo.CreateDebt(ctx, in)
	if err != nil {
		return domain.Debt{}, err
	}
	return s.view(ctx, created, in.UserID), nil
}

func sameCounterpartyName(d domain.Debt, name string) bool {
	wanted := normalizeName(name)
	return wanted != "" && (normalizeName(d.Counterparty) == wanted || normalizeName(d.Account) == wanted)
}

func normalizeName(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func (s *Service) createDebtBalanceRequest(ctx context.Context, in domain.CreateDebt, debts []domain.Debt) (domain.Debt, error) {
	if len(debts) == 0 {
		return domain.Debt{}, fmt.Errorf("%w: не найден активный долг для взаимозачёта", domain.ErrValidation)
	}
	anchor := debts[0]
	otherID := anchor.Other(in.UserID)
	items := make([]domain.DebtSettlementItem, 0, len(debts))
	netRUB := domain.Money(0)
	netNative := domain.Money(0)
	sameCurrency := true
	for _, d := range debts {
		if d.Currency != in.Currency {
			sameCurrency = false
		}
		if d.RemainingRUB == nil {
			return domain.Debt{}, fmt.Errorf("%w: для взаимозачёта не хватает курса %s", domain.ErrValidation, d.Currency)
		}
		items = append(items, domain.DebtSettlementItem{
			DebtID: d.ID, RemainingSnapshot: d.Remaining, OffsetAmount: d.Remaining,
		})
		sign := domain.Money(1)
		if d.Direction == domain.IOwe {
			sign = -1
		}
		netRUB += sign * *d.RemainingRUB
		netNative += sign * d.Remaining
	}
	additionalRubles, ok := s.rubles(ctx, in.Amount, in.Currency)
	if !ok {
		return domain.Debt{}, fmt.Errorf("%w: для взаимозачёта не хватает курса %s", domain.ErrValidation, in.Currency)
	}
	additionalSign := domain.Money(1)
	if in.Direction == domain.IOwe {
		additionalSign = -1
	}
	netRUB += additionalSign * additionalRubles
	netNative += additionalSign * in.Amount
	residualCurrency := "RUB"
	residualAmount := absDebtMoney(netRUB)
	residualSigned := netRUB
	if sameCurrency {
		residualCurrency = in.Currency
		residualAmount = absDebtMoney(netNative)
		residualSigned = netNative
	}
	residualDirection := domain.OwedToMe
	if residualSigned < 0 {
		residualDirection = domain.IOwe
	}
	creatorView := anchor.ViewedBy(in.UserID)
	otherView := anchor.ViewedBy(otherID)
	request, err := s.repo.CreateDebtSettlement(ctx, domain.DebtSettlementRequest{
		Kind: "balance", CreatorID: in.UserID, CounterpartyID: otherID,
		CreatorName: otherView.Counterparty, CounterpartyName: creatorView.Counterparty,
		NetRUB: netRUB, AdditionalAmount: in.Amount, AdditionalDirection: in.Direction,
		Currency: in.Currency, ResidualAmount: residualAmount,
		ResidualCurrency: residualCurrency, ResidualDirection: residualDirection,
		DebtCount: len(items), RateDate: domain.Date{Time: s.today()}, Items: items,
	})
	if err != nil {
		return domain.Debt{}, err
	}
	request = request.ViewedBy(in.UserID)
	anchor.SettlementRequest = &request
	proposal := request.ViewedBy(otherID)
	proposal.Debts = s.viewAll(ctx, debts, otherID)
	s.notifySettlement(ctx, proposal, otherID, domain.SettlementProposed)
	return anchor, nil
}

func absDebtMoney(amount domain.Money) domain.Money {
	if amount < 0 {
		return -amount
	}
	return amount
}

func (s *Service) convertAmount(ctx context.Context, amount domain.Money, from, to string) (domain.Money, error) {
	if from == to {
		return amount, nil
	}
	rate := func(currency string) (domain.Price, error) {
		if currency == "RUB" {
			return 100_000_000, nil
		}
		if s.rates == nil {
			return 0, fmt.Errorf("%w: для конвертации %s → %s нужен курс валют", domain.ErrValidation, from, to)
		}
		value, err := s.rates.Rate(ctx, currency, s.today())
		if err != nil {
			return 0, fmt.Errorf("%w: не удалось получить курс %s для конвертации долга", domain.ErrValidation, currency)
		}
		return value, nil
	}
	fromRate, err := rate(from)
	if err != nil {
		return 0, err
	}
	toRate, err := rate(to)
	if err != nil {
		return 0, err
	}
	inRubles := domain.ConvertAt(amount, fromRate)
	converted := domain.ConvertBack(inRubles, toRate)
	if converted <= 0 {
		return 0, fmt.Errorf("%w: сумма слишком мала после конвертации %s → %s", domain.ErrValidation, from, to)
	}
	return converted, nil
}

func (s *Service) Get(ctx context.Context, id, userID int64) (domain.Debt, error) {
	if id <= 0 {
		return domain.Debt{}, fmt.Errorf("%w: некорректный ID долга", domain.ErrValidation)
	}
	if userID <= 0 {
		return domain.Debt{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	d, err := s.repo.GetDebt(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	return s.view(ctx, d, userID), nil
}

func (s *Service) List(ctx context.Context, f domain.DebtFilter) (domain.DebtList, error) {
	if f.UserID <= 0 {
		return domain.DebtList{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	debts, err := s.repo.ListDebts(ctx, f)
	if err != nil {
		return domain.DebtList{}, err
	}
	invites, err := s.repo.ListDebtInvites(ctx, f.UserID)
	if err != nil {
		return domain.DebtList{}, err
	}
	requests, err := s.repo.ListDebtSettlements(ctx, f.UserID)
	if err != nil {
		return domain.DebtList{}, err
	}
	list := domain.DebtList{
		Items:              make([]domain.Debt, 0, len(debts)),
		Invites:            make([]domain.Debt, 0, len(invites)),
		Outgoing:           make([]domain.Debt, 0),
		Settlements:        make([]domain.DebtSettlement, 0),
		SettlementRequests: make([]domain.DebtSettlementRequest, 0, len(requests)),
	}
	type settlementAmounts struct {
		settlement domain.DebtSettlement
		owed       []domain.Debt
		owe        []domain.Debt
		blocked    bool
		missing    bool
	}
	settlements := make(map[string]*settlementAmounts)
	now := s.now()
	for _, d := range debts {
		d = s.view(ctx, d, f.UserID)
		// Долг входит в список и суммы только после подтверждения второй стороной; неотправленные черновики скрыты.
		if d.Status != domain.DebtConfirmed {
			if d.Awaiting(now) {
				list.Outgoing = append(list.Outgoing, d)
			}
			continue
		}
		list.Items = append(list.Items, d)
		if !f.IncludeClosed && d.Remaining > 0 {
			name := d.Account
			if name == "" {
				name = d.Counterparty
			}
			otherID := d.Other(f.UserID)
			key := "name:" + strings.ToLower(strings.Join(strings.Fields(name), " "))
			if otherID != 0 {
				key = fmt.Sprintf("user:%d", otherID)
			}
			amounts := settlements[key]
			if amounts == nil {
				amounts = &settlementAmounts{
					settlement: domain.DebtSettlement{Counterparty: name, OtherUserID: otherID},
				}
				settlements[key] = amounts
			}
			if d.Unconfirmed > 0 {
				amounts.blocked = true
			} else if d.RemainingRUB == nil {
				amounts.missing = true
			} else if d.Direction == domain.OwedToMe {
				amounts.owed = append(amounts.owed, d)
			} else {
				amounts.owe = append(amounts.owe, d)
			}
		}
		if d.RemainingRUB == nil {
			list.Warning = "Для части долгов нет курса, они не учтены в итоге в рублях"
			continue
		}
		if d.Direction == domain.OwedToMe {
			list.OwedToMe += *d.RemainingRUB
		} else {
			list.IOwe += *d.RemainingRUB
		}
	}
	// Взаимозачёт с человеком ждёт, пока он не ответит на отправленный ему долг.
	for _, d := range list.Outgoing {
		if d.Status != domain.DebtPending || d.InviteeID == nil {
			continue
		}
		if amounts := settlements[fmt.Sprintf("user:%d", *d.InviteeID)]; amounts != nil {
			amounts.blocked = true
		}
	}
	for _, amounts := range settlements {
		if amounts.blocked || amounts.missing {
			continue
		}
		amounts.settlement.OwedToMeRUB = sumDebtRubles(amounts.owed)
		amounts.settlement.IOweRUB = sumDebtRubles(amounts.owe)
		if amounts.settlement.OwedToMeRUB == 0 || amounts.settlement.IOweRUB == 0 {
			continue
		}
		amounts.settlement.NetRUB = amounts.settlement.OwedToMeRUB - amounts.settlement.IOweRUB
		if amounts.settlement.OtherUserID != 0 {
			amounts.settlement.CanPropose = true
			if len(amounts.owed) > 0 {
				amounts.settlement.AnchorDebtID = amounts.owed[0].ID
			} else {
				amounts.settlement.AnchorDebtID = amounts.owe[0].ID
			}
		}
		list.Settlements = append(list.Settlements, amounts.settlement)
	}
	sort.Slice(list.Settlements, func(i, j int) bool {
		return strings.ToLower(list.Settlements[i].Counterparty) < strings.ToLower(list.Settlements[j].Counterparty)
	})
	for _, d := range invites {
		list.Invites = append(list.Invites, s.view(ctx, d, f.UserID))
	}
	for _, request := range requests {
		list.SettlementRequests = append(list.SettlementRequests, request.ViewedBy(f.UserID))
	}
	return list, nil
}

func sumDebtRubles(debts []domain.Debt) domain.Money {
	var total domain.Money
	for _, d := range debts {
		if d.RemainingRUB != nil {
			total += *d.RemainingRUB
		}
	}
	return total
}

func (s *Service) Update(ctx context.Context, id, userID int64, in domain.UpdateDebt) (domain.Debt, error) {
	if in == (domain.UpdateDebt{}) {
		return domain.Debt{}, fmt.Errorf("%w: нужно указать хотя бы одно поле для изменения", domain.ErrValidation)
	}
	current, err := s.Get(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if in.AccountID != nil {
		if in != (domain.UpdateDebt{AccountID: in.AccountID}) {
			return domain.Debt{}, fmt.Errorf("%w: счёт долга меняется отдельно от остальных полей", domain.ErrValidation)
		}
		return s.moveAccount(ctx, current, userID, *in.AccountID)
	}
	if hasSettlementPayment(current.Payments) {
		return domain.Debt{}, fmt.Errorf("%w: запись закрыта взаимозачётом и хранится как история", domain.ErrValidation)
	}
	if in.Counterparty != nil {
		name, err := counterparty(*in.Counterparty)
		if err != nil {
			return domain.Debt{}, err
		}
		in.Counterparty = &name
		if userID != current.CreatedBy {
			in.Counterparty, in.PartnerLabel = nil, &name
		}
	}
	if in.Amount != nil {
		if !in.Amount.Valid() {
			return domain.Debt{}, fmt.Errorf("%w: сумма долга должна быть больше нуля", domain.ErrValidation)
		}
		if *in.Amount < current.Repaid+current.Unconfirmed {
			return domain.Debt{}, fmt.Errorf("%w: уже вернули %s %s, сумма долга не может быть меньше", domain.ErrValidation, current.Repaid+current.Unconfirmed, current.Currency)
		}
		if *in.Amount == current.Amount {
			in.Amount = nil
		}
	}
	if strings.TrimSpace(in.Currency) != "" {
		if in.Currency, err = s.currency(ctx, in.Currency); err != nil {
			return domain.Debt{}, err
		}
		if in.Currency == current.Currency {
			in.Currency = ""
		}
		if in.Currency != "" && len(current.Payments) > 0 {
			return domain.Debt{}, fmt.Errorf("%w: по долгу уже есть возвраты в %s — валюту поменять нельзя; удалите возвраты или запишите долг заново", domain.ErrValidation, current.Currency)
		}
	}
	lent := budget.DateOnly(current.LentAt.Time, s.location)
	if in.LentAt != nil {
		value, err := s.date(*in.LentAt, "дата долга")
		if err != nil {
			return domain.Debt{}, err
		}
		in.LentAt = nil
		if !value.Equal(lent) {
			in.LentAt, lent = &value, value
		}
	}
	var currentDue, due *time.Time
	if current.DueAt != nil {
		value := budget.DateOnly(current.DueAt.Time, s.location)
		currentDue, due = &value, &value
	}
	if in.DueAt != nil {
		value, err := s.date(*in.DueAt, "срок возврата")
		if err != nil {
			return domain.Debt{}, err
		}
		in.DueAt = nil
		if currentDue == nil || !value.Equal(*currentDue) {
			in.DueAt, due = &value, &value
		}
	}
	if due != nil && due.Before(lent) {
		return domain.Debt{}, fmt.Errorf("%w: срок возврата не может быть раньше даты долга", domain.ErrValidation)
	}
	if in.Comment != nil {
		comment, err := note(*in.Comment)
		if err != nil {
			return domain.Debt{}, err
		}
		in.Comment = &comment
	}
	material := in.Amount != nil || in.Currency != "" || in.LentAt != nil || in.DueAt != nil
	if current.Status == domain.DebtConfirmed {
		if err := checkConfirmedUpdate(current, currentDue, userID, in); err != nil {
			return domain.Debt{}, err
		}
	}
	in.Status = current.Status
	updated, err := s.repo.UpdateDebt(ctx, id, userID, in)
	if err != nil {
		return domain.Debt{}, err
	}
	if current.Status == domain.DebtPending && material {
		if updated, err = s.repo.SetDebtInvite(ctx, id, userID, domain.DebtInvite{}); err != nil {
			return domain.Debt{}, err
		}
	}
	if current.Status == domain.DebtConfirmed && material {
		s.notify(ctx, updated, userID, domain.DebtChanged, nil)
	}
	return s.view(ctx, updated, userID), nil
}

func checkConfirmedUpdate(current domain.Debt, currentDue *time.Time, userID int64, in domain.UpdateDebt) error {
	if in.Currency != "" || in.LentAt != nil {
		return fmt.Errorf("%w: после подтверждения второй стороной валюту и дату долга не меняют", domain.ErrValidation)
	}
	creditor := current.Creditor(userID)
	if in.Amount != nil && (*in.Amount < current.Amount) != creditor {
		return againstOther(current)
	}
	if in.DueAt != nil {
		later := currentDue != nil && in.DueAt.After(*currentDue)
		earlier := currentDue == nil || in.DueAt.Before(*currentDue)
		if later && !creditor || earlier && creditor {
			return againstOther(current)
		}
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, id, userID int64) (domain.Debt, error) {
	current, err := s.Get(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if hasSettlementPayment(current.Payments) {
		return domain.Debt{}, fmt.Errorf("%w: запись закрыта взаимозачётом и хранится как история", domain.ErrValidation)
	}
	if current.Status == domain.DebtConfirmed && !current.Creditor(userID) {
		return domain.Debt{}, fmt.Errorf("%w: подтверждённый долг удаляет только тот, кому должны; отметьте возврат или попросите %s списать долг", domain.ErrValidation, current.Counterparty)
	}
	deleted, err := s.repo.DeleteDebt(ctx, id, userID, current.Status)
	if err != nil {
		return domain.Debt{}, err
	}
	if current.Status == domain.DebtConfirmed {
		s.notify(ctx, deleted, userID, domain.DebtForgiven, nil)
	}
	return s.view(ctx, deleted, userID), nil
}

func (s *Service) Repay(ctx context.Context, in domain.CreateDebtPayment) (domain.DebtPayment, domain.Debt, error) {
	current, err := s.Get(ctx, in.DebtID, in.UserID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	available := current.Remaining - current.Unconfirmed
	if available <= 0 {
		if current.Unconfirmed > 0 {
			return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: остаток долга «%s» уже отмечен возвратом, который ждёт подтверждения", domain.ErrValidation, current.Counterparty)
		}
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: долг «%s» уже полностью возвращён", domain.ErrValidation, current.Counterparty)
	}
	if in.Amount == 0 {
		in.Amount = available
	}
	if !in.Amount.Valid() {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: сумма возврата должна быть больше нуля", domain.ErrValidation)
	}
	if code := strings.ToUpper(strings.TrimSpace(in.Currency)); code != "" && code != current.Currency {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: возврат указывается в валюте долга %s; уточните сумму в %s", domain.ErrValidation, current.Currency, current.Currency)
	}
	if in.Amount > available {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: возврат %s %s больше остатка долга «%s» %s %s", domain.ErrValidation, in.Amount, current.Currency, current.Counterparty, available, current.Currency)
	}
	if err := s.checkDuplicatePayment(current, in); err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	if in.PaidAt.IsZero() {
		in.PaidAt = s.today()
	}
	if in.PaidAt, err = s.date(in.PaidAt, "дата возврата"); err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	if in.Comment, err = note(in.Comment); err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	in.Confirmed = current.Status != domain.DebtConfirmed || current.Creditor(in.UserID)
	in.Status = current.Status
	payment, err := s.repo.AddDebtPayment(ctx, in)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	payment.Currency = current.Currency
	if current.Status == domain.DebtPending {
		if _, err := s.repo.SetDebtInvite(ctx, in.DebtID, in.UserID, domain.DebtInvite{}); err != nil {
			return domain.DebtPayment{}, domain.Debt{}, err
		}
	}
	updated, err := s.repo.GetDebt(ctx, in.DebtID, in.UserID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	if current.Status == domain.DebtConfirmed {
		kind := domain.PaymentProposed
		if payment.Confirmed {
			kind = domain.PaymentAdded
		}
		s.notify(ctx, updated, in.UserID, kind, &payment)
	}
	return payment, s.view(ctx, updated, in.UserID), nil
}

func (s *Service) checkDuplicatePayment(current domain.Debt, in domain.CreateDebtPayment) error {
	for _, payment := range current.Payments {
		if payment.Amount != in.Amount {
			continue
		}
		if !payment.Confirmed && payment.CreatedBy != in.UserID && current.Creditor(in.UserID) {
			return fmt.Errorf("%w: возврат %s %s уже отмечен второй стороной и ждёт вашего подтверждения — подтвердите его кнопкой в разделе «🤝 Долги»", domain.ErrValidation, payment.Amount, current.Currency)
		}
		if !in.AllowDuplicate && s.now().Sub(payment.CreatedAt) < budget.DuplicateWindow {
			return fmt.Errorf("%w: возврат %s %s по долгу «%s»", domain.ErrDuplicate, payment.Amount, current.Currency, current.Counterparty)
		}
	}
	return nil
}

func (s *Service) ConfirmPayment(ctx context.Context, id, userID int64) (domain.DebtPayment, domain.Debt, error) {
	payment, current, err := s.payment(ctx, id, userID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	if payment.Confirmed {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: возврат уже подтверждён", domain.ErrValidation)
	}
	if !current.Creditor(userID) {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: подтвердить возврат может только тот, кому должны", domain.ErrValidation)
	}
	if payment, err = s.repo.ConfirmDebtPayment(ctx, id, userID); err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	payment.Currency = current.Currency
	updated, err := s.repo.GetDebt(ctx, payment.DebtID, userID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	s.notify(ctx, updated, userID, domain.PaymentConfirmed, &payment)
	return payment, s.view(ctx, updated, userID), nil
}

func (s *Service) RejectPayment(ctx context.Context, id, userID int64) (domain.DebtPayment, domain.Debt, error) {
	payment, current, err := s.payment(ctx, id, userID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	if payment.Confirmed || !current.Creditor(userID) {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: отклонить можно только возврат, который ждёт вашего подтверждения", domain.ErrValidation)
	}
	return s.removePayment(ctx, payment, current, userID, domain.PaymentRejected)
}

func (s *Service) DeletePayment(ctx context.Context, id, userID int64) (domain.DebtPayment, domain.Debt, error) {
	payment, current, err := s.payment(ctx, id, userID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	if payment.SettlementID != nil {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: возврат взаимозачёта нельзя удалить отдельно", domain.ErrValidation)
	}
	kind := domain.PaymentRemoved
	if current.Status == domain.DebtConfirmed {
		switch {
		case !payment.Confirmed && current.Creditor(userID):
			kind = domain.PaymentRejected
		case !payment.Confirmed && payment.CreatedBy == userID:
		case payment.Confirmed && current.Debtor(userID):
		default:
			return domain.DebtPayment{}, domain.Debt{}, againstOther(current)
		}
	}
	return s.removePayment(ctx, payment, current, userID, kind)
}

func hasSettlementPayment(payments []domain.DebtPayment) bool {
	for _, payment := range payments {
		if payment.SettlementID != nil {
			return true
		}
	}
	return false
}

func (s *Service) removePayment(ctx context.Context, payment domain.DebtPayment, current domain.Debt, userID int64, kind domain.DebtEventKind) (domain.DebtPayment, domain.Debt, error) {
	removed, err := s.repo.DeleteDebtPayment(ctx, payment.ID, userID, current.Status)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	removed.Currency = current.Currency
	if current.Status == domain.DebtPending {
		if _, err := s.repo.SetDebtInvite(ctx, removed.DebtID, userID, domain.DebtInvite{}); err != nil {
			return domain.DebtPayment{}, domain.Debt{}, err
		}
	}
	updated, err := s.repo.GetDebt(ctx, removed.DebtID, userID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	if current.Status == domain.DebtConfirmed {
		s.notify(ctx, updated, userID, kind, &removed)
	}
	return removed, s.view(ctx, updated, userID), nil
}

func (s *Service) payment(ctx context.Context, id, userID int64) (domain.DebtPayment, domain.Debt, error) {
	if id <= 0 {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: некорректный ID возврата", domain.ErrValidation)
	}
	if userID <= 0 {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	payment, err := s.repo.GetDebtPayment(ctx, id, userID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	current, err := s.Get(ctx, payment.DebtID, userID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	return payment, current, nil
}

func (s *Service) notify(ctx context.Context, d domain.Debt, actorID int64, kind domain.DebtEventKind, payment *domain.DebtPayment) {
	recipient := d.Other(actorID)
	if s.notifier == nil || recipient == 0 {
		return
	}
	_ = s.notifier.NotifyDebt(ctx, recipient, domain.DebtEvent{Kind: kind, Debt: s.view(ctx, d, recipient), Payment: payment})
}

func (s *Service) view(ctx context.Context, d domain.Debt, userID int64) domain.Debt {
	d = d.ViewedBy(userID)
	if value, ok := s.rubles(ctx, d.Remaining, d.Currency); ok {
		d.RemainingRUB = &value
	}
	return d
}

func (s *Service) rubles(ctx context.Context, amount domain.Money, currency string) (domain.Money, bool) {
	if currency == "" || currency == "RUB" {
		return amount, true
	}
	if s.rates == nil {
		return 0, false
	}
	rate, err := s.rates.Rate(ctx, currency, s.today())
	if err != nil {
		return 0, false
	}
	return domain.ConvertAt(amount, rate), true
}

func (s *Service) currency(ctx context.Context, currency string) (string, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" || currency == "RUB" {
		return "RUB", nil
	}
	if !budget.ValidCurrency(currency) {
		return "", fmt.Errorf("%w: код валюты должен состоять из трёх латинских букв, например GEL", domain.ErrValidation)
	}
	if s.rates == nil {
		return "", fmt.Errorf("%w: долги в валюте не поддерживаются, укажите сумму в рублях", domain.ErrValidation)
	}
	if _, err := s.rates.Rate(ctx, currency, s.today()); err != nil {
		return "", fmt.Errorf("%w: не удалось получить курс %s", domain.ErrValidation, currency)
	}
	return currency, nil
}

func (s *Service) date(value time.Time, what string) (time.Time, error) {
	if !budget.ValidDate(value) {
		return time.Time{}, fmt.Errorf("%w: %s должна быть в формате YYYY-MM-DD", domain.ErrValidation, what)
	}
	return budget.DateOnly(value, s.location), nil
}

func againstOther(d domain.Debt) error {
	return fmt.Errorf("%w: это изменение не в пользу второй стороны долга, внести его может только %s", domain.ErrValidation, d.Counterparty)
}

func note(comment string) (string, error) {
	comment = strings.TrimSpace(comment)
	if utf8.RuneCountInString(comment) > maxComment {
		return "", fmt.Errorf("%w: комментарий должен быть не длиннее %d символов", domain.ErrValidation, maxComment)
	}
	return comment, nil
}

func counterparty(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", fmt.Errorf("%w: укажите, с кем долг", domain.ErrValidation)
	}
	if utf8.RuneCountInString(name) > maxCounterparty {
		return "", fmt.Errorf("%w: имя должно быть не длиннее %d символов", domain.ErrValidation, maxCounterparty)
	}
	return name, nil
}

func (s *Service) Balance(ctx context.Context, userID int64, start time.Time) (domain.DebtBalance, error) {
	debts, err := s.repo.ListDebts(ctx, domain.DebtFilter{UserID: userID, IncludeClosed: true})
	if err != nil {
		return domain.DebtBalance{}, err
	}
	since := start.Format(domain.DateLayout)
	var balance domain.DebtBalance
	for _, raw := range debts {
		d := s.view(ctx, raw, userID)
		if d.Status != domain.DebtConfirmed {
			continue
		}
		if d.RemainingRUB == nil {
			balance.Warning = "Для части долгов нет курса, они не учтены в итоге"
			continue
		}
		if d.Direction == domain.OwedToMe {
			balance.OwedToMe += *d.RemainingRUB
		} else {
			balance.IOwe += *d.RemainingRUB
		}

		var flow domain.Money
		if d.SettlementID == nil && d.LentAt.Format(domain.DateLayout) >= since && !(d.DebtorPaidFor && d.Direction == domain.IOwe) {
			flow = d.Amount
		}
		for _, payment := range d.Payments {
			if payment.SettlementID == nil && payment.Confirmed && payment.PaidAt.Format(domain.DateLayout) >= since {
				flow -= payment.Amount
			}
		}
		flowRUB, ok := s.rubles(ctx, flow, d.Currency)
		if !ok {
			balance.Warning = "Для части долгов нет курса, они не учтены в итоге"
			continue
		}
		if d.Direction == domain.OwedToMe {
			balance.CashShift -= flowRUB
			flow, flowRUB = -flow, -flowRUB
		} else {
			balance.CashShift += flowRUB
		}
		if flow != 0 {
			balance.Flows = append(balance.Flows, domain.DebtFlow{AccountID: d.MoneyAccountID, Amount: flow, Currency: d.Currency, RUB: flowRUB})
		}
	}
	return balance, nil
}
