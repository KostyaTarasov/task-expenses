package receipt

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const MaxAmount domain.Money = 1_000_000_000_00

var idPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

const draftTTL = 72 * time.Hour
const draftLimit = 20

func ValidID(id string) bool { return idPattern.MatchString(id) }

type Repository interface {
	CreateReceipt(context.Context, domain.ReceiptDraft, int) (domain.ReceiptDraft, error)
	GetReceipt(context.Context, string, int64) (domain.ReceiptDraft, error)
	UpdateReceipt(context.Context, string, int64, int64, domain.ReceiptInput, time.Time) (domain.ReceiptDraft, error)
	CommitReceipt(context.Context, string, int64, int64, domain.ReceiptWrites, time.Time) (domain.ReceiptResult, error)
	DeleteReceipt(context.Context, string, int64, int64) error
}
type AccountPicker interface {
	PickAccount(context.Context, int64, *int64, string) (*int64, error)
}
type Service struct {
	repo         Repository
	now          func() time.Time
	accounts     AccountPicker
	rates        budget.Rates
	location     *time.Location
	answered     func(ctx context.Context, answer domain.ReceiptAnswer)
	ownerUpdated func(context.Context, int64, string)
	shareChanged func(ctx context.Context, change domain.ReceiptShareChange)
	debts        ShareDebts
}

type ShareDebts interface {
	SyncReceiptDebt(ctx context.Context, in domain.ReceiptShareDebt) (int64, error)
	Get(ctx context.Context, id, userID int64) (domain.Debt, error)
}

func New(repo Repository) *Service { return &Service{repo: repo, now: time.Now, location: time.UTC} }
func (s *Service) WithLocation(location *time.Location) *Service {
	if location != nil {
		s.location = location
	}
	return s
}
func (s *Service) WithAccounts(accounts AccountPicker) *Service { s.accounts = accounts; return s }
func (s *Service) WithRates(rates budget.Rates) *Service        { s.rates = rates; return s }

func (s *Service) WithShareDebts(debts ShareDebts) *Service {
	s.debts = debts
	return s
}

func (s *Service) WithAnswered(notify func(ctx context.Context, answer domain.ReceiptAnswer)) *Service {
	s.answered = notify
	return s
}

func (s *Service) WithShareChanged(notify func(context.Context, domain.ReceiptShareChange)) *Service {
	s.shareChanged = notify
	return s
}

func (s *Service) atomic(ctx context.Context, run func(context.Context) error) error {
	if repo, ok := s.repo.(interface {
		Atomic(context.Context, func(context.Context) error) error
	}); ok {
		return repo.Atomic(ctx, run)
	}
	return run(ctx)
}

func (s *Service) Create(ctx context.Context, userID int64, in domain.ReceiptInput) (domain.ReceiptDraft, error) {
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return domain.ReceiptDraft{}, fmt.Errorf("создать идентификатор чека: %w", err)
	}
	return s.create(ctx, hex.EncodeToString(entropy[:]), userID, in)
}

