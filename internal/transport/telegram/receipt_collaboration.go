package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const receiptCollaborationPrefix = "rc:"
const receiptBoundPrefix = "r:"
const receiptNewCallback = "receipt:new"
const receiptListCallback = "receipt:list"

func (h *Handler) receiptListCommand(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	if text := strings.TrimSpace(m.Text); text != buttonReceipts && strings.SplitN(strings.ToLower(text), "@", 2)[0] != "/receipts" {
		return false
	}
	h.clearPending(m.From.ID)
	h.sendReceiptList(ctx, b, m.Chat.ID, m.From.ID)
	return true
}

func (h *Handler) handleReceiptListCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if q.Data != receiptListCallback {
		return false
	}
	h.answer(ctx, b, q.ID, "", false)
	if q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate {
		return true
	}
	h.clearPending(q.From.ID)
	h.sendReceiptList(ctx, b, q.From.ID, q.From.ID)
	return true
}

func (h *Handler) sendReceiptList(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	if h.receipts == nil {
		h.sendWithMenu(ctx, b, chatID, "Совместные чеки пока недоступны.")
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	views, err := h.receipts.ListCollaborations(requestCtx, userID)
	if err != nil {
		h.sendWithMenu(ctx, b, chatID, "Не удалось загрузить совместные чеки. Попробуйте /receipts позже.")
		return
	}
	text := "🧾 Чеки\n\nНовый чек: пришлите фото чека — бот прочитает позиции и предложит, как разделить. Без фото — кнопка «✍️ Новый чек вручную»."
	if len(views) > 0 {
		text += "\n\nНезавершённые чеки — откройте нужный, чтобы выбрать своё или посмотреть ответы:"
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(views)+1)
	for _, view := range views {
		title := fmt.Sprintf("№%s · %s · %s %s · %s", view.ReceiptID[len(view.ReceiptID)-6:], view.Input.Date.String(), view.Total, view.Input.Currency, view.PayerName)
		rows = append(rows, []models.InlineKeyboardButton{{Text: title, CallbackData: collectionCallback(view, "open")}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: "✍️ Новый чек вручную", CallbackData: receiptNewCallback}})
	if _, err := b.SendMessage(requestCtx, &bot.SendMessageParams{ChatID: chatID, Text: text, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось показать совместные чеки", "error", err)
	}
}

func (h *Handler) handleNewReceiptCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if q.Data != receiptNewCallback {
		return false
	}
	h.answer(ctx, b, q.ID, "", false)
	if q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate {
		return true
	}
	h.createReceiptDraft(ctx, b, &models.Message{From: &q.From, Chat: q.Message.Message.Chat}, nil)
	return true
}

func receiptCallback(id, action string) string { return receiptCollaborationPrefix + id + ":" + action }

func collectionCallback(view domain.ReceiptCollaborationView, action string) string {
	if action == "send" {
		action = "s:" + strconv.FormatInt(view.Revision, 36)
	}
	if strings.HasPrefix(action, "add:") {
		id, err := strconv.ParseInt(strings.TrimPrefix(action, "add:"), 10, 64)
		if err != nil {
			return ""
		}
		action = "a:" + strconv.FormatInt(id, 36)
	}
	return receiptBoundPrefix + view.ReceiptID + ":" + strconv.FormatInt(view.CallbackVersion, 36) + ":" + action
}

func (h *Handler) receiptEditorLink(ctx context.Context, userID int64, id string) (string, error) {
	if h.auth == nil || h.panel == "" {
		return "", fmt.Errorf("редактор чеков пока недоступен")
	}
	token, err := h.auth.IssueLogin(ctx, userID)
	if err != nil {
		return "", err
	}
	return h.panel + "/api/auth/login?" + url.Values{"token": {token}, "next": {"/#receipt=" + id}}.Encode(), nil
}

func (h *Handler) receiptApp(id string) string {
	app := h.panelApp()
	if app == "" {
		return ""
	}
	return app + "?" + url.Values{"receipt": {id}}.Encode()
}

func (h *Handler) receiptEditorButton(ctx context.Context, userID int64, id string) (models.InlineKeyboardButton, error) {
	if app := h.receiptApp(id); app != "" && h.auth != nil {
		return models.InlineKeyboardButton{WebApp: &models.WebAppInfo{URL: app}}, nil
	}
	link, err := h.receiptEditorLink(ctx, userID, id)
	return models.InlineKeyboardButton{URL: link}, err
}

func (h *Handler) sendReceiptModes(ctx context.Context, b *bot.Bot, m *models.Message, draft domain.ReceiptDraft, text string) {
	editor, err := h.receiptEditorButton(ctx, m.From.ID, draft.ID)
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, "Чек создан, но редактор пока не удалось открыть. Попробуйте позже.")
		return
	}
	editor.Text = "Распределю сам"
	revision := strconv.FormatInt(draft.Revision, 36)
	rows := [][]models.InlineKeyboardButton{
		{{Text: "Поровну", CallbackData: receiptCallback(draft.ID, "mode:equal:"+revision)}},
		{{Text: "Каждый укажет сумму", CallbackData: receiptCallback(draft.ID, "mode:amounts:"+revision)}},
		{{Text: "Каждый выбирает своё", CallbackData: receiptCallback(draft.ID, "mode:items:"+revision)}},
		{editor},
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: m.Chat.ID, Text: text + "\n\nКак разделить чек? Сначала выберите способ, затем людей. Перед отправкой участникам проверьте позиции и суммы в редакторе.", ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось предложить способ разделения чека", "error", err)
	}
}

