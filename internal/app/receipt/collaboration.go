package receipt

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type collaborationRepository interface {
	ListCollaborationReceipts(context.Context, int64, time.Time, int) ([]domain.ReceiptDraft, error)
	GetCollaborationReceipt(context.Context, string, int64) (domain.ReceiptDraft, error)
	SaveCollaborationReceipt(context.Context, domain.ReceiptDraft, int64, time.Time) (domain.ReceiptDraft, error)
	ReceiptByContactRequest(context.Context, int64, int32) (domain.ReceiptDraft, error)
	SetReceiptDebtUndelivered(ctx context.Context, receiptID string, owner int64, slot int, participant, until int64) error
}

type collaborationExpenseRepository interface {
	GetExpense(context.Context, int64, *int64) (domain.Expense, error)
	SetReceiptMemberExpense(ctx context.Context, receiptID string, slot int, userID, expenseID int64) error
	CreateExpense(context.Context, domain.CreateExpense) (domain.Expense, error)
	ListExpenses(context.Context, domain.ExpenseFilter) (domain.ExpenseList, error)
	UpdateExpense(context.Context, int64, *int64, domain.UpdateExpense) (domain.Expense, error)
	DeleteExpense(context.Context, int64, *int64) (domain.Expense, error)
}

func (s *Service) collaborationRepo() (collaborationRepository, error) {
	r, ok := s.repo.(collaborationRepository)
	if !ok {
		return nil, invalid("совместные чеки недоступны")
	}
	return r, nil
}
func validCollaborationMode(mode string) bool {
	switch mode {
	case domain.ReceiptModeEqual, domain.ReceiptModeItems, domain.ReceiptModeAmounts, domain.ReceiptModeManual:
		return true
	default:
		return false
	}
}

func (s *Service) ChangeCollaborationMode(ctx context.Context, id string, owner, revision int64, mode string, in domain.ReceiptInput) (domain.ReceiptCollaborationView, error) {
	d, err := s.ownerCollaboration(ctx, id, owner, revision, domain.ReceiptStateSetup)
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	if !validCollaborationMode(mode) {
		return domain.ReceiptCollaborationView{}, invalid("выбери способ разделения")
	}
	if mode == d.Collaboration.Mode {
		return s.collaborationView(d, owner)
	}
	in.Participants = memberNames(d.Collaboration)
	resetReceiptDistribution(&in)
	in.NeedsReview = true
	now := s.now()
	if err := normalize(&in, now.In(s.location)); err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	d.Input = in
	d.Collaboration.Mode = mode
	d.Collaboration.Generation = d.Revision + 1
	if mode != domain.ReceiptModeManual {
		d.ExpiresAt = now.Add(7 * 24 * time.Hour)
	}
	return s.saveCollaboration(ctx, d, revision, owner)
}

func resetReceiptDistribution(in *domain.ReceiptInput) {
	in.Allocations = map[string][]int{}
	in.Shares = nil
	for _, charge := range []*domain.ReceiptCharge{&in.Service, &in.Tip} {
		if charge.Method == domain.ChargeCustom {
			charge.Method = domain.ChargeEqual
		}
		charge.Custom = nil
	}
}

func (s *Service) StartCollaboration(ctx context.Context, id string, owner, revision int64, mode string) (domain.ReceiptCollaborationView, error) {
	d, err := s.Get(ctx, id, owner)
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	if d.Revision != revision || d.Status != domain.ReceiptStatusDraft {
		return domain.ReceiptCollaborationView{}, domain.ErrReceiptStale
	}
	if d.Collaboration != nil {
		return domain.ReceiptCollaborationView{}, invalid("совместный чек уже открыт")
	}
	if !validCollaborationMode(mode) {
		return domain.ReceiptCollaborationView{}, invalid("выбери способ разделения")
	}
	var entropy [4]byte
	if _, err = rand.Read(entropy[:]); err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	requestID := -int32(binary.BigEndian.Uint32(entropy[:]) & 0x7fffffff)
	if requestID == 0 {
		requestID = -1
	}
	ownerName := "Плательщик"
	if names, ok := s.repo.(interface {
		ReceiptUserName(context.Context, int64) (string, error)
	}); ok {
		name, err := names.ReceiptUserName(ctx, owner)
		if err != nil {
			return domain.ReceiptCollaborationView{}, err
		}
		name = strings.Join(strings.Fields(name), " ")
		if name != "" {
			runes := []rune(name)
			if len(runes) > 128 {
				runes = runes[:128]
			}
			ownerName = string(runes)
		}
	}
	d.Collaboration = &domain.ReceiptCollaboration{Generation: d.Revision + 1, OwnerName: ownerName, Mode: mode, State: domain.ReceiptStateSetup, RequestID: requestID, Members: []domain.ReceiptMember{{UserID: owner, Name: "Я", Version: 1, ItemIDs: []string{}}}}
	if mode != domain.ReceiptModeManual {
		d.Input.Participants = []string{"Я"}
		resetReceiptDistribution(&d.Input)
		d.ExpiresAt = s.now().Add(7 * 24 * time.Hour)
	}
	return s.saveCollaboration(ctx, d, revision, owner)
}
func (s *Service) AddCollaborationParticipant(ctx context.Context, id string, owner, revision, userID int64, name string) (domain.ReceiptCollaborationView, error) {
	return s.AddCollaborationContact(ctx, id, owner, revision, userID, name, "")
}

func (s *Service) AddCollaborationContact(ctx context.Context, id string, owner, revision, userID int64, name, username string) (domain.ReceiptCollaborationView, error) {
	return s.AddCollaborationContacts(ctx, id, owner, revision, []Contact{{UserID: userID, Name: name, Username: username}})
}

type Contact struct {
	UserID   int64
	Name     string
	Username string
}

func (s *Service) AddCollaborationContacts(ctx context.Context, id string, owner, revision int64, contacts []Contact) (domain.ReceiptCollaborationView, error) {
	d, err := s.ownerCollaboration(ctx, id, owner, revision, domain.ReceiptStateSetup)
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	before := len(d.Collaboration.Members)
	var contactErr error
	for _, contact := range contacts {
		if contactErr = appendCollaborationContact(&d, contact); contactErr != nil {
			break
		}
	}
	if len(d.Collaboration.Members) == before {
		if contactErr != nil {
			return domain.ReceiptCollaborationView{}, contactErr
		}
		return s.collaborationView(d, owner)
	}
	if err = normalize(&d.Input, s.now().In(s.location)); err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	view, err := s.saveCollaboration(ctx, d, revision, owner)
	if err != nil {
		return view, err
	}
	return view, contactErr
}

func (s *Service) RemoveCollaborationContact(ctx context.Context, id string, owner, revision int64, slot int) (domain.ReceiptCollaborationView, error) {
	d, err := s.ownerCollaboration(ctx, id, owner, revision, domain.ReceiptStateSetup)
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	if slot <= 0 || slot >= len(d.Collaboration.Members) {
		return domain.ReceiptCollaborationView{}, invalid("выбери участника чека")
	}
	name := d.Collaboration.Members[slot].Name
	d.Collaboration.Members = slices.Delete(d.Collaboration.Members, slot, slot+1)
	in := &d.Input
	if d.Collaboration.Mode == domain.ReceiptModeManual {
		index := slices.Index(in.Participants, name)
		if index <= 0 {
			return domain.ReceiptCollaborationView{}, invalid("выбери участника чека")
		}
		in.Participants = slices.Delete(in.Participants, index, index+1)
		if index < len(in.Shares) {
			in.Shares = slices.Delete(in.Shares, index, index+1)
		}
		for _, charge := range []*domain.ReceiptCharge{&in.Service, &in.Tip} {
			if index < len(charge.Custom) {
				charge.Custom = slices.Delete(charge.Custom, index, index+1)
			}
		}
		for itemID, owners := range in.Allocations {
			owners = slices.DeleteFunc(owners, func(owner int) bool { return owner == index })
			for i, owner := range owners {
				if owner > index {
					owners[i]--
				}
			}
			in.Allocations[itemID] = owners
		}
		in.NeedsReview = true
	} else {
		in.Participants = memberNames(d.Collaboration)
	}
	return s.saveCollaboration(ctx, d, revision, owner)
}