func (s *Service) create(ctx context.Context, id string, userID int64, in domain.ReceiptInput) (domain.ReceiptDraft, error) {
	if userID <= 0 {
		return domain.ReceiptDraft{}, domain.ErrUnauthorized
	}
	for _, method := range []*string{&in.Service.Method, &in.Tip.Method, &in.Discount.Method} {
		if *method == "" {
			*method = domain.ChargeEqual
		}
	}
	if err := normalize(&in, s.now().In(s.location)); err != nil {
		return domain.ReceiptDraft{}, err
	}
	now := s.now()
	return s.repo.CreateReceipt(ctx, domain.ReceiptDraft{ID: id, UserID: userID, Input: in, Revision: 1, Status: domain.ReceiptStatusDraft, CreatedAt: now, ExpiresAt: now.Add(draftTTL)}, draftLimit)
}
func (s *Service) Get(ctx context.Context, id string, userID int64) (domain.ReceiptDraft, error) {
	if !ValidID(id) || userID <= 0 {
		return domain.ReceiptDraft{}, domain.ErrReceiptNotFound
	}
	d, err := s.repo.GetReceipt(ctx, id, userID)
	if err != nil {
		return d, err
	}
	if err := checkCollectionGeneration(ctx, d); err != nil {
		return domain.ReceiptDraft{}, err
	}
	if d.Status != domain.ReceiptStatusCommitted && !d.HasUnfinishedCollection() && !s.now().Before(d.ExpiresAt) {
		return domain.ReceiptDraft{}, domain.ErrReceiptExpired
	}
	if err := s.refreshDeletedAmounts(ctx, &d); err != nil {
		return domain.ReceiptDraft{}, err
	}
	return d, nil
}
func (s *Service) Update(ctx context.Context, id string, userID, revision int64, in domain.ReceiptInput) (domain.ReceiptDraft, error) {
	d, err := s.Get(ctx, id, userID)
	if err != nil {
		return domain.ReceiptDraft{}, err
	}
	if d.Collaboration != nil {
		if d.Collaboration.State != domain.ReceiptStateSetup {
			return domain.ReceiptDraft{}, domain.ErrReceiptStale
		}
		if d.Collaboration.Mode != domain.ReceiptModeManual {
			in.Participants = memberNames(d.Collaboration)
			in.Allocations = map[string][]int{}
			in.Shares = nil
		}
	}
	if revision <= 0 {
		return domain.ReceiptDraft{}, domain.ErrReceiptStale
	}
	if err := normalize(&in, s.now().In(s.location)); err != nil {
		return domain.ReceiptDraft{}, err
	}
	if d.Collaboration != nil && d.Collaboration.Mode == domain.ReceiptModeManual {
		d.Collaboration.Members = slices.DeleteFunc(d.Collaboration.Members, func(member domain.ReceiptMember) bool {
			return member.UserID != userID && !slices.Contains(in.Participants[1:], member.Name)
		})
		d.Input = in
		r, err := s.collaborationRepo()
		if err != nil {
			return domain.ReceiptDraft{}, err
		}
		return r.SaveCollaborationReceipt(ctx, d, revision, s.now())
	}
	return s.repo.UpdateReceipt(ctx, id, userID, revision, in, s.now())
}
func (s *Service) Delete(ctx context.Context, id string, userID, revision int64) error {
	if !ValidID(id) || userID <= 0 || revision <= 0 {
		return domain.ErrReceiptNotFound
	}
	return s.repo.DeleteReceipt(ctx, id, userID, revision)
}
func (s *Service) Preview(ctx context.Context, id string, userID, revision int64) (domain.ReceiptPreview, error) {
	d, err := s.Get(ctx, id, userID)
	if err != nil {
		return domain.ReceiptPreview{}, err
	}
	if d.Revision != revision || !d.CanCommit() {
		return domain.ReceiptPreview{}, domain.ErrReceiptStale
	}
	return Calculate(d.Input)
}
func (s *Service) Commit(ctx context.Context, id string, userID, revision int64) (domain.ReceiptResult, error) {
	d, err := s.Get(ctx, id, userID)
	if err != nil {
		return domain.ReceiptResult{}, err
	}
	if d.Status == domain.ReceiptStatusCommitted && d.Result != nil {
		return *d.Result, nil
	}
	if d.Revision != revision || !d.CanCommit() {
		return domain.ReceiptResult{}, domain.ErrReceiptStale
	}
	preview, err := Calculate(d.Input)
	if err != nil {
		return domain.ReceiptResult{}, err
	}
	var account *int64
	if s.accounts != nil {
		account, err = s.accounts.PickAccount(ctx, userID, d.Input.AccountID, d.Input.Currency)
		if err != nil {
			return domain.ReceiptResult{}, err
		}
	} else if d.Input.AccountID != nil && *d.Input.AccountID != 0 {
		return domain.ReceiptResult{}, fmt.Errorf("%w: счета не подключены", domain.ErrValidation)
	}
	rate := domain.Price(100_000_000)
	if d.Input.Currency != "RUB" {
		if s.rates == nil {
			return domain.ReceiptResult{}, invalid("для записи чека нужен курс " + d.Input.Currency)
		}
		rate, err = s.rates.Rate(ctx, d.Input.Currency, d.Input.Date.Time)
		if err != nil || rate <= 0 {
			return domain.ReceiptResult{}, invalid("не удалось получить курс " + d.Input.Currency)
		}
	}
	writes := domain.ReceiptWrites{Debts: []domain.CreateDebt{}}
	own := preview.Shares[0]
	if own.Amount > 0 {
		rubles := own.Amount
		note := own.Comment
		if d.Input.Currency != "RUB" {
			rubles = domain.ConvertAt(own.Amount, rate)
			note = domain.AppendComment(note, fmt.Sprintf("%s %s по курсу ЦБ %s", own.Amount, d.Input.Currency, rate))
		}
		if !rubles.Valid() {
			return domain.ReceiptResult{}, fmt.Errorf("%w: собственная доля в рублях слишком мала", domain.ErrValidation)
		}
		writes.Expense = &domain.CreateExpense{Source: &domain.OperationSource{Amount: own.Amount, Currency: d.Input.Currency, Rate: rate, Date: d.Input.Date}, UserID: userID, Amount: rubles, Category: expenseCategory(d.Input), SpentAt: d.Input.Date.Time, Comment: note, AccountID: account}
		if account != nil {
			placer, ok := s.accounts.(interface {
				ReceiptPlacement(context.Context, int64, *int64, domain.Money, string, domain.Money, time.Time) (*int64, domain.Money, error)
			})
			if !ok {
				return domain.ReceiptResult{}, invalid("не удалось определить валюту выбранного счёта")
			}
			writes.Expense.AccountID, writes.Expense.AccountAmount, err = placer.ReceiptPlacement(ctx, userID, account, own.Amount, d.Input.Currency, rubles, d.Input.Date.Time)
			if err != nil {
				return domain.ReceiptResult{}, err
			}
		}
	}
	for i, share := range preview.Shares[1:] {
		if member := sharedMember(d, i+1); member != nil && s.debts != nil {
			if member.UserID == 0 {
				if member.DebtID > 0 {
					writes.Existing = append(writes.Existing, member.DebtID)
				}
				continue
			}
			if !member.Submitted && share.Amount == 0 {
				continue
			}
			id, err := s.syncReceiptShare(ctx, d, *member, share, account)
			if err != nil {
				return domain.ReceiptResult{}, err
			}
			if id > 0 {
				writes.Existing = append(writes.Existing, id)
			}
			continue
		}
		if share.Amount == 0 {
			continue
		}
		writes.Debts = append(writes.Debts, domain.CreateDebt{UserID: userID, Direction: domain.OwedToMe, Counterparty: share.Name, Amount: share.Amount, Currency: d.Input.Currency, LentAt: d.Input.Date.Time, Comment: share.Comment, AccountID: account})
	}
	return s.repo.CommitReceipt(ctx, id, userID, revision, writes, s.now())
}

