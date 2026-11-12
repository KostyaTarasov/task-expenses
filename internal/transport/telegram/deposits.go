package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	depositCallback = "deposit:"
	depositPaid     = "paid"
	depositRenew    = "renew"
	depositSame     = "same"
	depositLater    = "later"
	depositBack     = "back"
)

var (
	textMonthForms = [3]string{"месяц", "месяца", "месяцев"}
	textDayForms   = [3]string{"день", "дня", "дней"}
)

func (n *Notifier) NotifyDepositMatured(ctx context.Context, deposit domain.DepositView) error {
	if deposit.State.MaturityAt != nil && !deposit.State.Matured {
		text := advanceMaturityCard(deposit.Deposit)
		if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{ChatID: deposit.UserID, Text: text, ParseMode: models.ParseModeHTML}); err != nil {
			n.logger.Warn("не удалось отправить заблаговременное напоминание о вкладе", "error", err, "user_id", deposit.UserID, "deposit_id", deposit.ID)
			return deliveryError(err)
		}
		return nil
	}
	text, markup := maturityCard(deposit.Deposit)
	if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{ChatID: deposit.UserID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: markup}); err != nil {
		n.logger.Warn("не удалось отправить напоминание об окончании вклада", "error", err, "user_id", deposit.UserID, "deposit_id", deposit.ID)
		return deliveryError(err)
	}
	return nil
}

func advanceMaturityCard(deposit domain.Deposit) string {
	maturity := *deposit.MaturityAt()
	return fmt.Sprintf(textDepositAdvanceCard,
		html.EscapeString(depositTitle(deposit)), maturity.Format("02.01.2006"), money(deposit.Payoff(maturity), deposit.Currency))
}

func maturityCard(deposit domain.Deposit) (string, models.InlineKeyboardMarkup) {
	maturity := *deposit.MaturityAt()
	text := fmt.Sprintf("⏰ Срок вклада «%s» закончился %s.\nС процентами: <b>%s</b>\n\nЧто сделал банк?",
		html.EscapeString(depositTitle(deposit)), maturity.Format("02.01.2006"), money(deposit.Payoff(maturity), deposit.Currency))
	return text, models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Style: "success", Text: "💸 Деньги пришли на счёт", CallbackData: depositData(depositPaid, deposit.ID)}},
		{{Style: "primary", Text: "🔁 Вклад продлён", CallbackData: depositData(depositRenew, deposit.ID)}},
		{{Text: "Позже", CallbackData: depositData(depositLater, deposit.ID)}},
	}}
}

func depositData(action string, id int64) string {
	return depositCallback + action + ":" + strconv.FormatInt(id, 10)
}

func depositTitle(deposit domain.Deposit) string {
	if deposit.Bank != "" {
		return deposit.Bank
	}
	return "на " + money(deposit.Principal, deposit.Currency)
}

func depositTermText(deposit domain.Deposit) string {
	if deposit.TermDays != nil {
		return plural(*deposit.TermDays, textDayForms)
	}
	if deposit.TermMonths != nil {
		return plural(*deposit.TermMonths, textMonthForms)
	}
	return ""
}

