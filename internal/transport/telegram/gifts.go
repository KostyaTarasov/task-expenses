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
	userID := message.From.ID
	if _, ok := h.pendingGiftInvite(userID); ok && message.UsersShared == nil {
		h.forgetGiftInvite(userID)
		h.sendMenu(request, b, userID)
		if message.Text == buttonBack || message.Text == buttonBackEN {
			return true
		}
	}
	command, arg, _ := strings.Cut(strings.TrimSpace(message.Text), " ")
	command, _, _ = strings.Cut(command, "@")
	arg = strings.TrimSpace(arg)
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
		if prompt, ok := h.pendingGiftPrompt(userID); ok && message.Text != "" && !strings.HasPrefix(command, "/") && actionFor(message.Text) == actionNone {
			h.forgetGiftPrompt(userID)
			if _, ok := giftAmountPrompt(prompt.text); ok {
				h.claimGift(request, b, message, prompt.token, prompt.text)
			} else {
				h.createGift(request, b, message, message.Text)
			}
			return true
		}
		return false
	}
	h.forgetGiftPrompt(userID)
	if reply.Text == textGiftNamePrompt || reply.Text == textGiftNamePromptEN {
		h.createGift(request, b, message, message.Text)
		return true
	}
	if _, ok := giftAmountPrompt(reply.Text); !ok {
		return false
	}
	for _, entity := range reply.Entities {
		prefix := h.giftLink("")
		if entity.Type == models.MessageEntityTypeTextLink && strings.HasPrefix(entity.URL, prefix) {
			h.claimGift(request, b, message, strings.TrimPrefix(entity.URL, prefix), reply.Text)
			return true
		}
	}
	h.sendWithMenu(request, b, userID, langText(textGiftUnavailable, textGiftUnavailableEN, h.language(request, userID)))
	return true
}

func giftAmountPrompt(text string) (string, bool) {
	for _, prompt := range []string{textGiftAmountPrompt, textGiftAmountPromptEN} {
		if strings.HasPrefix(text, prompt) {
			return prompt, true
		}
	}
	return "", false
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
		h.sendGiftPrompt(ctx, b, userID, langText(textGiftNamePrompt, textGiftNamePromptEN, h.language(ctx, userID)), "")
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
		lang := h.language(ctx, notice.UserID)
		text := fmt.Sprintf(langText(textGiftClaimNotice, textGiftClaimNoticeEN, lang), notice.Title, truncateRunes(fullName(message.From.FirstName, message.From.LastName), 45),
			money(notice.Amount, notice.Currency))
		h.sendGiftCard(ctx, b, notice.UserID, text, [][]models.InlineKeyboardButton{{{
			Text: langText(buttonGiftOpen, buttonGiftOpenEN, lang), CallbackData: giftCallbackPrefix + "owner:" + token,
		}}})
	}
	h.sendGiftGuest(ctx, b, userID, token)
}

