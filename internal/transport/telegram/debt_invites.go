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
	if h.debts == nil {
		h.send(ctx, b, m.Chat.ID, textSectionUnavailable)
		return
	}
	if err := h.service.UpsertUser(ctx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.logger.Error("не удалось сохранить данные пользователя Telegram", "error", err)
		h.send(ctx, b, m.Chat.ID, textUnavailable)
		return
	}
	d, err := h.debts.Claim(ctx, token, m.From.ID)
	if err != nil {
		h.send(ctx, b, m.Chat.ID, h.userError(err, m.From.ID))
		return
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: m.Chat.ID, Text: inviteCard(d), ParseMode: models.ParseModeHTML, ReplyMarkup: inviteButtons(d)}); err != nil {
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

// offerInvite показывает, как отправить долг. Вызывающий держит inviteLock пользователя.
func (h *Handler) offerInvite(ctx context.Context, b *bot.Bot, chatID, userID, debtID int64, batch inviteBatch) {
	token, d, err := h.debts.CreateInvite(ctx, debtID, userID)
	if err != nil {
		h.sendWithMenu(ctx, b, chatID, h.userError(err, userID))
		h.continueBatch(ctx, b, chatID, userID, batch, 0)
		return
	}
	partners, err := h.debts.QuickPartners(ctx, debtID, userID)
	if err != nil {
		h.logger.Warn("не удалось подобрать частых собеседников", "error", err, "user_id", userID)
		partners = nil
	}
	// Кому уже ушла доля из этой же очереди, второй раз среди недавних не показываем.
	var fresh []domain.DebtPartner
	for _, partner := range partners {
		if !batch.excludes(partner.UserID) {
			fresh = append(fresh, partner)
		}
	}
	partners = fresh
	name, sum := html.EscapeString(d.Counterparty), html.EscapeString(debtSum(d))
	pick := debtID <= math.MaxInt32
	if !pick {
		h.offerInline(ctx, b, chatID, d, token, partners)
		h.continueBatch(ctx, b, chatID, userID, batch, 0)
		return
	}
	// Кому отправить, выбирается кнопками внизу: недавние — сразу в бот, из контактов — в бот, если
	// человек им пользуется, а иначе бот предложит приглашение ссылкой.
	matched := namedPartner(partners, d.Counterparty)
	if matched > 0 {
		partners = append([]domain.DebtPartner{partners[matched]}, append(partners[:matched:matched], partners[matched+1:]...)...)
	}
	if len(partners) > maxRecentPartners {
		partners = partners[:maxRecentPartners]
	}
	prompt := fmt.Sprintf(textInviteChoose, name, sum)
	if batch.total > 1 {
		prompt = fmt.Sprintf(textInviteBatch, batch.number, batch.total) + prompt
	}
	if len(partners) > 0 {
		prompt += textInviteChooseRecent
	}
	prompt += textInviteChooseContact
	if hasComments(d) {
		prompt += textInviteComments
	}
	// В вопросе над недавними только сумма: имя из записи легко спутать с подписью кнопки.
	invite := newPendingInvite(debtID, sum, prompt, partners)
	invite.batch = batch
	invite.listing = matched >= 0
	h.rememberInvite(userID, invite)
	h.sendInviteStep(ctx, b, chatID, invite)
}

// offerInline — запасной путь для долгов, чей id не помещается в кнопку контактов: недавние и ссылка
// приходят кнопками в сообщении, поэтому несколько таких долгов друг другу не мешают.
func (h *Handler) offerInline(ctx context.Context, b *bot.Bot, chatID int64, d domain.Debt, token string, partners []domain.DebtPartner) {
	link := h.inviteLink(token)
	name, sum := html.EscapeString(d.Counterparty), html.EscapeString(debtSum(d))
	if link == "" && len(partners) == 0 {
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	debtID := d.ID
	text := fmt.Sprintf(textInviteHowNoPick, name, sum)
	rows := make([][]models.InlineKeyboardButton, 0, len(partners)+1)
	for _, partner := range partners {
		rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf(buttonQuickSend, partnerTitle(partner)), CallbackData: sendCallback(debtID, partner.UserID)}})
	}
	if link != "" {
		rows = append(rows, []models.InlineKeyboardButton{shareButton(buttonInviteShare, invitePrefix+token)})
	}
	if len(rows) > 0 {
		header := fmt.Sprintf(textInviteShareTitle, name, sum)
		if len(partners) > 0 {
			header = fmt.Sprintf(textInviteQuick, name, sum)
		}
		if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: header, ParseMode: models.ParseModeHTML, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			return
		}
		text = ""
	}
	if hasComments(d) {
		text += textInviteComments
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
	// Очередь продолжается, только если контакт выбран для того долга, который бот сейчас предлагал.
	var batch inviteBatch
	if invite, ok := h.pendingInvite(m.From.ID); ok && m.UsersShared != nil && invite.debtID == int64(m.UsersShared.RequestID) {
		batch = invite.batch
	}
	h.forgetInvite(m.From.ID)
	shared := m.UsersShared
	if h.debts == nil || len(shared.Users) == 0 {
		h.sendWithMenu(ctx, b, m.Chat.ID, textBack)
		return
	}
	debtID, inviteeID := int64(shared.RequestID), shared.Users[0].UserID
	token, d, delivered, err := h.debts.InviteUser(ctx, debtID, m.From.ID, inviteeID)
	h.logger.Info("выбор контакта для долга", "user_id", m.From.ID, "id", debtID, "partner_id", inviteeID, "delivered", delivered, "error", errText(err))
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, h.userError(err, m.From.ID))
		h.retryInBatch(ctx, b, m.Chat.ID, m.From.ID, debtID, batch)
		return
	}
	h.reportInvite(ctx, b, m.Chat.ID, token, d, delivered)
	h.continueBatch(ctx, b, m.Chat.ID, m.From.ID, batch, inviteeID)
}

