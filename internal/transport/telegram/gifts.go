package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/KostyaTarasov/task-expenses/internal/app/gift"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	giftStartPrefix    = "gift_"
	giftCallbackPrefix = "gift:"
)

func (h *Handler) WithGifts(service *gift.Service) *Handler {
	h.gifts = service
	return h
}

func (h *Handler) giftLink(token string) string {
	return "https://t.me/" + h.botUsername + "?start=" + giftStartPrefix + token
}

func (h *Handler) giftMessage(ctx context.Context, b *bot.Bot, message *models.Message) bool {
	if h.gifts == nil || h.botUsername == "" || h.service == nil || message.Chat.ID != message.From.ID {
		return false
	}
	request, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	command, arg, _ := strings.Cut(strings.TrimSpace(message.Text), " ")
	command, _, _ = strings.Cut(command, "@")
	arg = strings.TrimSpace(arg)
	userID := message.From.ID
	switch {
	case command == "/gift" && arg == "":
		h.clearPending(userID)
		h.sendGiftOwner(request, b, userID, "")
		return true
	case command == "/gift":
		h.clearPending(userID)
		h.createGift(request, b, message, arg)
		return true
	case command == "/start" && strings.HasPrefix(arg, giftStartPrefix):
		h.clearPending(userID)
		h.sendGiftGuest(request, b, userID, strings.TrimPrefix(arg, giftStartPrefix))
		return true
	}

	reply := message.ReplyToMessage
	if reply == nil || reply.From == nil || reply.From.ID != b.ID() || message.Text == "" || strings.HasPrefix(command, "/") {
		return false
	}
	if reply.Text == textGiftNamePrompt {
		h.createGift(request, b, message, message.Text)
		return true
	}
	if !strings.HasPrefix(reply.Text, textGiftAmountPrompt) {
		return false
	}
	for _, entity := range reply.Entities {
		prefix := h.giftLink("")
		if entity.Type == models.MessageEntityTypeTextLink && strings.HasPrefix(entity.URL, prefix) {
			h.claimGift(request, b, message, strings.TrimPrefix(entity.URL, prefix), reply.Text)
			return true
		}
	}
	h.send(request, b, userID, textGiftUnavailable)
	return true
}

func (h *Handler) createGift(ctx context.Context, b *bot.Bot, message *models.Message, title string) {
	userID := message.From.ID
	if err := h.service.UpsertUser(ctx, userID, fullName(message.From.FirstName, message.From.LastName)); err != nil {
		h.giftFailed(ctx, b, userID, err)
		return
	}
	currency, err := h.service.InputCurrency(ctx, userID)
	if err != nil {
		h.giftFailed(ctx, b, userID, err)
		return
	}
	collection, err := h.gifts.Create(ctx, userID, message.ID, title, currency.Code)
	switch {
	case err == nil:
		h.sendGiftOwner(ctx, b, userID, collection.Token)
	case errors.Is(err, domain.ErrGiftActive):
		h.sendGiftOwner(ctx, b, userID, "")
	case errors.Is(err, domain.ErrValidation):
		h.sendGiftPrompt(ctx, b, userID, textGiftNamePrompt, "")
	default:
		h.giftFailed(ctx, b, userID, err)
	}
}

func (h *Handler) claimGift(ctx context.Context, b *bot.Bot, message *models.Message, token, prompt string) {
	userID := message.From.ID
	amount, err := gift.ParseAmount(message.Text)
	if err != nil {
		h.sendGiftPrompt(ctx, b, userID, prompt, token)
		return
	}
	if err := h.service.UpsertUser(ctx, userID, fullName(message.From.FirstName, message.From.LastName)); err != nil {
		h.giftFailed(ctx, b, userID, err)
		return
	}
	notice, err := h.gifts.Claim(ctx, userID, token, message.ID, amount)
	if err != nil {
		h.giftFailed(ctx, b, userID, err)
		return
	}
	if notice.UserID != 0 {
		text := fmt.Sprintf(textGiftClaimNotice, notice.Title, truncateRunes(fullName(message.From.FirstName, message.From.LastName), 45),
			money(notice.Amount, notice.Currency))
		h.sendGiftCard(ctx, b, notice.UserID, text, [][]models.InlineKeyboardButton{{{
			Text: buttonGiftOpen, CallbackData: giftCallbackPrefix + "owner:" + token,
		}}})
	}
	h.sendGiftGuest(ctx, b, userID, token)
}

