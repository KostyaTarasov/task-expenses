package telegram

import (
	"context"
	"fmt"
	"html"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	maxRecentPartners = 5
	inviteStepTTL     = 30 * time.Minute
)

// pendingInvite — долг, который пользователь сейчас отправляет кнопками внизу. Кнопки клавиатуры
// присылают только текст, поэтому, какой это долг, бот помнит сам; после перезапуска шаг начинается заново.
type pendingInvite struct {
	debtID   int64
	title    string
	prompt   string
	partners []domain.DebtPartner
	labels   []string
	listing  bool
	batch    inviteBatch
	until    time.Time
}

// inviteBatch — долги из одного сообщения (например, доли поделённого счёта): клавиатура внизу одна, поэтому
// бот предлагает их по очереди, а уже выбранных в этой очереди людей в недавних не показывает.
type inviteBatch struct {
	next   []int64
	chosen []int64
	number int
	total  int
}

// after — следующий долг очереди; partnerID — кому ушёл текущий (0 — никому).
func (q inviteBatch) after(partnerID int64) (int64, inviteBatch, bool) {
	if len(q.next) == 0 {
		return 0, inviteBatch{}, false
	}
	chosen := append([]int64(nil), q.chosen...)
	if partnerID > 0 {
		chosen = append(chosen, partnerID)
	}
	return q.next[0], inviteBatch{next: q.next[1:], chosen: chosen, number: q.number + 1, total: q.total}, true
}

func (q inviteBatch) excludes(userID int64) bool {
	for _, id := range q.chosen {
		if id == userID {
			return true
		}
	}
	return false
}

// newPendingInvite подписывает недавних так, чтобы подписи не совпадали: кнопка присылает только текст,
// и у двух «Саш» он должен различаться, иначе запрос мог бы уйти не тому.
func newPendingInvite(debtID int64, title, prompt string, partners []domain.DebtPartner) pendingInvite {
	labels := make([]string, len(partners))
	seen := map[string]int{}
	for i, partner := range partners {
		label := fmt.Sprintf(buttonQuickSend, partnerTitle(partner))
		seen[label]++
		if seen[label] > 1 {
			label = fmt.Sprintf("%s · %d", label, seen[label])
		}
		labels[i] = label
	}
	return pendingInvite{debtID: debtID, title: title, prompt: prompt, partners: partners, labels: labels}
}

func (h *Handler) rememberInvite(userID int64, invite pendingInvite) {
	h.invitesMu.Lock()
	defer h.invitesMu.Unlock()
	if h.invites == nil {
		h.invites = map[int64]pendingInvite{}
	}
	h.pruneInvites(time.Now())
	invite.until = time.Now().Add(inviteStepTTL)
	h.invites[userID] = invite
}

func (h *Handler) pendingInvite(userID int64) (pendingInvite, bool) {
	h.invitesMu.Lock()
	defer h.invitesMu.Unlock()
	h.pruneInvites(time.Now())
	invite, ok := h.invites[userID]
	if ok && time.Now().After(invite.until) {
		delete(h.invites, userID)
		return pendingInvite{}, false
	}
	return invite, ok
}

// takeInvite забирает шаг отправки ровно один раз: повторное нажатие или параллельный запрос его уже не найдут.
func (h *Handler) takeInvite(userID, debtID int64) bool {
	h.invitesMu.Lock()
	defer h.invitesMu.Unlock()
	invite, ok := h.invites[userID]
	if !ok || invite.debtID != debtID {
		return false
	}
	delete(h.invites, userID)
	return true
}

// inviteLock выстраивает шаги отправки одного пользователя по очереди, чтобы клавиатура внизу всегда
// относилась к тому долгу, который бот запомнил.
type inviteMutex struct {
	mu   sync.Mutex
	refs int
}

func (h *Handler) inviteLock(userID int64) func() {
	h.invitesMu.Lock()
	if h.inviteLocks == nil {
		h.inviteLocks = map[int64]*inviteMutex{}
	}
	lock := h.inviteLocks[userID]
	if lock == nil {
		lock = &inviteMutex{}
		h.inviteLocks[userID] = lock
	}
	lock.refs++
	h.invitesMu.Unlock()
	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		h.invitesMu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(h.inviteLocks, userID)
		}
		h.invitesMu.Unlock()
	}
}

func (h *Handler) pruneInvites(now time.Time) {
	if now.Sub(h.invitesSwept) < time.Minute {
		return
	}
	h.invitesSwept = now
	for id, invite := range h.invites {
		if !now.Before(invite.until) {
			delete(h.invites, id)
		}
	}
}

func (h *Handler) forgetInvite(userID int64) {
	h.invitesMu.Lock()
	defer h.invitesMu.Unlock()
	delete(h.invites, userID)
}

// sendInviteStep показывает шаг выбора: «Недавние» и «Из контактов» или список недавних.
func (h *Handler) sendInviteStep(ctx context.Context, b *bot.Bot, chatID int64, invite pendingInvite) {
	text, keyboard := invite.prompt, chooseKeyboard(invite)
	if invite.listing {
		text, keyboard = recentPartnerChoicesText(invite), partnersKeyboard(invite)
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: keyboard}); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func chooseKeyboard(invite pendingInvite) models.ReplyKeyboardMarkup {
	row := []models.KeyboardButton{}
	if len(invite.partners) > 0 {
		row = append(row, models.KeyboardButton{Text: buttonRecentPartners})
	}
	row = append(row, models.KeyboardButton{Text: buttonPickContact, RequestUsers: &models.KeyboardButtonRequestUsers{RequestID: int32(invite.debtID), MaxQuantity: 1, RequestName: true}})
	last := []models.KeyboardButton{{Text: buttonBack}}
	if len(invite.batch.next) > 0 {
		last = []models.KeyboardButton{{Text: buttonSkipInvite}, {Text: buttonBack}}
	}
	return models.ReplyKeyboardMarkup{Keyboard: [][]models.KeyboardButton{row, last}, ResizeKeyboard: true}
}