func (h *Handler) receiptCollaborationResult(ctx context.Context, b *bot.Bot, m *models.Message, id string) bool {
	view, err := h.receipts.Collaboration(ctx, id, m.From.ID)
	if err != nil {
		return false
	}
	if err := h.service.UpsertUser(ctx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, textUnavailable)
		return true
	}
	if view.Owner && view.State != "setup" && view.State != "collecting" {
		if draft, getErr := h.receipts.Get(ctx, id, m.From.ID); getErr == nil && draft.Status == "committed" {
			h.sendSharedReceiptDebts(ctx, b, m.Chat.ID, m.From.ID, draft)
			return true
		}
	}
	h.sendReceiptCollaboration(ctx, b, m.Chat.ID, m.From.ID, view)
	return true
}

func (h *Handler) sendReceiptCollaboration(ctx context.Context, b *bot.Bot, chatID, userID int64, view domain.ReceiptCollaborationView) {
	if view.Owner && view.State == "committed" {
		draft, err := h.receipts.Get(ctx, view.ReceiptID, userID)
		if err != nil {
			h.sendWithMenu(ctx, b, chatID, h.userError(err, userID))
			return
		}
		h.sendSharedReceiptDebts(ctx, b, chatID, userID, draft)
		return
	}
	editor, err := h.receiptEditorButton(ctx, userID, view.ReceiptID)
	if err != nil {
		h.sendWithMenu(ctx, b, chatID, "Не удалось открыть чек. Попробуйте позже нажать его кнопку ещё раз.")
		return
	}
	text := html.EscapeString(fmt.Sprintf("🧾 Чек №%s · %s · %s %s", view.ReceiptID[len(view.ReceiptID)-6:], view.Input.Date.String(), view.Total, view.Input.Currency))
	if view.PayerName != "" {
		text += "\nОплатил: " + html.EscapeString(view.PayerName)
	}
	var rows [][]models.InlineKeyboardButton
	if !view.Owner {
		text += "\nВыберите свои блюда или укажите сумму в редакторе. Ответ относится только к этому чеку. Обычные сообщения и другие долги можно отправлять как всегда."
		editor.Text = "Выбрать своё"
		rows = append(rows, []models.InlineKeyboardButton{editor})
	} else {
		people, peopleErr := h.receipts.Recipients(ctx, view.ReceiptID, userID)
		if peopleErr != nil {
			h.sendWithMenu(ctx, b, chatID, h.userError(peopleErr, userID))
			return
		}
		bySlot := map[int]domain.ReceiptRecipient{}
		unsent, waiting := 0, 0
		for _, person := range people {
			bySlot[person.Slot] = person
			if !person.Notified {
				unsent++
			}
		}
		for _, participant := range view.Participants {
			status := "ждём ответа"
			if participant.Status == "submitted" {
				status = "ответил"
				if view.Mode == "equal" {
					status = "доля рассчитана"
				}
			}
			name := html.EscapeString(participant.Name)
			_, guest := bySlot[participant.Slot]
			if guest && participant.Status != "submitted" {
				waiting++
			}
			if !guest && view.Mode != "equal" && participant.Status != "submitted" {
				status = "плательщик, отвечать не обязательно"
			}
			if person, ok := bySlot[participant.Slot]; ok {
				name = fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, person.UserID, name)
			}
			text += "\n• " + name + " — " + status
		}
		if view.State == "setup" {
			text += "\n\nДобавьте людей, проверьте суммы и сборы в редакторе. Затем отправьте приглашения. Ничего ещё не отправлено и долги не созданы."
			if view.Mode == "equal" && len(view.Participants) > 1 {
				text += "\nПоровну можно разделить сразу, без приглашений: я покажу доли и сохраню только после вашего подтверждения."
				rows = append(rows, []models.InlineKeyboardButton{{Style: "success", Text: "⚡ Разделить поровну сейчас", CallbackData: collectionCallback(view, "eq:"+strconv.FormatInt(view.Revision, 36))}})
			}
			rows = append(rows, []models.InlineKeyboardButton{{Text: "Недавние", CallbackData: collectionCallback(view, "recent")}, {Text: "Из контактов", CallbackData: collectionCallback(view, "contacts")}})
			editor.Text = "✏️ Позиции и суммы"
			rows = append(rows, []models.InlineKeyboardButton{editor})
			rows = append(rows, []models.InlineKeyboardButton{{Text: "Отправить участникам", CallbackData: collectionCallback(view, "send")}})
		} else if view.State == "collecting" {
			text += "\n\nДолг каждого записывается сразу после его ответа. Когда ответят все, чек сохранится сам, а я пришлю итог. Бот продолжает работать как обычно."
			editor.Text = "Выбрать своё и проверить ответы"
			rows = append(rows, []models.InlineKeyboardButton{editor})
			if unsent > 0 {
				rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf("📨 Отправить приглашения, кому ещё не ушли (%d)", unsent), CallbackData: collectionCallback(view, "send")}})
			}
			if waiting > 0 {
				rows = append(rows, []models.InlineKeyboardButton{{Text: "🔔 Напомнить участнику", CallbackData: collectionCallback(view, "resends")}})
			}
		} else {
			text += "\n\nСбор ответов завершён. Проверьте итоговые доли и подтвердите сохранение в редакторе."
			editor.Text = "Проверить итог"
			rows = append(rows, []models.InlineKeyboardButton{editor})
		}
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось открыть совместный чек", "error", err)
	}
}

func (h *Handler) handleReceiptCollaborationCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	bound := strings.HasPrefix(q.Data, receiptBoundPrefix)
	if !bound && !strings.HasPrefix(q.Data, receiptCollaborationPrefix) {
		return false
	}
	parts := strings.Split(q.Data, ":")
	var generation int64
	if bound {
		if len(parts) < 4 {
			h.answer(ctx, b, q.ID, "Кнопка устарела. Откройте /receipts.", true)
			return true
		}
		var parseErr error
		generation, parseErr = strconv.ParseInt(parts[2], 36, 64)
		if parseErr != nil {
			h.answer(ctx, b, q.ID, "Кнопка устарела. Откройте /receipts.", true)
			return true
		}
		parts = append(parts[:2], parts[3:]...)
		if parts[2] == "s" {
			parts[2] = "send"
		}
		if parts[2] == "mode" {
			h.answer(ctx, b, q.ID, "Кнопка устарела.", true)
			return true
		}
		if parts[2] == "a" && len(parts) == 4 {
			id, err := strconv.ParseInt(parts[3], 36, 64)
			if err != nil {
				h.answer(ctx, b, q.ID, "Кнопка устарела.", true)
				return true
			}
			parts[2], parts[3] = "add", strconv.FormatInt(id, 10)
		}
	}
	if h.receipts == nil || len(parts) < 3 || !receipt.ValidID(parts[1]) || q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate || q.Message.Message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, "Откройте чек в личном чате с ботом.", true)
		return true
	}
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	id, action := parts[1], parts[2]
	var view domain.ReceiptCollaborationView
	var err error
	if action == "mode" && len(parts) == 5 {
		revision, parseErr := strconv.ParseInt(parts[4], 36, 64)
		if parseErr != nil {
			h.answer(ctx, b, q.ID, "Выбор устарел. Откройте чек ещё раз.", true)
			return true
		}
		view, err = h.receipts.StartCollaboration(requestCtx, id, q.From.ID, revision, parts[3])
	} else {
		view, err = h.receipts.Collaboration(requestCtx, id, q.From.ID)
	}
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, q.From.ID), true)
		return true
	}
	if bound && generation != view.CallbackVersion || !bound && action != "mode" && action != "open" {
		h.answer(ctx, b, q.ID, "Кнопка устарела. Откройте нужный чек через /receipts.", true)
		return true
	}
	requestCtx = receipt.WithCollaborationGeneration(requestCtx, view.CallbackVersion)
	if action != "open" && !view.Owner {
		h.answer(ctx, b, q.ID, "Это действие доступно плательщику.", true)
		return true
	}
	switch action {
	case "mode", "open":
		h.answer(ctx, b, q.ID, "", false)
		h.sendReceiptCollaboration(requestCtx, b, q.From.ID, q.From.ID, view)
	case "debt":
		if len(parts) != 4 || view.State != "committed" {
			h.answer(ctx, b, q.ID, "Сначала сохраните проверенные итоговые доли.", true)
			return true
		}
		slot, parseErr := strconv.Atoi(parts[3])
		if parseErr != nil || slot <= 0 {
			h.answer(ctx, b, q.ID, "Участник недоступен.", true)
			return true
		}
		h.answer(ctx, b, q.ID, "", false)
		h.sendSharedReceiptDebt(requestCtx, b, q.From.ID, id, slot)
	case "eq", "eqok":
		retry := action == "eqok" && view.State == "review" && view.Mode == "equal"
		if len(parts) != 4 || view.Mode != "equal" || view.State != "setup" && !retry {
			h.answer(ctx, b, q.ID, "Чек изменился. Откройте актуальную карточку через /receipts.", true)
			return true
		}
		revision, parseErr := strconv.ParseInt(parts[3], 36, 64)
		if parseErr != nil || revision != view.Revision && !retry {
			h.answer(ctx, b, q.ID, "Участники или чек изменились. Откройте актуальную карточку и проверьте доли ещё раз.", true)
			return true
		}
		if action == "eq" {
			preview, previewErr := h.receipts.EqualPreview(requestCtx, id, q.From.ID, revision)
			if previewErr != nil {
				h.answer(ctx, b, q.ID, h.userError(previewErr, q.From.ID), true)
				return true
			}
			h.answer(ctx, b, q.ID, "", false)
			h.sendEqualSplitPreview(requestCtx, b, q.From.ID, view, preview)
			return true
		}
		if _, splitErr := h.receipts.SplitEqually(requestCtx, id, q.From.ID, revision); splitErr != nil {
			h.answer(ctx, b, q.ID, h.userError(splitErr, q.From.ID), true)
			return true
		}
		h.answer(ctx, b, q.ID, "Чек сохранён", false)
		h.sendAllSharedReceiptDebts(requestCtx, b, q.From.ID, id)
	case "debtall":
		if view.State != "committed" {
			h.answer(ctx, b, q.ID, "Сначала сохраните проверенные итоговые доли.", true)
			return true
		}
		h.answer(ctx, b, q.ID, "", false)
		h.sendAllSharedReceiptDebts(requestCtx, b, q.From.ID, id)
	case "recent":
		h.answer(ctx, b, q.ID, "", false)
		h.receiptRecentPartners(requestCtx, b, q.From.ID, view)
	case "contacts":
		requestID, requestErr := h.receipts.ContactRequest(requestCtx, id, q.From.ID)
		if requestErr != nil {
			h.answer(ctx, b, q.ID, h.userError(requestErr, q.From.ID), true)
			return true
		}
		h.answer(ctx, b, q.ID, "", false)
		keyboard := models.ReplyKeyboardMarkup{Keyboard: [][]models.KeyboardButton{{{Text: "Выбрать участников чека", RequestUsers: &models.KeyboardButtonRequestUsers{RequestID: requestID, MaxQuantity: 9, RequestName: true}}}, {{Text: buttonBack}}}, ResizeKeyboard: true, OneTimeKeyboard: true}
		if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: q.From.ID, Text: "Выберите людей для чека №" + id[len(id)-6:] + ". Пока приглашения не отправляются. Вернуться к этому чеку можно по его карточке.", ReplyMarkup: keyboard}); err != nil {
			h.logger.Warn("не удалось предложить контакты чека", "error", err)
		}
	case "add":
		if len(parts) != 4 {
			h.answer(ctx, b, q.ID, "Выбор устарел.", true)
			return true
		}
		partnerID, parseErr := strconv.ParseInt(parts[3], 10, 64)
		if parseErr != nil || h.debts == nil {
			h.answer(ctx, b, q.ID, "Выберите человека из контактов.", true)
			return true
		}
		partners, listErr := h.debts.RecentPartners(requestCtx, q.From.ID)
		if listErr != nil {
			h.answer(ctx, b, q.ID, "Не удалось загрузить недавних участников.", true)
			return true
		}
		found := false
		for _, partner := range partners {
			if partner.UserID != partnerID {
				continue
			}
			found = true
			name := partner.Name
			if name == "" {
				name = partner.Label
			}
			view, err = h.receipts.AddCollaborationParticipant(requestCtx, id, q.From.ID, view.Revision, partnerID, name)
			break
		}
		if !found {
			h.answer(ctx, b, q.ID, "Этого человека больше нет среди недавних. Выберите его из контактов.", true)
			return true
		}
		if err != nil {
			h.answer(ctx, b, q.ID, h.userError(err, q.From.ID), true)
			return true
		}
		h.answer(ctx, b, q.ID, "Участник добавлен; приглашение пока не отправлено.", false)
		h.sendReceiptCollaboration(requestCtx, b, q.From.ID, q.From.ID, view)
	case "send":
		if view.State == "setup" {
			if len(parts) != 4 {
				h.answer(ctx, b, q.ID, "Состав участников изменился. Откройте актуальную карточку.", true)
				return true
			}
			expected, parseErr := strconv.ParseInt(parts[3], 36, 64)
			if parseErr != nil || expected != view.Revision {
				h.answer(ctx, b, q.ID, "Состав участников или чек изменились. Проверьте актуальную карточку.", true)
				return true
			}
		}
		if view.State == "setup" {
			view, err = h.receipts.PublishCollaboration(requestCtx, id, q.From.ID, view.Revision)
			if err != nil {
				h.answer(ctx, b, q.ID, h.userError(err, q.From.ID), true)
				return true
			}
		}
		h.answer(ctx, b, q.ID, "", false)
		h.sendReceiptInvitations(requestCtx, b, q.From.ID, view)
	case "resend":
		if len(parts) != 4 || view.State != "collecting" {
			h.answer(ctx, b, q.ID, "Сбор ответов уже завершён.", true)
			return true
		}
		slot, parseErr := strconv.Atoi(parts[3])
		if parseErr != nil {
			h.answer(ctx, b, q.ID, "Откройте актуальную карточку чека.", true)
			return true
		}
		recipients, listErr := h.receipts.Recipients(requestCtx, id, q.From.ID)
		if listErr != nil {
			h.answer(ctx, b, q.ID, h.userError(listErr, q.From.ID), true)
			return true
		}
		for _, person := range recipients {
			if person.Slot != slot {
				continue
			}
			if !h.deliverReceiptInvitation(requestCtx, b, q.From.ID, view, person, true) {
				h.answer(ctx, b, q.ID, "Не удалось доставить — ниже ссылка, чтобы передать её вручную.", false)
				return true
			}
			h.answer(ctx, b, q.ID, "🔔 Напоминание отправлено: "+person.Name, false)
			if message := q.Message.Message; message != nil {
				h.editCard(requestCtx, b, message, "🔔 Напоминание про чек №"+id[len(id)-6:]+" отправлено: "+html.EscapeString(person.Name)+". Когда ответит, его долг запишется сам.")
			}
			return true
		}
		h.answer(ctx, b, q.ID, "Участник недоступен.", true)
	case "resends":
		if view.State != "collecting" {
			h.answer(ctx, b, q.ID, "Сбор ответов уже завершён.", true)
			return true
		}
		recipients, listErr := h.receipts.Recipients(requestCtx, id, q.From.ID)
		if listErr != nil {
			h.answer(ctx, b, q.ID, h.userError(listErr, q.From.ID), true)
			return true
		}
		answered := map[int]bool{}
		for _, participant := range view.Participants {
			answered[participant.Slot] = participant.Status == "submitted"
		}
		var rows [][]models.InlineKeyboardButton
		for _, person := range recipients {
			if !answered[person.Slot] {
				rows = append(rows, []models.InlineKeyboardButton{{Text: "🔔 " + person.Name, CallbackData: collectionCallback(view, "resend:"+strconv.Itoa(person.Slot))}})
			}
		}
		if len(rows) == 0 {
			h.answer(ctx, b, q.ID, "Все участники уже ответили.", true)
			return true
		}
		h.answer(ctx, b, q.ID, "", false)
		if _, err := b.SendMessage(requestCtx, &bot.SendMessageParams{ChatID: q.From.ID, Text: "Кому напомнить про чек №" + id[len(id)-6:] + "? Здесь только те, кто ещё не ответил; напоминание придёт только выбранному человеку.", ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
			h.logger.Warn("не удалось предложить повторное приглашение", "error", err)
		}
	default:
		h.answer(ctx, b, q.ID, "Откройте актуальную карточку чека.", true)
	}
	return true
}