func (h *Handler) sendGiftOwner(ctx context.Context, b *bot.Bot, ownerID int64, token string) {
	view, err := h.gifts.Owner(ctx, ownerID, token)
	if errors.Is(err, domain.ErrGiftNotFound) {
		if token == "" {
			h.sendGiftCard(ctx, b, ownerID, textGiftEmpty, [][]models.InlineKeyboardButton{{{Text: buttonGiftCreate, CallbackData: giftCallbackPrefix + "new"}}})
		} else {
			h.send(ctx, b, ownerID, textGiftUnavailable)
		}
		return
	}
	if err != nil {
		h.giftFailed(ctx, b, ownerID, err)
		return
	}
	lines := []string{
		fmt.Sprintf(textGiftTitle, view.Title),
		fmt.Sprintf(textGiftTotal, money(view.Total, view.Currency)),
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(view.Pending)+2)
	if view.Closed {
		lines = append(lines, textGiftClosed)
	} else {
		link := h.giftLink(view.Token)
		lines = append(lines, fmt.Sprintf(textGiftShare, link))
		rows = append(rows, []models.InlineKeyboardButton{{Text: buttonGiftCopy, CopyText: &models.CopyTextButton{Text: link}}})
	}
	if len(view.Confirmed) > 0 {
		confirmed := []string{textGiftConfirmedList}
		for _, item := range view.Confirmed {
			confirmed = append(confirmed, fmt.Sprintf(textGiftConfirmedRow, giftParticipantName(item.Name), money(item.Amount, view.Currency)))
		}
		lines = append(lines, strings.Join(confirmed, "\n"))
	}
	for _, pending := range view.Pending {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         fmt.Sprintf(buttonGiftConfirm, giftParticipantName(pending.Name), money(pending.Amount, view.Currency)),
			CallbackData: giftCallbackPrefix + "confirm:" + view.Token + ":" + strconv.FormatInt(pending.ID, 10),
		}})
	}
	refresh := []models.InlineKeyboardButton{{Text: buttonGiftRefresh, CallbackData: giftCallbackPrefix + "owner:" + view.Token}}
	if !view.Closed {
		refresh = append(refresh, models.InlineKeyboardButton{Text: buttonGiftClose, CallbackData: giftCallbackPrefix + "close:" + view.Token})
	}
	rows = append(rows, refresh)
	h.sendGiftCard(ctx, b, ownerID, strings.Join(lines, "\n\n"), rows)
}

func giftParticipantName(name string) string {
	name = truncateRunes(strings.TrimSpace(name), 30)
	if name == "" {
		return textGiftAnonymous
	}
	return name
}

func (h *Handler) sendGiftGuest(ctx context.Context, b *bot.Bot, userID int64, token string) {
	view, err := h.gifts.Guest(ctx, userID, token)
	if errors.Is(err, domain.ErrGiftNotFound) {
		h.send(ctx, b, userID, textGiftUnavailable)
		return
	}
	if err != nil {
		h.giftFailed(ctx, b, userID, err)
		return
	}
	if view.OwnCollection {
		h.sendGiftOwner(ctx, b, userID, token)
		return
	}
	lines := []string{fmt.Sprintf(textGiftTitle, view.Title)}
	var rows [][]models.InlineKeyboardButton
	switch {
	case view.Contribution.Received:
		lines = append(lines, fmt.Sprintf(textGiftOwnReceived, money(view.Contribution.Amount, view.Currency)))
	case view.Contribution.ID != 0:
		lines = append(lines, fmt.Sprintf(textGiftOwnPending, money(view.Contribution.Amount, view.Currency)))
		rows = [][]models.InlineKeyboardButton{{{
			Text:         buttonGiftCancel,
			CallbackData: giftCallbackPrefix + "cancel:" + view.Token + ":" + strconv.FormatInt(view.Contribution.ID, 10),
		}}}
	case view.Closed:
		lines = append(lines, textGiftClosed)
	default:
		organizer := truncateRunes(strings.TrimSpace(view.OrganizerName), 80)
		if organizer != "" {
			lines = append(lines, fmt.Sprintf(textGiftOrganizer, organizer))
		}
		lines = append(lines, fmt.Sprintf(textGiftGuest, view.Currency))
		rows = [][]models.InlineKeyboardButton{{{Text: buttonGiftClaim, CallbackData: giftCallbackPrefix + "amount:" + view.Token}}}
	}
	h.sendGiftCard(ctx, b, userID, strings.Join(lines, "\n\n"), rows)
}