func appendCollaborationContact(d *domain.ReceiptDraft, contact Contact) error {
	if contact.UserID <= 0 || contact.UserID == d.UserID {
		return invalid("выбери другого участника")
	}
	for _, member := range d.Collaboration.Members {
		if member.UserID == contact.UserID {
			return nil
		}
	}
	name := strings.Join(strings.Fields(contact.Name), " ")
	if name == "" {
		if d.Collaboration.Mode == domain.ReceiptModeManual {
			return invalid("не удалось получить имя участника, впиши его в редакторе")
		}
		name = fmt.Sprintf("Участник %d", len(d.Input.Participants)+1)
	}
	if runes := []rune(name); len(runes) > 56 {
		name = string(runes[:56])
	}
	if d.Collaboration.Mode == domain.ReceiptModeManual {
		for i := 1; i < len(d.Input.Participants); i++ {
			existing := d.Input.Participants[i]
			if strings.EqualFold(existing, name) && !slices.ContainsFunc(d.Collaboration.Members, func(member domain.ReceiptMember) bool { return member.Name == existing }) {
				d.Collaboration.Members = append(d.Collaboration.Members, domain.ReceiptMember{UserID: contact.UserID, Name: existing, Username: contact.Username, Version: 1, ItemIDs: []string{}})
				return nil
			}
		}
	}
	if len(d.Input.Participants) >= 10 {
		return invalid("максимум 10 участников вместе с тобой")
	}
	base := name
	for suffix := 2; slices.ContainsFunc(d.Input.Participants, func(existing string) bool { return strings.EqualFold(existing, name) }); suffix++ {
		name = fmt.Sprintf("%s (%d)", base, suffix)
	}
	d.Collaboration.Members = append(d.Collaboration.Members, domain.ReceiptMember{UserID: contact.UserID, Name: name, Username: contact.Username, Version: 1, ItemIDs: []string{}})
	d.Input.Participants = append(d.Input.Participants, name)
	if d.Collaboration.Mode == domain.ReceiptModeManual {
		if len(d.Input.Shares) > 0 {
			d.Input.Shares = append(d.Input.Shares, 0)
		}
		for _, charge := range []*domain.ReceiptCharge{&d.Input.Service, &d.Input.Tip} {
			if charge.Method == domain.ChargeCustom && len(charge.Custom) == len(d.Input.Participants)-1 {
				charge.Custom = append(charge.Custom, 0)
			}
		}
	}
	return nil
}
func (s *Service) PublishCollaboration(ctx context.Context, id string, owner, revision int64) (domain.ReceiptCollaborationView, error) {
	var view domain.ReceiptCollaborationView
	err := s.atomic(ctx, func(ctx context.Context) error {
		var err error
		view, err = s.publishCollaboration(ctx, id, owner, revision)
		return err
	})
	return view, err
}

func (s *Service) publishCollaboration(ctx context.Context, id string, owner, revision int64) (domain.ReceiptCollaborationView, error) {
	d, err := s.ownerCollaboration(ctx, id, owner, revision, domain.ReceiptStateSetup)
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	if d.Collaboration.Mode == domain.ReceiptModeManual {
		return domain.ReceiptCollaborationView{}, domain.ErrReceiptStale
	}
	if len(d.Collaboration.Members) < 2 {
		return domain.ReceiptCollaborationView{}, invalid("добавь хотя бы одного участника")
	}
	if err = validatePublishedInput(d.Input, d.Collaboration.Mode == domain.ReceiptModeItems); err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	d.Input.NeedsReview = false
	d.Input.Participants = memberNames(d.Collaboration)
	d.Input.Allocations = map[string][]int{}
	d.Input.Shares = nil
	d.Collaboration.State = domain.ReceiptStateCollecting
	publishedAt := s.now()
	d.Collaboration.PublishedAt = &publishedAt
	if d.Collaboration.Mode == domain.ReceiptModeEqual {
		d.Collaboration.Members[0].Submitted = true
	}
	view, err := s.saveCollaboration(ctx, d, revision, owner)
	return view, err
}
func validatePublishedInput(in domain.ReceiptInput, requireItems bool) error {
	if in.Total <= 0 {
		return invalid("укажи итог чека")
	}
	positionsOptional := !requireItems && (len(in.Items) == 0 || !in.NeedsReview)
	in.NeedsReview = false
	in.Participants = []string{"Я"}
	in.Items = slices.Clone(in.Items)
	in.Allocations = map[string][]int{}
	in.Shares = nil
	for _, item := range in.Items {
		in.Allocations[item.ID] = []int{0}
	}
	for _, charge := range []*domain.ReceiptCharge{&in.Service, &in.Tip} {
		if charge.Method == domain.ChargeCustom {
			return invalid("до приглашения участников выбери сервис и чаевые поровну, пропорционально или за свой счёт")
		}
	}
	if positionsOptional {
		in.Shares = []domain.Money{collaborationTotal(in)}
	}
	_, err := Calculate(in)
	return err
}
func (s *Service) Collaboration(ctx context.Context, id string, viewer int64) (domain.ReceiptCollaborationView, error) {
	d, err := s.collaborationDraft(ctx, id, viewer)
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	if d.Collaboration.State == domain.ReceiptStateSetup && viewer != d.UserID {
		return domain.ReceiptCollaborationView{}, domain.ErrReceiptNotFound
	}
	if s.debts != nil && d.Status == domain.ReceiptStatusDraft && d.Collaboration.State == domain.ReceiptStateReview {
		err := s.atomic(ctx, func(ctx context.Context) error {
			if _, err := s.completeCollaboration(ctx, id, d.UserID); err != nil {
				return err
			}
			var err error
			d, err = s.collaborationDraft(ctx, id, viewer)
			return err
		})
		if err != nil {
			return domain.ReceiptCollaborationView{}, err
		}
	}
	return s.collaborationViewForViewer(ctx, d, viewer)
}
func (s *Service) SubmitCollaboration(ctx context.Context, id string, viewer, version int64, itemIDs []string, amount *domain.Money) (domain.ReceiptCollaborationView, error) {
	return s.submitCollaborationAtRevision(ctx, id, viewer, version, nil, itemIDs, amount)
}

func (s *Service) SubmitPreviewedCollaboration(ctx context.Context, id string, viewer, version, revision int64, itemIDs []string) (domain.ReceiptCollaborationView, error) {
	return s.submitCollaborationAtRevision(ctx, id, viewer, version, &revision, itemIDs, nil)
}

func (s *Service) PreviewCollaborationShare(ctx context.Context, id string, viewer, version int64, itemIDs []string) (domain.ReceiptSharePreview, error) {
	d, err := s.collaborationDraft(ctx, id, viewer)
	if err != nil {
		return domain.ReceiptSharePreview{}, err
	}
	slot := memberSlot(d.Collaboration, viewer)
	if d.Status != domain.ReceiptStatusDraft || d.Collaboration.State != domain.ReceiptStateCollecting || d.Collaboration.Mode != domain.ReceiptModeItems || slot <= 0 || d.Collaboration.Members[slot].Version != version {
		return domain.ReceiptSharePreview{}, domain.ErrReceiptStale
	}
	ids, err := collaborationItemIDs(d.Input.Items, itemIDs)
	if err != nil {
		return domain.ReceiptSharePreview{}, err
	}
	member := &d.Collaboration.Members[slot]
	member.ItemIDs, member.Submitted = ids, true
	preview, err := previewGuestShares(d, false)
	if err != nil {
		return domain.ReceiptSharePreview{}, err
	}
	return domain.ReceiptSharePreview{Amount: preview.Shares[slot].Amount, Revision: d.Revision}, nil
}

func (s *Service) submitCollaborationAtRevision(ctx context.Context, id string, viewer, version int64, revision *int64, itemIDs []string, amount *domain.Money) (domain.ReceiptCollaborationView, error) {
	for attempt := 0; attempt < 10; attempt++ {
		var view domain.ReceiptCollaborationView
		var answer domain.ReceiptAnswer
		err := s.atomic(ctx, func(ctx context.Context) error {
			var err error
			view, answer, err = s.submitCollaboration(ctx, id, viewer, version, revision, itemIDs, amount)
			return err
		})
		if revision == nil && errors.Is(err, domain.ErrReceiptStale) {
			continue
		}
		if err != nil {
			return domain.ReceiptCollaborationView{}, err
		}
		if answer.ReceiptID != "" {
			if s.debts != nil {
				answer = s.complete(ctx, answer)
				if answer.Result != nil {
					view, err = s.Collaboration(ctx, id, viewer)
				}
			}
			if s.answered != nil {
				s.answered(ctx, answer)
			}
		}
		return view, err
	}
	return domain.ReceiptCollaborationView{}, domain.ErrReceiptStale
}

