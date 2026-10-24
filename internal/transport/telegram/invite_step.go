package telegram

import (
	"context"
	"fmt"
	"strings"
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
	prompt   string
	partners []domain.DebtPartner
	listing  bool
	until    time.Time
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

func (h *Handler) forgetInvite(userID int64) {
	h.invitesMu.Lock()
	defer h.invitesMu.Unlock()
	delete(h.invites, userID)
}

// sendInviteStep показывает шаг выбора: «Недавние» и «Из контактов» или список недавних.
func (h *Handler) sendInviteStep(ctx context.Context, b *bot.Bot, chatID int64, invite pendingInvite) {
	text, keyboard := invite.prompt, chooseKeyboard(invite)
	if invite.listing {
		text, keyboard = textRecentPartners, partnersKeyboard(invite)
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
	for _, partner := range invite.partners {
		rows = append(rows, []models.KeyboardButton{{Text: partnerButton(partner)}})
	}
	return models.ReplyKeyboardMarkup{Keyboard: append(rows, []models.KeyboardButton{{Text: buttonBack}}), ResizeKeyboard: true}
}

func partnerButton(partner domain.DebtPartner) string {
	return fmt.Sprintf(buttonQuickSend, partnerTitle(partner))
}

// inviteStep обрабатывает нажатия внизу во время отправки долга. Возвращает false, если сообщение не
// относится к шагу: тогда шаг забывается и сообщение обрабатывается как обычно.
func (h *Handler) inviteStep(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	userID := m.From.ID
	invite, ok := h.pendingInvite(userID)
	if !ok {
		return false
	}
	text := strings.TrimSpace(m.Text)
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
		for _, partner := range invite.partners {
			if text != partnerButton(partner) {
				continue
			}
			h.forgetInvite(userID)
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
