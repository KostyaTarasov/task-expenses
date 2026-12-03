package telegram

import (
	"context"
	"html"
	"net/url"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func helpRequest(text string) bool { _, ok := helpPageFor(text); return ok }
func helpPageFor(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == buttonHelp || text == buttonHelpEN || text == "❔" || text == buttonHelpAlt {
		return "home", true
	}
	switch text {
	case buttonHelpBudget, buttonHelpBudgetEN:
		return "budget", true
	case buttonHelpDebts, buttonHelpDebtsEN:
		return "debts", true
	case buttonHelpAccounts, buttonHelpAccountsEN:
		return "accounts", true
	case buttonHelpInvest, buttonHelpInvestEN:
		return "invest", true
	case buttonHelpPrivacy, buttonHelpPrivacyEN:
		return "privacy", true
	}
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return "", false
	}
	command := strings.SplitN(strings.ToLower(fields[0]), "@", 2)[0]
	if command == "/help" {
		if len(fields) == 2 {
			if _, ok := helpPages[fields[1]]; ok {
				return fields[1], true
			}
		}
		return "home", true
	}
	page := ""
	if command == "/start" && len(fields) == 2 && strings.HasPrefix(fields[1], "help_") {
		page = strings.TrimPrefix(fields[1], "help_")
	} else if strings.HasPrefix(command, "/help_") {
		page = strings.TrimPrefix(command, "/help_")
	}
	if _, ok := helpPages[page]; ok {
		return page, true
	}
	return "", false
}

const buttonHelpAlt = "Помощь ❔"

var helpPages = map[string]string{
	"home":     textHelpHome,
	"budget":   textHelpBudget,
	"debts":    textHelpDebts,
	"accounts": textHelpAccounts,
	"invest":   textHelpInvest,
	"privacy":  textHelpPrivacy,
}

func (h *Handler) rememberHelpTopic(userID int64, topic bool) {
	h.helpBackMu.Lock()
	defer h.helpBackMu.Unlock()
	if h.helpBack == nil {
		h.helpBack = make(map[int64]bool)
	}
	if topic {
		h.helpBack[userID] = true
	} else {
		delete(h.helpBack, userID)
	}
}

func (h *Handler) leavingHelpTopic(userID int64) bool {
	h.helpBackMu.Lock()
	defer h.helpBackMu.Unlock()
	ok := h.helpBack[userID]
	delete(h.helpBack, userID)
	return ok
}

func (h *Handler) sendHelp(ctx context.Context, b *bot.Bot, chatID int64, page string) {
	lang := h.language(ctx, chatID)
	text, ok := helpText(page, lang)
	if !ok {
		return
	}
	h.rememberHelpTopic(chatID, page != "home")
	if page == "home" {
		text += langText(textHelpTopicsFooter, textHelpTopicsFooterEN, lang)
		if h.botUsername != "" && h.feedback != nil {
			invite := langText(textHelpFeedbackUser, textHelpFeedbackUserEN, lang)
			if h.auth.IsAdmin(chatID) {
				invite = langText(textHelpFeedbackAdmin, textHelpFeedbackAdminEN, lang)
			}
			target := "https://t.me/" + url.PathEscape(h.botUsername) + "?start=feedback"
			text += "\n\n" + invite + "\n<a href=\"" + html.EscapeString(target) + "\">" + h.feedbackLabel(ctx, chatID, lang) + "</a>"
		}
	}
	if page == "privacy" && strings.TrimSpace(h.panel) != "" {
		link := strings.TrimRight(strings.TrimSpace(h.panel), "/") + "/privacy"
		text += "\n\n<a href=\"" + html.EscapeString(link) + "\">" + langText(buttonHelpPrivacyPolicy, buttonHelpPrivacyPolicyEN, lang) + "</a>"
	}
	h.sendHelpMessage(ctx, b, chatID, text, h.helpKeyboard(ctx, page, chatID))
}

func helpText(page, lang string) (string, bool) {
	switch page {
	case "home":
		return langText(textHelpHome, textHelpHomeEN, lang), true
	case "budget":
		return langText(textHelpBudget, textHelpBudgetEN, lang), true
	case "debts":
		return langText(textHelpDebts, textHelpDebtsEN, lang), true
	case "accounts":
		return langText(textHelpAccounts, textHelpAccountsEN, lang), true
	case "invest":
		return langText(textHelpInvest, textHelpInvestEN, lang), true
	case "privacy":
		return langText(textHelpPrivacy, textHelpPrivacyEN, lang), true
	}
	return "", false
}