func (h *Handler) sendGiftOwner(ctx context.Context, b *bot.Bot, ownerID int64, token string) {
	lang := h.language(ctx, ownerID)
	view, err := h.gifts.Owner(ctx, ownerID, token)
	if errors.Is(err, domain.ErrGiftNotFound) {
		if token == "" {
			h.sendGiftCard(ctx, b, ownerID, langText(textGiftEmpty, textGiftEmptyEN, lang), [][]models.InlineKeyboardButton{{{Text: langText(buttonGiftCreate, buttonGiftCreateEN, lang), CallbackData: giftCallbackPrefix + "new"}}})
		} else {
			h.sendWithMenu(ctx, b, ownerID, langText(textGiftUnavailable, textGiftUnavailableEN, lang))
		}
		return
	}
	if err != nil {
		h.giftFailed(ctx, b, ownerID, err)
		return
	}
	lines := []string{
		fmt.Sprintf(textGiftTitle, view.Title),
		fmt.Sprintf(langText(textGiftTotal, textGiftTotalEN, lang), money(view.Total, view.Currency)),
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(view.Pending)+3)
	if view.Closed {
		lines = append(lines, langText(textGiftClosed, textGiftClosedEN, lang))
	} else {
		link := h.giftLink(view.Token)
		lines = append(lines, langText(textGiftShare, textGiftShareEN, lang))
		rows = append(rows, []models.InlineKeyboardButton{{Text: langText(buttonGiftCopy, buttonGiftCopyEN, lang), CopyText: &models.CopyTextButton{Text: link}}})
		rows = append(rows, []models.InlineKeyboardButton{{Text: langText(buttonGiftInvite, buttonGiftInviteEN, lang), CallbackData: giftCallbackPrefix + "invite:" + view.Token}})
	}
	if len(view.Confirmed) > 0 {
		confirmed := []string{langText(textGiftConfirmedList, textGiftConfirmedListEN, lang)}
		for _, item := range view.Confirmed {
			confirmed = append(confirmed, fmt.Sprintf(textGiftConfirmedRow, giftParticipantName(item.Name, lang), money(item.Amount, view.Currency)))
		}
		lines = append(lines, strings.Join(confirmed, "\n"))
	}
	for _, pending := range view.Pending {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         fmt.Sprintf(langText(buttonGiftConfirm, buttonGiftConfirmEN, lang), giftParticipantName(pending.Name, lang), money(pending.Amount, view.Currency)),
			CallbackData: giftCallbackPrefix + "confirm:" + view.Token + ":" + strconv.FormatInt(pending.ID, 10),
		}})
	}
	if !view.Closed {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: langText(buttonGiftRefresh, buttonGiftRefreshEN, lang), CallbackData: giftCallbackPrefix + "owner:" + view.Token},
			{Text: langText(buttonGiftClose, buttonGiftCloseEN, lang), CallbackData: giftCallbackPrefix + "close:" + view.Token},
		})
	}
	h.sendGiftCard(ctx, b, ownerID, strings.Join(lines, "\n\n"), rows)
	h.sendMenu(ctx, b, ownerID)
}

func giftParticipantName(name, lang string) string {
	name = truncateRunes(strings.TrimSpace(name), 30)
	if name == "" {
		return langText(textGiftAnonymous, textGiftAnonymousEN, lang)
	}
	return name
}

func (h *Handler) sendGiftGuest(ctx context.Context, b *bot.Bot, userID int64, token string) {
	lang := h.language(ctx, userID)
	view, err := h.gifts.Guest(ctx, userID, token)
	if errors.Is(err, domain.ErrGiftNotFound) {
		h.sendWithMenu(ctx, b, userID, langText(textGiftUnavailable, textGiftUnavailableEN, lang))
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
		lines = append(lines, fmt.Sprintf(langText(textGiftOwnReceived, textGiftOwnReceivedEN, lang), money(view.Contribution.Amount, view.Currency)))
	case view.Contribution.ID != 0:
		lines = append(lines, fmt.Sprintf(langText(textGiftOwnPending, textGiftOwnPendingEN, lang), money(view.Contribution.Amount, view.Currency)))
		rows = [][]models.InlineKeyboardButton{{{
			Text:         langText(buttonGiftCancel, buttonGiftCancelEN, lang),
			CallbackData: giftCallbackPrefix + "cancel:" + view.Token + ":" + strconv.FormatInt(view.Contribution.ID, 10),
		}}}
	case view.Closed:
		lines = append(lines, langText(textGiftClosed, textGiftClosedEN, lang))
	default:
		organizer := truncateRunes(strings.TrimSpace(view.OrganizerName), 80)
		if organizer != "" {
			lines = append(lines, fmt.Sprintf(langText(textGiftOrganizer, textGiftOrganizerEN, lang), organizer))
		}
		lines = append(lines, fmt.Sprintf(langText(textGiftGuest, textGiftGuestEN, lang), view.Currency))
		rows = [][]models.InlineKeyboardButton{{{Text: langText(buttonGiftClaim, buttonGiftClaimEN, lang), CallbackData: giftCallbackPrefix + "amount:" + view.Token}}}
	}
	h.sendGiftCard(ctx, b, userID, strings.Join(lines, "\n\n"), rows)
	h.sendMenu(ctx, b, userID)
}