func (h *Handler) reportInvite(ctx context.Context, b *bot.Bot, chatID int64, token string, d domain.Debt, delivered bool) {
	defer h.askPaymentDetails(ctx, b, chatID, d)
	name := who(d, textEventAccount)
	if delivered {
		h.sendMenuMessage(ctx, b, chatID, fmt.Sprintf(textInviteSent, name), models.ParseModeHTML)
		return
	}
	text := fmt.Sprintf(textInviteNotSent, name)
	link := h.inviteLink(token)
	if link == "" {
		h.sendMenuMessage(ctx, b, chatID, text+textInviteNoLink, models.ParseModeHTML)
		return
	}
	// Первое сообщение возвращает основное меню, второе несёт кнопку: у одного сообщения не может быть обеих клавиатур.
	h.sendMenuMessage(ctx, b, chatID, text, models.ParseModeHTML)
	params := &bot.SendMessageParams{ChatID: chatID, Text: textInviteShare, ReplyMarkup: models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{{shareButton(buttonInviteShare, invitePrefix+token)}},
	}}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

// shareText — сообщение от имени отправителя второму человеку: без рода, чтобы подходило любому.
func shareText(d domain.Debt) string {
	due := ""
	if d.DueAt != nil {
		due = fmt.Sprintf(textShareDue, d.DueAt.Format("02.01.2006"))
	}
	format := textShareOwedToMe
	if d.Direction == domain.IOwe {
		format = textShareIOwe
	}
	return fmt.Sprintf(format, debtAmount(d.Remaining, d.Currency), due)
}

func (h *Handler) quickSend(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, message *models.Message, debtID, partnerID int64) {
	userID := q.From.ID
	token, d, delivered, err := h.debts.SendToPartner(ctx, debtID, userID, partnerID)
	h.logger.Info("нажатие кнопки долга", "user_id", userID, "action", cbDebtSend, "id", debtID, "partner_id", partnerID, "delivered", delivered, "error", errText(err))
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, userID), true)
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
		h.editCard(ctx, b, message, fmt.Sprintf(textInviteQuickDone, html.EscapeString(d.Counterparty), html.EscapeString(debtSum(d)), html.EscapeString(account)))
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

func namedPartner(partners []domain.DebtPartner, name string) int {
	want := normalizeTitle(name)
	if want == "" || domain.IsSplitPlaceholder(strings.TrimSpace(name)) {
		return -1
	}
	found := -1
	for i, partner := range partners {
		if normalizeTitle(partner.Label) != want && normalizeTitle(partner.Name) != want {
			continue
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	return found
}