func (h *Handler) giftCallback(ctx context.Context, b *bot.Bot, query *models.CallbackQuery) bool {
	value, ok := strings.CutPrefix(query.Data, giftCallbackPrefix)
	if !ok {
		return false
	}
	request, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	message := query.Message.Message
	if h.gifts == nil || h.botUsername == "" || message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != query.From.ID {
		h.answer(request, b, query.ID, textGiftUnavailable, true)
		return true
	}

	action, key, _ := strings.Cut(value, ":")
	token, contribution, _ := strings.Cut(key, ":")
	userID := query.From.ID
	h.clearPending(userID)
	h.answer(request, b, query.ID, "", false)
	switch action {
	case "new":
		h.sendGiftPrompt(request, b, userID, textGiftNamePrompt, "")
	case "owner":
		if token != "" {
			h.sendGiftOwner(request, b, userID, token)
		}
	case "amount":
		view, err := h.gifts.Guest(request, userID, token)
		if err != nil || view.OwnCollection || view.Closed || view.Contribution.ID != 0 {
			h.sendGiftGuest(request, b, userID, token)
		} else {
			h.sendGiftPrompt(request, b, userID, textGiftAmountPrompt+fmt.Sprintf(textGiftAmountCurrency, view.Currency), token)
		}
	case "confirm", "cancel":
		id, err := strconv.ParseInt(contribution, 10, 64)
		if err != nil {
			h.send(request, b, userID, textGiftUnavailable)
			return true
		}
		if action == "confirm" {
			h.confirmGift(request, b, userID, token, id)
		} else if err := h.gifts.Cancel(request, userID, token, id); err != nil {
			h.giftFailed(request, b, userID, err)
		} else {
			h.dropButtons(request, b, message)
			h.sendGiftGuest(request, b, userID, token)
		}
	case "close":
		switch err := h.gifts.Close(request, userID, token); {
		case errors.Is(err, domain.ErrGiftNotFound):
			h.send(request, b, userID, textGiftUnavailable)
		case err != nil:
			h.giftFailed(request, b, userID, err)
		default:
			h.dropButtons(request, b, message)
			h.sendGiftOwner(request, b, userID, token)
		}
	default:
		h.send(request, b, userID, textGiftUnavailable)
	}
	return true
}

func (h *Handler) confirmGift(ctx context.Context, b *bot.Bot, ownerID int64, token string, contributionID int64) {
	notice, err := h.gifts.Confirm(ctx, ownerID, token, contributionID)
	if errors.Is(err, domain.ErrGiftNotFound) {
		h.send(ctx, b, ownerID, textGiftUnavailable)
		return
	}
	if err != nil {
		h.giftFailed(ctx, b, ownerID, err)
		return
	}
	if notice.UserID != 0 {
		h.send(ctx, b, notice.UserID, fmt.Sprintf(textGiftConfirmedNotice, notice.Title, money(notice.Amount, notice.Currency)))
	}
	h.sendGiftOwner(ctx, b, ownerID, token)
}

func (h *Handler) sendGiftPrompt(ctx context.Context, b *bot.Bot, userID int64, text, token string) {
	params := &bot.SendMessageParams{ChatID: userID, Text: text, ReplyMarkup: models.ForceReply{ForceReply: true}}
	if token != "" {
		params.Entities = []models.MessageEntity{{
			Type: models.MessageEntityTypeTextLink, Length: len(utf16.Encode([]rune(textGiftAmountPrompt))),
			URL: h.giftLink(token),
		}}
	}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Warn("не удалось отправить запрос данных для сбора", "user_id", userID, "error", err)
	}
}

func (h *Handler) sendGiftCard(ctx context.Context, b *bot.Bot, userID int64, text string, rows [][]models.InlineKeyboardButton) {
	disabled := true
	params := &bot.SendMessageParams{ChatID: userID, Text: text, LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled}}
	if len(rows) > 0 {
		params.ReplyMarkup = models.InlineKeyboardMarkup{InlineKeyboard: rows}
	}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Warn("не удалось отправить карточку сбора", "user_id", userID, "error", err)
	}
}

func (h *Handler) giftFailed(ctx context.Context, b *bot.Bot, userID int64, err error) {
	h.logger.Error("не удалось обработать сбор", "user_id", userID, "error", err)
	h.send(ctx, b, userID, textGiftFailed)
}
