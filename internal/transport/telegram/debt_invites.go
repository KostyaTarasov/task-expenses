package telegram

import (
	"context"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func inviteToken(text string) (string, bool) {
	fields := strings.Fields(text)
	if len(fields) != 2 || strings.SplitN(strings.ToLower(fields[0]), "@", 2)[0] != "/start" || !strings.HasPrefix(fields[1], invitePrefix) {
		return "", false
	}
	return strings.TrimPrefix(fields[1], invitePrefix), true
}

func (h *Handler) claimInvite(ctx context.Context, b *bot.Bot, m *models.Message, token string) {
	lang := h.language(ctx, m.From.ID)
	if h.debts == nil {
		h.send(ctx, b, m.Chat.ID, langText(textSectionUnavailable, textSectionUnavailableEN, lang))
		return
	}
	if err := h.service.UpsertUser(ctx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.logger.Error("не удалось сохранить данные пользователя Telegram", "error", err)
		h.send(ctx, b, m.Chat.ID, langText(textUnavailable, textUnavailableEN, lang))
		return
	}
	d, err := h.debts.Claim(ctx, token, m.From.ID)
	if err != nil {
		h.send(ctx, b, m.Chat.ID, h.userError(err, m.From.ID, lang))
		return
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: m.Chat.ID, Text: inviteCard(d, lang), ParseMode: models.ParseModeHTML, ReplyMarkup: inviteButtons(d, lang)}); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

// offerInvites предлагает отправить долги, записанные одним сообщением, по очереди: клавиатура внизу одна.
func (h *Handler) offerInvites(ctx context.Context, b *bot.Bot, chatID, userID int64, ids []int64) {
	if len(ids) == 0 {
		return
	}
	release := h.inviteLock(userID)
	defer release()
	h.offerInvite(ctx, b, chatID, userID, ids[0], inviteBatch{next: ids[1:], number: 1, total: len(ids)})
}

func (h *Handler) offerInvite(ctx context.Context, b *bot.Bot, chatID, userID, debtID int64, batch inviteBatch) {
	var token string
	var d domain.Debt
	var err error
	lang := h.language(ctx, userID)
	if debtID > math.MaxInt32 && h.botUsername != "" {
		token, d, err = h.debts.CreateInvite(ctx, debtID, userID)
	} else {
		d, err = h.debts.DebtForInvite(ctx, debtID, userID)
	}
	if err != nil {
		h.sendWithMenu(ctx, b, chatID, h.userError(err, userID, lang))
		h.continueBatch(ctx, b, chatID, userID, batch, 0)
		return
	}
	partners, matched, err := h.debts.QuickPartners(ctx, debtID, userID)
	if err != nil {
		h.logger.Warn("не удалось подобрать частых собеседников", "error", err, "user_id", userID)
		partners = nil
	}
	showRecent := matched && len(partners) > 0 && !batch.excludes(partners[0].UserID)
	var fresh []domain.DebtPartner
	for _, partner := range partners {
		if !batch.excludes(partner.UserID) {
			fresh = append(fresh, partner)
		}
	}
	partners = fresh
	name, sum := html.EscapeString(d.Counterparty), html.EscapeString(debtSum(d, lang))
	if debtID > math.MaxInt32 {
		h.offerInline(ctx, b, chatID, d, token, partners, lang)
		h.continueBatch(ctx, b, chatID, userID, batch, 0)
		return
	}
	prefix := ""
	if batch.total > 1 {
		prefix = fmt.Sprintf(langText(textInviteBatch, textInviteBatchEN, lang), batch.number, batch.total)
	}
	note := ""
	if d.Comment != "" {
		note = "\n" + fmt.Sprintf(langText(textInviteCardNote, textInviteCardNoteEN, lang), html.EscapeString(d.Comment))
	}
	prompt := prefix + fmt.Sprintf(langText(textInviteChoose, textInviteChooseEN, lang), name, sum) + note
	recentPrompt := prefix + fmt.Sprintf(langText(textRecentPartners, textRecentPartnersEN, lang), sum) + note
	if len(partners) > 0 {
		prompt += langText(textInviteChooseRecent, textInviteChooseRecentEN, lang)
	}
	prompt += langText(textInviteChooseContact, textInviteChooseContactEN, lang)
	if hasComments(d) {
		prompt += langText(textInviteComments, textInviteCommentsEN, lang)
		recentPrompt += langText(textInviteComments, textInviteCommentsEN, lang)
	}
	invite := newPendingInvite(debtID, recentPrompt, prompt, lang, partners)
	invite.batch = batch
	invite.listing = showRecent
	h.rememberInvite(userID, invite)
	h.sendInviteStep(ctx, b, chatID, invite)
}

// offerInline — запасной путь для долгов, чей id не помещается в кнопку контактов: недавние и ссылка
// приходят кнопками в сообщении, поэтому несколько таких долгов друг другу не мешают.
func (h *Handler) offerInline(ctx context.Context, b *bot.Bot, chatID int64, d domain.Debt, token string, partners []domain.DebtPartner, lang string) {
	link := h.inviteLink(token)
	name, sum := html.EscapeString(d.Counterparty), html.EscapeString(debtSum(d, lang))
	if link == "" && len(partners) == 0 {
		h.sendWithMenu(ctx, b, chatID, langText(textMenuFailed, textMenuFailedEN, lang))
		return
	}
	debtID := d.ID
	text := fmt.Sprintf(langText(textInviteHowNoPick, textInviteHowNoPickEN, lang), name, sum)
	rows := make([][]models.InlineKeyboardButton, 0, len(partners)+1)
	for _, partner := range partners {
		rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf(buttonQuickSend, partnerTitle(partner)), CallbackData: sendCallback(debtID, partner.UserID)}})
	}
	if link != "" {
		rows = append(rows, []models.InlineKeyboardButton{shareButton(langText(buttonInviteShare, buttonInviteShareEN, lang), invitePrefix+token)})
	}
	if len(rows) > 0 {
		header := fmt.Sprintf(langText(textInviteShareTitle, textInviteShareTitleEN, lang), name, sum)
		if len(partners) > 0 {
			header = fmt.Sprintf(langText(textInviteQuick, textInviteQuickEN, lang), name, sum)
		}
		if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: header, ParseMode: models.ParseModeHTML, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			return
		}
		text = ""
	}
	if hasComments(d) {
		text += langText(textInviteComments, textInviteCommentsEN, lang)
	}
	text = strings.TrimLeft(text, "\n")
	if text == "" {
		return
	}
	disabled := true
	params := &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled}}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func (h *Handler) inviteShared(ctx context.Context, b *bot.Bot, m *models.Message) {
	release := h.inviteLock(m.From.ID)
	defer release()
	lang := h.language(ctx, m.From.ID)
	// Очередь продолжается, только если контакт выбран для того долга, который бот сейчас предлагал.
	var batch inviteBatch
	if invite, ok := h.pendingInvite(m.From.ID); ok && m.UsersShared != nil && invite.debtID == int64(m.UsersShared.RequestID) {
		batch = invite.batch
	}
	h.forgetInvite(m.From.ID)
	shared := m.UsersShared
	if h.debts == nil || len(shared.Users) == 0 {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textBack, textBackEN, lang))
		return
	}
	debtID, inviteeID := int64(shared.RequestID), shared.Users[0].UserID
	token, d, delivered, err := h.debts.InviteUser(ctx, debtID, m.From.ID, inviteeID)
	h.logger.Info("выбор контакта для долга", "user_id", m.From.ID, "id", debtID, "partner_id", inviteeID, "delivered", delivered, "error", errText(err))
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, h.userError(err, m.From.ID, lang))
		h.retryInBatch(ctx, b, m.Chat.ID, m.From.ID, debtID, batch)
		return
	}
	h.reportInvite(ctx, b, m.Chat.ID, token, d, delivered)
	h.continueBatch(ctx, b, m.Chat.ID, m.From.ID, batch, inviteeID)
}