func sharedReceiptDebt(draft domain.ReceiptDraft, person domain.ReceiptRecipient) (domain.Debt, bool) {
	if draft.Result == nil {
		return domain.Debt{}, false
	}
	var matched domain.Debt
	count := 0
	for _, debt := range draft.Result.Debts {
		if debt.Counterparty == person.Name && debt.Amount > 0 {
			matched = debt
			count++
		}
	}
	return matched, count == 1
}

func (h *Handler) sendSharedReceiptDebts(ctx context.Context, b *bot.Bot, chatID, owner int64, draft domain.ReceiptDraft) {
	view, err := h.receipts.Collaboration(ctx, draft.ID, owner)
	if err != nil {
		h.sendWithMenu(ctx, b, chatID, h.userError(err, owner))
		return
	}
	people, err := h.receipts.Recipients(ctx, draft.ID, owner)
	if err != nil {
		h.sendWithMenu(ctx, b, chatID, h.userError(err, owner))
		return
	}
	text := "🧾 Чек сохранён. Получатели уже выбраны: отправьте долги всем сразу или по одному."
	var rows [][]models.InlineKeyboardButton
	var recorded []string
	unsent := 0
	for _, person := range people {
		debt, ok := sharedReceiptDebt(draft, person)
		if !ok {
			continue
		}
		if h.debts != nil {
			if current, err := h.debts.Get(ctx, debt.ID, owner); err == nil && current.Status == domain.DebtPersonal {
				unsent++
			} else if err == nil && current.Status == domain.DebtConfirmed {
				recorded = append(recorded, person.Name+" — "+debtSum(current))
				continue
			}
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: "Отправить долг: " + person.Name + " · " + debtSum(debt), CallbackData: collectionCallback(view, "debt:"+strconv.Itoa(person.Slot))}, {Text: "Профиль", URL: "tg://user?id=" + strconv.FormatInt(person.UserID, 10)}})
	}
	if len(rows) == 0 {
		if len(recorded) > 0 {
			h.sendWithMenu(ctx, b, chatID, "🧾 Чек сохранён, долги записаны:\n• "+strings.Join(recorded, "\n• "))
			return
		}
		h.sendWithMenu(ctx, b, chatID, "Чек сохранён. Долгов для отправки нет.")
		return
	}
	if unsent > 1 {
		rows = append([][]models.InlineKeyboardButton{{{Style: "success", Text: fmt.Sprintf("📤 Отправить долги всем (%d)", unsent), CallbackData: collectionCallback(view, "debtall")}}}, rows...)
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось предложить отправку долгов совместного чека", "error", err)
	}
}

