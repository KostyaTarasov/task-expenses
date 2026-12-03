package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type Notifier struct {
	bot    *bot.Bot
	logger *slog.Logger
	lang   func(context.Context, int64) string
}

func NewNotifier(b *bot.Bot, logger *slog.Logger) *Notifier {
	return &Notifier{bot: b, logger: logger}
}

func (n *Notifier) WithLanguage(fn func(context.Context, int64) string) *Notifier {
	n.lang = fn
	return n
}

func (n *Notifier) userLang(ctx context.Context, userID int64) string {
	if n.lang == nil {
		return domain.DefaultLanguage()
	}
	if lang := n.lang(ctx, userID); domain.ValidLanguage(lang) {
		return lang
	}
	return domain.DefaultLanguage()
}

func (n *Notifier) NotifyDebt(ctx context.Context, recipientID int64, event domain.DebtEvent) error {
	lang := n.userLang(ctx, recipientID)
	text, markup := debtEvent(event, lang)
	if text == "" {
		return nil
	}
	params := &bot.SendMessageParams{ChatID: recipientID, Text: text, ParseMode: models.ParseModeHTML}
	if markup != nil {
		params.ReplyMarkup = markup
	}
	if _, err := n.bot.SendMessage(ctx, params); err != nil {
		n.logger.Warn("не удалось отправить уведомление о долге", "error", err, "user_id", recipientID, "event", event.Kind)
		return deliveryError(err)
	}
	return nil
}

func (n *Notifier) NotifyReminders(ctx context.Context, recipientID int64, reminders []domain.DebtEvent) error {
	if len(reminders) == 0 {
		return nil
	}
	lang := n.userLang(ctx, recipientID)
	for i, part := range screenParts(reminderDigest(reminders, lang)) {
		if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{ChatID: recipientID, Text: part, ParseMode: models.ParseModeHTML}); err != nil {
			n.logger.Warn("не удалось отправить напоминание о долгах", "error", err, "user_id", recipientID, "part", i+1)
			if i > 0 {
				return nil
			}
			return deliveryError(err)
		}
	}
	return nil
}

func (n *Notifier) NotifyCreditReminders(ctx context.Context, recipientID int64, payments []domain.CreditPayment) error {
	if len(payments) == 0 {
		return nil
	}
	lang := n.userLang(ctx, recipientID)
	lines := []string{langText(textCreditRemindersTitle, textCreditRemindersTitleEN, lang)}
	rows := make([][]models.InlineKeyboardButton, 0, len(payments))
	for _, payment := range payments {
		lines = append(lines, fmt.Sprintf(langText(textCreditReminderLine, textCreditReminderLineEN, lang),
			html.EscapeString(payment.CreditName), rubles(payment.Amount), payment.DueAt.Format("02.01.2006")))
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         langText(buttonCreditPaidRemind, buttonCreditPaidRemindEN, lang) + payment.DueAt.Format("02.01"),
			CallbackData: callback(cbCreditPaid, payment.ID, false),
		}})
	}
	markup := models.InlineKeyboardMarkup{InlineKeyboard: rows}
	if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: recipientID, Text: strings.Join(lines, "\n"), ParseMode: models.ParseModeHTML, ReplyMarkup: markup,
	}); err != nil {
		n.logger.Warn("не удалось отправить напоминание о кредите", "error", err, "user_id", recipientID, "payments", len(payments))
		return deliveryError(err)
	}
	return nil
}

func deliveryError(err error) error {
	if errors.Is(err, bot.ErrorForbidden) || errors.Is(err, bot.ErrorBadRequest) {
		return fmt.Errorf("%w: %w", domain.ErrUnreachable, err)
	}
	return err
}

func reminderDigest(reminders []domain.DebtEvent, lang string) string {
	lines := []string{langText(textRemindersTitle, textRemindersTitleEN, lang)}
	for _, event := range reminders {
		d := event.Debt
		owed := langText(textInviteCardOwe, textInviteCardOweEN, lang)
		if d.Direction == domain.OwedToMe {
			owed = langText(textInviteCardOwed, textInviteCardOwedEN, lang)
		}
		name, sum := who(d, accountFormat(lang)), html.EscapeString(debtSum(d, lang))
		if event.Kind == domain.DebtOverdue && d.DueAt != nil {
			lines = append(lines, fmt.Sprintf(langText(textReminderOverdue, textReminderOverdueEN, lang), d.DueAt.Format("02.01.2006"), owed, name, sum))
			continue
		}
		lines = append(lines, fmt.Sprintf(langText(textReminderDue, textReminderDueEN, lang), owed, name, sum))
	}
	return strings.Join(lines, "\n")
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