func (h *Handler) sendHelpMessage(ctx context.Context, b *bot.Bot, chatID int64, text string, keyboard models.ReplyKeyboardMarkup) bool {
	disabled := true
	params := &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled}, ReplyMarkup: keyboard}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить справку", "error", err)
		return false
	}
	return true
}

func (h *Handler) handleHelpCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	page, ok := strings.CutPrefix(q.Data, "help:")
	if !ok {
		return false
	}
	if q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate || q.Message.Message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, langText(textHelpPrivateOnly, textHelpPrivateOnlyEN, h.language(ctx, q.From.ID)), true)
		return true
	}
	if _, exists := helpPages[page]; !exists {
		h.answer(ctx, b, q.ID, langText(textHelpCommandHint, textHelpCommandHintEN, h.language(ctx, q.From.ID)), true)
		return true
	}
	h.clearPending(q.From.ID)
	h.answer(ctx, b, q.ID, "", false)
	h.sendHelp(ctx, b, q.From.ID, page)
	return true
}

func (h *Handler) helpKeyboard(ctx context.Context, page string, chatID int64) models.ReplyKeyboardMarkup {
	lang := h.language(ctx, chatID)
	var rows [][]models.KeyboardButton
	if page == "home" {
		notifButton := langText(buttonHelpNotifications, buttonHelpNotificationsEN, lang)
		if h.service != nil {
			if enabled, err := h.service.NotificationsEnabled(ctx, chatID); err == nil && !enabled {
				notifButton = langText(buttonNotificationsOff, buttonNotificationsOffEN, lang)
			}
		}
		rows = [][]models.KeyboardButton{
			{{Text: langText(buttonHelpBudget, buttonHelpBudgetEN, lang)}, {Text: langText(buttonHelpDebts, buttonHelpDebtsEN, lang)}},
			{{Text: langText(buttonHelpAccounts, buttonHelpAccountsEN, lang)}, {Text: langText(buttonHelpInvest, buttonHelpInvestEN, lang)}},
			{{Text: langText(buttonHelpPrivacy, buttonHelpPrivacyEN, lang)}, {Text: notifButton}},
		}
		if h.auth.IsAdmin(chatID) {
			rows = append(rows, []models.KeyboardButton{{Text: langText(buttonHelpSettings, buttonHelpSettingsEN, lang)}})
		}
		rows = append(rows, []models.KeyboardButton{{Text: langText(buttonLanguage, buttonLanguageEN, lang)}})
		rows = append(rows, []models.KeyboardButton{{Text: langText(buttonBack, buttonBackEN, lang)}})
	} else {
		if page == "accounts" && h.startingBalancesEnabled() {
			rows = append(rows, []models.KeyboardButton{{Text: langText(buttonStartingBalances, buttonStartingBalancesEN, lang)}})
		}
		rows = append(rows, []models.KeyboardButton{{Text: langText(buttonBack, buttonBackEN, lang)}})
	}
	return models.ReplyKeyboardMarkup{Keyboard: rows, ResizeKeyboard: true, IsPersistent: true}
}

func (h *Handler) settingsKeyboard(lang string) models.ReplyKeyboardMarkup {
	var rows [][]models.KeyboardButton
	if h.widgets != nil {
		rows = append(rows, []models.KeyboardButton{{Text: langText(buttonHelpWidgets, buttonHelpWidgetsEN, lang)}})
	}
	rows = append(rows, []models.KeyboardButton{{Text: langText(buttonBack, buttonBackEN, lang)}})
	return models.ReplyKeyboardMarkup{Keyboard: rows, ResizeKeyboard: true, IsPersistent: true}
}