func (h *Handler) sendAllSharedReceiptDebts(ctx context.Context, b *bot.Bot, owner int64, receiptID string) {
	if h.debts == nil {
		h.sendWithMenu(ctx, b, owner, textSectionUnavailable)
		return
	}
	release := h.inviteLock(owner)
	defer release()
	draft, people, err := h.committedReceipt(ctx, owner, receiptID)
	if err != nil {
		h.sendWithMenu(ctx, b, owner, err.Error())
		return
	}
	var sent, skipped []string
	for _, person := range people {
		current, problem := h.unsentReceiptDebt(ctx, owner, draft, person)
		if problem != "" {
			continue
		}
		if current.Status != domain.DebtPersonal {
			skipped = append(skipped, person.Name)
			continue
		}
		token, updated, delivered, err := h.debts.InviteReceiptDebt(ctx, current, owner, person.UserID)
		if err != nil {
			h.sendWithMenu(ctx, b, owner, person.Name+": "+h.userError(err, owner))
			continue
		}
		if delivered {
			sent = append(sent, person.Name+" · "+debtSum(updated))
			continue
		}
		h.reportInvite(ctx, b, owner, token, updated, delivered)
	}
	text := "Новых долгов для отправки нет."
	if len(sent) > 0 {
		text = "✅ Отправлено на подтверждение:\n• " + strings.Join(sent, "\n• ")
	}
	if len(skipped) > 0 {
		text += "\nУже были отправлены раньше: " + strings.Join(skipped, ", ") + "."
	}
	h.sendWithMenu(ctx, b, owner, text)
}