func collaborationItemIDs(items []domain.ReceiptItem, itemIDs []string) ([]string, error) {
	ids := append([]string{}, itemIDs...)
	slices.Sort(ids)
	if len(ids) > 60 || len(slices.Compact(append([]string{}, ids...))) != len(ids) {
		return nil, invalid("проверь выбранные позиции")
	}
	for _, itemID := range ids {
		if !slices.ContainsFunc(items, func(item domain.ReceiptItem) bool { return item.ID == itemID }) {
			return nil, invalid("позиция отсутствует в чеке")
		}
	}
	return ids, nil
}

func (s *Service) submitCollaboration(ctx context.Context, id string, viewer, version int64, revision *int64, itemIDs []string, amount *domain.Money) (domain.ReceiptCollaborationView, domain.ReceiptAnswer, error) {
	d, err := s.collaborationDraft(ctx, id, viewer)
	if err != nil {
		return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, err
	}
	if d.Status == domain.ReceiptStatusDraft && !s.now().Before(d.ExpiresAt) {
		return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, domain.ErrReceiptExpired
	}
	slot := memberSlot(d.Collaboration, viewer)
	if slot < 0 {
		return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, domain.ErrReceiptNotFound
	}
	if revision != nil && (d.Collaboration.Mode != domain.ReceiptModeItems || slot == 0) {
		return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, domain.ErrReceiptStale
	}
	member := &d.Collaboration.Members[slot]
	ids, err := collaborationItemIDs(d.Input.Items, itemIDs)
	if err != nil {
		return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, err
	}
	if revision != nil && member.Submitted && version == member.Version-1 && slices.Equal(member.ItemIDs, ids) {
		view, err := s.collaborationViewForViewer(ctx, d, viewer)
		return view, domain.ReceiptAnswer{}, err
	}
	if d.Collaboration.State != domain.ReceiptStateCollecting || d.Status != domain.ReceiptStatusDraft || revision != nil && *revision != d.Revision {
		return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, domain.ErrReceiptStale
	}
	amountText := ""
	var previousAmount domain.Money
	switch d.Collaboration.Mode {
	case domain.ReceiptModeItems:
		if amount != nil {
			return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, invalid("в этом чеке выбери блюда")
		}
	case domain.ReceiptModeAmounts:
		if len(ids) != 0 || amount == nil || *amount < 0 || *amount > MaxAmount {
			return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, invalid("укажи окончательную сумму с сервисом и чаевыми")
		}
		amountText = amount.String()
		if member.Submitted {
			previousAmount, err = domain.ParseMoneyOrZeroJSON([]byte(member.Amount))
			if err != nil {
				return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, fmt.Errorf("прочитать прежнюю долю: %w", err)
			}
		}
	case domain.ReceiptModeEqual:
		view, err := s.collaborationViewForViewer(ctx, d, viewer)
		return view, domain.ReceiptAnswer{}, err
	}
	if member.Submitted && !member.ShareUpdateBlocked && slices.Equal(member.ItemIDs, ids) && (d.Collaboration.Mode != domain.ReceiptModeAmounts || member.Amount == amountText) {
		view, err := s.collaborationViewForViewer(ctx, d, viewer)
		return view, domain.ReceiptAnswer{}, err
	}
	if member.Version != version {
		return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, domain.ErrReceiptStale
	}
	last := !member.Submitted && viewer != d.UserID && guestsSubmitted(d.Collaboration, d.UserID, slot)
	member.ItemIDs, member.Amount, member.Submitted = ids, amountText, true
	member.Version++
	if d.Collaboration.Mode == domain.ReceiptModeAmounts && *amount > previousAmount {
		in, err := guestInput(d, true)
		if err != nil {
			return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, err
		}
		if _, err := Calculate(in); err != nil {
			return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, err
		}
	}
	var changes []domain.ReceiptShareChange
	if s.debts != nil {
		changes, err = s.syncShareDebts(ctx, &d, slot)
		if err != nil {
			return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, err
		}
	}
	view, err := s.saveCollaboration(ctx, d, d.Revision, viewer)
	if err != nil {
		return view, domain.ReceiptAnswer{}, err
	}
	if s.shareChanged != nil && len(changes) != 0 {
		if err := domain.AfterCommit(ctx, func() error {
			for _, change := range changes {
				s.shareChanged(ctx, change)
			}
			return nil
		}); err != nil {
			return domain.ReceiptCollaborationView{}, domain.ReceiptAnswer{}, err
		}
	}
	if !last {
		return view, domain.ReceiptAnswer{}, nil
	}
	return view, domain.ReceiptAnswer{Owner: d.UserID, ReceiptID: d.ID, Name: member.Name, Currency: d.Input.Currency}, nil
}

func (s *Service) RespondEqualCollaboration(ctx context.Context, id string, viewer, version int64, accept bool) (domain.ReceiptCollaborationView, error) {
	for attempt := 0; attempt < 10; attempt++ {
		var view domain.ReceiptCollaborationView
		var answer domain.ReceiptAnswer
		notify := false
		err := s.atomic(ctx, func(ctx context.Context) error {
			d, err := s.collaborationDraft(ctx, id, viewer)
			if err != nil {
				return err
			}
			if d.Status != domain.ReceiptStatusDraft || d.Collaboration.State != domain.ReceiptStateCollecting || d.Collaboration.Mode != domain.ReceiptModeEqual {
				return domain.ErrReceiptStale
			}
			slot := memberSlot(d.Collaboration, viewer)
			if slot <= 0 {
				return domain.ErrReceiptNotFound
			}
			member := &d.Collaboration.Members[slot]
			if member.Submitted || member.Version != version {
				return domain.ErrReceiptStale
			}
			last := guestsSubmitted(d.Collaboration, d.UserID, slot)
			member.Submitted = true
			member.Rejected = !accept
			member.Version++
			if accept {
				shares := equalShares(domain.ReceiptInput{Total: payableTotal(d.Input), Participants: memberNames(d.Collaboration)})
				member.Amount = shares[slot].String()
			} else {
				member.Amount = "0"
			}
			if s.debts != nil {
				if _, err := s.syncShareDebts(ctx, &d, slot); err != nil {
					return err
				}
			}
			view, err = s.saveCollaboration(ctx, d, d.Revision, viewer)
			if err != nil {
				return err
			}
			if last && s.debts != nil {
				answer = s.complete(ctx, domain.ReceiptAnswer{Owner: d.UserID, ReceiptID: d.ID, Name: d.Collaboration.Members[slot].Name, Currency: d.Input.Currency})
				if answer.Result != nil {
					view, err = s.Collaboration(ctx, id, viewer)
					if err != nil {
						return err
					}
				}
				notify = true
			}
			return nil
		})
		if errors.Is(err, domain.ErrReceiptStale) {
			continue
		}
		if err != nil {
			return domain.ReceiptCollaborationView{}, err
		}
		if notify && s.answered != nil {
			s.answered(ctx, answer)
		}
		return view, nil
	}
	return domain.ReceiptCollaborationView{}, domain.ErrReceiptStale
}
func (s *Service) FinishCollaboration(ctx context.Context, id string, owner, revision int64) (domain.ReceiptCollaborationView, error) {
	return s.finishCollaboration(ctx, id, owner, revision, false)
}

func (s *Service) PreviewFinishWithoutPending(ctx context.Context, id string, owner, revision int64) (domain.ReceiptShare, error) {
	d, err := s.ownerCollaboration(ctx, id, owner, revision, domain.ReceiptStateCollecting)
	if err != nil {
		return domain.ReceiptShare{}, err
	}
	if guestsSubmitted(d.Collaboration, owner, -1) {
		return domain.ReceiptShare{}, domain.ErrReceiptStale
	}
	_, preview, err := finalGuestInput(d)
	if err != nil {
		return domain.ReceiptShare{}, err
	}
	return preview.Shares[0], nil
}

func (s *Service) FinishWithoutPending(ctx context.Context, id string, owner, revision int64) (domain.ReceiptCollaborationView, error) {
	return s.finishCollaboration(ctx, id, owner, revision, true)
}