func expenseCategory(in domain.ReceiptInput) domain.Category {
	if in.Category.Valid() {
		return in.Category
	}
	return domain.Other
}

func normalize(in *domain.ReceiptInput, now time.Time) error {
	in.Place = strings.Join(strings.Fields(in.Place), " ")
	if !utf8.ValidString(in.Place) || utf8.RuneCountInString(in.Place) > 120 || strings.ContainsRune(in.Place, 0) {
		return invalid("укажи название заведения до 120 символов")
	}
	if in.Category != "" && !in.Category.Valid() {
		return invalid("выбери категорию расхода из списка")
	}
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if in.Currency == "" {
		in.Currency = "RUB"
	}
	if !budget.ValidCurrency(in.Currency) {
		return invalid("укажи трёхбуквенный код валюты")
	}
	if in.Date.IsZero() {
		in.Date = domain.Date{Time: budget.DateOnly(now, now.Location())}
	}
	if !budget.ValidDate(in.Date.Time) {
		return invalid("неверная дата чека")
	}
	if in.AccountID != nil && *in.AccountID < 0 {
		return invalid("неверный счёт")
	}
	if in.Total < 0 || in.Total > MaxAmount {
		return invalid("недопустимая сумма чека")
	}
	if len(in.Items) > 60 || len(in.Participants) > 10 {
		return invalid("максимум 60 позиций и 10 участников")
	}
	if len(in.Participants) == 0 {
		in.Participants = []string{"Я"}
	}
	if err := normalizeParticipants(in.Participants); err != nil {
		return err
	}
	seenIDs := map[string]bool{}
	for i, item := range in.Items {
		item, err := normalizeItem(item, seenIDs)
		if err != nil {
			return err
		}
		seenIDs[item.ID] = true
		in.Items[i] = item
	}
	if err := validateAllocations(in.Allocations, seenIDs, len(in.Participants)); err != nil {
		return err
	}
	for _, charge := range []*domain.ReceiptCharge{&in.Service, &in.Tip} {
		if err := normalizeCharge(charge); err != nil {
			return err
		}
	}
	if in.Discount.Amount < 0 || in.Discount.Amount > MaxAmount {
		return invalid("недопустимая скидка")
	}
	switch in.Discount.Method {
	case "", domain.ChargeEqual, domain.ChargeProportional:
	default:
		return invalid("неверный способ распределения скидки")
	}
	if err := validateShares(in.Shares, len(in.Participants)); err != nil {
		return err
	}
	encoded, err := json.Marshal(in)
	if err != nil {
		return invalid("не удалось проверить данные чека")
	}
	if len(encoded) > 48<<10 {
		return invalid("слишком большой чек: сократи длинные названия позиций")
	}
	return nil
}

