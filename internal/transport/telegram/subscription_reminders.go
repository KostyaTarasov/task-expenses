package telegram

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/subscription"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const subscriptionDeletePrefix = "sub:del:"

func (h *Handler) WithSubscriptions(service *subscription.Service) *Handler {
	h.subscriptions = service
	return h
}

func (h *Handler) subscriptionReminderCommand(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	args := strings.Fields(m.Text)
	if len(args) == 0 {
		return false
	}
	command, _, _ := strings.Cut(args[0], "@")
	if command != "/subscription" || m.Chat.ID != m.From.ID {
		return false
	}
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	lang := h.language(requestCtx, m.From.ID)
	if h.subscriptions == nil || h.service == nil {
		h.send(requestCtx, b, m.Chat.ID, langText(textSubscriptionFailed, textSubscriptionFailedEN, lang))
		return true
	}
	h.clearPending(m.From.ID)
	switch {
	case len(args) == 1:
		h.sendSubscriptionReminders(requestCtx, b, m.From.ID, lang)
	case len(args) < 3:
		h.send(requestCtx, b, m.Chat.ID, langText(textSubscriptionHelp, textSubscriptionHelpEN, lang))
	default:
		if err := h.service.UpsertUser(requestCtx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
			h.logger.Warn("не удалось сохранить пользователя для подписок", "user_id", m.From.ID, "error", err)
			h.send(requestCtx, b, m.Chat.ID, langText(textSubscriptionFailed, textSubscriptionFailedEN, lang))
			return true
		}
		name := strings.Join(args[2:], " ")
		zone := ""
		if len(args) >= 4 && looksLikeExplicitZone(args[2]) {
			if canonical, _, err := domain.ParseTimeZone(args[2]); err == nil {
				zone = canonical
				name = strings.Join(args[3:], " ")
			}
		}
		if zone == "" {
			var err error
			zone, err = h.service.EffectiveNotificationZone(requestCtx, m.From.ID)
			if err != nil {
				h.logger.Warn("не удалось определить часовой пояс для подписок", "user_id", m.From.ID, "error", err)
				h.send(requestCtx, b, m.Chat.ID, langText(textSubscriptionFailed, textSubscriptionFailedEN, lang))
				return true
			}
		}
		reminder, err := h.subscriptions.Save(requestCtx, m.From.ID, name, args[1], zone)
		if err != nil {
			if errors.Is(err, domain.ErrValidation) {
				h.send(requestCtx, b, m.Chat.ID, langText(textSubscriptionInvalid, textSubscriptionInvalidEN, lang)+"\n\n"+langText(textSubscriptionHelp, textSubscriptionHelpEN, lang))
			} else {
				h.logger.Warn("не удалось установить напоминание о подписке", "user_id", m.From.ID, "error", err)
				h.send(requestCtx, b, m.Chat.ID, langText(textSubscriptionFailed, textSubscriptionFailedEN, lang))
			}
			return true
		}
		text := fmt.Sprintf(langText(textSubscriptionSaved, textSubscriptionSavedEN, lang), reminder.Name, reminder.DueOn.Format(domain.DateLayout), zoneLabel(reminder.Zone, h.service.Now()))
		if reminder.Sent {
			text += "\n" + langText(textSubscriptionAlreadySent, textSubscriptionAlreadySentEN, lang)
		}
		h.send(requestCtx, b, m.Chat.ID, text)
	}
	return true
}

func looksLikeExplicitZone(token string) bool {
	upper := strings.ToUpper(token)
	return strings.Contains(token, "/") || upper == "UTC" || strings.HasPrefix(upper, "UTC+") || strings.HasPrefix(upper, "UTC-")
}

