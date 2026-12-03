package telegram

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/profile"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const profileDeletePrefix = "profile:delete:"
const profileCancelPrefix = "profile:cancel:"

func (h *Handler) WithProfile(service *profile.Service) *Handler {
	h.profile = service
	return h
}

func profileDeletionCommand(text string) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	command, _, _ := strings.Cut(strings.ToLower(fields[0]), "@")
	return command == "/delete_me"
}

func (h *Handler) handleProfileDeletion(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	if m.Chat.ID != m.From.ID || !profileDeletionCommand(m.Text) {
		return false
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	lang := h.language(reqCtx, m.From.ID)
	if h.profile == nil {
		h.send(reqCtx, b, m.Chat.ID, langText(textProfileDeleteFailed, textProfileDeleteFailedEN, lang))
		return true
	}
	token, err := h.profile.RequestDeletion(m.From.ID)
	if err != nil {
		h.logger.Warn("не удалось подготовить удаление профиля", "user_id", m.From.ID, "error", err)
		h.send(reqCtx, b, m.Chat.ID, langText(textProfileDeleteFailed, textProfileDeleteFailedEN, lang))
		return true
	}
	_, err = b.SendMessage(reqCtx, &bot.SendMessageParams{
		ChatID: m.Chat.ID,
		Text:   langText(textProfileDeleteConfirm, textProfileDeleteConfirmEN, lang),
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Text: langText(buttonProfileDelete, buttonProfileDeleteEN, lang), CallbackData: profileDeletePrefix + token},
			{Text: langText(buttonProfileCancel, buttonProfileCancelEN, lang), CallbackData: profileCancelPrefix + token},
		}}},
	})
	if err != nil {
		h.profile.TakeConfirmation(m.From.ID, token)
		h.logger.Warn("не удалось отправить подтверждение удаления", "user_id", m.From.ID, "error", err)
	}
	return true
}

func (h *Handler) handleProfileDeletionCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	token, confirm := strings.CutPrefix(q.Data, profileDeletePrefix)
	if !confirm {
		var ok bool
		token, ok = strings.CutPrefix(q.Data, profileCancelPrefix)
		if !ok {
			return false
		}
	}
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	lang := h.language(reqCtx, q.From.ID)
	m := q.Message.Message
	if h.profile == nil || m == nil || m.Chat.Type != models.ChatTypePrivate || m.Chat.ID != q.From.ID {
		h.answer(reqCtx, b, q.ID, langText(textProfileDeleteExpired, textProfileDeleteExpiredEN, lang), true)
		return true
	}
	if !confirm {
		if h.profile.TakeConfirmation(q.From.ID, token) {
			h.answer(reqCtx, b, q.ID, langText(textProfileDeleteCancelled, textProfileDeleteCancelledEN, lang), false)
			h.dropButtons(reqCtx, b, m)
		} else {
			h.answer(reqCtx, b, q.ID, langText(textProfileDeleteExpired, textProfileDeleteExpiredEN, lang), true)
		}
		return true
	}
	if err := h.profile.Delete(reqCtx, q.From.ID, token); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			h.answer(reqCtx, b, q.ID, langText(textProfileDeleteExpired, textProfileDeleteExpiredEN, lang), true)
		} else {
			h.logger.Warn("не удалось удалить профиль", "user_id", q.From.ID, "error", err)
			h.answer(reqCtx, b, q.ID, langText(textProfileDeleteFailed, textProfileDeleteFailedEN, lang), true)
		}
		return true
	}
	h.clearProfileDrafts(q.From.ID)
	h.answer(reqCtx, b, q.ID, "", false)
	h.dropButtons(reqCtx, b, m)
	h.send(reqCtx, b, q.From.ID, langText(textProfileDeleted, textProfileDeletedEN, lang))
	return true
}

func (h *Handler) clearProfileDrafts(userID int64) {
	h.clearPending(userID)
	h.forgetInvite(userID)

	h.undoMu.Lock()
	delete(h.undo, userID)
	h.undoMu.Unlock()

	h.quickRepeatMu.Lock()
	delete(h.quickRepeats, userID)
	h.quickRepeatMu.Unlock()

	h.balanceMu.Lock()
	for key, pending := range h.balanceChoices {
		if pending.userID == userID {
			delete(h.balanceChoices, key)
		}
	}
	h.balanceMu.Unlock()

	h.investPhotoMu.Lock()
	delete(h.investPhotoLatest, userID)
	for token, pending := range h.investPhotos {
		if pending.userID == userID {
			delete(h.investPhotos, token)
		}
	}
	h.investPhotoMu.Unlock()

	if s := h.feedbackDrafts; s != nil {
		s.mu.Lock()
		s.remove(userID)
		delete(s.expired, userID)
		delete(s.receipts, userID)
		s.mu.Unlock()
	}

	s := h.photoChoices
	s.mu.Lock()
	delete(s.awaiting, userID)
	for token, choice := range s.choices {
		if choice.message.From.ID == userID {
			delete(s.choices, token)
			delete(s.messages, photoKey(&choice.message))
		}
	}
	s.mu.Unlock()
}
