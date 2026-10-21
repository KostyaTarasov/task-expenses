package telegram

import (
	_ "embed"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/go-telegram/bot/models"
)

const (
	buttonBudget   = "📊 Бюджет"
	buttonCapital  = "💰 Всего"
	buttonDeposits = "🏦 Вклады"
	buttonStocks   = "📈 Акции"
	buttonCrypto   = "💎 Крипта"
	buttonRecent   = "🕒 История"
	buttonPanel    = "🌐 Веб-панель"
	buttonDebts    = "🤝 Долги"
)

var legacyButtons = map[string]menuAction{
	"💰 Всего денег":    actionCapital,
	"💰 Капитал":        actionCapital,
	"📈 Крипта и акции": actionPortfolio,
	"📈 Портфель":       actionPortfolio,
	"₿ Крипта":         actionCrypto,
	"🪙 Крипта":         actionCrypto,
	"🕒 Последние":      actionRecent,
	"🧾 Последние":      actionRecent,
	"🔐 Веб-панель":     actionPanel,
}

var BotCommands = []models.BotCommand{
	{Command: "recent", Description: "История операций"},
	{Command: "budget", Description: "Бюджет за текущий месяц"},
	{Command: "capital", Description: "Сколько всего денег на сегодня"},
	{Command: "deposits", Description: "Вклады и начисленные проценты"},
	{Command: "stocks", Description: "Акции по текущим ценам"},
	{Command: "crypto", Description: "Крипта по текущим ценам"},
	{Command: "debts", Description: "Кто кому сколько должен"},
	{Command: "panel", Description: "Открыть веб-панель"},
	{Command: "help", Description: "Шпаргалка: что и как писать"},
}

//go:embed greeting.html
var greetingFile string

var greeting = strings.TrimRight(greetingFile, "\n")

const (
	textNoAccess           = "Нет доступа"
	textOnlyText           = "Понимаю только текст"
	textUnavailable        = "Сервис сейчас недоступен, попробуйте позже"
	textDailyLimit         = "На сегодня исчерпан суточный лимит бесплатных запросов к ИИ. Он обновится в 00:00 UTC, данные не потеряны."
	textOverloaded         = "Все модели ИИ сейчас перегружены. Попробуйте %s."
	textRetrySoon          = "через минуту"
	textRetryIn            = "через %s"
	textMenuFailed         = "Не удалось получить данные, попробуйте позже."
	textSectionUnavailable = "Раздел пока недоступен."
	textWarning            = "⚠️ "

	textPanelNotConfigured = "Веб-панель не настроена."
	textPanelLinkFailed    = "Не удалось подготовить ссылку, попробуйте позже."
	textPanelTitle         = "🌐 Вход в веб-панель"
	textPanelButton        = "Открыть панель"

	textBudgetTitle      = "📊 Бюджет за %s %d"
	textBudgetEarned     = "Заработано: "
	textBudgetSpent      = "Потрачено: "
	textBudgetSaved      = "Отложено: "
	textBudgetToAssets   = "  — в акции и крипту: "
	textBudgetToDeposits = "  — во вклады: "
	textBudgetInterest   = "Проценты по вкладам: +"
	textBudgetLeft       = "Осталось: "

	textWorthTitle    = "💰 Всего денег на сегодня: "
	textWorthCash     = "Деньги на руках: "
	textWorthCrypto   = "Крипта: "
	textWorthStocks   = "Акции: "
	textWorthDeposits = "Вклады: "

	textAssetsTitle   = "📈 <b>Крипта и акции</b>"
	textAssetsEmpty   = "📈 Крипты и акций пока нет. Напишите, например: «у меня 0,01 BTC, купил давно»."
	textCryptoTitle   = "💎 <b>Крипта</b>"
	textCryptoEmpty   = "💎 Крипты пока нет. Напишите, например: «у меня 0,01 BTC, купил давно»."
	textStocksTitle   = "📈 <b>Акции</b>"
	textStocksEmpty   = "📈 Акций пока нет. Напишите, например: «купил 10 акций Сбера по 300 ₽»."
	textCryptoGroup   = "Крипта"
	textStocksGroup   = "Акции"
	textCryptoColumn  = "Монета"
	textStocksColumn  = "Акция"
	textAssetQuantity = "Кол-во"
	textAssetValue    = "Сумма"
	textAssetProfit   = "Прибыль"
	textAssetPercent  = "%"
	textTotal         = "Итого"
	textTotalRUB      = "Всего в рублях: "
	textPricesAt      = "Цены на "

	textDepositsTitle  = "🏦 <b>Вклады</b>"
	textDepositsEmpty  = "🏦 Вкладов пока нет. Напишите, например: «открыл вклад в Сбере 300к под 16% на полгода»."
	textDepositsTotal  = "Всего с процентами: "
	textDepositBank    = "Банк"
	textDepositAmount  = "Сумма"
	textDepositRate    = "Ставка"
	textDepositUntil   = "До"
	textDepositUnnamed = "Вклад"
	textDepositClosed  = "закрыт"

	textRecentEmpty      = "🕒 Записей пока нет. Напишите, например: «кофе 350»."
	textRecentHint       = "Исправить можно сообщением, например: «удали такси» или «кофе было не 350, а 400»."
	textRecentSpent      = "🕒 <b>Сегодня потрачено: %s</b>"
	textRecentNoSpending = "🕒 <b>Сегодня трат нет</b>"
	textRecentReceived   = "Получено: "
	textRecentToday      = "Сегодня"
	textRecentYesterday  = "Вчера"
	textRecentMore       = "…и ещё %s за %s"
	textRecentIncomeMark = " 🟢"

	textDebtsTitle    = "🤝 <b>Долги</b>"
	textDebtsEmpty    = "🤝 Долгов нет. Напишите, например: «дал Васе в долг 5000 до 15 ноября» или «занял у мамы 3000»."
	textDebtsOwedToMe = "Мне должны: "
	textDebtsIOwe     = "Мои долги: "
	textDebtsOf       = " из %s"
	textDebtsDue      = ", до %s"
	textDebtsOverdue  = " ⚠️ срок прошёл"
	textDebtsHint     = "Отметить возврат: «Вася вернул 2000» или «отдал маме долг»."
)

var months = []string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"}

var monthsGenitive = []string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}

var weekdays = []string{"Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"}

var (
	textSecondForms = [3]string{"секунду", "секунды", "секунд"}
	textMinuteForms = [3]string{"минуту", "минуты", "минут"}
	textHourForms   = [3]string{"час", "часа", "часов"}
	textEntryForms  = [3]string{"запись", "записи", "записей"}
)

func retryText(err error) string {
	var limited *llm.RateLimitError
	if !errors.As(err, &limited) || limited.RetryAfter <= 0 {
		return textRetrySoon
	}
	seconds := int((limited.RetryAfter + time.Second - 1) / time.Second)
	if seconds < 60 {
		return fmt.Sprintf(textRetryIn, plural(seconds, textSecondForms))
	}
	minutes := (seconds + 59) / 60
	if minutes < 60 {
		return fmt.Sprintf(textRetryIn, plural(minutes, textMinuteForms))
	}
	hours := (minutes + 59) / 60
	return fmt.Sprintf(textRetryIn, plural(hours, textHourForms))
}

func plural(n int, forms [3]string) string {
	word := forms[2]
	switch {
	case n%10 == 1 && n%100 != 11:
		word = forms[0]
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		word = forms[1]
	}
	return strconv.Itoa(n) + " " + word
}
