package telegram

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const feedbackPageSize = 5

func feedbackPreview(text string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return string(runes)
}

func (h *Handler) sendAdminFeedback(ctx context.Context, b *bot.Bot, userID int64, text string, rows [][]models.InlineKeyboardButton) {
	disabled := true
	runes := []rune(text)
	for len(runes) > 0 {
		n := min(len(runes), 1800)
		params := &bot.SendMessageParams{ChatID: userID, Text: string(runes[:n]), LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled}}
		if n == len(runes) {
			params.ReplyMarkup = &models.InlineKeyboardMarkup{InlineKeyboard: rows}
		}
		if _, err := b.SendMessage(ctx, params); err != nil {
			h.logger.Error("не удалось показать обращения администратору", "error", err)
			return
		}
		runes = runes[n:]
	}
}

func (h *Handler) sendAdminFeedbackList(ctx context.Context, b *bot.Bot, userID int64, offset int) {
	list, err := h.feedback.List(ctx, feedbackPageSize, offset, "new")
	if err == nil && offset > 0 && offset >= list.TotalCount {
		offset = max(0, (list.TotalCount-1)/feedbackPageSize*feedbackPageSize)
		list, err = h.feedback.List(ctx, feedbackPageSize, offset, "new")
	}
	if err != nil {
		h.logger.Warn("не удалось загрузить обращения", "error", err)
		h.send(ctx, b, userID, "Не удалось загрузить обращения. Откройте «❔ Помощь» → «💡 Предложения», чтобы повторить.")
		return
	}
	text := fmt.Sprintf("💡 Предложения и ошибки · новые: %d", list.TotalCount)
	var rows [][]models.InlineKeyboardButton
	for _, item := range list.Items {
		name := feedbackPreview(item.UserName, 40)
		if name == "" {
			name = "Без имени"
		}
		preview := feedbackPreview(item.Text, 180)
		if preview == "" {
			preview = "Без текста"
		}
		text += fmt.Sprintf("\n\n#%d · %s · %s\n%s", item.ID, name, item.CreatedAt.In(h.service.Location()).Format("02.01 15:04"), preview)
		if len(item.Attachments) > 0 {
			text += fmt.Sprintf("\nСкриншотов: %d", len(item.Attachments))
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf("Открыть #%d", item.ID), CallbackData: fmt.Sprintf("fb:open:%d:%d", item.ID, offset)}})
	}
	if len(list.Items) == 0 {
		text += "\n\nНовых обращений пока нет."
	}
	var nav []models.InlineKeyboardButton
	if offset > 0 {
		nav = append(nav, models.InlineKeyboardButton{Text: "← Назад", CallbackData: fmt.Sprintf("fb:list:%d", max(0, offset-feedbackPageSize))})
	}
	if offset+len(list.Items) < list.TotalCount {
		nav = append(nav, models.InlineKeyboardButton{Text: "Далее →", CallbackData: fmt.Sprintf("fb:list:%d", offset+feedbackPageSize)})
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: "Обновить", CallbackData: fmt.Sprintf("fb:list:%d", offset)}})
	h.sendAdminFeedback(ctx, b, userID, text, rows)
}

func (h *Handler) openAdminFeedback(ctx context.Context, b *bot.Bot, userID, id int64, offset int) {
	item, err := h.feedback.Get(ctx, id)
	if err != nil {
		h.send(ctx, b, userID, "Не удалось открыть обращение. Обновите список и попробуйте ещё раз.")
		return
	}
	status := "Новое"
	if item.Status == "reviewed" {
		status = "Просмотрено"
	}
	name := feedbackPreview(item.UserName, 100)
	if name == "" {
		name = "Без имени"
	}
	text := fmt.Sprintf("💡 Обращение #%d · %s\nАвтор: %s (ID %d)\n%s\n\n%s", item.ID, status, name, item.UserID, item.CreatedAt.In(h.service.Location()).Format("02.01.2006 15:04"), item.Text)
	var rows [][]models.InlineKeyboardButton
	for i, attachment := range item.Attachments {
		rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf("Скриншот %d", i+1), CallbackData: fmt.Sprintf("fb:image:%d:%d", id, attachment.ID)}})
	}
	if item.Status == "new" {
		rows = append(rows, []models.InlineKeyboardButton{{Text: "Отметить просмотренным", CallbackData: fmt.Sprintf("fb:review:%d:%d", id, offset)}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: "← К списку", CallbackData: fmt.Sprintf("fb:list:%d", offset)}})
	h.sendAdminFeedback(ctx, b, userID, text, rows)
}

func (h *Handler) handleAdminFeedbackCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if !strings.HasPrefix(q.Data, "fb:") {
		return false
	}
	if !h.auth.IsAdmin(q.From.ID) || q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate || q.Message.Message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, "Доступно только администратору в личном чате.", true)
		return true
	}
	parts := strings.Split(q.Data, ":")
	valid := len(parts) >= 3 && len(q.Data) <= 64 && h.feedback != nil
	values := make([]int64, 0, len(parts)-2)
	for _, part := range parts[2:] {
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil || n < 0 {
			valid = false
		}
		values = append(values, n)
	}
	if valid {
		switch parts[1] {
		case "list":
			valid = len(values) == 1 && values[0] <= 1_000_000_000
		case "open", "review":
			valid = len(values) == 2 && values[0] > 0 && values[1] <= 1_000_000_000
		case "image":
			valid = len(values) == 2 && values[0] > 0 && values[1] > 0
		default:
			valid = false
		}
	}
	if !valid {
		h.answer(ctx, b, q.ID, "Откройте список: «❔ Помощь» → «💡 Предложения».", true)
		return true
	}
	h.clearPending(q.From.ID)
	h.answer(ctx, b, q.ID, "", false)
	requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	switch parts[1] {
	case "list":
		h.sendAdminFeedbackList(requestCtx, b, q.From.ID, int(values[0]))
	case "open":
		h.openAdminFeedback(requestCtx, b, q.From.ID, values[0], int(values[1]))
	case "review":
		if err := h.feedback.SetStatus(requestCtx, values[0], "reviewed"); err != nil {
			h.send(ctx, b, q.From.ID, "Не удалось изменить статус обращения. Попробуйте ещё раз.")
			return true
		}
		h.sendWithMenu(ctx, b, q.From.ID, fmt.Sprintf("Обращение #%d отмечено просмотренным.", values[0]))
		h.sendAdminFeedbackList(requestCtx, b, q.From.ID, int(values[1]))
	case "image":
		image, err := h.feedback.Image(requestCtx, values[0], values[1])
		if err != nil || len(image.Data) == 0 || len(image.Data) > feedback.MaxImageBytes || image.ContentType != "image/png" && image.ContentType != "image/jpeg" {
			h.send(ctx, b, q.From.ID, "Не удалось открыть скриншот. Попробуйте ещё раз.")
			return true
		}
		ext := ".png"
		if image.ContentType == "image/jpeg" {
			ext = ".jpg"
		}
		if _, err := b.SendDocument(requestCtx, &bot.SendDocumentParams{ChatID: q.From.ID, Document: &models.InputFileUpload{Filename: fmt.Sprintf("feedback-%d-%d%s", values[0], values[1], ext), Data: bytes.NewReader(image.Data)}}); err != nil {
			h.logger.Warn("не удалось показать скриншот администратору", "error", err)
			h.send(ctx, b, q.From.ID, "Не удалось отправить скриншот. Попробуйте ещё раз.")
		}
	}
	return true
}