func (h *Handler) committedReceipt(ctx context.Context, owner int64, receiptID string) (domain.ReceiptDraft, []domain.ReceiptRecipient, error) {
	draft, err := h.receipts.Get(ctx, receiptID, owner)
	if err != nil || draft.Status != "committed" || draft.Collaboration == nil {
		return domain.ReceiptDraft{}, nil, errors.New("Сохранённый совместный чек недоступен.")
	}
	people, err := h.receipts.Recipients(ctx, receiptID, owner)
	if err != nil {
		return domain.ReceiptDraft{}, nil, errors.New(h.userError(err, owner))
	}
	return draft, people, nil
}

func (h *Handler) unsentReceiptDebt(ctx context.Context, owner int64, draft domain.ReceiptDraft, person domain.ReceiptRecipient) (domain.Debt, string) {
	debt, matched := sharedReceiptDebt(draft, person)
	if !matched {
		return domain.Debt{}, "Для этого участника нет отдельного долга из чека."
	}
	current, err := h.debts.Get(ctx, debt.ID, owner)
	if err != nil {
		return domain.Debt{}, h.userError(err, owner)
	}
	if current.Status == domain.DebtConfirmed || current.Status == domain.DebtDeclined {
		return domain.Debt{}, "Получатель уже ответил на этот долг. Посмотрите его состояние в разделе «Долги»."
	}
	if current.Status == domain.DebtPending {
		if current.InviteeID == nil || *current.InviteeID != person.UserID {
			return domain.Debt{}, "Получатель долга изменился. Посмотрите запись в разделе «Долги»."
		}
		return current, ""
	}
	if current.Status != domain.DebtPersonal {
		return domain.Debt{}, "Этот долг уже обработан."
	}
	if current.CreatedBy != owner || current.Direction != domain.OwedToMe || current.Counterparty != debt.Counterparty || current.Amount != debt.Amount || current.Currency != debt.Currency || current.Remaining != debt.Amount {
		return domain.Debt{}, "Долг изменился после разделения чека. Проверьте запись и получателя в разделе «Долги»."
	}
	return current, ""
}