func (s *Service) finishCollaboration(ctx context.Context, id string, owner, revision int64, withoutPending bool) (domain.ReceiptCollaborationView, error) {
	var view domain.ReceiptCollaborationView
	err := s.atomic(ctx, func(ctx context.Context) error {
		d, err := s.Get(ctx, id, owner)
		if err != nil {
			return err
		}
		if d.Collaboration == nil {
			return domain.ErrReceiptNotFound
		}
		if d.Status == domain.ReceiptStatusCommitted {
			view, err = s.collaborationView(d, owner)
			return err
		}
		if d.Revision != revision || d.Collaboration.State != domain.ReceiptStateCollecting && d.Collaboration.State != domain.ReceiptStateReview {
			return domain.ErrReceiptStale
		}
		if !withoutPending && d.Collaboration.State == domain.ReceiptStateCollecting && !guestsSubmitted(d.Collaboration, owner, -1) {
			view, err = s.collaborationView(d, owner)
			return err
		}
		if _, err := s.commitCollaboration(ctx, d); err != nil {
			return err
		}
		d, err = s.Get(ctx, id, owner)
		if err != nil {
			return err
		}
		view, err = s.collaborationView(d, owner)
		return err
	})
	return view, err
}
func (s *Service) CancelCollaboration(ctx context.Context, id string, owner, revision int64) (domain.ReceiptCollaborationView, error) {
	r, err := s.collaborationRepo()
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	var d domain.ReceiptDraft
	err = s.atomic(ctx, func(ctx context.Context) error {
		current, err := s.Get(ctx, id, owner)
		if err != nil {
			return err
		}
		if current.Revision != revision || current.Status != domain.ReceiptStatusDraft || current.Collaboration == nil {
			return domain.ErrReceiptStale
		}
		for _, member := range current.Collaboration.Members {
			if member.UserID == 0 {
				if member.DebtID > 0 {
					return invalid("сбор нельзя отменить: по доле есть подтверждённый долг удалённого аккаунта")
				}
				continue
			}
			if s.debts == nil || member.UserID == owner || !member.Submitted && member.DebtID == 0 && member.ExpenseID == 0 {
				continue
			}
			if _, err := s.syncReceiptShare(ctx, current, member, domain.ReceiptShare{}, current.Input.AccountID); errors.Is(err, domain.ErrReceiptShareLocked) {
				return invalid("сбор нельзя отменить: по доле участника уже есть возврат или зачёт")
			} else if err != nil {
				return err
			}
		}
		current.Collaboration = nil
		current.Input.NeedsReview = true
		now := s.now()
		if !now.Before(current.ExpiresAt) {
			current.ExpiresAt = now.Add(draftTTL)
		}
		d, err = r.SaveCollaborationReceipt(ctx, current, revision, now)
		return err
	})
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	return domain.ReceiptCollaborationView{ReceiptID: d.ID, Revision: d.Revision, Owner: true, OwnerID: owner, State: domain.ReceiptStateCancelled, Input: d.Input, ExpiresAt: d.ExpiresAt}, nil
}
func (s *Service) Recipients(ctx context.Context, id string, owner int64) ([]domain.ReceiptRecipient, error) {
	d, err := s.Get(ctx, id, owner)
	if err != nil {
		return nil, err
	}
	if d.Collaboration == nil {
		return nil, domain.ErrReceiptNotFound
	}
	out := []domain.ReceiptRecipient{}
	for i, m := range d.Collaboration.Members {
		if m.UserID > 0 && m.UserID != owner {
			out = append(out, domain.ReceiptRecipient{UserID: m.UserID, Name: m.Name, Username: m.Username, Slot: i, Notified: m.Notified, UndeliveredUntil: m.UndeliveredUntil})
		}
	}
	return out, nil
}

func (s *Service) RecordUndeliveredDebtInvite(ctx context.Context, id string, owner, participant int64, until time.Time) error {
	d, err := s.Get(ctx, id, owner)
	if err != nil {
		return err
	}
	if d.Status != domain.ReceiptStatusCommitted || d.Collaboration == nil || d.Collaboration.Mode != domain.ReceiptModeManual || participant <= 0 || participant == owner || until.IsZero() {
		return domain.ErrReceiptNotFound
	}
	slot := memberSlot(d.Collaboration, participant)
	if slot <= 0 {
		return domain.ErrReceiptNotFound
	}
	r, err := s.collaborationRepo()
	if err != nil {
		return err
	}
	return r.SetReceiptDebtUndelivered(ctx, id, owner, slot, participant, until.UnixMicro())
}
func (s *Service) ContactRequest(ctx context.Context, id string, owner int64) (int32, error) {
	d, err := s.Get(ctx, id, owner)
	if err != nil {
		return 0, err
	}
	if d.Status != domain.ReceiptStatusDraft || d.Collaboration == nil || d.Collaboration.State != domain.ReceiptStateSetup {
		return 0, domain.ErrReceiptStale
	}
	return d.Collaboration.RequestID, nil
}

func (s *Service) ContactSlots(ctx context.Context, id string, owner int64) (map[int64]int, error) {
	d, err := s.Get(ctx, id, owner)
	if err != nil {
		return nil, err
	}
	if d.Status != domain.ReceiptStatusDraft || d.Collaboration != nil && d.Collaboration.State != domain.ReceiptStateSetup {
		return nil, domain.ErrReceiptStale
	}
	slots := map[int64]int{}
	if d.Collaboration == nil {
		return slots, nil
	}
	for i, member := range d.Collaboration.Members {
		if member.UserID > 0 && member.UserID != owner {
			slots[member.UserID] = i
		}
	}
	return slots, nil
}

func (s *Service) ManualDelivery(ctx context.Context, view *domain.ReceiptCollaborationView) error {
	if !view.Owner || view.Mode != domain.ReceiptModeManual || view.State != domain.ReceiptStateCommitted || s.debts == nil {
		return nil
	}
	draft, err := s.Get(ctx, view.ReceiptID, view.OwnerID)
	if err != nil {
		return err
	}
	for i, member := range draft.Collaboration.Members {
		if i == 0 || i >= len(view.Participants) || view.Participants[i].Name != member.Name {
			continue
		}
		for _, saved := range draft.Result.Debts {
			if saved.Counterparty != member.Name {
				continue
			}
			person := &view.Participants[i]
			current, err := s.debts.Get(ctx, saved.ID, view.OwnerID)
			if errors.Is(err, domain.ErrDebtNotFound) {
				person.Status = domain.ReceiptParticipantRemoved
				break
			}
			if err != nil {
				return fmt.Errorf("статус запроса по долгу чека: %w", err)
			}
			switch current.Status {
			case domain.DebtConfirmed:
				person.Status = domain.ReceiptParticipantSubmitted
			case domain.DebtDeclined:
				person.Status = domain.ReceiptParticipantDeclined
			case domain.DebtPending:
				person.InvitationDelivery = domain.ReceiptInvitationSent
				if current.InviteUntil != nil && current.InviteUntil.UnixMicro() == member.UndeliveredUntil {
					person.InvitationDelivery = domain.ReceiptInvitationFailed
				}
			}
			break
		}
	}
	return nil
}
func (s *Service) ResolveContactRequest(ctx context.Context, owner int64, requestID int32) (domain.ReceiptCollaborationView, error) {
	if owner <= 0 || requestID >= 0 {
		return domain.ReceiptCollaborationView{}, domain.ErrReceiptNotFound
	}
	r, err := s.collaborationRepo()
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	d, err := r.ReceiptByContactRequest(ctx, owner, requestID)
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	return s.Collaboration(ctx, d.ID, owner)
}
func (s *Service) collaborationDraft(ctx context.Context, id string, viewer int64) (domain.ReceiptDraft, error) {
	if !ValidID(id) || viewer <= 0 {
		return domain.ReceiptDraft{}, domain.ErrReceiptNotFound
	}
	r, err := s.collaborationRepo()
	if err != nil {
		return domain.ReceiptDraft{}, err
	}
	d, err := r.GetCollaborationReceipt(ctx, id, viewer)
	if err != nil {
		return d, err
	}
	if d.Collaboration == nil {
		return domain.ReceiptDraft{}, domain.ErrReceiptNotFound
	}
	if err := checkCollectionGeneration(ctx, d); err != nil {
		return domain.ReceiptDraft{}, err
	}
	canResolve := viewer == d.UserID && d.HasUnfinishedCollection()
	if d.Status != domain.ReceiptStatusCommitted && !s.now().Before(d.ExpiresAt) && !canResolve {
		return domain.ReceiptDraft{}, domain.ErrReceiptExpired
	}
	if err := s.refreshDeletedAmounts(ctx, &d); err != nil {
		return domain.ReceiptDraft{}, err
	}
	return d, nil
}