func (h *Handler) giftCallback(ctx context.Context, b *bot.Bot, query *models.CallbackQuery) bool {
	value, ok := strings.CutPrefix(query.Data, giftCallbackPrefix)
	if !ok {
		return false
	}
	request, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	message := query.Message.Message
	lang := h.language(request, query.From.ID)
	if h.gifts == nil || h.botUsername == "" || message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != query.From.ID {
		h.answer(request, b, query.ID, langText(textGiftUnavailable, textGiftUnavailableEN, lang), true)
		return true
	}

	action, key, _ := strings.Cut(value, ":")
	token, contribution, _ := strings.Cut(key, ":")
	userID := query.From.ID
	h.clearPending(userID)
	h.answer(request, b, query.ID, "", false)
	switch action {
	case "new":
		h.sendGiftPrompt(request, b, userID, langText(textGiftNamePrompt, textGiftNamePromptEN, lang), "")
	case "owner":
		h.sendGiftOwner(request, b, userID, token)
	case "invite":
		h.sendGiftInvite(request, b, userID, token)
	case "amount":
		view, err := h.gifts.Guest(request, userID, token)
		if err != nil || view.OwnCollection || view.Closed || view.Contribution.ID != 0 {
			h.sendGiftGuest(request, b, userID, token)
		} else {
			h.sendGiftPrompt(request, b, userID, langText(textGiftAmountPrompt, textGiftAmountPromptEN, lang)+fmt.Sprintf(langText(textGiftAmountCurrency, textGiftAmountCurrencyEN, lang), view.Currency), token)
		}
	case "confirm", "cancel":
		id, err := strconv.ParseInt(contribution, 10, 64)
		if err != nil {
			h.sendWithMenu(request, b, userID, langText(textGiftUnavailable, textGiftUnavailableEN, lang))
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
			h.sendWithMenu(request, b, userID, langText(textGiftUnavailable, textGiftUnavailableEN, lang))
		case err != nil:
			h.giftFailed(request, b, userID, err)
		default:
			h.dropButtons(request, b, message)
			h.sendGiftOwner(request, b, userID, token)
		}
	default:
		h.sendWithMenu(request, b, userID, langText(textGiftUnavailable, textGiftUnavailableEN, lang))
	}
	return true
}

func (h *Handler) confirmGift(ctx context.Context, b *bot.Bot, ownerID int64, token string, contributionID int64) {
	notice, err := h.gifts.Confirm(ctx, ownerID, token, contributionID)
	if errors.Is(err, domain.ErrGiftNotFound) {
		h.sendWithMenu(ctx, b, ownerID, langText(textGiftUnavailable, textGiftUnavailableEN, h.language(ctx, ownerID)))
		return
	}
	if err != nil {
		h.giftFailed(ctx, b, ownerID, err)
		return
	}
	if notice.UserID != 0 {
		h.send(ctx, b, notice.UserID, fmt.Sprintf(langText(textGiftConfirmedNotice, textGiftConfirmedNoticeEN, h.language(ctx, notice.UserID)), notice.Title, money(notice.Amount, notice.Currency)))
	}
	h.sendGiftOwner(ctx, b, ownerID, token)
}

func (h *Handler) sendGiftPrompt(ctx context.Context, b *bot.Bot, userID int64, text, token string) {
	params := &bot.SendMessageParams{ChatID: userID, Text: text, ReplyMarkup: models.ForceReply{ForceReply: true}}
	if prompt, ok := giftAmountPrompt(text); ok && token != "" {
		params.Entities = []models.MessageEntity{{
			Type: models.MessageEntityTypeTextLink, Length: len(utf16.Encode([]rune(prompt))),
			URL: h.giftLink(token),
		}}
	}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Warn("не удалось отправить запрос данных для сбора", "user_id", userID, "error", err)
		return
	}
	h.rememberGiftPrompt(userID, pendingGiftPrompt{token: token, text: text})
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
	h.sendWithMenu(ctx, b, userID, langText(textGiftFailed, textGiftFailedEN, h.language(ctx, userID)))
}

type pendingGiftInvite struct {
	token     string
	requestID int32
}

func (h *Handler) pendingGiftInvite(userID int64) (pendingGiftInvite, bool) {
	h.giftInvitesMu.Lock()
	defer h.giftInvitesMu.Unlock()
	invite, ok := h.giftInvites[userID]
	return invite, ok
}