func partnersKeyboard(invite pendingInvite) models.ReplyKeyboardMarkup {
	rows := make([][]models.KeyboardButton, 0, len(invite.partners)+1)
	for _, label := range invite.labels {
		rows = append(rows, []models.KeyboardButton{{Text: label}})
	}
	return models.ReplyKeyboardMarkup{Keyboard: append(rows, []models.KeyboardButton{{Text: buttonBack}}), ResizeKeyboard: true}
}

func (h *Handler) inviteStep(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	userID := m.From.ID
	text := strings.TrimSpace(m.Text)
	release := h.inviteLock(userID)
	defer release()
	invite, ok := h.pendingInvite(userID)
	if !ok {
		// Кнопка от шага, который бот уже забыл (прошло 30 минут или бот перезапускался): не отдаём её ИИ.
		if text == buttonRecentPartners || text == buttonSkipInvite || strings.HasPrefix(text, strings.TrimSuffix(buttonQuickSend, "%s")) {
			h.sendWithMenu(ctx, b, m.Chat.ID, textInviteStepExpired)
			return true
		}
		return false
	}
	switch {
	case text == buttonRecentPartners && len(invite.partners) > 0:
		invite.listing = true
		h.rememberInvite(userID, invite)
		h.sendInviteStep(ctx, b, m.Chat.ID, invite)
		return true
	case text == buttonBack && invite.listing:
		invite.listing = false
		h.rememberInvite(userID, invite)
		h.sendInviteStep(ctx, b, m.Chat.ID, invite)
		return true
	case text == buttonSkipInvite && !invite.listing && len(invite.batch.next) > 0:
		h.forgetInvite(userID)
		h.sendWithMenu(ctx, b, m.Chat.ID, textInviteSkipped)
		h.continueBatch(ctx, b, m.Chat.ID, userID, invite.batch, 0)
		return true
	case invite.listing:
		for i, partner := range invite.partners {
			if text != invite.labels[i] {
				continue
			}
			if !h.takeInvite(userID, invite.debtID) {
				return true
			}
			token, d, delivered, err := h.debts.SendToPartner(ctx, invite.debtID, userID, partner.UserID)
			h.logger.Info("выбор недавнего для долга", "user_id", userID, "id", invite.debtID, "partner_id", partner.UserID, "delivered", delivered, "error", errText(err))
			if err != nil {
				h.sendWithMenu(ctx, b, m.Chat.ID, h.userError(err, userID))
				h.retryInBatch(ctx, b, m.Chat.ID, userID, invite.debtID, invite.batch)
				return true
			}
			h.reportInvite(ctx, b, m.Chat.ID, token, d, delivered)
			h.continueBatch(ctx, b, m.Chat.ID, userID, invite.batch, partner.UserID)
			return true
		}
	}
	return false
}

func (h *Handler) pendingDebtTerms(ctx context.Context, userID int64) (pendingInvite, string) {
	invite, ok := h.pendingInvite(userID)
	if !ok || h.debts == nil {
		return pendingInvite{}, ""
	}
	d, err := h.debts.Get(ctx, invite.debtID, userID)
	if err != nil {
		return pendingInvite{}, ""
	}
	return invite, debtTerms(d)
}

func (h *Handler) reofferChangedInvite(ctx context.Context, b *bot.Bot, chatID, userID int64, invite pendingInvite, terms string) {
	if invite.debtID == 0 {
		return
	}
	release := h.inviteLock(userID)
	defer release()
	if current, ok := h.pendingInvite(userID); !ok || current.debtID != invite.debtID {
		return
	}
	d, err := h.debts.Get(ctx, invite.debtID, userID)
	if err != nil || d.Status != domain.DebtPersonal || debtTerms(d) == terms {
		h.forgetInvite(userID)
		return
	}
	h.offerInvite(ctx, b, chatID, userID, invite.debtID, invite.batch)
}

func debtTerms(d domain.Debt) string {
	due := ""
	if d.DueAt != nil {
		due = d.DueAt.String()
	}
	return fmt.Sprint(d.Amount, d.Currency, d.Counterparty, d.Comment, d.LentAt.String(), due)
}

// continueBatch предлагает следующий долг очереди. Вызывающий держит inviteLock пользователя.
func (h *Handler) continueBatch(ctx context.Context, b *bot.Bot, chatID, userID int64, batch inviteBatch, partnerID int64) {
	if next, rest, ok := batch.after(partnerID); ok {
		h.offerInvite(ctx, b, chatID, userID, next, rest)
	}
}

// retryInBatch снова показывает выбор для долга, который не удалось отправить, если он часть очереди:
// иначе остальные долги потерялись бы вместе с ним. Одиночный долг ведёт себя как раньше.
func (h *Handler) retryInBatch(ctx context.Context, b *bot.Bot, chatID, userID, debtID int64, batch inviteBatch) {
	if batch.total > 1 {
		h.offerInvite(ctx, b, chatID, userID, debtID, batch)
	}
}

func recentPartnerChoicesText(invite pendingInvite) string {
	text := fmt.Sprintf(textRecentPartners, invite.title)
	for i, partner := range invite.partners {
		label := partnerTitle(partner)
		if i < len(invite.labels) {
			label = invite.labels[i]
		}
		text += fmt.Sprintf("\n<a href=\"tg://user?id=%d\">%s</a>", partner.UserID, html.EscapeString(label))
	}
	return text
}