func (h *Handler) handleDepositCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	rest, ok := strings.CutPrefix(q.Data, depositCallback)
	if !ok {
		return false
	}
	action, rawID, _ := strings.Cut(rest, ":")
	id, err := strconv.ParseInt(rawID, 10, 64)
	message := q.Message.Message
	if err != nil || id <= 0 || h.investments == nil || message == nil {
		h.answer(ctx, b, q.ID, "", false)
		return true
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	userID := q.From.ID
	deposits, err := h.investments.ListDeposits(requestCtx, &userID)
	if err != nil {
		h.logger.Error("не удалось загрузить вклад для кнопки", "error", err, "user_id", userID)
		h.answer(ctx, b, q.ID, textUnavailable, true)
		return true
	}
	var deposit domain.Deposit
	for _, item := range deposits {
		if item.ID == id {
			deposit = item.Deposit
		}
	}
	title := html.EscapeString(depositTitle(deposit))
	if deposit.ID == 0 || deposit.ClosedAt != nil || deposit.MaturityAt() == nil {
		h.answer(ctx, b, q.ID, "Этот вклад уже закрыт или продлён.", false)
		h.dropButtons(requestCtx, b, message)
		return true
	}
	switch action {
	case depositPaid:
		closed, err := h.investments.CloseDeposit(requestCtx, id, &userID)
		if err != nil {
			h.answer(ctx, b, q.ID, h.depositError(err), true)
			return true
		}
		h.answer(ctx, b, q.ID, "Вклад закрыт", false)
		h.editCard(requestCtx, b, message, fmt.Sprintf("✅ Вклад «%s» закрыт: %s вернулись на счёт.", title, money(closed.Payoff(closed.ClosedAt.Time), closed.Currency)))
	case depositRenew:
		h.answer(ctx, b, q.ID, "", false)
		question := fmt.Sprintf("🔁 Под какую ставку и на какой срок продлили вклад «%s»?\nНапишите, например: <i>15%% на 3 месяца</i>", title)
		same := "🔁 На тех же условиях · " + rate(domain.DepositView{Deposit: deposit, State: deposit.StateAt(*deposit.MaturityAt())}.CurrentRateBP())
		if term := depositTermText(deposit); term != "" {
			same += ", " + term
		}
		h.editMarkup(requestCtx, b, message, question, [][]models.InlineKeyboardButton{
			{{Style: "primary", Text: same, CallbackData: depositData(depositSame, id)}},
			{{Text: "← Назад", CallbackData: depositData(depositBack, id)}},
		})
		if h.agent != nil {
			h.agent.Remember(userID, fmt.Sprintf("Банк продлил вклад «%s» (id %d), срок которого закончился %s", depositTitle(deposit), id, deposit.MaturityAt().Format("02.01.2006")),
				fmt.Sprintf("Под какую ставку и на какой срок продлили вклад «%s»? Напишите, например: 15%% на 3 месяца", depositTitle(deposit)))
		}
	case depositSame:
		current := domain.DepositView{Deposit: deposit, State: deposit.StateAt(*deposit.MaturityAt())}
		created, err := h.investments.ProlongDeposit(requestCtx, id, &userID, domain.ProlongDeposit{RateBP: current.CurrentRateBP()})
		if err != nil {
			h.answer(ctx, b, q.ID, h.depositError(err), true)
			return true
		}
		h.answer(ctx, b, q.ID, "Вклад продлён", false)
		h.editCard(requestCtx, b, message, fmt.Sprintf("✅ Вклад «%s» продлён: <b>%s</b> под %s до %s.", title, money(created.Principal, created.Currency), rate(created.RateBP), created.State.MaturityAt.Format("02.01.2006")))
	case depositLater:
		if err := h.investments.SnoozeMaturityReminder(requestCtx, id, userID); err != nil {
			h.answer(ctx, b, q.ID, h.depositError(err), true)
			return true
		}
		h.answer(ctx, b, q.ID, "Напомню завтра", false)
		h.editCard(requestCtx, b, message, fmt.Sprintf("⏰ Вклад «%s»: напомню завтра в 15:00.", title))
	case depositBack:
		h.answer(ctx, b, q.ID, "", false)
		text, markup := maturityCard(deposit)
		h.editMarkup(requestCtx, b, message, text, markup.InlineKeyboard)
	default:
		h.answer(ctx, b, q.ID, "", false)
	}
	return true
}

func (h *Handler) editMarkup(ctx context.Context, b *bot.Bot, message *models.Message, text string, rows [][]models.InlineKeyboardButton) {
	if rows == nil {
		rows = [][]models.InlineKeyboardButton{}
	}
	if _, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: message.Chat.ID, MessageID: message.ID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось обновить сообщение с кнопками", "error", err)
	}
}

func (h *Handler) depositError(err error) string {
	switch {
	case errors.Is(err, domain.ErrDepositNotFound):
		return "Этот вклад уже закрыт или продлён."
	case errors.Is(err, domain.ErrValidation):
		return strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": ")
	}
	h.logger.Error("не удалось обработать кнопку вклада", "error", err)
	return textUnavailable
}