func (h *Handler) sendSubscriptionReminders(ctx context.Context, b *bot.Bot, userID int64, lang string) {
	items, err := h.subscriptions.List(ctx, userID)
	if err != nil {
		h.logger.Warn("не удалось получить список напоминаний о подписках", "user_id", userID, "error", err)
		h.send(ctx, b, userID, langText(textSubscriptionFailed, textSubscriptionFailedEN, lang))
		return
	}
	h.send(ctx, b, userID, langText(textSubscriptionHelp, textSubscriptionHelpEN, lang))
	now := h.service.Now()
	for page := range slices.Chunk(items, 10) {
		lines := make([]string, 0, len(page))
		buttons := make([][]models.InlineKeyboardButton, 0, len(page))
		for _, item := range page {
			lines = append(lines, fmt.Sprintf(langText(textSubscriptionRow, textSubscriptionRowEN, lang), item.Name, item.DueOn.Format(domain.DateLayout), zoneLabel(item.Zone, now)))
			buttons = append(buttons, []models.InlineKeyboardButton{{
				Text: fmt.Sprintf(langText(buttonSubscriptionDelete, buttonSubscriptionDeleteEN, lang), item.Name), CallbackData: fmt.Sprintf("%s%d:%d", subscriptionDeletePrefix, item.ID, item.Version),
			}})
		}
		if _, err := b.SendMessage(ctx, &bot.SendMessageParams{
			ChatID: userID, Text: strings.Join(lines, "\n"), ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: buttons},
		}); err != nil {
			h.logger.Warn("не удалось показать список напоминаний о подписках", "user_id", userID, "error", err)
			return
		}
	}
}

func (h *Handler) subscriptionReminderCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	data, ok := strings.CutPrefix(q.Data, subscriptionDeletePrefix)
	if !ok {
		return false
	}
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	lang := h.language(requestCtx, q.From.ID)
	m := q.Message.Message
	idText, versionText, _ := strings.Cut(data, ":")
	id, idErr := strconv.ParseInt(idText, 10, 64)
	version, versionErr := strconv.ParseInt(versionText, 10, 64)
	if h.subscriptions == nil || m == nil || m.Chat.Type != models.ChatTypePrivate || m.Chat.ID != q.From.ID || idErr != nil || versionErr != nil {
		h.answer(requestCtx, b, q.ID, langText(textSubscriptionStale, textSubscriptionStaleEN, lang), true)
		return true
	}
	if err := h.subscriptions.Delete(requestCtx, q.From.ID, id, version); err != nil {
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrValidation) {
			h.answer(requestCtx, b, q.ID, langText(textSubscriptionStale, textSubscriptionStaleEN, lang), true)
		} else {
			h.logger.Warn("не удалось удалить напоминание о подписке", "user_id", q.From.ID, "error", err)
			h.answer(requestCtx, b, q.ID, langText(textSubscriptionFailed, textSubscriptionFailedEN, lang), true)
		}
		return true
	}
	h.answer(requestCtx, b, q.ID, langText(textSubscriptionRemoved, textSubscriptionRemovedEN, lang), false)
	h.dropButtons(requestCtx, b, m)
	h.sendSubscriptionReminders(requestCtx, b, q.From.ID, lang)
	return true
}

func (n *Notifier) NotifySubscriptionReminder(ctx context.Context, reminder domain.SubscriptionReminder) error {
	lang := n.userLang(ctx, reminder.UserID)
	if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: reminder.UserID, Text: fmt.Sprintf(langText(textSubscriptionReminder, textSubscriptionReminderEN, lang), reminder.DueOn.Format(domain.DateLayout), reminder.Name),
	}); err != nil {
		return deliveryError(err)
	}
	return nil
}

func (h *Handler) RunSubscriptionReminders(ctx context.Context, notifier *Notifier) {
	if h.subscriptions == nil {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		runCtx, cancel := context.WithTimeout(ctx, time.Minute)
		err := h.subscriptions.SendReminders(runCtx, notifier)
		cancel()
		if err != nil && ctx.Err() == nil {
			h.logger.Warn("не удалось обработать напоминания о подписках", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
