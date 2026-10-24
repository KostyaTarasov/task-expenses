package telegram

import (
	"context"
	"fmt"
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
	until    time.Time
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
	invite.until = time.Now().Add(inviteStepTTL)
	h.invites[userID] = invite
}

func (h *Handler) pendingInvite(userID int64) (pendingInvite, bool) {
	h.invitesMu.Lock()
	defer h.invitesMu.Unlock()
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
func (h *Handler) inviteLock(userID int64) *sync.Mutex {
	h.invitesMu.Lock()
	defer h.invitesMu.Unlock()
	if h.inviteLocks == nil {
		h.inviteLocks = map[int64]*sync.Mutex{}
	}
	lock, ok := h.inviteLocks[userID]
	if !ok {
		lock = &sync.Mutex{}
		h.inviteLocks[userID] = lock
	}
	return lock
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
		text, keyboard = fmt.Sprintf(textRecentPartners, invite.title), partnersKeyboard(invite)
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
	return models.ReplyKeyboardMarkup{Keyboard: [][]models.KeyboardButton{row, {{Text: buttonBack}}}, ResizeKeyboard: true}
}

func partnersKeyboard(invite pendingInvite) models.ReplyKeyboardMarkup {
	rows := make([][]models.KeyboardButton, 0, len(invite.partners)+1)
	for _, label := range invite.labels {
		rows = append(rows, []models.KeyboardButton{{Text: label}})
	}
	return models.ReplyKeyboardMarkup{Keyboard: append(rows, []models.KeyboardButton{{Text: buttonBack}}), ResizeKeyboard: true}
}

// inviteStep обрабатывает нажатия внизу во время отправки долга. Возвращает false, если сообщение не
// относится к шагу: тогда шаг забывается и сообщение обрабатывается как обычно.
func (h *Handler) inviteStep(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	userID := m.From.ID
	text := strings.TrimSpace(m.Text)
	lock := h.inviteLock(userID)
	lock.Lock()
	defer lock.Unlock()
	invite, ok := h.pendingInvite(userID)
	if !ok {
		// Кнопка от шага, который бот уже забыл (прошло 30 минут или бот перезапускался): не отдаём её ИИ.
		if text == buttonRecentPartners || strings.HasPrefix(text, strings.TrimSuffix(buttonQuickSend, "%s")) {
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
	case invite.listing:
		for i, partner := range invite.partners {
			if text != invite.labels[i] {
				continue
			}
			if !h.takeInvite(userID, invite.debtID) {
				return true
			}
			token, d, delivered, err := h.debts.SendToPartner(ctx, invite.debtID, userID, partner.UserID)
			if err != nil {
				h.sendWithMenu(ctx, b, m.Chat.ID, h.userError(err, userID))
				return true
			}
			h.reportInvite(ctx, b, m.Chat.ID, token, d, delivered)
			return true
		}
	}
	h.forgetInvite(userID)
	return false
}