func (h *Handler) notificationHelpKeyboard(enabled bool, lang string) models.ReplyKeyboardMarkup {
	toggle := langText(buttonDigestOn, buttonDigestOnEN, lang)
	if enabled {
		toggle = langText(buttonDigestOff, buttonDigestOffEN, lang)
	}
	return models.ReplyKeyboardMarkup{
		Keyboard:       [][]models.KeyboardButton{{{Text: toggle}}, {{Text: langText(buttonBack, buttonBackEN, lang)}}},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func (h *Handler) sendHelpNotifications(ctx context.Context, b *bot.Bot, userID int64, lang string) {
	h.rememberHelpTopic(userID, true)
	enabled, err := h.service.NotificationsEnabled(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось получить состояние уведомлений", "error", err, "user_id", userID)
		h.sendWithMenu(ctx, b, userID, langText(textMenuFailed, textMenuFailedEN, lang))
		return
	}
	text := formatNotificationsScreen(enabled, lang)
	h.sendHelpMessage(ctx, b, userID, text, h.notificationHelpKeyboard(enabled, lang))
}

func (h *Handler) toggleNotifications(ctx context.Context, userID int64, name string) (bool, error) {
	enabled, err := h.service.NotificationsEnabled(ctx, userID)
	if err != nil {
		return false, err
	}
	if enabled {
		if err := h.service.SetNotificationZone(ctx, userID, ""); err != nil {
			return false, err
		}
		return false, nil
	}
	zone, err := h.service.EffectiveNotificationZone(ctx, userID)
	if err != nil {
		return false, err
	}
	if err := h.service.UpsertUser(ctx, userID, name); err != nil {
		return false, err
	}
	if err := h.service.SetNotificationZone(ctx, userID, zone); err != nil {
		return false, err
	}
	return true, nil
}

func (h *Handler) handleHelpAction(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	if m.Chat.ID != m.From.ID {
		return false
	}
	userID := m.From.ID
	lang := h.language(ctx, userID)
	switch m.Text {
	case buttonBack, buttonBackEN:
		if !h.leavingHelpTopic(userID) {
			return false
		}
		h.sendHelp(ctx, b, userID, "home")
		return true
	case buttonHelpNotifications, buttonNotificationsOff, buttonHelpNotificationsEN, buttonNotificationsOffEN:
		if h.service == nil {
			return false
		}
		h.clearPending(userID)
		requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		enabled, err := h.toggleNotifications(requestCtx, userID, fullName(m.From.FirstName, m.From.LastName))
		if err != nil {
			h.logger.Warn("не удалось переключить уведомления", "user_id", userID, "error", err)
			h.send(requestCtx, b, userID, langText(textDigestUpdateFailed, textDigestUpdateFailedEN, lang))
			return true
		}
		text := langText(textDigestTurnedOff, textDigestTurnedOffEN, lang)
		if enabled {
			text = langText(textDigestTurnedOn, textDigestTurnedOnEN, lang)
		}
		h.sendHelpMessage(requestCtx, b, userID, text, h.helpKeyboard(requestCtx, "home", userID))
		return true
	case buttonHelpSettings, buttonHelpSettingsEN:
		if !h.auth.IsAdmin(userID) {
			return false
		}
		h.clearPending(userID)
		h.rememberHelpTopic(userID, true)
		h.sendHelpMessage(ctx, b, userID, langText(textHelpSettingsHeader, textHelpSettingsHeaderEN, lang), h.settingsKeyboard(lang))
		return true
	case buttonHelpWidgets, buttonHelpWidgetsEN:
		if h.widgets == nil || !h.auth.IsAdmin(userID) {
			return false
		}
		settings, err := h.widgets.Settings(ctx, userID)
		if err != nil {
			h.logger.Warn("не удалось загрузить режим карточек", "user_id", userID, "error", err)
			return true
		}
		h.sendWidgetSettings(ctx, b, userID, settings, lang)
		return true
	case buttonLanguage, buttonLanguageEN:
		current := h.language(ctx, userID)
		newLang := domain.LanguageRussian
		if current != domain.LanguageEnglish {
			newLang = domain.LanguageEnglish
		}
		requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		h.setLanguageAndCurrency(requestCtx, userID, newLang)
		h.sendHelp(ctx, b, userID, "home")
		return true
	case buttonStartingBalances, buttonStartingBalancesEN:
		if !h.startingBalancesEnabled() {
			return false
		}
		h.clearPending(userID)
		requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
		defer cancel()
		h.startStartingBalances(requestCtx, b, userID)
		return true
	}
	return false
}