func (h *Handler) sendSharedReceiptDebt(ctx context.Context, b *bot.Bot, owner int64, receiptID string, slot int) {
	if h.debts == nil {
		h.sendWithMenu(ctx, b, owner, textSectionUnavailable)
		return
	}
	release := h.inviteLock(owner)
	defer release()
	draft, people, err := h.committedReceipt(ctx, owner, receiptID)
	if err != nil {
		h.sendWithMenu(ctx, b, owner, err.Error())
		return
	}
	var person domain.ReceiptRecipient
	found := false
	for _, candidate := range people {
		if candidate.Slot == slot {
			person, found = candidate, true
			break
		}
	}
	if !found {
		h.sendWithMenu(ctx, b, owner, "Для этого участника нет отдельного долга из чека.")
		return
	}
	current, problem := h.unsentReceiptDebt(ctx, owner, draft, person)
	if problem != "" {
		h.sendWithMenu(ctx, b, owner, problem)
		return
	}
	if current.Status == domain.DebtPending {
		token, waiting, err := h.debts.CreateInvite(ctx, current.ID, owner)
		if err != nil {
			h.sendWithMenu(ctx, b, owner, h.userError(err, owner))
			return
		}
		h.sendWithMenu(ctx, b, owner, "Долг уже отправлен и ждёт подтверждения. При необходимости передайте получателю ссылку.")
		h.reportInvite(ctx, b, owner, token, waiting, false)
		return
	}
	token, updated, delivered, err := h.debts.InviteReceiptDebt(ctx, current, owner, person.UserID)
	if err != nil {
		h.sendWithMenu(ctx, b, owner, h.userError(err, owner))
		return
	}
	h.reportInvite(ctx, b, owner, token, updated, delivered)
}

func (h *Handler) receiptRecentPartners(ctx context.Context, b *bot.Bot, userID int64, view domain.ReceiptCollaborationView) {
	if h.debts == nil {
		h.sendWithMenu(ctx, b, userID, "Выберите участников из контактов.")
		return
	}
	partners, err := h.debts.RecentPartners(ctx, userID)
	if err != nil {
		h.sendWithMenu(ctx, b, userID, "Не удалось загрузить недавних участников.")
		return
	}
	var rows [][]models.InlineKeyboardButton
	for _, partner := range partners {
		rows = append(rows, []models.InlineKeyboardButton{{Text: partnerTitle(partner), CallbackData: collectionCallback(view, "add:"+strconv.FormatInt(partner.UserID, 10))}, {Text: "Профиль", URL: "tg://user?id=" + strconv.FormatInt(partner.UserID, 10)}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: "Из контактов", CallbackData: collectionCallback(view, "contacts")}})
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: userID, Text: "Кого добавить в чек №" + view.ReceiptID[len(view.ReceiptID)-6:] + "? Приглашения отправятся после проверки и отдельного нажатия.", ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось показать недавних для чека", "error", err)
	}
}

func (h *Handler) receiptContactsShared(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	if m.UsersShared == nil || m.UsersShared.RequestID >= 0 {
		return false
	}
	if h.receipts == nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, "Этот выбор участников чека больше недоступен.")
		return true
	}
	view, err := h.receipts.ResolveContactRequest(ctx, m.From.ID, int32(m.UsersShared.RequestID))
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, "Выбор контактов устарел или чек уже отправлен. Откройте нужный чек по его карточке.")
		return true
	}
	for _, person := range m.UsersShared.Users {
		name := strings.TrimSpace(person.FirstName + " " + person.LastName)
		if name == "" {
			name = person.Username
		}
		view, err = h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, m.From.ID, view.Revision, person.UserID, name)
		if err != nil {
			h.sendWithMenu(ctx, b, m.Chat.ID, h.userError(err, m.From.ID))
			return true
		}
	}
	h.sendWithMenu(ctx, b, m.Chat.ID, "Участники добавлены. Приглашения пока не отправлены.")
	h.sendReceiptCollaboration(ctx, b, m.Chat.ID, m.From.ID, view)
	return true
}