func (h *Handler) reportInvite(ctx context.Context, b *bot.Bot, chatID int64, token string, d domain.Debt, delivered bool) {
	defer h.askPaymentDetails(ctx, b, chatID, d)
	lang := h.language(ctx, chatID)
	name := who(d, accountFormat(lang))
	if delivered {
		h.sendMenuMessage(ctx, b, chatID, lang, fmt.Sprintf(langText(textInviteSent, textInviteSentEN, lang), name), models.ParseModeHTML)
		return
	}
	text := fmt.Sprintf(langText(textInviteNotSent, textInviteNotSentEN, lang), name)
	link := h.inviteLink(token)
	if link == "" {
		h.sendMenuMessage(ctx, b, chatID, lang, text+langText(textInviteNoLink, textInviteNoLinkEN, lang), models.ParseModeHTML)
		return
	}
	// Первое сообщение возвращает основное меню, второе несёт кнопку: у одного сообщения не может быть обеих клавиатур.
	h.sendMenuMessage(ctx, b, chatID, lang, text, models.ParseModeHTML)
	params := &bot.SendMessageParams{ChatID: chatID, Text: langText(textInviteShare, textInviteShareEN, lang), ReplyMarkup: models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{{shareButton(langText(buttonInviteShare, buttonInviteShareEN, lang), invitePrefix+token)}},
	}}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

