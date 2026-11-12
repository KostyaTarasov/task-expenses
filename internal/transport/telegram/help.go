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
Записали по ошибке — нажмите «↩️ Отменить» или «✏️ Исправить» под ответом бота (либо поставьте 👎 на сообщение).
Краткая сводка за 7 дней и управление напоминаниями — <b>/digest</b>.`,
	"debts": `🤝 <b>Долги и совместные чеки</b>

«мне должен Иван 5 рублей»
«Володя вернул 3 лари»
Или кнопками в «🤝 Долги и чеки»: «➕ Новый долг», «📥 Мне вернули», «📤 Я вернул».
Реквизиты для возврата — кнопкой под списком долгов, должники скопируют номер.

Перед отправкой <b>проверьте человека и сумму</b>. Получатель подтверждает долг в Telegram.

Общий чек: фото → «Разделить чек» → выбрать людей.
Подпись к фото «поровну» или «на 5 человек» сразу открывает разделение.
Каждый отмечает своё, плательщик проверяет итог.
«🤝 Долги и чеки» → «🧾 Чеки» или <b>/receipts</b> — незавершённые чеки; <b>/split</b> — ручной ввод.`,
	"accounts": `💳 <b>Счета и кредиты</b>

«стартовые накопления 250 000» — начальный остаток основного счёта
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
	"privacy": `🔒 <b>Приватность, выгрузка и удаление</b>

• <b>Кто что видит:</b> личные траты, доходы и счета видите только вы. В общем чеке участники видят позиции чека и выбранные доли; в долге вторая сторона видит сумму и комментарий. Банковские пароли и ключи не запрашиваются.
• <b>Голос и фото:</b> отправляются настроенному сервису распознавания. Фото чеков хранятся 30 дней для сверки и удаляются автоматически.
• <b>Выгрузка и удаление:</b> экспорт в Excel есть в веб-панели. Для полной выгрузки или удаления данных напишите через кнопку «Предложить идею» — личные записи удалим, а общие долги останутся у второй стороны.`,
}

func (h *Handler) sendHelp(ctx context.Context, b *bot.Bot, chatID int64, page string) {
	text, ok := helpPages[page]
	if !ok {
		return
	}
	if page == "home" {
		text += "\n\n📖 <b>Подробнее по темам</b> 👇"
	}
	if !h.sendHelpMessage(ctx, b, chatID, text, h.helpButtons(page, chatID)) || page != "home" || h.botUsername == "" || h.feedback == nil {
		return
	}
	invite := "💡 <b>Есть идея, как сделать бота удобнее, или нашли ошибку?</b>"
	if h.auth.IsAdmin(chatID) {
		invite = "💡 <b>Обращения пользователей</b>"
	}
	target := "https://t.me/" + url.PathEscape(h.botUsername) + "?start=feedback"
	h.sendHelpMessage(ctx, b, chatID, invite, [][]models.InlineKeyboardButton{{{Style: "primary", Text: h.feedbackLabel(ctx, chatID), URL: target}}})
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

func (h *Handler) helpButtons(page string, chatID int64) [][]models.InlineKeyboardButton {
	topic := func(key, label string) models.InlineKeyboardButton {
		return models.InlineKeyboardButton{Text: label, CallbackData: "help:" + key}
	}
	if page != "home" {
		return [][]models.InlineKeyboardButton{{topic("home", "← К помощи")}}
	}
	rows := [][]models.InlineKeyboardButton{
		{topic("budget", "💸 Траты и доходы"), topic("debts", "🤝 Долги и чеки")},
		{topic("accounts", "💳 Счета и кредиты"), topic("invest", "📈 Инвестиции")},
		{topic("privacy", "🔒 Данные и приватность"), {Text: "📅 Итог недели", CallbackData: digestShowCallback}},
	}
	if h.widgets != nil && h.auth.IsAdmin(chatID) {
		rows = append(rows, []models.InlineKeyboardButton{{Text: "🧩 Живые карточки", CallbackData: widgetShowCallback}})
	}
	return rows
}
