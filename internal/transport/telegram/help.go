package telegram

import (
	"context"
	"net/url"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func helpRequest(text string) bool { _, ok := helpPageFor(text); return ok }
func helpPageFor(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == buttonHelp || text == "❔" || text == buttonHelpAlt {
		return "home", true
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

func (h *Handler) sendHelp(ctx context.Context, b *bot.Bot, chatID int64, page string) {
	text, ok := helpPages[page]
	if !ok {
		return
	}
	if page == "home" {
		text += textHelpTopicsFooter
	}
	if !h.sendHelpMessage(ctx, b, chatID, text, h.helpButtons(page, chatID)) || page != "home" || h.botUsername == "" || h.feedback == nil {
		return
	}
	invite := textHelpFeedbackUser
	if h.auth.IsAdmin(chatID) {
		invite = textHelpFeedbackAdmin
	}
	target := "https://t.me/" + url.PathEscape(h.botUsername) + "?start=feedback"
	h.sendHelpMessage(ctx, b, chatID, invite, [][]models.InlineKeyboardButton{{{Text: h.feedbackLabel(ctx, chatID), URL: target}}})
}

func (h *Handler) sendHelpMessage(ctx context.Context, b *bot.Bot, chatID int64, text string, rows [][]models.InlineKeyboardButton) bool {
	disabled := true
	params := &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled}, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}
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
		h.answer(ctx, b, q.ID, textHelpPrivateOnly, true)
		return true
	}
	if _, exists := helpPages[page]; !exists {
		h.answer(ctx, b, q.ID, textHelpCommandHint, true)
		return true
	}
	h.clearPending(q.From.ID)
	h.answer(ctx, b, q.ID, "", false)
	h.sendHelp(ctx, b, q.From.ID, page)
	return true
}

func (h *Handler) helpButtons(page string, chatID int64) [][]models.InlineKeyboardButton {
	topic := func(key, label string) models.InlineKeyboardButton {
		return models.InlineKeyboardButton{Text: label, CallbackData: "help:" + key}
	}
	if page != "home" {
		var rows [][]models.InlineKeyboardButton
		if page == "accounts" && h.startingBalancesEnabled() {
			rows = append(rows, []models.InlineKeyboardButton{startingBalancesButton()})
		}
		if page == "privacy" && strings.TrimSpace(h.panel) != "" {
			rows = append(rows, []models.InlineKeyboardButton{{Text: buttonHelpPrivacyPolicy, URL: strings.TrimRight(strings.TrimSpace(h.panel), "/") + "/privacy"}})
		}
		rows = append(rows, []models.InlineKeyboardButton{topic("home", buttonHelpBack)})
		return rows
	}
	rows := [][]models.InlineKeyboardButton{
		{topic("budget", buttonHelpBudget), topic("debts", buttonHelpDebts)},
		{topic("accounts", buttonHelpAccounts), topic("invest", buttonHelpInvest)},
		{topic("privacy", buttonHelpPrivacy), {Text: buttonHelpNotifications, CallbackData: notifShowCallback}},
	}
	if h.widgets != nil && h.auth.IsAdmin(chatID) {
		rows = append(rows, []models.InlineKeyboardButton{{Text: buttonHelpWidgets, CallbackData: widgetShowCallback}})
	}
	return rows
}