func (s *Service) refreshDeletedAmounts(ctx context.Context, d *domain.ReceiptDraft) error {
	if s.debts == nil || d.Status != domain.ReceiptStatusDraft || d.Collaboration == nil ||
		d.Collaboration.Mode != domain.ReceiptModeAmounts || d.Collaboration.State != domain.ReceiptStateCollecting {
		return nil
	}
	for i := range d.Collaboration.Members {
		member := &d.Collaboration.Members[i]
		if member.UserID != 0 || member.DebtID == 0 {
			continue
		}
		debt, err := s.debts.Get(ctx, member.DebtID, d.UserID)
		if errors.Is(err, domain.ErrDebtNotFound) {
			member.DebtID, member.Amount, member.Rejected = 0, "0.00", true
			continue
		}
		if err != nil {
			return fmt.Errorf("проверить обезличенный долг по чеку: %w", err)
		}
		member.Amount = debt.Amount.String()
	}
	return nil
}
func (s *Service) ownerCollaboration(ctx context.Context, id string, owner, revision int64, state string) (domain.ReceiptDraft, error) {
	d, err := s.Get(ctx, id, owner)
	if err != nil {
		return d, err
	}
	if d.Collaboration == nil {
		return domain.ReceiptDraft{}, domain.ErrReceiptNotFound
	}
	if d.Status != domain.ReceiptStatusDraft || d.Revision != revision || d.Collaboration.State != state {
		return domain.ReceiptDraft{}, domain.ErrReceiptStale
	}
	return d, nil
}
func (s *Service) saveCollaboration(ctx context.Context, d domain.ReceiptDraft, revision, viewer int64) (domain.ReceiptCollaborationView, error) {
	r, err := s.collaborationRepo()
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	encoded, err := json.Marshal(d.Collaboration)
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	if len(encoded) > 24<<10 {
		return domain.ReceiptCollaborationView{}, invalid("слишком большой состав совместного чека")
	}
	d, err = r.SaveCollaborationReceipt(ctx, d, revision, s.now())
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	return s.collaborationViewForViewer(ctx, d, viewer)
}
func (s *Service) collaborationViewForViewer(ctx context.Context, d domain.ReceiptDraft, viewer int64) (domain.ReceiptCollaborationView, error) {
	view, err := s.collaborationView(d, viewer)
	if err != nil || view.Owner || view.SelfSlot < 0 || view.SelfSlot >= len(view.Participants) {
		return view, err
	}
	existing, found, err := s.findMemberExpense(ctx, d, d.Collaboration.Members[view.SelfSlot])
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	if found {
		view.Participants[view.SelfSlot].ExpenseID = existing.ID
	}
	return view, nil
}
func memberSlot(c *domain.ReceiptCollaboration, userID int64) int {
	for i, m := range c.Members {
		if m.UserID == userID {
			return i
		}
	}
	return -1
}
func memberNames(c *domain.ReceiptCollaboration) []string {
	out := []string{}
	for _, m := range c.Members {
		out = append(out, m.Name)
	}
	return out
}
func (s *Service) collaborationView(d domain.ReceiptDraft, viewer int64) (domain.ReceiptCollaborationView, error) {
	c := d.Collaboration
	if c == nil || c.Mode == domain.ReceiptModeManual && viewer != d.UserID {
		return domain.ReceiptCollaborationView{}, domain.ErrReceiptNotFound
	}
	slot := memberSlot(c, viewer)
	if slot < 0 {
		return domain.ReceiptCollaborationView{}, domain.ErrReceiptNotFound
	}
	name := c.OwnerName
	if strings.TrimSpace(name) == "" {
		name = "Плательщик"
	}
	in := d.Input
	in.AccountID = nil
	if viewer != d.UserID {
		in.Category = ""
	}
	in.Participants = append([]string{}, in.Participants...)
	if viewer != d.UserID && len(in.Participants) > 0 {
		in.Participants[0] = name
	}
	view := domain.ReceiptCollaborationView{CallbackVersion: collectionGeneration(c), OwnerID: d.UserID, ReceiptID: d.ID, PayerName: name, Revision: d.Revision, Total: collaborationTotal(in), Mode: c.Mode, State: c.State, Owner: viewer == d.UserID, SelfSlot: slot, SelfVersion: c.Members[slot].Version, ExpiresAt: d.ExpiresAt, Input: in, Participants: []domain.ReceiptParticipantView{}}
	if view.Owner && d.HasUnfinishedCollection() && !s.now().Before(d.ExpiresAt) {
		view.State = domain.ReceiptStateExpired
	}
	if view.Owner && view.State == domain.ReceiptStateSetup && c.Mode != domain.ReceiptModeManual {
		if err := validatePublishedInput(in, c.Mode == domain.ReceiptModeItems); err != nil {
			view.SetupIssue = strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": ")
		}
	}
	var shares []domain.ReceiptShare
	if d.Status == domain.ReceiptStatusCommitted {
		view.State = domain.ReceiptStateCommitted
		preview, err := Calculate(d.Input)
		if err != nil {
			return view, err
		}
		shares = preview.Shares
	} else if c.Mode == domain.ReceiptModeEqual {
		in.Participants = memberNames(c)
		shares = make([]domain.ReceiptShare, len(in.Participants))
		for i, amount := range equalShares(in) {
			shares[i] = domain.ReceiptShare{Name: in.Participants[i], Amount: amount}
		}
	}
	for i, m := range c.Members {
		if view.Owner && i > 0 && !m.Notified && !m.Submitted && (view.State == domain.ReceiptStateSetup || view.State == domain.ReceiptStateCollecting) {
			view.PendingInvites++
		}
		p := domain.ReceiptParticipantView{Slot: i, Name: m.Name, Status: domain.ReceiptParticipantPending, ItemIDs: append([]string{}, m.ItemIDs...), Version: m.Version, Notified: m.Notified, InvitationDelivery: m.InvitationDelivery}
		p.ShareUpdateBlocked = (viewer == d.UserID || viewer == m.UserID) && m.ShareUpdateBlocked
		if i == 0 && viewer != d.UserID {
			p.Name = name
		}
		if m.Submitted {
			p.Status = domain.ReceiptParticipantSubmitted
			if m.Rejected {
				p.Status = domain.ReceiptParticipantDeclined
			}
		}
		if m.Amount != "" {
			amount, err := domain.ParseMoneyOrZeroJSON([]byte(m.Amount))
			if err != nil {
				return view, err
			}
			p.Amount = &amount
		}
		shareSlot := i
		if c.Mode == domain.ReceiptModeManual && i > 0 {
			shareSlot = slices.Index(in.Participants, m.Name)
		}
		if shareSlot >= 0 && shareSlot < len(shares) {
			p.Amount = &shares[shareSlot].Amount
			p.Comment = shares[shareSlot].Comment
		}
		if c.Mode == domain.ReceiptModeEqual && m.Rejected {
			zero := domain.Money(0)
			p.Amount = &zero
		}
		view.Participants = append(view.Participants, p)
	}
	return view, nil
}
func (s *Service) ClaimCollaborationNotification(ctx context.Context, id string, owner int64, slot int) (domain.ReceiptRecipient, bool, error) {
	for attempt := 0; attempt < 10; attempt++ {
		d, err := s.Get(ctx, id, owner)
		if err != nil {
			return domain.ReceiptRecipient{}, false, err
		}
		if !s.now().Before(d.ExpiresAt) || d.Collaboration == nil || d.Collaboration.State != domain.ReceiptStateCollecting || slot <= 0 || slot >= len(d.Collaboration.Members) {
			return domain.ReceiptRecipient{}, false, domain.ErrReceiptStale
		}
		m := &d.Collaboration.Members[slot]
		recipient := domain.ReceiptRecipient{UserID: m.UserID, Name: m.Name, Username: m.Username, Slot: slot}
		if m.Notified || m.Submitted {
			return recipient, false, nil
		}
		m.Notified = true
		_, err = s.saveCollaboration(ctx, d, d.Revision, owner)
		if errors.Is(err, domain.ErrReceiptStale) {
			continue
		}
		return recipient, err == nil, err
	}
	return domain.ReceiptRecipient{}, false, domain.ErrReceiptStale
}

func collaborationTotal(in domain.ReceiptInput) domain.Money {
	total := in.Total
	if !in.Service.Included {
		total += in.Service.Amount
	}
	if !in.Tip.Included {
		total += in.Tip.Amount
	}
	if !in.Discount.Included {
		total -= in.Discount.Amount
	}
	return total
}

