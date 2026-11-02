package telegram

import (
	"context"
	"html"
	"net/url"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func helpRequest(text string) bool { _, ok := helpPageFor(text); return ok }
func helpPageFor(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == buttonHelp || text == "❔" || text == "Помощь ❔" {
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

var helpPages = map[string]string{
	"home": `❔ <b>Как пользоваться ботом</b>

Просто напишите:
• «кофе 350» — <b>расход</b>
• «зарплата 150 000» — <b>доход</b>
• «мне должен Иван 5 рублей» — <b>долг</b>
• «Вася вернул 2000» — <b>возврат долга</b>

<b>Можно голосом.</b> Чек или скрин пришлите фото — бот предложит действие.`,
	"budget": `📊 <b>Расходы и доходы</b>

«вчера продукты 85 лари»
«зарплата 150 000»
«сколько потратил за месяц?»

<b>Укажите сумму</b>; дату и валюту — при необходимости.
Туалетная бумага и бытовая химия — тоже <b>продукты</b>.
Валюту можно уточнить следующим сообщением: «это было в лари».
Другие исправления — сообщением или в веб-панели.`,
	"debts": `🤝 <b>Долги и совместные чеки</b>

«мне должен Иван 5 рублей»
«Самвел должен мне 5 лари»
«Я должен Володе 10 лари»
«Володя вернул 3 лари»

Перед отправкой <b>проверьте человека и сумму</b>. Получатель подтверждает долг в Telegram.

Общий чек: фото → «Разделить чек» → выбрать людей.
Подпись к фото «поровну» или «на 5 человек» сразу открывает разделение.
Каждый отмечает своё, плательщик проверяет итог.
Кнопка «🧾 Чеки» или <b>/receipts</b> — незавершённые чеки; <b>/split</b> — ручной ввод.`,
	"accounts": `💳 <b>Счета и кредиты</b>

«открыл счёт TBC в лари, на нём 3200»
«потратил 20 лари со счёта TBC»
«ипотека, платёж 35 000 до 15 числа»

Если счетов несколько, <b>укажите нужный</b>.
Кнопка «✅ Оплатил» у напоминания запишет платёж по кредиту.
<b>Проверьте сумму перед подтверждением.</b>`,
	"invest": `📈 <b>Инвестиции и вклады</b>

«купил 0,05 ETH за 580 долларов»
«купил 10 акций SBER по 300 рублей»
«открыл вклад 300 000 под 16% на полгода»

Для покупки укажите <b>количество, цену и валюту</b>.
Для вклада — <b>сумму, ставку и срок</b>.
Сводки открываются в «💼 Финансы».`,
}

func (h *Handler) sendHelp(ctx context.Context, b *bot.Bot, chatID int64, page string) {
	text, ok := helpPages[page]
	if !ok {
		return
	}
	text += "\n\n" + h.helpLinks(page)
	disabled := true
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled}}); err != nil {
		h.logger.Error("не удалось отправить справку", "error", err)
	}
}

func (h *Handler) handleHelpCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	page, ok := strings.CutPrefix(q.Data, "help:")
	if !ok {
		return false
	}
	if q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate || q.Message.Message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, "Откройте помощь в личном чате с ботом.", true)
		return true
	}
	if _, exists := helpPages[page]; !exists {
		h.answer(ctx, b, q.ID, "Откройте помощь командой /help.", true)
		return true
	}
	h.clearPending(q.From.ID)
	h.answer(ctx, b, q.ID, "", false)
	h.sendHelp(ctx, b, q.From.ID, page)
	return true
}

func (h *Handler) helpLinks(page string) string {
	link := func(key, label string) string {
		if h.botUsername == "" {
			return label + " — /help_" + key
		}
		target := "https://t.me/" + url.PathEscape(h.botUsername) + "?start=help_" + key
		return "<a href=\"" + html.EscapeString(target) + "\">" + label + "</a>"
	}
	if page != "home" {
		return link("home", "← К помощи")
	}
	return link("budget", "Расходы и доходы") + " · " + link("debts", "Долги и чеки") + "\n" + link("accounts", "Счета и кредиты") + " · " + link("invest", "Инвестиции и вклады")
}