// shareText — сообщение от имени отправителя второму человеку: без рода, чтобы подходило любому.
func shareText(d domain.Debt, lang string) string {
	due := ""
	if d.DueAt != nil {
		due = fmt.Sprintf(langText(textShareDue, textShareDueEN, lang), d.DueAt.Format("02.01.2006"))
	}
	format := langText(textShareOwedToMe, textShareOwedToMeEN, lang)
	if d.Direction == domain.IOwe {
		format = langText(textShareIOwe, textShareIOweEN, lang)
	}
	return fmt.Sprintf(format, debtAmount(d.Remaining, d.Currency), due)
}

func (h *Handler) quickSend(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, message *models.Message, debtID, partnerID int64) {
	userID := q.From.ID
	lang := h.language(ctx, userID)
	token, d, delivered, err := h.debts.SendToPartner(ctx, debtID, userID, partnerID)
	h.logger.Info("нажатие кнопки долга", "user_id", userID, "action", cbDebtSend, "id", debtID, "partner_id", partnerID, "delivered", delivered, "error", errText(err))
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, userID, lang), true)
		return
	}
	h.answer(ctx, b, q.ID, "", false)
	chatID := userID
	if message != nil {
		chatID = message.Chat.ID
		account := d.Account
		if account == "" {
			account = d.Counterparty
		}
		h.editCard(ctx, b, message, fmt.Sprintf(langText(textInviteQuickDone, textInviteQuickDoneEN, lang), html.EscapeString(d.Counterparty), html.EscapeString(debtSum(d, lang)), html.EscapeString(account)))
	}
	h.reportInvite(ctx, b, chatID, token, d, delivered)
}

func partnerTitle(partner domain.DebtPartner) string {
	name := strings.TrimSpace(partner.Name)
	label := strings.TrimSpace(partner.Label)
	switch {
	case label == "" && name == "":
		return strconv.FormatInt(partner.UserID, 10)
	case label == "" || normalizeTitle(label) == normalizeTitle(name):
		if name == "" {
			return label
		}
		return name
	case name == "":
		return label
	}
	return label + " (" + name + ")"
}

func partnerTitles(partners []domain.DebtPartner) []string {
	titles := make([]string, len(partners))
	used := make(map[string]bool, len(partners))
	for i, partner := range partners {
		base := partnerTitle(partner)
		title := base
		for suffix := 2; used[title]; suffix++ {
			title = fmt.Sprintf(textPartnerTitleDup, base, suffix)
		}
		used[title] = true
		titles[i] = title
	}
	return titles
}

func normalizeTitle(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func sendCallback(debtID, partnerID int64) string {
	return cbDebtSend + ":" + strconv.FormatInt(debtID, 10) + ":" + strconv.FormatInt(partnerID, 10)
}

func parseSendCallback(data string) (int64, int64, bool) {
	parts := strings.Split(data, ":")
	if len(parts) != 3 || parts[0] != cbDebtSend {
		return 0, 0, false
	}
	debtID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || debtID <= 0 {
		return 0, 0, false
	}
	partnerID, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || partnerID <= 0 {
		return 0, 0, false
	}
	return debtID, partnerID, true
}

const (
	maxButtonRunes = 34
	minButtonName  = 4
)

func fitName(name string, build func(string) string) string {
	text := build(name)
	short := []rune(strings.TrimSpace(name))
	for len([]rune(text)) > maxButtonRunes && len(short) > minButtonName {
		short = short[:len(short)-1]
		text = build(strings.TrimSpace(string(short)) + "…")
	}
	return text
}