func normalizeParticipants(participants []string) error {
	seenNames := map[string]bool{}
	for i, name := range participants {
		name = strings.Join(strings.Fields(name), " ")
		if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 || strings.ContainsRune(name, 0) {
			return invalid("укажи имя каждого участника до 64 символов")
		}
		key := strings.ToLower(name)
		if seenNames[key] {
			return invalid("имена участников должны отличаться")
		}
		seenNames[key] = true
		participants[i] = name
	}
	return nil
}

func normalizeItem(item domain.ReceiptItem, seenIDs map[string]bool) (domain.ReceiptItem, error) {
	item.ID = strings.TrimSpace(item.ID)
	item.Name = strings.Join(strings.Fields(item.Name), " ")
	item.OriginalName = strings.Join(strings.Fields(item.OriginalName), " ")
	if !utf8.ValidString(item.OriginalName) || utf8.RuneCountInString(item.OriginalName) > 120 || strings.ContainsRune(item.OriginalName, 0) {
		return item, invalid("проверь оригинальное название позиции: максимум 120 символов")
	}
	if item.OriginalName == item.Name {
		item.OriginalName = ""
	}
	if item.Quantity < 0 || item.Quantity > 999 {
		return item, invalid("количество в позиции — от 1 до 999")
	}
	if item.Quantity == 1 {
		item.Quantity = 0
	}
	if item.ID == "" || len(item.ID) > 64 || !utf8.ValidString(item.ID) || strings.ContainsRune(item.ID, 0) || seenIDs[item.ID] || item.Amount < 0 || item.Amount > MaxAmount || !utf8.ValidString(item.Name) || utf8.RuneCountInString(item.Name) > 120 || strings.ContainsRune(item.Name, 0) {
		return item, invalid("проверь название, сумму и уникальный код позиции")
	}
	return item, nil
}

func validateAllocations(allocations map[string][]int, seenIDs map[string]bool, participants int) error {
	if len(allocations) > 60 {
		return invalid("слишком много распределений")
	}
	for id, owners := range allocations {
		if !seenIDs[id] {
			return invalid("распределение ссылается на отсутствующую позицию")
		}
		seen := map[int]bool{}
		for _, owner := range owners {
			if owner < 0 || owner >= participants || seen[owner] {
				return invalid("неверные участники у позиции")
			}
			seen[owner] = true
		}
	}
	return nil
}

func normalizeCharge(charge *domain.ReceiptCharge) error {
	if charge.Method == "" {
		charge.Method = domain.ChargeProportional
	}
	if charge.Amount < 0 || charge.Amount > MaxAmount {
		return invalid("недопустимый сбор")
	}
	switch charge.Method {
	case domain.ChargeProportional, domain.ChargeEqual, domain.ChargePayer, domain.ChargeCustom:
	default:
		return invalid("неверный способ распределения сбора")
	}
	if len(charge.Custom) > 10 {
		return invalid("слишком много долей сбора")
	}
	for _, amount := range charge.Custom {
		if amount < 0 || amount > MaxAmount {
			return invalid("недопустимая доля сбора")
		}
	}
	return nil
}

func validateShares(shares []domain.Money, participants int) error {
	if shares == nil {
		return nil
	}
	if len(shares) != participants {
		return invalid("укажи итоговую сумму каждому участнику")
	}
	for _, amount := range shares {
		if amount < 0 || amount > MaxAmount {
			return invalid("недопустимая доля")
		}
	}
	return nil
}
func invalid(message string) error { return fmt.Errorf("%w: %s", domain.ErrValidation, message) }

func (s *Service) UpdateOwnerMessage(ctx context.Context, id string, owner int64, render func(context.Context, int) (int, error)) error {
	if repo, ok := s.repo.(interface {
		UpdateReceiptOwnerMessage(context.Context, string, int64, func(context.Context, int) (int, error)) error
	}); ok {
		return repo.UpdateReceiptOwnerMessage(ctx, id, owner, render)
	}
	_, err := render(ctx, 0)
	return err
}

func (s *Service) WithOwnerUpdated(update func(context.Context, int64, string)) *Service {
	s.ownerUpdated = update
	return s
}

func (s *Service) NotifyOwnerUpdated(ctx context.Context, owner int64, id string) {
	if s.ownerUpdated != nil {
		s.ownerUpdated(ctx, owner, id)
	}
}
