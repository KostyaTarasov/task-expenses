package debt

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	inviteTTL                   = 7 * 24 * time.Hour
	inviteCooldown              = 5 * time.Hour
	inviteRejectionWindow       = 24 * time.Hour
	maxRejectionsBeforeCooldown = 5
	maxInvitesPerDay            = 15
	quickPartners               = 5
)

func (s *Service) CreateInvite(ctx context.Context, id, userID int64) (string, domain.Debt, error) {
	current, err := s.DebtForInvite(ctx, id, userID)
	if err != nil {
		return "", domain.Debt{}, err
	}
	token, updated, err := s.issueInvite(ctx, current, userID, current.InviteeID, false)
	if err != nil {
		return "", domain.Debt{}, err
	}
	return token, s.view(ctx, updated, userID), nil
}

func (s *Service) ShareUnaddressedInvite(ctx context.Context, id, userID, revision int64, token string) (domain.Debt, error) {
	current, err := s.DebtForInvite(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if token == "" || current.Status != domain.DebtPersonal || current.InviteeID != nil || current.InviteUntil == nil {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	if current.UpdatedAt.UnixMicro() == revision {
		updated, err := s.storeInvite(ctx, current, userID, nil, token, false)
		if err == nil {
			return s.view(ctx, updated, userID), nil
		}
		if !errors.Is(err, domain.ErrDebtChanged) {
			return domain.Debt{}, err
		}
	}
	issued, err := s.OwnInvite(ctx, token, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if issued.ID != id || issued.Status != domain.DebtPersonal || issued.InviteeID != nil {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	return issued, nil
}

func (s *Service) InviteUser(ctx context.Context, id, userID, inviteeID int64) (string, domain.Debt, bool, error) {
	return s.invite(ctx, id, userID, inviteeID, "", false)
}

func (s *Service) InviteReceiptDebt(ctx context.Context, expected domain.Debt, owner, inviteeID int64) (string, domain.Debt, bool, error) {
	if owner <= 0 || expected.CreatedBy != owner || expected.Status != domain.DebtPersonal || expected.Direction != domain.OwedToMe || expected.Remaining != expected.Amount || inviteeID <= 0 || inviteeID == owner {
		return "", domain.Debt{}, false, domain.ErrDebtChanged
	}
	if err := s.checkInviteLimits(ctx, owner, inviteeID); err != nil {
		return "", domain.Debt{}, false, err
	}
	return s.sendInvite(ctx, expected, owner, inviteeID, "", false)
}

func (s *Service) PrepareReceiptDebtInvite(ctx context.Context, owner int64, expected domain.Debt, invitee *int64, revision int64, token string) (domain.Debt, error) {
	current, err := s.DebtForInvite(ctx, expected.ID, owner)
	if err != nil {
		return domain.Debt{}, err
	}
	if token == "" || current.Direction != domain.OwedToMe || current.Counterparty != expected.Counterparty || current.Currency != expected.Currency || current.Amount != expected.Amount || current.Remaining != expected.Amount ||
		current.Status != domain.DebtPersonal && current.Status != domain.DebtPending || current.InviteeID != nil && (invitee == nil || *current.InviteeID != *invitee) {
		return domain.Debt{}, domain.ErrDebtChanged
	}
	if current.UpdatedAt.UnixMicro() != revision {
		issued, err := s.OwnInvite(ctx, token, owner)
		if err != nil {
			return domain.Debt{}, err
		}
		if issued.ID != current.ID || (issued.InviteeID == nil) != (invitee == nil) || invitee != nil && *issued.InviteeID != *invitee {
			return domain.Debt{}, domain.ErrDebtChanged
		}
		return issued, nil
	}
	if invitee != nil && current.Status == domain.DebtPersonal {
		if *invitee <= 0 || *invitee == owner {
			return domain.Debt{}, domain.ErrDebtChanged
		}
		if err := s.checkInviteLimits(ctx, owner, *invitee); err != nil {
			return domain.Debt{}, err
		}
	}
	updated, err := s.storeInvite(ctx, current, owner, invitee, token, false)
	if err != nil {
		return domain.Debt{}, err
	}
	return s.view(ctx, updated, owner), nil
}

func (s *Service) QuickPartners(ctx context.Context, id, userID int64) ([]domain.DebtPartner, bool, error) {
	current, err := s.DebtForInvite(ctx, id, userID)
	if err != nil {
		return nil, false, err
	}
	partners, err := s.repo.ListDebtPartners(ctx, userID)
	if err != nil {
		return nil, false, err
	}
	preferred := matchingPartnerID(partners, current.Counterparty)
	sort.Slice(partners, func(i, j int) bool {
		if partners[i].UserID == preferred || partners[j].UserID == preferred {
			return partners[i].UserID == preferred && partners[j].UserID != preferred
		}
		if !partners[i].LastAt.Equal(partners[j].LastAt) {
			return partners[i].LastAt.After(partners[j].LastAt)
		}
		return partners[i].UserID < partners[j].UserID
	})
	quick := make([]domain.DebtPartner, 0, quickPartners)
	for _, partner := range partners {
		if len(quick) == quickPartners {
			break
		}
		if partner.UserID == userID || current.Status == domain.DebtPending && current.InviteeID != nil && *current.InviteeID == partner.UserID {
			continue
		}
		blocked, err := s.rejectionCooldown(ctx, userID, partner.UserID)
		if err != nil {
			return nil, false, err
		}
		if !blocked {
			quick = append(quick, partner)
		}
	}
	return quick, len(quick) > 0 && quick[0].UserID == preferred, nil
}

func matchingPartnerID(partners []domain.DebtPartner, counterparty string) int64 {
	name := normalizeName(counterparty)
	if name == "" || domain.IsSplitPlaceholder(counterparty) {
		return 0
	}
	var matched int64
	for _, partner := range partners {
		if normalizeName(partner.Label) != name && normalizeName(partner.Name) != name {
			continue
		}
		if matched != 0 {
			return 0
		}
		matched = partner.UserID
	}
	return matched
}

func (s *Service) RecentPartners(ctx context.Context, userID int64) ([]domain.DebtPartner, error) {
	if userID <= 0 {
		return nil, domain.ErrUnauthorized
	}
	partners, err := s.repo.ListDebtPartners(ctx, userID)
	if err != nil {
		return nil, err
	}
	sort.Slice(partners, func(i, j int) bool {
		if !partners[i].LastAt.Equal(partners[j].LastAt) {
			return partners[i].LastAt.After(partners[j].LastAt)
		}
		return partners[i].UserID < partners[j].UserID
	})
	result := make([]domain.DebtPartner, 0, quickPartners)
	for _, partner := range partners {
		if len(result) == quickPartners {
			break
		}
		if partner.UserID == userID || partner.UserID <= 0 {
			continue
		}
		blocked, err := s.rejectionCooldown(ctx, userID, partner.UserID)
		if err != nil {
			return nil, err
		}
		if !blocked {
			result = append(result, partner)
		}
	}
	return result, nil
}

func (s *Service) SendToPartner(ctx context.Context, id, userID, partnerID int64) (string, domain.Debt, bool, error) {
	partners, err := s.repo.ListDebtPartners(ctx, userID)
	if err != nil {
		return "", domain.Debt{}, false, err
	}
	for _, partner := range partners {
		if partner.UserID == partnerID && partnerID != userID {
			name := partner.Label
			if name == "" || domain.IsSplitPlaceholder(name) {
				name = partner.Name
			}
			return s.invite(ctx, id, userID, partnerID, name, true)
		}
	}
	return "", domain.Debt{}, false, fmt.Errorf("%w: этого человека нет среди тех, с кем у тебя были общие долги — выбери его в контактах", domain.ErrValidation)
}

func (s *Service) invite(ctx context.Context, id, userID, inviteeID int64, name string, fresh bool) (string, domain.Debt, bool, error) {
	if inviteeID <= 0 {
		return "", domain.Debt{}, false, fmt.Errorf("%w: некорректный пользователь Telegram", domain.ErrValidation)
	}
	if inviteeID == userID {
		return "", domain.Debt{}, false, fmt.Errorf("%w: нельзя отправить долг самому себе", domain.ErrValidation)
	}
	current, err := s.DebtForInvite(ctx, id, userID)
	if err != nil {
		return "", domain.Debt{}, false, err
	}
	if err := s.checkInviteLimits(ctx, userID, inviteeID); err != nil {
		return "", domain.Debt{}, false, err
	}
	return s.sendInvite(ctx, current, userID, inviteeID, name, fresh)
}

func (s *Service) sendInvite(ctx context.Context, current domain.Debt, userID, inviteeID int64, name string, fresh bool) (string, domain.Debt, bool, error) {
	token, updated, err := s.issueInvite(ctx, current, userID, &inviteeID, fresh)
	if err != nil {
		return "", domain.Debt{}, false, err
	}
	updated = s.nameShare(ctx, updated, name)
	delivered := false
	if s.notifier != nil {
		event := domain.DebtEvent{Kind: domain.DebtInvited, Debt: s.view(ctx, updated, inviteeID)}
		delivered = s.notifier.NotifyDebt(ctx, inviteeID, event) == nil
	}
	if delivered {
		if err := s.repo.AddDebtInviteEvent(ctx, userID, inviteeID, domain.InviteSent); err != nil {
			return "", domain.Debt{}, false, err
		}
	}
	return token, s.view(ctx, updated, userID), delivered, nil
}

func (s *Service) rejectionCooldown(ctx context.Context, userID, inviteeID int64) (bool, error) {
	now := s.now()
	rejected, err := s.repo.CountDebtInviteEvents(ctx, domain.InviteEventFilter{CreatorID: userID, InviteeID: &inviteeID, Event: domain.InviteRejected, Since: now.Add(-inviteRejectionWindow)})
	if err != nil || rejected < maxRejectionsBeforeCooldown {
		return false, err
	}
	recentRejections, err := s.repo.CountDebtInviteEvents(ctx, domain.InviteEventFilter{CreatorID: userID, InviteeID: &inviteeID, Event: domain.InviteRejected, Since: now.Add(-inviteCooldown)})
	return recentRejections > 0, err
}

func (s *Service) checkInviteLimits(ctx context.Context, userID, inviteeID int64) error {
	blocked, err := s.rejectionCooldown(ctx, userID, inviteeID)
	if err != nil {
		return err
	}
	if blocked {
		return fmt.Errorf("%w: этот человек отклонил не менее %d приглашений за сутки — повторная отправка ограничена на 5 часов после последнего отказа; если вы договорились, перешли ссылку", domain.ErrValidation, maxRejectionsBeforeCooldown)
	}
	sent, err := s.repo.CountDebtInviteEvents(ctx, domain.InviteEventFilter{CreatorID: userID, Event: domain.InviteSent, Since: s.now().Add(-24 * time.Hour)})
	if err != nil {
		return err
	}
	if sent >= maxInvitesPerDay {
		return fmt.Errorf("%w: за сутки можно отправить не больше %d запросов — попробуй позже или перешли ссылку", domain.ErrValidation, maxInvitesPerDay)
	}
	return nil
}

func (s *Service) OwnInvite(ctx context.Context, token string, userID int64) (domain.Debt, error) {
	token = strings.TrimSpace(token)
	if token == "" || userID <= 0 {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	found, err := s.repo.FindDebtInvite(ctx, hashToken(token))
	if err != nil {
		return domain.Debt{}, err
	}
	if found.CreatedBy != userID || found.Status == domain.DebtConfirmed || found.InviteUntil == nil || !s.now().Before(*found.InviteUntil) {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	return s.view(ctx, found, userID), nil
}

func (s *Service) Claim(ctx context.Context, token string, userID int64) (domain.Debt, error) {
	token = strings.TrimSpace(token)
	if token == "" || userID <= 0 {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	hash := hashToken(token)
	found, err := s.repo.FindDebtInvite(ctx, hash)
	if err != nil {
		return domain.Debt{}, err
	}
	if found.Status == domain.DebtConfirmed || found.InviteUntil == nil || !s.now().Before(*found.InviteUntil) {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	if found.CreatedBy == userID {
		return domain.Debt{}, fmt.Errorf("%w: это твоя запись — перешли ссылку человеку, с которым долг", domain.ErrValidation)
	}
	if found.InviteeID != nil && *found.InviteeID != userID {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	updated, err := s.repo.SetDebtInvite(ctx, found.ID, found.CreatedBy, domain.DebtInvite{Expected: &found, InviteeID: &userID, Hash: hash, ExpiresAt: *found.InviteUntil})
	if err != nil {
		return domain.Debt{}, err
	}
	return s.view(ctx, s.nameShare(ctx, updated, ""), userID), nil
}

func (s *Service) DropDuplicate(ctx context.Context, id, userID int64) (domain.Debt, error) {
	current, err := s.Get(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if current.CreatedBy != userID || current.Status != domain.DebtPersonal {
		return domain.Debt{}, fmt.Errorf("%w: эта запись уже не только твоя — удалить её этой кнопкой нельзя", domain.ErrValidation)
	}
	return s.deleteDebt(ctx, current, userID)
}

func (s *Service) CancelInvite(ctx context.Context, id, userID int64) (domain.Debt, error) {
	current, err := s.DebtForInvite(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	cancelled, err := s.repo.SetDebtInvite(ctx, id, userID, domain.DebtInvite{Expected: &current})
	if err != nil {
		return domain.Debt{}, err
	}
	return s.view(ctx, cancelled, userID), nil
}

func (s *Service) DeleteInvitedDebt(ctx context.Context, id, userID int64) error {
	current, err := s.DebtForInvite(ctx, id, userID)
	if err != nil {
		return err
	}
	if current.Status != domain.DebtPending && (current.Status != domain.DebtPersonal || current.InviteUntil == nil) {
		return domain.ErrInviteNotFound
	}
	_, err = s.deleteDebt(ctx, current, userID)
	return err
}

func (s *Service) Duplicates(ctx context.Context, id, userID int64) ([]domain.Debt, error) {
	shared, err := s.Get(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	own, err := s.repo.ListDebts(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		return nil, err
	}
	var similar []domain.Debt
	for _, d := range own {
		d = s.view(ctx, d, userID)
		if d.ID == shared.ID || d.CreatedBy != userID || d.Status != domain.DebtPersonal {
			continue
		}
		if d.Direction == shared.Direction && d.Currency == shared.Currency && (d.Amount == shared.Amount || d.Remaining == shared.Remaining) {
			similar = append(similar, d)
		}
	}
	return similar, nil
}

func (s *Service) Accept(ctx context.Context, id, userID int64, paidFor bool) (domain.Debt, error) {
	if id <= 0 || userID <= 0 {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	accepted, err := s.repo.AcceptDebtInvite(ctx, id, userID, paidFor)
	if err != nil {
		return domain.Debt{}, err
	}
	// Вторая сторона получает или отдаёт деньги через свой счёт в валюте долга, если он у неё один.
	if account, err := s.pickAccount(ctx, userID, nil, accepted.Currency); err != nil {
		return domain.Debt{}, err
	} else if account != nil {
		if accepted, err = s.repo.UpdateDebt(ctx, id, userID, domain.UpdateDebt{AccountID: account}); err != nil {
			return domain.Debt{}, err
		}
	}
	if err := s.notify(ctx, accepted, userID, domain.DebtAccepted, nil); err != nil {
		return domain.Debt{}, savedButUndelivered(err)
	}
	if err := s.autoSettleWith(ctx, userID, accepted.Other(userID)); err != nil {
		return domain.Debt{}, savedButUndelivered(err)
	}
	return s.view(ctx, accepted, userID), nil
}

func (s *Service) Reject(ctx context.Context, id, userID int64) (domain.Debt, error) {
	if id <= 0 || userID <= 0 {
		return domain.Debt{}, domain.ErrInviteNotFound
	}
	account := ""
	invites, err := s.repo.ListDebtInvites(ctx, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	for _, invite := range invites {
		if invite.ID == id {
			account = invite.InviteeName
		}
	}
	rejected, err := s.repo.RejectDebtInvite(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	rejected.InviteeName = account
	if err := s.repo.AddDebtInviteEvent(ctx, rejected.CreatedBy, userID, domain.InviteRejected); err != nil {
		return domain.Debt{}, err
	}
	if s.notifier != nil {
		if err := s.notifier.NotifyDebt(ctx, rejected.CreatedBy, domain.DebtEvent{Kind: domain.DebtRejected, Debt: s.view(ctx, rejected, rejected.CreatedBy)}); err != nil {
			return domain.Debt{}, savedButUndelivered(err)
		}
	}
	return s.view(ctx, rejected, userID), nil
}

func (s *Service) DebtForInvite(ctx context.Context, id, userID int64) (domain.Debt, error) {
	current, err := s.Get(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if current.CreatedBy != userID {
		return domain.Debt{}, fmt.Errorf("%w: отправить долг может только тот, кто его записал", domain.ErrValidation)
	}
	if current.Status == domain.DebtConfirmed {
		return domain.Debt{}, fmt.Errorf("%w: долг уже подтверждён второй стороной", domain.ErrValidation)
	}
	return current, nil
}

func (s *Service) issueInvite(ctx context.Context, current domain.Debt, userID int64, inviteeID *int64, fresh bool) (string, domain.Debt, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", domain.Debt{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	updated, err := s.storeInvite(ctx, current, userID, inviteeID, token, fresh)
	if err != nil {
		return "", domain.Debt{}, err
	}
	return token, updated, nil
}

func (s *Service) storeInvite(ctx context.Context, current domain.Debt, userID int64, inviteeID *int64, token string, fresh bool) (domain.Debt, error) {
	return s.repo.SetDebtInvite(ctx, current.ID, userID, domain.DebtInvite{Expected: &current, InviteeID: inviteeID, Hash: hashToken(token), ExpiresAt: s.now().Add(inviteTTL), Fresh: fresh})
}

// nameShare называет долю поделённого счёта по человеку, которому её отправили: «Участник 1» было
// временным именем. Без имени (человек ещё не пользуется ботом) доля остаётся как есть.
func (s *Service) nameShare(ctx context.Context, d domain.Debt, name string) domain.Debt {
	if !domain.IsSplitPlaceholder(d.Counterparty) {
		return d
	}
	if strings.TrimSpace(name) == "" {
		name = d.InviteeName
	}
	name, err := counterparty(name)
	if err != nil {
		return d
	}
	renamed, err := s.repo.UpdateDebt(ctx, d.ID, d.CreatedBy, domain.UpdateDebt{Counterparty: &name})
	if err != nil {
		return d
	}
	d.Counterparty = renamed.Counterparty
	return d
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