func (s *Service) ListCollaborations(ctx context.Context, userID int64) ([]domain.ReceiptCollaborationView, error) {
	if userID <= 0 {
		return nil, domain.ErrUnauthorized
	}
	r, err := s.collaborationRepo()
	if err != nil {
		return nil, err
	}
	drafts, err := r.ListCollaborationReceipts(ctx, userID, s.now(), 20)
	if err != nil {
		return nil, err
	}
	out := []domain.ReceiptCollaborationView{}
	for _, d := range drafts {
		if d.Collaboration == nil {
			if d.UserID == userID {
				out = append(out, domain.ReceiptCollaborationView{ReceiptID: d.ID, Owner: true, OwnerID: userID, Revision: d.Revision,
					State: domain.ReceiptStateSetup, Input: d.Input, Total: collaborationTotal(d.Input), ExpiresAt: d.ExpiresAt, Participants: []domain.ReceiptParticipantView{}})
			}
			continue
		}
		if d.Collaboration.State == domain.ReceiptStateSetup && d.UserID != userID {
			continue
		}
		view, err := s.collaborationView(d, userID)
		if err != nil {
			return nil, err
		}
		out = append(out, view)
	}
	return out, nil
}

type collectionGenerationKey struct{}

func WithCollaborationGeneration(ctx context.Context, generation int64) context.Context {
	return context.WithValue(ctx, collectionGenerationKey{}, generation)
}
func collectionGeneration(c *domain.ReceiptCollaboration) int64 {
	if c.Generation != 0 {
		return c.Generation
	}
	return int64(c.RequestID)
}
func checkCollectionGeneration(ctx context.Context, d domain.ReceiptDraft) error {
	if generation, ok := ctx.Value(collectionGenerationKey{}).(int64); ok && (d.Collaboration == nil || collectionGeneration(d.Collaboration) != generation) {
		return domain.ErrReceiptStale
	}
	return nil
}

func guestsSubmitted(c *domain.ReceiptCollaboration, owner int64, slot int) bool {
	for i, member := range c.Members {
		if i != slot && member.UserID != owner && !member.Submitted {
			return false
		}
	}
	return true
}

func (s *Service) syncShareDebts(ctx context.Context, d *domain.ReceiptDraft, slot int) ([]domain.ReceiptShareChange, error) {
	preview, err := previewGuestShares(*d, false)
	if err != nil {
		return nil, err
	}
	var changes []domain.ReceiptShareChange
	for i := range d.Collaboration.Members {
		member := &d.Collaboration.Members[i]
		if member.UserID == 0 || member.UserID == d.UserID || !member.Submitted && member.DebtID == 0 {
			continue
		}
		share := domain.ReceiptShare{}
		if member.Submitted && !member.Rejected {
			share = preview.Shares[i]
		}
		id, err := s.syncReceiptShare(ctx, *d, *member, share, d.Input.AccountID)
		if i != slot && errors.Is(err, domain.ErrReceiptShareLocked) {
			member.ShareUpdateBlocked = true
			slog.WarnContext(ctx, "не удалось изменить долю по чеку", "user_id", member.UserID, "error", err)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("не удалось обновить долг по чеку: %w", err)
		}
		member.ShareUpdateBlocked = false
		if i != slot && member.Submitted && member.Amount != "" {
			previous, err := domain.ParseMoneyOrZeroJSON([]byte(member.Amount))
			if err != nil {
				return nil, fmt.Errorf("не удалось прочитать предыдущую долю: %w", err)
			}
			if previous != share.Amount {
				changes = append(changes, domain.ReceiptShareChange{UserID: member.UserID, ReceiptID: d.ID, Currency: d.Input.Currency, Previous: previous, Current: share.Amount})
			}
		}
		member.DebtID = id
		if member.Submitted {
			member.Amount = share.Amount.String()
		}
	}
	return changes, nil
}

func previewGuestShares(d domain.ReceiptDraft, final bool) (domain.ReceiptPreview, error) {
	in, err := guestInput(d, final)
	if err != nil {
		return domain.ReceiptPreview{}, err
	}
	preview, err := Calculate(in)
	if err != nil {
		if d.Collaboration.Mode == domain.ReceiptModeAmounts {
			preview = domain.ReceiptPreview{Shares: make([]domain.ReceiptShare, len(in.Shares))}
			for i, amount := range in.Shares {
				preview.Shares[i] = domain.ReceiptShare{Name: in.Participants[i], Amount: amount}
			}
			return preview, nil
		}
		return domain.ReceiptPreview{}, err
	}
	if err := keepDeletedMemberShares(d.Collaboration, &in, &preview); err != nil {
		return domain.ReceiptPreview{}, err
	}
	return preview, nil
}

func (s *Service) SaveCollaborationExpense(ctx context.Context, id string, viewer int64, category domain.Category) (domain.ReceiptCollaborationView, error) {
	if category != "" && !category.Valid() {
		return domain.ReceiptCollaborationView{}, invalid("неизвестная категория")
	}
	store, ok := s.repo.(collaborationExpenseRepository)
	if !ok {
		return domain.ReceiptCollaborationView{}, invalid("запись расходов недоступна")
	}
	err := s.atomic(ctx, func(ctx context.Context) error {
		d, err := s.collaborationDraft(ctx, id, viewer)
		if err != nil {
			return err
		}
		if viewer == d.UserID {
			return invalid("доля плательщика записывается автоматически при сохранении чека")
		}
		slot := memberSlot(d.Collaboration, viewer)
		if slot <= 0 {
			return domain.ErrReceiptNotFound
		}
		member := d.Collaboration.Members[slot]
		if member.ShareUpdateBlocked {
			return fmt.Errorf("%w: %w", domain.ErrValidation, domain.ErrReceiptShareLocked)
		}
		var share domain.ReceiptShare
		switch {
		case d.Status == domain.ReceiptStatusCommitted:
			preview, err := Calculate(d.Input)
			if err != nil {
				return err
			}
			if slot < len(preview.Shares) {
				share = preview.Shares[slot]
			}
		case d.Collaboration.State == domain.ReceiptStateCollecting || d.Collaboration.State == domain.ReceiptStateReview:
			if !member.Submitted {
				return invalid("сначала подтверди своё участие в чеке")
			}
			preview, err := previewGuestShares(d, d.Collaboration.State == domain.ReceiptStateReview)
			if err != nil {
				return err
			}
			if slot < len(preview.Shares) {
				share = preview.Shares[slot]
			}
		default:
			return domain.ErrReceiptStale
		}
		if share.Amount <= 0 {
			return invalid("твоя доля в чеке равна нулю")
		}
		existing, _, err := s.findMemberExpense(ctx, d, member)
		if err != nil {
			return err
		}
		existing, err = s.saveMemberExpense(ctx, store, d, member, share, category, existing)
		if err != nil {
			return err
		}
		if member.ExpenseID != existing.ID {
			if err := store.SetReceiptMemberExpense(ctx, d.ID, slot, viewer, existing.ID); err != nil {
				return fmt.Errorf("связать расход с чеком: %w", err)
			}
		}
		if s.debts != nil {
			debtIn := shareDebt(d, member, share, d.Input.AccountID)
			debtIn.ExpenseID = existing.ID
			if _, err := s.debts.SyncReceiptDebt(ctx, debtIn); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return domain.ReceiptCollaborationView{}, err
	}
	return s.Collaboration(ctx, id, viewer)
}

func (s *Service) findMemberExpense(ctx context.Context, d domain.ReceiptDraft, member domain.ReceiptMember) (domain.Expense, bool, error) {
	store, ok := s.repo.(collaborationExpenseRepository)
	userID := member.UserID
	if !ok || userID <= 0 || len(d.ID) < 6 {
		return domain.Expense{}, false, nil
	}
	if member.ExpenseID > 0 {
		expense, err := store.GetExpense(ctx, member.ExpenseID, &userID)
		if errors.Is(err, domain.ErrNotFound) {
			return domain.Expense{}, false, nil
		}
		return expense, err == nil, err
	}
	marker := domain.ReceiptMarker + d.ID[len(d.ID)-6:]
	date := d.Input.Date.Time
	list, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID, From: &date, To: &date, Query: marker, Limit: 20})
	if err != nil {
		return domain.Expense{}, false, err
	}
	for _, item := range list.Items {
		if item.UserID == userID && strings.HasPrefix(item.Comment, marker) {
			return item, true, nil
		}
	}
	return domain.Expense{}, false, nil
}