func (h *Handler) rememberGiftInvite(userID int64, invite pendingGiftInvite) {
	h.giftInvitesMu.Lock()
	defer h.giftInvitesMu.Unlock()
	if h.giftInvites == nil {
		h.giftInvites = map[int64]pendingGiftInvite{}
	}
	h.giftInvites[userID] = invite
}

func (h *Handler) forgetGiftInvite(userID int64) {
	h.giftInvitesMu.Lock()
	defer h.giftInvitesMu.Unlock()
	delete(h.giftInvites, userID)
}

type pendingGiftPrompt struct {
	token string
	text  string
}

func (h *Handler) pendingGiftPrompt(userID int64) (pendingGiftPrompt, bool) {
	h.giftPromptsMu.Lock()
	defer h.giftPromptsMu.Unlock()
	prompt, ok := h.giftPrompts[userID]
	return prompt, ok
}

func (h *Handler) rememberGiftPrompt(userID int64, prompt pendingGiftPrompt) {
	h.giftPromptsMu.Lock()
	defer h.giftPromptsMu.Unlock()
	if h.giftPrompts == nil {
		h.giftPrompts = map[int64]pendingGiftPrompt{}
	}
	h.giftPrompts[userID] = prompt
}

func (h *Handler) forgetGiftPrompt(userID int64) {
	h.giftPromptsMu.Lock()
	defer h.giftPromptsMu.Unlock()
	delete(h.giftPrompts, userID)
}

func (h *Handler) sendGiftInvite(ctx context.Context, b *bot.Bot, userID int64, token string) {
	lang := h.language(ctx, userID)
	view, err := h.gifts.Owner(ctx, userID, token)
	if errors.Is(err, domain.ErrGiftNotFound) {
		h.sendWithMenu(ctx, b, userID, langText(textGiftUnavailable, textGiftUnavailableEN, lang))
		return
	}
	if err != nil {
		h.giftFailed(ctx, b, userID, err)
		return
	}
	if view.Closed {
		h.sendWithMenu(ctx, b, userID, langText(textGiftClosed, textGiftClosedEN, lang))
		return
	}
	requestID := int32(h.giftInviteSeq.Add(1))
	h.rememberGiftInvite(userID, pendingGiftInvite{token: token, requestID: requestID})
	keyboard := models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: langText(buttonPickContact, buttonPickContactEN, lang), RequestUsers: &models.KeyboardButtonRequestUsers{RequestID: requestID, MaxQuantity: 1, RequestName: true}}},
			{{Text: langText(buttonBack, buttonBackEN, lang)}},
		},
		ResizeKeyboard:  true,
		OneTimeKeyboard: true,
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: userID, Text: fmt.Sprintf(langText(textGiftInvite, textGiftInviteEN, lang), view.Title), ReplyMarkup: keyboard}); err != nil {
		h.logger.Warn("не удалось показать выбор контакта для сбора", "user_id", userID, "error", err)
	}
}

func (h *Handler) giftContactsShared(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	if m.UsersShared == nil {
		return false
	}
	invite, ok := h.pendingGiftInvite(m.From.ID)
	if !ok || invite.requestID != int32(m.UsersShared.RequestID) {
		return false
	}
	h.forgetGiftInvite(m.From.ID)
	view, err := h.gifts.Owner(ctx, m.From.ID, invite.token)
	if err != nil || len(m.UsersShared.Users) == 0 {
		h.sendMenu(ctx, b, m.Chat.ID)
		return true
	}
	link := h.giftLink(view.Token)
	h.sendMenu(ctx, b, m.Chat.ID)
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: m.Chat.ID, Text: fmt.Sprintf(langText(textGiftInviteSent, textGiftInviteSentEN, h.language(ctx, m.From.ID)), view.Title, link)}); err != nil {
		h.logger.Warn("не удалось отправить приглашение для сбора", "user_id", m.From.ID, "error", err)
	}
	return true
}

func (h *Handler) sendMenu(ctx context.Context, b *bot.Bot, userID int64) {
	h.sendWithMenu(ctx, b, userID, langText(textMenuRestored, textMenuRestoredEN, h.language(ctx, userID)))
}