func (h *Handler) sendReceiptInvitations(ctx context.Context, b *bot.Bot, ownerID int64, view domain.ReceiptCollaborationView) {
	if view.State != "collecting" || h.botUsername == "" {
		h.sendWithMenu(ctx, b, ownerID, "Сначала откройте сбор ответов в редакторе чека.")
		return
	}
	recipients, err := h.receipts.Recipients(ctx, view.ReceiptID, ownerID)
	if err != nil {
		h.sendWithMenu(ctx, b, ownerID, h.userError(err, ownerID))
		return
	}
	sent := 0
	for _, person := range recipients {
		claimed, fresh, err := h.receipts.ClaimCollaborationNotification(ctx, view.ReceiptID, ownerID, person.Slot)
		if err != nil {
			h.sendWithMenu(ctx, b, ownerID, "Не удалось подготовить все приглашения. Нажмите «Отправить приглашения» ещё раз; уже подготовленные повторно не отправятся.")
			return
		}
		if !fresh {
			continue
		}
		if h.deliverReceiptInvitation(ctx, b, ownerID, view, claimed, false) {
			sent++
		}
	}
	h.sendWithMenu(ctx, b, ownerID, fmt.Sprintf("Чек №%s: отправлено новых приглашений — %d. Можно пользоваться ботом как обычно; когда ответят все, я пришлю сообщение.", view.ReceiptID[len(view.ReceiptID)-6:], sent))
	h.sendReceiptCollaboration(ctx, b, ownerID, ownerID, view)
}

func (h *Handler) deliverReceiptInvitation(ctx context.Context, b *bot.Bot, ownerID int64, view domain.ReceiptCollaborationView, person domain.ReceiptRecipient, reminder bool) bool {
	link := "https://t.me/" + h.botUsername + "?start=receipt_" + view.ReceiptID
	text := fmt.Sprintf("🧾 Вас пригласили разделить чек №%s от %s · %s %s.\n", view.ReceiptID[len(view.ReceiptID)-6:], view.Input.Date.String(), view.Total, view.Input.Currency)
	if reminder {
		text = fmt.Sprintf("🔔 Напоминание: вы ещё не ответили по чеку №%s от %s · %s %s.\n", view.ReceiptID[len(view.ReceiptID)-6:], view.Input.Date.String(), view.Total, view.Input.Currency)
	}
	if view.PayerName != "" {
		text += "Оплатил: " + view.PayerName + ".\n"
	}
	switch view.Mode {
	case "equal":
		text += "Плательщик предлагает разделить поровну. Откройте чек и проверьте условия; после проверки плательщиком вам придёт отдельный долг для подтверждения."
	case "amounts":
		text += "Укажите вашу итоговую сумму с учётом сервиса и чаевых — после ответа она сразу запишется вашим долгом плательщику."
	default:
		text += "Выберите, какие блюда были ваши. Общие позиции можно отметить нескольким людям. После ответа ваша доля сразу запишется долгом плательщику."
	}
	text += "\nОтветить можно по этой кнопке. Обычные сообщения и другие долги работают как всегда."
	if view.Mode == "equal" {
		text += " Это ещё не подтверждение долга."
	}
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: person.UserID, Text: text, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Открыть свой чек", URL: link}}}}})
	if err == nil {
		return true
	}
	h.logger.Warn("не удалось доставить приглашение в совместный чек", "error", err, "receipt_id", view.ReceiptID, "user_id", person.UserID)
	rows := [][]models.InlineKeyboardButton{{shareButton("Передать приглашение", receiptInvitePrefix+view.ReceiptID)}, {{Text: "Повторить только этому участнику", CallbackData: collectionCallback(view, "resend:"+strconv.Itoa(person.Slot))}}}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: ownerID, Text: "Не удалось доставить приглашение участнику «" + person.Name + "». Передайте ему ссылку: открыть её сможет только выбранный человек.", ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось сообщить о недоставленном приглашении", "error", err)
	}
	return false
}

func (h *Handler) sendEqualSplitPreview(ctx context.Context, b *bot.Bot, chatID int64, view domain.ReceiptCollaborationView, preview domain.ReceiptPreview) {
	currency := view.Input.Currency
	text := fmt.Sprintf("⚡ <b>Поровну · чек №%s · %s</b>\nВсего: %s", view.ReceiptID[len(view.ReceiptID)-6:], view.Input.Date.String(), html.EscapeString(debtAmount(preview.Total, currency)))
	for i, share := range preview.Shares {
		name := share.Name
		if i == 0 {
			name = "Я"
		}
		text += "\n• " + html.EscapeString(name) + " — " + html.EscapeString(debtAmount(share.Amount, currency))
	}
	text += "\n\nСверьте итог с чеком. После сохранения ваша доля станет расходом, а остальным сразу уйдут долги на подтверждение. Приглашения выбирать блюда не отправляются."
	rows := [][]models.InlineKeyboardButton{{{Style: "success", Text: "✅ Сохранить и отправить долги", CallbackData: collectionCallback(view, "eqok:"+strconv.FormatInt(view.Revision, 36))}}}
	if editor, err := h.receiptEditorButton(ctx, chatID, view.ReceiptID); err == nil {
		editor.Text = "✏️ Исправить чек в редакторе"
		rows = append(rows, []models.InlineKeyboardButton{editor})
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось показать доли поровну", "error", err)
	}
}