func (s *Service) syncReceiptShare(ctx context.Context, d domain.ReceiptDraft, member domain.ReceiptMember, share domain.ReceiptShare, account *int64) (int64, error) {
	existing, found, err := s.findMemberExpense(ctx, d, member)
	if err != nil {
		return 0, fmt.Errorf("не удалось найти расход по чеку: %w", err)
	}
	debtIn := shareDebt(d, member, share, account)
	if found && share.Amount > 0 {
		debtIn.ExpenseID = existing.ID
	}
	id, err := s.debts.SyncReceiptDebt(ctx, debtIn)
	if err != nil || !found {
		return id, err
	}
	store := s.repo.(collaborationExpenseRepository)
	userID := member.UserID
	if share.Amount <= 0 {
		_, err := store.DeleteExpense(ctx, existing.ID, &userID)
		if err != nil {
			return 0, fmt.Errorf("не удалось удалить расход по чеку: %w", err)
		}
		return id, nil
	}
	if _, err := s.saveMemberExpense(ctx, store, d, member, share, existing.Category, existing); err != nil {
		return 0, fmt.Errorf("не удалось обновить расход по чеку: %w", err)
	}
	return id, nil
}

func (s *Service) saveMemberExpense(ctx context.Context, store collaborationExpenseRepository, d domain.ReceiptDraft, member domain.ReceiptMember, share domain.ReceiptShare, category domain.Category, existing domain.Expense) (domain.Expense, error) {
	desired, err := s.buildMemberExpense(ctx, d, member, share, category, existing)
	if err != nil {
		return domain.Expense{}, err
	}
	if existing.ID == 0 {
		return store.CreateExpense(ctx, desired)
	}
	if existing.Amount == desired.Amount && existing.Comment == desired.Comment && existing.Category == desired.Category {
		return existing, nil
	}
	update := domain.UpdateExpense{Source: desired.Source, Amount: &desired.Amount, Category: &desired.Category, Comment: &desired.Comment}
	if existing.AccountID != nil {
		update.AccountAmount = &desired.AccountAmount
	}
	return store.UpdateExpense(ctx, existing.ID, &member.UserID, update)
}

func (s *Service) buildMemberExpense(ctx context.Context, d domain.ReceiptDraft, member domain.ReceiptMember, share domain.ReceiptShare, category domain.Category, existing domain.Expense) (domain.CreateExpense, error) {
	if !category.Valid() {
		category = existing.Category
		if !category.Valid() {
			category = expenseCategory(d.Input)
		}
	}
	account := existing.AccountID
	if existing.ID == 0 && s.accounts != nil {
		var err error
		account, err = s.accounts.PickAccount(ctx, member.UserID, nil, d.Input.Currency)
		if err != nil {
			return domain.CreateExpense{}, err
		}
	}
	rate := domain.Price(100_000_000)
	if d.Input.Currency != "RUB" {
		if s.rates == nil {
			return domain.CreateExpense{}, invalid("для записи чека нужен курс " + d.Input.Currency)
		}
		var err error
		rate, err = s.rates.Rate(ctx, d.Input.Currency, d.Input.Date.Time)
		if err != nil || rate <= 0 {
			return domain.CreateExpense{}, invalid("не удалось получить курс " + d.Input.Currency)
		}
	}
	rubles := share.Amount
	debtInfo := shareDebt(d, member, share, nil)
	note := debtInfo.Comment
	if d.Input.Currency != "RUB" {
		rubles = domain.ConvertAt(share.Amount, rate)
		note = domain.AppendComment(note, fmt.Sprintf("%s %s по курсу ЦБ %s", share.Amount, d.Input.Currency, rate))
	}
	if !rubles.Valid() {
		return domain.CreateExpense{}, fmt.Errorf("%w: доля в рублях слишком мала", domain.ErrValidation)
	}
	out := domain.CreateExpense{
		Source:    &domain.OperationSource{Amount: share.Amount, Currency: d.Input.Currency, Rate: rate, Date: d.Input.Date},
		UserID:    member.UserID,
		Amount:    rubles,
		Category:  category,
		SpentAt:   d.Input.Date.Time,
		Comment:   note,
		AccountID: account,
	}
	if account != nil {
		placer, ok := s.accounts.(interface {
			ReceiptPlacement(context.Context, int64, *int64, domain.Money, string, domain.Money, time.Time) (*int64, domain.Money, error)
		})
		if !ok {
			return domain.CreateExpense{}, invalid("не удалось определить валюту выбранного счёта")
		}
		var err error
		out.AccountID, out.AccountAmount, err = placer.ReceiptPlacement(ctx, member.UserID, account, share.Amount, d.Input.Currency, rubles, d.Input.Date.Time)
		if err != nil {
			return domain.CreateExpense{}, err
		}
	}
	return out, nil
}

func (s *Service) complete(ctx context.Context, answer domain.ReceiptAnswer) domain.ReceiptAnswer {
	var result domain.ReceiptResult
	err := s.atomic(ctx, func(ctx context.Context) error {
		var err error
		result, err = s.completeCollaboration(ctx, answer.ReceiptID, answer.Owner)
		return err
	})
	if err != nil {
		answer.Problem = err.Error()
		return answer
	}
	answer.Result = &result
	return answer
}

func (s *Service) completeCollaboration(ctx context.Context, id string, owner int64) (domain.ReceiptResult, error) {
	d, err := s.Get(ctx, id, owner)
	if err != nil {
		return domain.ReceiptResult{}, err
	}
	if d.Status == domain.ReceiptStatusCommitted && d.Result != nil {
		return *d.Result, nil
	}
	return s.commitCollaboration(ctx, d)
}

func (s *Service) commitCollaboration(ctx context.Context, d domain.ReceiptDraft) (domain.ReceiptResult, error) {
	if d.Collaboration == nil || d.Status != domain.ReceiptStatusDraft {
		return domain.ReceiptResult{}, domain.ErrReceiptStale
	}
	if d.Collaboration.State == domain.ReceiptStateReview {
		return s.Commit(ctx, d.ID, d.UserID, d.Revision)
	}
	if d.Collaboration.State != domain.ReceiptStateCollecting {
		return domain.ReceiptResult{}, domain.ErrReceiptStale
	}
	in, _, err := finalGuestInput(d)
	if err != nil {
		return domain.ReceiptResult{}, err
	}
	d.Input = in
	d.Collaboration.State = domain.ReceiptStateReview
	view, err := s.saveCollaboration(ctx, d, d.Revision, d.UserID)
	if err != nil {
		return domain.ReceiptResult{}, err
	}
	return s.Commit(ctx, d.ID, d.UserID, view.Revision)
}

func finalGuestInput(d domain.ReceiptDraft) (domain.ReceiptInput, domain.ReceiptPreview, error) {
	if slices.ContainsFunc(d.Collaboration.Members, func(member domain.ReceiptMember) bool { return member.ShareUpdateBlocked }) {
		return domain.ReceiptInput{}, domain.ReceiptPreview{}, invalid("перед завершением чека нужно согласовать доли, которые не удалось обновить")
	}
	in, err := guestInput(d, true)
	if err != nil {
		if member := slices.IndexFunc(d.Collaboration.Members, func(member domain.ReceiptMember) bool {
			return d.Collaboration.Mode == domain.ReceiptModeAmounts && member.UserID == 0 && member.DebtID > 0
		}); member >= 0 {
			return in, domain.ReceiptPreview{}, fmt.Errorf("%w. Проверь сумму обезличенного долга №%d и при необходимости исправь её в боте", err, d.Collaboration.Members[member].DebtID)
		}
		return in, domain.ReceiptPreview{}, err
	}
	preview, err := Calculate(in)
	if err == nil {
		err = keepDeletedMemberShares(d.Collaboration, &in, &preview)
	}
	return in, preview, err
}

func keepDeletedMemberShares(c *domain.ReceiptCollaboration, in *domain.ReceiptInput, preview *domain.ReceiptPreview) error {
	if c.Mode != domain.ReceiptModeItems {
		return nil
	}
	changed := false
	for i, member := range c.Members {
		if member.UserID != 0 || member.DebtID == 0 {
			continue
		}
		fixed, err := domain.ParseMoneyOrZeroJSON([]byte(member.Amount))
		if err != nil {
			return fmt.Errorf("прочитать сохранённую долю: %w", err)
		}
		changed = changed || fixed != preview.Shares[i].Amount
		preview.Shares[0].Amount += preview.Shares[i].Amount - fixed
		preview.Shares[i].Amount = fixed
	}
	if preview.Shares[0].Amount < 0 {
		return invalid("для этой доли не хватает остатка после сохранённых долей удалённых аккаунтов")
	}
	if changed {
		in.Shares = make([]domain.Money, len(preview.Shares))
		for i, share := range preview.Shares {
			in.Shares[i] = share.Amount
		}
	}
	return nil
}

func guestInput(d domain.ReceiptDraft, final bool) (domain.ReceiptInput, error) {
	in := d.Input
	in.Participants = memberNames(d.Collaboration)
	in.Allocations = map[string][]int{}
	in.Shares = nil
	in.NeedsReview = false
	owner := memberSlot(d.Collaboration, d.UserID)
	switch d.Collaboration.Mode {
	case domain.ReceiptModeEqual:
		in.Shares = equalShares(in)
		if owner >= 0 {
			others := domain.Money(0)
			for i, member := range d.Collaboration.Members {
				if i == owner {
					continue
				}
				if !member.Submitted || member.Rejected {
					in.Shares[i] = 0
					continue
				}
				others += in.Shares[i]
			}
			in.Shares[owner] = payableTotal(in) - others
		}
	case domain.ReceiptModeItems:
		for i, member := range d.Collaboration.Members {
			if !member.Submitted {
				continue
			}
			for _, itemID := range member.ItemIDs {
				in.Allocations[itemID] = append(in.Allocations[itemID], i)
			}
		}
		for _, item := range in.Items {
			if len(in.Allocations[item.ID]) == 0 && owner >= 0 {
				in.Allocations[item.ID] = []int{owner}
			}
		}
		unassigned := func(m domain.ReceiptMember) bool { return m.UserID == 0 && m.Rejected || final && !m.Submitted }
		if owner >= 0 && slices.ContainsFunc(d.Collaboration.Members, unassigned) {
			for _, charge := range []*domain.ReceiptCharge{&in.Service, &in.Tip} {
				if charge.Method != domain.ChargeEqual || charge.Amount == 0 {
					continue
				}
				shares, err := chargeShares(*charge, make([]domain.Money, len(in.Participants)))
				if err != nil {
					return in, err
				}
				charge.Custom = shares
				charge.Method = domain.ChargeCustom
				for i, member := range d.Collaboration.Members {
					if i != owner && unassigned(member) {
						charge.Custom[owner] += charge.Custom[i]
						charge.Custom[i] = 0
					}
				}
			}
		}
	case domain.ReceiptModeAmounts:
		total := payableTotal(in)
		var others domain.Money
		for i, member := range d.Collaboration.Members {
			value := domain.Money(0)
			if member.Submitted {
				parsed, err := domain.ParseMoneyOrZeroJSON([]byte(member.Amount))
				if err != nil {
					return in, err
				}
				value = parsed
			}
			if i != owner {
				others += value
			}
			in.Shares = append(in.Shares, value)
		}
		if final && owner >= 0 {
			in.Shares[owner] = 0
			surplus := others - total
			switch {
			case surplus <= 0:
				in.Shares[owner] = total - others
			case surplus*10 <= total && in.Tip.Included:
				in.Total += surplus
			case surplus*10 <= total:
				in.Tip.Amount += surplus
			default:
				return in, invalid(fmt.Sprintf("участники указали %s %s, а итог чека %s %s — проверь, нет ли опечатки", others, in.Currency, total, in.Currency))
			}
		}
	default:
		return in, invalid("долги сразу формируются только для ответов участников")
	}
	return in, nil
}

func payableTotal(in domain.ReceiptInput) domain.Money {
	total := in.Total
	if !in.Service.Included {
		total += in.Service.Amount
	}
	if !in.Tip.Included {
		total += in.Tip.Amount
	}
	if !in.Discount.Included {
		total -= in.Discount.Amount
	}
	return total
}

func sharedMember(d domain.ReceiptDraft, slot int) *domain.ReceiptMember {
	if d.Collaboration == nil || d.Collaboration.Mode == domain.ReceiptModeManual || slot < 0 || slot >= len(d.Collaboration.Members) || d.Collaboration.Members[slot].UserID == d.UserID {
		return nil
	}
	return &d.Collaboration.Members[slot]
}

func shareDebt(d domain.ReceiptDraft, member domain.ReceiptMember, share domain.ReceiptShare, account *int64) domain.ReceiptShareDebt {
	marker := domain.ReceiptMarker + d.ID[len(d.ID)-6:]
	what := strings.TrimSpace(share.Comment)
	if d.Collaboration.Mode == domain.ReceiptModeAmounts || what == "" {
		what = "своя сумма"
	}
	if d.Collaboration.Mode == domain.ReceiptModeEqual {
		what = "поровну по чеку"
	}
	if (d.Collaboration.Mode == domain.ReceiptModeEqual || d.Collaboration.Mode == domain.ReceiptModeAmounts) && len(d.Input.Items) > 0 {
		items := make([]string, 0, len(d.Input.Items))
		for _, item := range d.Input.Items {
			items = append(items, item.Label())
		}
		what += "; позиции чека: " + strings.Join(items, "; ")
	}
	comment := []rune(marker + " от " + d.Input.Date.String() + ": " + what)
	if len(comment) > 300 {
		comment = append(comment[:299], '…')
	}
	return domain.ReceiptShareDebt{Owner: d.UserID, Debtor: member.UserID, DebtID: member.DebtID, Marker: marker, Name: member.Name, Currency: d.Input.Currency,
		Comment: string(comment), Amount: share.Amount, LentAt: d.Input.Date.Time, AccountID: account}
}

func equalShares(in domain.ReceiptInput) []domain.Money {
	total := payableTotal(in)
	people := domain.Money(len(in.Participants))
	shares := make([]domain.Money, 0, len(in.Participants))
	for i := range in.Participants {
		share := total / people
		if domain.Money(i) < total%people {
			share++
		}
		shares = append(shares, share)
	}
	return shares
}

func AnswerMessage(answer domain.ReceiptAnswer) (string, string) {
	number := answer.ReceiptID[len(answer.ReceiptID)-6:]
	switch {
	case answer.Problem != "":
		return fmt.Sprintf("🧾 Чек №%s: долги по ответам уже учтены. Не удалось автоматически записать долю плательщика: %s. Проверь суммы ответов.", number, answer.Problem), "Открыть чек"
	case answer.Result != nil:
		text := fmt.Sprintf("🧾 Чек №%s: все ответили, долги записаны.", number)
		for _, debt := range answer.Result.Debts {
			text += "\n• " + debt.Counterparty + " — " + domain.MoneyText(debt.Amount, debt.Currency)
		}
		if expense := answer.Result.Expense; expense != nil {
			own := domain.MoneyText(expense.Amount, "RUB")
			if expense.Source != nil {
				own = domain.MoneyText(expense.Source.Amount, expense.Source.Currency)
			}
			text += "\nТвоя доля " + own + " записана расходом."
		}
		return text, "Открыть чек"
	}
	return fmt.Sprintf("🧾 Чек №%s: ответы участников сохранены, последним ответил %s. Доли учитываются автоматически.", number, answer.Name), "Открыть чек"
}

type closedRepository interface {
	ListClosedReceipts(ctx context.Context, userID int64, limit int) ([]domain.ReceiptDraft, error)
}

func (s *Service) ListClosed(ctx context.Context, userID int64) ([]domain.ReceiptCollaborationView, error) {
	if userID <= 0 {
		return nil, domain.ErrUnauthorized
	}
	r, ok := s.repo.(closedRepository)
	if !ok {
		return []domain.ReceiptCollaborationView{}, nil
	}
	drafts, err := r.ListClosedReceipts(ctx, userID, 50)
	if err != nil {
		return nil, err
	}
	out := []domain.ReceiptCollaborationView{}
	for _, d := range drafts {
		if d.Collaboration == nil {
			if d.UserID == userID {
				out = append(out, domain.ReceiptCollaborationView{ReceiptID: d.ID, Revision: d.Revision, Total: payableTotal(d.Input), State: domain.ReceiptStateCommitted, Owner: true, ExpiresAt: d.ExpiresAt, Input: d.Input, Participants: []domain.ReceiptParticipantView{}})
			}
			continue
		}
		view, err := s.collaborationView(d, userID)
		if err != nil {
			continue
		}
		out = append(out, view)
	}
	return out, nil
}
