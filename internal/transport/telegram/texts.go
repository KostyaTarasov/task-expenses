package telegram

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

const (
	buttonDepositPaid        = "💸 Деньги пришли на счёт"
	buttonDepositRenew       = "🔁 Вклад продлён"
	buttonDepositLater       = "Позже"
	buttonDepositBack        = "← Назад"
	buttonDepositSame        = "🔁 На тех же условиях · "
	textDepositTitlePrefix   = "на "
	textDepositMaturityCard  = "⏰ Срок вклада «%s» закончился %s.\nС процентами: <b>%s</b>\n\nЧто сделал банк?"
	textDepositAlreadyClosed = "Этот вклад уже закрыт или продлён."
	textDepositClosed        = "Вклад закрыт"
	textDepositClosedCard    = "✅ Вклад «%s» закрыт.\nСумма по вкладу: <b>%s</b>\nПривязанный счёт: %s"
	textDepositAccountLabel  = "«%s» · %s"
	textDepositLinkedAccount = "не удалось загрузить"
	textDepositRateMissing   = "\nЗачисление на этот счёт пока не отражено. Не удалось получить курс на дату закрытия."
	textDepositRenewQuestion = "🔁 Под какую ставку и на какой срок продлили вклад «%s»?\nНапиши, например: <i>15%% на 3 месяца</i>"
	textDepositRenewContext  = "Банк продлил вклад «%s» (id %d), срок которого закончился %s"
	textDepositRenewReply    = "Под какую ставку и на какой срок продлили вклад «%s»? Напиши, например: 15%% на 3 месяца"
	textDepositRenewed       = "Вклад продлён"
	textDepositRenewedCard   = "✅ Вклад «%s» продлён: <b>%s</b> под %s до %s."
	textDepositSnoozed       = "Напомню завтра"
	textDepositSnoozedCard   = "⏰ Вклад «%s»: напомню завтра в 15:00."
)

var (
	textMonthForms = [3]string{"месяц", "месяца", "месяцев"}
	textDayForms   = [3]string{"день", "дня", "дней"}
)

const (
	buttonBudget         = "🕒 История"
	buttonCapital        = "💰 Всего"
	buttonWealth         = "💼 Финансы"
	buttonDeposits       = "🏦 Вклады"
	buttonStocks         = "📈 Акции"
	buttonCrypto         = "💎 Крипта"
	buttonPanel          = "🌐 Веб-панель"
	buttonDebts          = "🤝 Долги и чеки"
	buttonDebtsOld       = "🤝 Долги"
	buttonCredits        = "💳 Кредиты"
	buttonHelp           = "❔ Помощь"
	buttonFeedback       = "💡 Предложения"
	buttonFeedbackInvite = "Предложить идею"
	buttonFeedbackAdmin  = "Предложения"
	buttonReceipts       = "🧾 Чеки"
)

const (
	textGreetingVoicePhoto = "🎙 Можно голосом, а чек или скрин — фото: распознаю и спрошу, что записать.\n" + textGreetingSplit
	textGreetingVoice      = "🎙 Можно голосом: «кофе триста пятьдесят»."
	textGreetingPhoto      = "📷 Чек или скрин — фото: распознаю и спрошу, что записать.\n" + textGreetingSplit
	textGreetingSplit      = "🧾 Чтобы разделить чек с друзьями, пришли его фото."

	BotDescription = "🐱 Куда уходят деньги?\nТратКот посчитает\n\n" +
		"✍️ Пиши расходы и доходы\n" +
		"🎙 Или голосом: «кофе 350»\n" +
		"📊 Бюджет, счета и долги\n" +
		"🧾 Дели чеки с друзьями по фото"
	BotShortDescription = "Учёт расходов и доходов текстом или голосом. Можно разделить чек с друзьями."
)

var BotCommands = []models.BotCommand{
	{Command: "menu", Description: "Показать кнопки"},
	{Command: "split", Description: "Разделить чек"},
	{Command: "receipts", Description: "Открыть список чеков"},
	{Command: "currency", Description: "Сменить валюту ввода"},
	{Command: "subscription", Description: "Напоминания о подписках"},
	{Command: "digest", Description: "Итог недели и настройки уведомлений"},
	{Command: "month", Description: "Итоги прошлого месяца"},
	{Command: "help", Description: "Открыть справку"},
}

const (
	textMonthlyHighlightsTitle           = "Итоги месяца · %s"
	textMonthlyHighlightsEmpty           = "За этот месяц нет записанных доходов и расходов."
	textMonthlyHighlightsBalance         = "Доходы минус расходы"
	textMonthlyHighlightsIncome          = "Доходы %s"
	textMonthlyHighlightsExpense         = "Расходы %s"
	textMonthlyHighlightsCategory        = "Больше всего расходов"
	textMonthlyHighlightsCategoryDetails = "%s · %s расходов"
	textMonthlyHighlightsPeak            = "Самый затратный день"
	textMonthlyHighlightsUnderOne        = "меньше 1%"
	textMonthlyHighlightsUsage           = "Отправь /month для итогов прошлого месяца или /month text для текста."
	buttonMonthlyHighlightsText          = "Показать текст"
	textMonthlyHighlightsFailed          = "Не удалось собрать итоги месяца. Попробуй ещё раз через /month."
)

const (
	buttonProfileDelete        = "Удалить профиль ТратКота"
	buttonProfileCancel        = "Отмена"
	textProfileDeleteConfirm   = "Удалить профиль и личные записи из базы ТратКота? Твой аккаунт и переписка в Telegram останутся. Вход в панель будет закрыт. Подтверждённые долги останутся у второй стороны без твоего имени. Данные в резервных копиях исчезнут по мере их ротации. Подтверждение действует 5 минут."
	textProfileDeleteCancelled = "Удаление отменено."
	textProfileDeleteExpired   = "Кнопка больше не действует. Чтобы начать заново, отправь /delete_me."
	textProfileDeleteFailed    = "Не удалось удалить профиль ТратКота. Попробуй снова через /delete_me."
	textProfileDeleted         = "Профиль и личные записи удалены из ТратКота."
)

const (
	textGiftEmpty           = "Здесь можно собрать на подарок. Каждый сам выбирает сумму и переводит её организатору. Ты подтверждаешь поступившие взносы."
	textGiftNamePrompt      = "Как назовём сбор? Ответь на это сообщение названием до 80 символов."
	textGiftTitle           = "🎁 %s"
	textGiftTotal           = "Подтверждено взносов на %s"
	textGiftConfirmedList   = "Последние подтверждённые взносы"
	textGiftConfirmedRow    = "• %s · %s"
	textGiftShare           = "Отправь ссылку участникам компании. Каждый переводит удобную сумму тебе напрямую и отмечает её в боте."
	textGiftOrganizer       = "Организатор — %s"
	textGiftGuest           = "Выбери удобную сумму в %s и переведи её организатору вне бота. Если нужны реквизиты, уточни их у организатора. После перевода отметь сумму здесь."
	textGiftAmountPrompt    = "Ответь суммой, которую перевёл"
	textGiftAmountCurrency  = " (%s). Одно число, например 500 или 500,50."
	textGiftOwnPending      = "Твой взнос %s ждёт подтверждения организатора."
	textGiftOwnReceived     = "Организатор подтвердил твой взнос %s."
	textGiftClaimNotice     = "🎁 %s\n%s отметил перевод на %s. Проверь, поступили ли деньги."
	textGiftConfirmedNotice = "🎁 %s\nОрганизатор подтвердил твой взнос %s."
	textGiftClosed          = "Приём взносов закрыт."
	textGiftUnavailable     = "Сбор недоступен. Попроси организатора прислать ссылку."
	textGiftFailed          = "Не удалось открыть или обновить сбор. Попробуй ещё раз."
	textGiftAnonymous       = "Участник"
	textGiftInvite          = "Кого пригласить в сбор «%s»? Выбери внизу 👇"
	textGiftInviteSent      = "Ссылка на сбор «%s» — отправь её выбранному контакту:\n%s"
	buttonGiftCollections   = "🎁 Сборы на подарки"
	buttonGiftCreate        = "Создать сбор"
	buttonGiftCopy          = "Скопировать ссылку"
	buttonGiftInvite        = "Пригласить"
	buttonGiftOpen          = "Открыть сбор"
	buttonGiftRefresh       = "Обновить"
	buttonGiftClose         = "Закрыть сбор"
	buttonGiftCancel        = "Отменить отметку"
	buttonGiftClaim         = "Я перевёл"
	buttonGiftConfirm       = "Получено · %s · %s"
)

const (
	buttonOpenReceipts        = "🧾 Открыть чеки"
	buttonOpenReceiptsWithNum = "🧾 Открыть чеки · незавершённых: %d"
	textReceiptListEmpty      = "🧾 Чеки\nНовый чек — пришли фото или нажми кнопку ниже."
	textReceiptListOpen       = "🧾 Чеки\nОткрой чек, чтобы выбрать своё или посмотреть ответы. Новый — по фото или кнопке ниже."
)

const (
	buttonSubscriptionDelete    = "Убрать: %s"
	textSubscriptionHelp        = "Чтобы поставить напоминание о подписке, отправь /subscription ГГГГ-ММ-ДД Название. Укажи ближайшую дату списания. Для изменения даты повтори команду с тем же названием. Напоминание придёт накануне в 10:00 по твоему часовому поясу, если уведомления включены в /digest. После списания следующую дату нужно указать вручную."
	textSubscriptionInvalid     = "Проверь, что дата в формате ГГГГ-ММ-ДД ещё не наступила, а название не длиннее 80 символов."
	textSubscriptionSaved       = "Сохранил «%s» на %s (%s)."
	textSubscriptionAlreadySent = "Напоминание на эту дату уже было обработано."
	textSubscriptionRow         = "«%s» · %s (%s)"
	textSubscriptionReminder    = "🔔 Завтра, %s, списание по подписке «%s»."
	textSubscriptionRemoved     = "Напоминание удалено."
	textSubscriptionStale       = "Напоминание изменилось или удалено. Открой /subscription."
	textSubscriptionFailed      = "Не удалось обработать напоминание о подписке. Попробуй позже."
)

const (
	textInputCurrencyHelp        = "Укажи валюту для следующих расходов или выбери её кнопкой ниже /currency.\n\nПоменять валюту или счёт по умолчанию можно также в разделе «Капитал → Счета»."
	textInputCurrencySaved       = "Валюта ввода — %s. Она применяется к новым суммам без валюты. Старые операции остаются на своих счетах."
	textInputCurrencyPickAccount = "Валюта ввода — %s. Выбери карту или счёт по умолчанию в разделе «Капитал → Счета» или кнопкой ниже:"
	textDefaultAccountSaved      = "По умолчанию для новых записей выбран счёт «%s» (%s). Поменять его можно в разделе «Капитал → Счета» или командой /currency."
	textInputCurrencyFailed      = "Не удалось изменить валюту ввода. Попробуй ещё раз."
	textCurrencyChoiceFirst      = "В какой валюте сумма? Запомню её по умолчанию для новых записей.\n\nПоменять валюту или счёт по умолчанию можно в разделе «Капитал → Счета» или командой /currency."
	textCurrencyChoicePrompt     = "В какой валюте сумма?\n\nВалюту и счёт по умолчанию можно закрепить в разделе «Капитал → Счета» или командой /currency."
	textCurrencyAccountPrompt    = "На какой счёт в %s записать сумму?%s\n\nПоменять счёт по умолчанию можно в разделе «Капитал → Счета» или командой /currency."
	textCurrencyAccountRemember  = " Выбранный счёт станет счётом по умолчанию."
	textCurrencyChoiceInvalid    = "Некорректная кнопка выбора валюты."
	textCurrencyChoiceExpired    = "Этот выбор валюты уже неактуален. Повтори сообщение или используй /currency."
	buttonCurrencyOther          = "Другая"
	buttonCurrencyBack           = "Назад"
)

var legacyButtons = map[string]menuAction{
	"💰 Всего денег":    actionCapital,
	"💰 Капитал":        actionCapital,
	"📈 Крипта и акции": actionPortfolio,
	"📈 Портфель":       actionPortfolio,
	"₿ Крипта":         actionCrypto,
	"🪙 Крипта":         actionCrypto,
	"📊 Бюджет":         actionBudget,
	"🕒 Последние":      actionRecent,
	"🧾 Последние":      actionRecent,
	"🔐 Веб-панель":     actionPanel,
	"❔":                actionStart,
	"Помощь ❔":         actionStart,
	"💼 Инвестиции":     actionWealth,
	"💼 Капитал":        actionWealth,
}

//go:embed greeting.html
var greetingFile string

var greeting = strings.TrimRight(greetingFile, "\n")

const (
	textOnlyText           = "Понимаю только текст"
	textTextAndVoice       = "Понимаю текст и голосовые"
	textTextAndPhoto       = "Понимаю текст и фото"
	textTextVoiceAndPhoto  = "Понимаю текст, голосовые и фото"
	textPhotoAsFile        = "Пришли картинку как фото, а не файлом"
	textRecordingTooLong   = "Распознаю записи до двух минут. Запиши короче или напиши текстом"
	textNotHeard           = "Не расслышал. Повтори или напиши текстом"
	textPhotoUnreadable    = "Не получилось разобрать фото. Пришли его чётче или напиши текстом"
	textVoiceNotice        = "ℹ️ Голос распознаю автоматически и могу ослышаться, особенно в числах. Если сумма не та, напиши, что исправить"
	textPhotoNotice        = "ℹ️ Фото читаю автоматически и могу ошибиться в цифрах. Сверь сумму с чеком и напиши, если нужно исправить"
	textUnavailable        = "Сервис сейчас недоступен, попробуй позже"
	textAIUnavailable      = "Ничего не записано. Сервис сейчас недоступен, попробуй позже."
	textDailyLimit         = "Ничего не записано. Суточный лимит бесплатных запросов к ИИ обновится в 00:00 UTC. Записать трату можно кнопками быстрых трат или в панели."
	textOverloaded         = "Ничего не записано. Все модели ИИ сейчас перегружены. Попробуй %s или запиши трату кнопками быстрых трат либо в панели."
	textAIQueued           = "⏳ Сейчас много запросов к ИИ, твоё сообщение в очереди. Отвечу, как только дойдёт очередь."
	textAIQueueFull        = "Сейчас слишком много запросов к ИИ. Сообщение не записано — отправь его ещё раз через минуту."
	textAIUserBusy         = "⏳ Ещё разбираю твои предыдущие сообщения. Это не записано — отправь его после ответа."
	textAIQueueTimeout     = "Очередь к ИИ не дошла до твоего сообщения, оно не записано. Отправь его ещё раз через минуту."
	textRetrySoon          = "через минуту"
	textRetryIn            = "через %s"
	textMenuFailed         = "Не удалось получить данные, попробуй позже."
	textMenuRestored       = "Выбери нужный раздел на клавиатуре ниже 👇"
	textSectionUnavailable = "Раздел пока недоступен."
	textWealthMenu         = "💼 <b>Финансы</b>\nВыбери раздел 👇"
	textWarning            = "⚠️ "

	textPanelNotConfigured  = "Веб-панель не настроена."
	textPanelOpenFailed     = "Не удалось открыть панель. Попробуй /panel ещё раз."
	textPanelTitle          = "🌐 Веб-панель"
	textPanelButton         = "Открыть панель"
	textCardDebtTitle       = "🤝 Отправить приглашение в долг"
	textCardDebt            = "🤝 <b>Долг в боте учёта расходов</b>\n"
	textCardReceiptTitle    = "🧾 Отправить приглашение в чек"
	textCardReceiptHint     = "Открой чек в боте, чтобы посмотреть свою долю."
	textCardReceiptDebtHint = "Открой бота, чтобы проверить свою долю."
	textCardOpen            = "Открыть в боте"

	textUndoAsk       = "Отменить записи из этого сообщения?"
	textUndoFailed    = "Не удалось отменить запись. Проверь, есть ли она в панели, и попробуй снова."
	textUndoDone      = "↩️ Отменил:"
	textUndoKept      = "Оставил как есть."
	textUndoExpired   = "Отменить уже нельзя: запись удалена или бот перезапускался. Удали её в веб-панели."
	textUndoTooOld    = "Отменить можно в течение двух суток. Удали запись в панели."
	textUndoExpense   = "расход"
	textUndoIncome    = "доход"
	buttonUndoDelete  = "🗑 Удалить"
	buttonUndoKeep    = "Оставить"
	buttonUndoReply   = "↩️ Отменить"
	buttonEditInPanel = "✏️ Исправить"
	PanelButton       = "Веб-панель"

	textBudgetTitle      = "За %s:"
	textBudgetEarned     = "💰 Получено: "
	textBudgetSpent      = "💸 Потрачено: "
	textBudgetDigestNone = "📅 <b>Итог недели (%s–%s):</b> трат не было"

	textWorthTitle    = "💰 Всего денег: "
	textWorthCash     = "Деньги на руках: "
	textWorthCrypto   = "Крипта: "
	textWorthStocks   = "Акции: "
	textWorthDeposits = "Вклады: "
	textWorthOwedToMe = "Мне должны: "
	textWorthIOwe     = "Мои долги: "
	textWorthAccount  = "  • "

	textAssetsTitle  = "📈 <b>Крипта и акции</b>"
	textAssetsEmpty  = "📈 Крипты и акций пока нет. Напиши, например: «у меня 0,01 BTC, купил давно»."
	textCryptoTitle  = "💎 <b>Крипта</b>"
	textCryptoEmpty  = "💎 Крипты пока нет. Напиши, например: «у меня 0,01 BTC, купил давно»."
	textStocksTitle  = "📈 <b>Акции</b>"
	textStocksEmpty  = "📈 Акций пока нет. Напиши, например: «купил 10 акций Сбера по 300 ₽»."
	textCryptoGroup  = "Крипта"
	textStocksGroup  = "Акции"
	textCryptoColumn = "Монета"
	textStocksColumn = "Акция"
	textAssetPrice   = "Цена"
	textAssetValue   = "Сумма"
	textAssetProfit  = "Прибыль"
	textAssetPercent = "%"
	textTotal        = "Итого"
	textTotalRUB     = "Всего в рублях: "
	textPricesAt     = "Цены на "

	textDepositsTitle  = "🏦 <b>Вклады</b>"
	textDepositsEmpty  = "🏦 Открытых вкладов нет. Напиши, например: «открыл вклад в Сбере 300к под 16% на полгода»."
	textDepositsTotal  = "Всего с процентами: "
	textDepositBank    = "Банк"
	textDepositAmount  = "Сумма"
	textDepositRate    = "%"
	textDepositUntil   = "До"
	textDepositUnnamed = "Вклад"
	textDepositMatured = "срок истёк"

	textCreditsTitle             = "💳 <b>Кредиты</b>"
	textCreditsEmpty             = "💳 Кредитов пока нет. Напиши, например: «ипотека 35 000 рублей до 15 числа»."
	textCreditName               = "Кредит"
	textCreditAmount             = "Платёж"
	textCreditNext               = "Когда"
	textCreditToday              = "сегодня"
	textCreditsTotal             = "В месяц: "
	textCreditsPaused            = "⏸ На паузе: "
	textCreditsHint              = "Нажми «Оплатил» у платежа, чтобы записать расход за дату по графику. Автоматические напоминания включаются через /digest."
	buttonCreditPayFromList      = "✅ Оплатил %s · %s · %s"
	textCreditPaymentUnavailable = "Этот платёж уже обработан или недоступен."
	textCreditPaymentSaved       = "Расход записан"
	textCreditPaymentSavedCard   = "✅ Платёж по кредиту «%s» отмечен.\nРасход %s записан за %s."

	textRecentEmpty        = "🕒 Записей пока нет. Напиши, например: «кофе 350»."
	textRecentTitle        = "<b>Сегодня:</b>"
	textRecentEntries      = "<b>Последние записи:</b>"
	textRecentExchangeFee  = "комиссия обмена"
	textRecentExchangeGain = "выгода обмена"
	textRecentTransferFee  = "комиссия перевода"
	textRecentReceived     = "💰 Получено: "
	textRecentSpent        = "💸 Потрачено: "
	textRecentToday        = "Сегодня"
	textRecentYesterday    = "Вчера"
	textRecentIncomeMark   = " 🟢"

	textDebtsTitle                 = "🤝 <b>Долги</b>"
	textDebtsEmpty                 = "🤝 Долгов пока нет.\n\n" + textDebtsHint
	textDebtsOwedToMe              = "Мне должны: "
	textDebtsIOwe                  = "Я должен другим: "
	textDebtsInvites               = "Ждут твоего подтверждения"
	textDebtsUnsent                = "📝 <b>Ниже — долги, которые ещё никому не отправлены.</b> Их видишь только ты, в суммы они не входят. Нажми на долг, чтобы открыть его."
	buttonDebtSendUnsent           = "📤 %s · %s"
	textDebtsOutgoing              = textSentTitle + " (в суммы пока не входят):"
	textDebtsOutgoingLine          = "• %s — %s"
	textDebtsOutgoingLinkMark      = " · 🔗 ссылка без получателя"
	textDebtsOutgoingLink          = "🔗 Бот не отправлял эти приглашения. Открой карточку нужного долга, чтобы продолжить отправку."
	textDebtsInviteOwed            = ": тебе должны "
	textDebtsInviteOwe             = ": с тебя "
	textDebtsApprox                = "≈ "
	textDebtsOf                    = " из %s"
	textDebtsDue                   = ", до %s"
	textDebtsOverdue               = " ⚠️ срок прошёл"
	textDebtsUnconfirmed           = " · ⏳ возврат %s ждёт подтверждения"
	textDebtsHint                  = "──────────────\n<b>Как добавить и вернуть</b>\n" + textDebtsHintBody
	textDebtsHintFolded            = "<blockquote expandable>💡 <b>Как добавить и вернуть</b>\n" + textDebtsHintBody + "</blockquote>"
	textDebtsHintBody              = "<b>Добавить:</b> «мне должен Иван 5 рублей».\n<b>Со сроком:</b> «дал Васе в долг 5000 долларов до 15 ноября».\n<b>Возврат долга:</b> «Вася вернул 2000 долларов».\nМожно прислать <b>фото чека</b> и выбрать «Разделить чек».\nИли нажми <b>«➕ Новый долг»</b>, <b>«📥 Мне вернули»</b> или <b>«📤 Я вернул»</b> внизу 👇"
	textPersonLineOwed             = "мне должны "
	textPersonLineOwe              = "с меня "
	textPersonTotalOwed            = "<b>Итого: мне должны %s</b>"
	textPersonTotalOwe             = "<b>Итого: с меня %s</b>"
	textPersonTotalEven            = "<b>Итого: долги взаимно гасятся</b>"
	textPersonTotalUnknown         = "Итог не посчитан: для части долгов нет курса."
	textPersonTotalNet             = "[%s − %s]"
	textSettlementRequests         = "📨 <b>Предложения изменить долги:</b>"
	textSettlementIncoming         = "• %s предлагает объединить твои долги в один — %s"
	textSettlementOutgoing         = "• Твоё предложение для %s ожидает подтверждения."
	textSettlementProposed         = "🧮 <b>%s предлагает объединить твои долги в один</b>%s\nЕсли согласишься, %s.\nДо твоего ответа долги не изменятся."
	textSettlementOwedPart         = "\n• тебе должны: %s"
	textSettlementOwePart          = "\n• с тебя: %s"
	textSettlementIncreaseProposed = "🤝 <b>%s предлагает добавить %s к существующему долгу</b>\nДолг изменится только после подтверждения."
	textSettlementAccepted         = "✅ %s: долги объединены в один."
	textSettlementIncreaseAccepted = "✅ %s подтвердил добавление %s к существующему долгу."
	textSettlementRejected         = "✖️ %s: предложение объединить долги отклонено, долги не изменены."
	textSettlementIncreaseRejected = "✖️ %s отклонил добавление %s к существующему долгу. Сумма не изменена."
	textSettlementStale            = "Долги изменились после отправки запроса. Создай новое предложение."

	buttonSettlementAccept  = "✅ Объединить"
	buttonSettlementReject  = "✖️ Не объединять"
	buttonIncreaseAccept    = "✅ Добавить %s"
	buttonIncreaseReject    = "✖️ Не добавлять"
	buttonDebtAccept        = "✅ %s, %s"
	buttonDebtReject        = "✖️ Отклонить"
	buttonDebtBorrowed      = "✅ Дали деньги: %s, %s"
	buttonPaymentAccept     = "✅ Возврат %s: %s"
	buttonPaymentReject     = "✖️ Не было"
	buttonPickContact       = "👤 Из контактов"
	buttonRecentPartners    = "🕒 Недавние"
	textInviteChoose        = "🔗 <b>Отправить долг: %s — %s</b>\nКому? Выбери внизу 👇"
	textInviteChooseRecent  = "\n🕒 Недавние — запрос придёт сразу в бот."
	textInviteChooseContact = "\n👤 Из контактов — если человек пользуется ботом, запрос придёт ему в бот, если нет — предложу отправить приглашение."
	textRecentPartners      = "🕒 Кому отправить долг %s?"
	textRecentPartnerHint   = "\n\nИмя открывает профиль. Кнопка внизу отправляет запрос."
	textInviteStepExpired   = "Этот выбор устарел. Запиши долг ещё раз, чтобы отправить его."
	buttonBack              = "⬅️ Назад"
	buttonSkipInvite        = "⏭ Пропустить"
	textInviteBatch         = "👥 <b>Долг %d из %d</b> — после отправки сразу предложу следующий.\n"
	textInviteSkipped       = "Пропустил: этот долг никому не отправлен, отменить его можно в разделе «🤝 Долги и чеки»."
	buttonCardAccept        = "✅ Подтвердить"
	buttonCardReject        = "✖️ Отклонить"
	buttonCardBorrowed      = "✅ Да, мне дали деньги"
	buttonCardPaidFor       = "✅ Да, за меня заплатили"
	buttonCardNotOwe        = "✖️ Я не должен"
	buttonPaymentsAccept    = "✅ Деньги получены: %s"
	buttonPaymentsListOK    = "✅ Возврат %s: %s сразу"
	textPaymentsCard        = "💸 <b>Возврат ждёт подтверждения</b>\n%s: %s сразу по нескольким долгам:\n%s\nПодтверди, если деньги получены."
	textPaymentsPart        = "• %s из %s%s — %s"
	textPaymentsClosed      = "долг закрыт"
	textPaymentsLeft        = "осталось %s"
	textEventPayments       = "💸 Возврат отмечен: %s — %s по нескольким долгам:\n%s"
	textEventPaymentsOK     = "✅ Возврат подтверждён: %s — %s по нескольким долгам:\n%s"
	textEventPaymentsNo     = "✖️ Возврат не подтверждён: %s — %s по нескольким долгам. Уточни у второй стороны."
	textCardPaysAccepted    = "✅ Возврат %s по %d долгам подтверждён."
	textCardPaysRejected    = "✖️ Возврат %s отклонён."
	buttonCardPayAccept     = "✅ Подтвердить"
	buttonCardPayReject     = "✖️ Не было"
	textBack                = "Меню на месте 👇"
	textInviteHowNoPick     = "🔗 <b>Отправить долг: %s — %s</b>"
	textInviteQuick         = "🔗 <b>Отправить долг: %s — %s</b>\nЧастые — одним нажатием, 📤 — приглашением в любой чат:"
	textInviteQuickDone     = "🔗 <b>Отправить долг: %s — %s</b>\n✅ Отправлено: %s"
	buttonQuickSend         = "📨 %s"
	textPartnerTitleDup     = "%s · %d"
	textInviteShareTitle    = "🔗 <b>Отправить долг: %s — %s</b>\n📤 Приглашение уйдёт сообщением от тебя в выбранный чат, ссылка действует 7 дней."
	textInviteSent          = "✅ Запрос отправлен: %s. Когда долг подтвердят, он появится у обоих, а я пришлю уведомление."
	textInviteNotSent       = "%s пока не пользуется ботом, поэтому запрос не дошёл."
	textInviteShare         = "📤 Нажми кнопку ниже и выбери чат с этим человеком — уйдёт сообщение от тебя со ссылкой, по которой можно подтвердить долг."
	buttonInviteShare       = "📤 Отправить приглашение"
	textShareOwedToMe       = "Привет! Записываю наши долги в боте учёта расходов: с тебя %s%s. Подтверди, пожалуйста, по ссылке."
	textShareIOwe           = "Привет! Записываю наши долги в боте учёта расходов: с меня %s%s. Подтверди, пожалуйста, по ссылке."
	textShareDue            = ", вернуть до %s"
	textInviteNoLink        = "\nПопроси открыть бота и запиши долг ещё раз, чтобы отправить его."
	textInviteGone          = "Приглашение не найдено или устарело. Попроси прислать новую ссылку."
	textPaymentGone         = "Этот возврат уже обработан или удалён."
	textInviteCard          = "🤝 <b>%s просит подтвердить долг</b>"
	textInviteCardOwed      = "Тебе должны: "
	textInviteCardOwe       = "Твой долг: "
	textInviteCardDue       = "Вернуть до %s"
	textInviteCardNote      = "Комментарий: %s"
	textInviteCardHint      = "Если всё верно, подтверди — долг появится в разделе «🤝 Долги и чеки» и будет виден обоим."
	textInviteCardHintOwe   = "Если всё верно, выбери, как это было:\n• «мне дали деньги» — деньги пришли тебе на карту или наличными\n• «за меня заплатили» — за тебя оплатили покупку или счёт\nЕсли долга нет — «Я не должен».\nДолг появится в разделе «🤝 Долги и чеки» и будет виден обоим."
	textPaymentCard         = "💸 <b>Возврат ждёт подтверждения</b>\n%s: %s по долгу %s\nПодтверди, если деньги получены."
	textCardAccepted        = "✅ Долг подтверждён. Он есть в разделе «🤝 Долги и чеки»."
	textCardRejected        = "✖️ Долг отклонён."
	textCardPayAccepted     = "✅ Возврат подтверждён."
	textCardPayRejected     = "✖️ Возврат отклонён."
	textEventAccepted       = "✅ Долг подтверждён второй стороной: %s — %s"
	textEventRejected       = "✖️ Долг не подтверждён: %s — %s. Проверь запись и при необходимости отправь снова."
	textEventChanged        = "✏️ Долг изменён: %s — теперь %s"
	textEventForgiven       = "🗑 Долг удалён второй стороной: %s — %s. Возвращать больше не нужно."
	textEventPayment        = "💸 Возврат отмечен: %s — %s. %s"
	textEventPayOK          = "✅ Возврат подтверждён: %s — %s. %s"
	textEventPayNo          = "✖️ Возврат не подтверждён: %s — %s. Уточни у второй стороны."
	textEventPayRemoved     = "✏️ Возврат удалён: %s — %s. %s"
	textEventLeft           = "Осталось: %s."
	textEventClosed         = "Долг закрыт."
	textEventAccount        = " (в Telegram: %s)"
	textInviteComments      = "\n\n⚠️ Комментарии к долгу и возвратам увидит и второй человек."
	buttonSentOne           = "⏳ %s · %s"
	buttonSentMany          = "⏳ Ждут ответа (%d)"
	buttonSentItem          = "%s · %s"
	buttonSentRemind        = "🔔 Напомнить: %s"
	buttonSentWithdraw      = "✖️ Отозвать запрос"
	buttonDebtCancelSmall   = "✖️"
	buttonSentAll           = "⬅️ Все запросы"
	textSentTitle           = "⏳ <b>Запросы на подтверждение</b>"
	textSentChoose          = textSentTitle + "\nВыбери долг, чтобы открыть карточку."
	textSentCard            = "⏳ <b>Ждёт подтверждения</b>\n%s"
	textSentLinkCard        = "🔗 <b>Приглашение по ссылке</b>\n%s"
	textSentOwedToMe        = "%s тебе должен %s"
	textSentIOwe            = "Твой долг: %s — %s"
	textSentFor             = "\nЗа что: %s"
	textSentAt              = "\nОтправлено: %s"
	textSentLinkCreatedAt   = "\nСсылка создана: %s"
	textSentWaiting         = "\n%s пока не ответил(а). Напомнить можно раз в 6 часов."
	textSentLinkOnly        = "\nБот никому не отправлял приглашение."
	textSentWithdrawHint    = "\n\n«Отозвать запрос» вернёт долг в неотправленные. «Удалить долг» удалит запись и отменит приглашение."
	textSentNone            = "Нет запросов на подтверждение долга."
	textSentGone            = "Этот долг уже не ждёт подтверждения. Посмотри его в «🤝 Долги и чеки»."
	textSentReminded        = "🔔 Напоминание отправлено: %s"
	textSentTooSoon         = "Напомнить %s можно после %s — между напоминаниями 6 часов."
	textDebtWithdrawn       = "↩️ Запрос отозван: %s · %s. Долг остался у тебя неотправленным — его можно исправить или отправить снова в «🤝 Долги и чеки»."
	textDebtUnsentRemoved   = "🗑 Неотправленный долг удалён."
	buttonDuplicateDrop     = "🗑 Удалить мою запись: %s"
	buttonDuplicateKeep     = "Оставить обе"
	textDuplicateFound      = "Похоже, этот долг у тебя уже был записан отдельно: %s. Удалить твою запись, чтобы не считать долг дважды?"
	textDuplicateDropped    = "🗑 Твоя отдельная запись удалена, остался общий долг."
	textDuplicateKept       = "Хорошо, обе записи остаются."
	textRemindersTitle      = "⏰ <b>Напоминание о долгах</b>"
	textReminderDue         = "• Сегодня срок возврата. %s%s — %s."
	textReminderOverdue     = "• Срок возврата прошёл %s. %s%s — %s."

	textDebtWithdrawnNote  = "Запрос отозван"
	textUnsentDebtCard     = "📝 <b>Неотправленный долг</b>\n%s · %s"
	textUnsentDebtGone     = "Этого долга уже нет среди неотправленных. Открой раздел «🤝 Долги и чеки» ещё раз."
	buttonUnsentDebtSend   = "📤 Выбрать получателя"
	buttonDebtRemove       = "🗑 Удалить долг"
	textDebtInvitedRemoved = "🗑 Долг удалён. Приглашение больше не действует."

	textSentLinkChoose = "\nЧтобы отправить запрос через бота, выбери получателя."
	textSentLinkShare  = "\nДля ручной отправки нажми «Отправить приглашение». После выбора чата прежняя ссылка будет заменена."
	textSentLinkReady  = "\nНажми «Отправить приглашение», выбери чат и отправь карточку. Получатель сможет открыть её в боте и подтвердить долг."
	textSentCardStale  = "Эта карточка устарела. Открой запрос в «Долги и чеки» ещё раз."

	textSettlementProposalSent         = "Предложение объединить долги отправлено."
	textSettlementIncreaseAcceptedCard = "✅ Добавление к существующему долгу подтверждено."
	textSettlementIncreaseAcceptedNote = "Изменение долга подтверждено."
	textSettlementAcceptedCard         = "✅ Долги объединены в один."
	textSettlementAcceptedNote         = "Долги объединены."
	textSettlementRejectedCard         = "✖️ Предложение объединить долги отклонено. Долги не изменены."
	textSettlementRejectedNote         = "Предложение отклонено."

	textDigestTitle                 = "📅 <b>Итог недели · %s–%s</b>"
	textDigestSpent                 = "По записанным тратам: <b>%s</b> (%s)."
	textDigestCategoryLine          = "• %s — %s"
	textDigestTopCategory           = "Заметная категория: <b>%s</b> — %s."
	textDigestDailyAverage          = "В среднем в день: %s."
	textDigestPrevWeek              = "За предыдущие 7 дней было записано: %s."
	textDigestActionPrefix          = "👉 "
	textDigestEmpty                 = "📅 <b>Итог недели</b>\n\nЗа последние 7 дней записанных трат не было — автоматическая сводка без записей не присылается."
	textDigestStatusOn              = "Автоматические уведомления <b>включены</b>: сводка, напоминания об учёте, долгах, кредитах, вкладах, общих чеках и подписках, а также предупреждения о лимитах."
	textDigestStatusOff             = "Автоматические уведомления <b>отключены</b>. Приглашения и запросы подтверждения от других участников будут приходить."
	buttonDigestOff                 = "🔕 Отключить уведомления"
	buttonDigestOn                  = "🔔 Включить уведомления"
	textDigestTurnedOff             = "Автоматические уведомления отключены"
	textDigestTurnedOn              = "Уведомления включены"
	textDigestPrivateOnly           = "Управление уведомлениями доступно только в личном чате с ботом."
	textDigestUpdateFailed          = "Не удалось обновить настройку уведомлений. Попробуй ещё раз."
	textNotificationsTitle          = "🔔 <b>Уведомления</b>"
	textNotificationsOn             = "Автоматические уведомления <b>включены</b>."
	textNotificationsEnabledList    = "Сейчас тебе приходят:\n• ежедневные напоминания записать траты — если за день нет записей;\n• еженедельный итог расходов за 7 дней;\n• напоминания о долгах, кредитах, вкладах и подписках;\n• уведомления по общим чекам и лимитам категорий."
	textNotificationsOff            = "Автоматические уведомления <b>отключены</b>."
	textNotificationsDisabledList   = "Сейчас выключены:\n• ежедневные напоминания записать траты — если за день нет записей;\n• еженедельный итог расходов за 7 дней;\n• напоминания о долгах, кредитах, вкладах и подписках;\n• предупреждения по лимитам категорий и общим чекам.\n\nПриглашения и запросы подтверждения от других участников всё равно приходят.\nНажми <b>«🔔 Включить уведомления»</b> — и все эти напоминания начнут приходить вовремя."
	textEntryReminder               = "Сегодня ещё нет записей. Если были траты, их можно записать сейчас."
	textExpenseWidgetUpdated        = "Записал расход: %s — %s (%s)"
	textExpenseWidgetLegacyCat      = "Для смены категории открой расход в панели"
	textExpenseWidgetLegacyUndo     = "Отмени запись кнопкой под сообщением."
	textExpenseWidgetUndoMissing    = "Расход уже удалён или недоступен"
	textExpenseWidgetLimitStatus    = "\nЛимит «%s»: %s из %s (%d%%)"
	textLimitAlmostTitle            = "⚠️ Лимит категории почти исчерпан"
	textLimitExhaustedTitle         = "🚨 Лимит категории исчерпан"
	textLimitNotice                 = "%s\n\n<b>%s</b> · %s\nПотрачено: %s из %s."
	textLimitSpentRUB               = " (≈ %s)"
	textLimitLeft                   = "\nОсталось: "
	textLimitOver                   = "\nПревышение: "
	textLimitPersonal               = "\nЭто твой личный лимит на месяц."
	textDashboardCaptionSpent       = "По записанным тратам: сегодня %s · месяц %s"
	buttonDashboardLimits           = "Лимиты"
	textDashboardLimitInvalid       = "Укажи сумму больше нуля"
	textDashboardLimitRateFailed    = "Не удалось проверить курс этой валюты"
	textDashboardLimitSaved         = "Лимит сохранён"
	textDashboardLimitRemoved       = "Лимит удалён"
	textDashboardStreak             = "\n🔥 Записи %s подряд"
	textDashboardQuickPrompt        = "Быстрый ввод в одно касание:"
	textDashboardWidgetTitleDay     = "По записанным тратам сегодня"
	textDashboardWidgetSubDay       = "За месяц: %s"
	buttonDashboardRefresh          = "🔄 Обновить"
	textDashboardRefreshed          = "Обновлено"
	textInvalidButton               = "Некорректная кнопка"
	textQuickSpendFailed            = "Не удалось записать трату"
	textQuickSpendChanged           = "Список обновился. Нажми ещё раз"
	textQuickRepeatAsk              = "Такая трата уже записана: %s. Записать ещё одну?"
	textQuickRepeatExpired          = "Подтверждение устарело или уже использовано."
	buttonQuickRepeat               = "Записать ещё раз"
	textQuickSpendDuplicate         = "Такая трата уже записана"
	textQuickSpendLegacyWidget      = "Используй кнопки под панелью"
	textQuickSpendSavedWithoutPanel = "Трата записана. Не удалось обновить панель"
	textQuickSpendRecorded          = "Записал расход: %s (%s)"
	textWidgetActionFailed          = "Не получилось, попробуй ещё раз"
	textDepositAdvanceCard          = "🔔 Скоро заканчивается вклад «%s» — %s.\nС процентами к окончанию срока: <b>%s</b>.\n\nВ день окончания пришлю карточку, чтобы отметить возврат денег или продление."
	textDigestSubscriptionsMonth    = "Подписки в этом месяце: <b>%s</b> (%s)."
	textCreditAdvanceWarning        = "\n⚠️ Ближайший платёж через %s: <b>%s</b> — %s (%s)"
)

var months = []string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"}

var monthsGenitive = []string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}

var weekdays = []string{"Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"}

var (
	textSecondForms  = [3]string{"секунду", "секунды", "секунд"}
	textMinuteForms  = [3]string{"минуту", "минуты", "минут"}
	textHourForms    = [3]string{"час", "часа", "часов"}
	textExpenseForms = [3]string{"запись", "записи", "записей"}
)

func aiQueueText(err error) string {
	switch {
	case errors.Is(err, errAIQueueFull):
		return textAIQueueFull
	case errors.Is(err, errAIUserBusy):
		return textAIUserBusy
	case errors.Is(err, context.DeadlineExceeded):
		return textAIQueueTimeout
	default:
		return textUnavailable
	}
}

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

const (
	textReceiptCardPayer                = "\nОплатил: "
	buttonReceiptCardChoose             = "Выбрать своё"
	buttonReceiptCardView               = "Посмотреть чек"
	textReceiptCardGuestDebt            = "\nТвоя доля записывается в долги сразу после ответа, независимо от других участников."
	textReceiptCardGuestDone            = " Доля по этому чеку уже рассчитана и записана."
	buttonReceiptCardViewOwn            = "Посмотреть свой чек"
	textReceiptCardWaiting              = "ждём ответа"
	textReceiptCardNotSent              = "приглашение не отправлено"
	textReceiptCardNoAnswer             = "ответа нет"
	textReceiptCardNotDelivered         = "не удалось доставить приглашение"
	textReceiptCardDeliveryUnknown      = "доставка не подтверждена"
	textReceiptNoReminders              = "Нет доставленных приглашений без ответа."
	textReceiptCardAnswered             = "ответил"
	textReceiptCardYou                  = "Ты"
	textReceiptCardYouPaid              = "плательщик"
	textReceiptCardMyShare              = "Твоя доля"
	textReceiptCardNeedsEdit            = "\n\nДальше — %s. Открой «" + buttonReceiptCardEdit + "»."
	textReceiptCardNeedsPeople          = "\n\nЧек готов. Добавь участников через «Недавние» или «Из контактов» внизу."
	textReceiptCardSetup                = "\n\nЧек готов. Нажми «" + buttonReceiptSend + "»."
	textReceiptEqualSendHint            = " Каждый подтвердит свою долю или откажется."
	textReceiptItemsSendHint            = " Каждый отметит свои позиции."
	textReceiptAmountsSendHint          = " Каждый укажет свою сумму."
	buttonReceiptCardRecent             = "Недавние"
	buttonReceiptCardContacts           = "Из контактов"
	textReceiptRecentUnavailable        = "Выбери участников из контактов."
	textReceiptRecentLoadFailed         = "Не удалось загрузить недавних участников."
	textReceiptRecentEmpty              = "Недавних участников нет. Выбери человека из контактов."
	textReceiptRecentPrompt             = "Кого добавить в чек №%s? Приглашения отправятся после проверки и отдельного нажатия."
	textReceiptRecentChoose             = "Кого добавить в чек №%s? «Недавние» покажет людей, с которыми уже были долги. Приглашения пока не отправляются."
	textReceiptRecentHint               = "\n\nНажми имя внизу, чтобы добавить участника. «Назад» — к выбору."
	textReceiptPickExpired              = "Выбор участников чека устарел. Открой карточку чека ещё раз."
	textReceiptCardPanel                = "Участников можно добавить через «Недавние» или «Из контактов» ↓"
	textReceiptManualPeople             = "\n\nОткрой «" + buttonReceiptCardEdit + "», чтобы назначить участникам позиции или суммы и рассчитать доли."
	textReceiptManualReview             = "\n\nДоли рассчитаны. Открой редактор, чтобы проверить и сохранить расчёт."
	textReceiptManualDraft              = "🧾 Расчёт сохранён. Проверь получателей и отправь запросы."
	textReceiptManualWaiting            = "🧾 Запросы подготовлены. Ждём подтверждения."
	buttonReceiptChooseDebtRecipient    = "Кому отправить · %s"
	buttonReceiptRestoreInvite          = "Переслать · %s"
	textReceiptForwardUnavailable       = "Запрос изменился. Открой карточку чека ещё раз."
	textReceiptForwardAccess            = "Это приглашение больше недоступно или предназначено другому участнику."
	textReceiptDebtNotFinished          = "Доля учитывается сразу после ответа участника. Посмотри запись в разделе «Долги»."
	textReceiptParticipantUnavailable   = "Участник недоступен."
	textReceiptPersonalList             = "Не удалось доставить приглашения. Нажми кнопку ниже и отправь готовое приглашение этому участнику в личку.\n\n"
	textReceiptForwardDate              = "🧾 Приглашение разделить чек от %s."
	textReceiptForwardPlace             = "🧾 Приглашение разделить чек «%s» от %s."
	textReceiptForwardPayer             = "\nЧек оплатил(а) %s."
	textReceiptForwardShare             = "Твоя доля — %s. Открой чек и подтверди сумму. После подтверждения она запишется как долг плательщику."
	textReceiptForwardItems             = "Открой чек и отметь свои позиции. После ответа твоя доля запишется как долг плательщику."
	textReceiptForwardAmounts           = "Открой чек и укажи свою часть оплаты. После ответа эта сумма запишется как долг плательщику."
	textReceiptCallbackPrivate          = "Открой чек в личном чате с ботом."
	textReceiptModeStale                = "Выбор устарел. Открой чек ещё раз."
	textReceiptCallbackStale            = "Кнопка устарела. Открой нужный чек через /receipts."
	textReceiptCallbackOwner            = "Это действие доступно плательщику."
	textReceiptSharePending             = "Доли учитываются сразу после ответов участников. Посмотри записи в разделе «Долги»."
	textReceiptOpenCurrent              = "Открой актуальную карточку чека."
	buttonReceiptChooseContacts         = "Выбрать участников чека"
	textReceiptDebtsReady               = "🧾 Чек сохранён. Получатели уже выбраны: отправь долги всем сразу или по одному."
	buttonReceiptDebtAll                = "📤 Отправить долги всем (%d)"
	textReceiptDeleted                  = "Чек удалён."
	textReceiptCardPanelExpired         = "Кнопки чека устарели. Открой нужный чек из списка ещё раз."
	textReceiptParticipantAdded         = "Участник добавлен; приглашение пока не отправлено."
	textReceiptParticipantsAdded        = "Участники добавлены. Приглашения пока не отправлены."
	textReceiptContactsUnavailable      = "Этот выбор участников чека больше недоступен."
	textReceiptContactsExpired          = "Выбор контактов устарел или чек уже отправлен. Открой нужный чек из списка ещё раз."
	textReceiptContactsFull             = "В чеке уже максимальное число участников. Новых добавить нельзя."
	buttonReceiptCardEdit               = "✏️ Изменить чек"
	textReceiptCardOwnerDebts           = "\n\nДолг каждого записывается после его ответа. Свою долю можно указать через «" + buttonReceiptCardAnswers + "»."
	buttonReceiptCardAnswers            = "Открыть ответы и доли"
	buttonReceiptCardInviteMore         = "📨 Отправить приглашения, кому ещё не ушли (%d)"
	buttonReceiptCardRemind             = "🔔 Напомнить участнику"
	textReceiptCardAutomatic            = "\n\nДоли сохраняются автоматически, дополнительное подтверждение не требуется."
	buttonReceiptCardOpen               = "Открыть чек"
	textReceiptCardExpired              = "\n\nПриём ответов закрыт. Открой чек, чтобы завершить или отменить расчёт."
	textReceiptInvite                   = "🧾 Тебя пригласили разделить чек от %s · %s.\n"
	textReceiptInviteReminder           = "🔔 Напоминание: нужен твой ответ по чеку от %s · %s.\n"
	textReceiptExpiryReminder           = "🔔 Срок сбора ответов по чеку истекает в течение суток. Открой чек, чтобы завершить расчёт."
	buttonReceiptExpiryReminder         = "Завершить сейчас"
	textReceiptInvitePlace              = "🧾 Тебя пригласили разделить чек «%s», %s · %s.\n"
	textReceiptInviteReminderPlace      = "🔔 Напоминание: нужен твой ответ по чеку «%s», %s · %s.\n"
	textReceiptTitlePlace               = "🧾 Чек «%s» · %s · %s"
	textReceiptTitleNumber              = "🧾 Чек №%s · %s · %s"
	textReceiptInvitePayer              = "Оплатил: %s.\n"
	textReceiptInviteEqual              = "Твоя доля: %s. Подтверди её или нажми «Это не мой чек»; до твоего ответа долг не записан."
	textReceiptInviteAmounts            = "Укажи свою итоговую сумму с учётом сервиса и чаевых — после ответа она сразу запишется твоим долгом плательщику."
	textReceiptInviteItems              = "Выбери, какие блюда были твои. Общие позиции можно отметить нескольким людям. После ответа твоя доля сразу запишется долгом плательщику."
	textReceiptInviteHint               = "\nОткрой свой чек по кнопке ниже. Обычные сообщения и другие долги работают как всегда."
	textReceiptCardChanged              = "Чек изменился. Проверь актуальную карточку ниже."
	textReceiptDebtsRecorded            = "Долги уже записаны"
	textReceiptNoNewDebts               = "Новых долгов для отправки нет."
	textReceiptDebtsForForwarding       = "Запросы готовы к пересылке."
	textReceiptDebtsSent                = "✅ Отправлено на подтверждение:\n• %s"
	textReceiptDebtsAlreadySent         = "\nЗапросы уже подготовлены: %s."
	textReceiptCommittedUnavailable     = "Сохранённый совместный чек недоступен."
	textReceiptDebtMissing              = "Для этого участника нет отдельного долга из чека."
	textReceiptDebtAnswered             = "Получатель уже ответил на этот долг. Посмотри его состояние в разделе «Долги»."
	textReceiptDebtRecipientChanged     = "Получатель долга изменился. Посмотри запись в разделе «Долги»."
	textReceiptDebtProcessed            = "Этот долг уже обработан."
	textReceiptDebtChanged              = "Долг изменился после разделения чека. Проверь запись и получателя в разделе «Долги»."
	textReceiptDebtAlreadyInvited       = "Долг уже отправлен и ждёт подтверждения. При необходимости передай получателю ссылку."
	textReceiptOpenCollectionFirst      = "Сначала открой сбор ответов в редакторе чека."
	textReceiptOwnerCancelled           = "Сбор ответов отменён. Чек остался черновиком."
	textReceiptSavedNoDebts             = "Чек сохранён. Долгов для отправки нет."
	textReceiptSavedDebts               = "🧾 Чек сохранён, долги записаны:\n• "
	textReceiptInvitationsSent          = "Чек №%s: отправлено новых приглашений — %d. Долг каждого запишется сразу после его ответа, без ожидания остальных."
	textReceiptInviteOpen               = "Открыть свой чек"
	buttonReceiptSend                   = "Отправить всем"
	buttonReceiptSendSelected           = "Отправить выбранным"
	buttonReceiptSendViaBot             = "Отправить через бота"
	buttonReceiptSendPrevious           = "Отправить участникам"
	textReceiptSendOnCard               = "Открой нужный чек и нажми «" + buttonReceiptSend + "» на его карточке."
	buttonReceiptManual                 = "Распределю сам"
	buttonReceiptModeEqual              = "Поровну"
	buttonReceiptModeAmounts            = "Каждый укажет сумму"
	buttonReceiptModeItems              = "Каждый выбирает своё"
	textReceiptDraftReading             = "🧾 Читаю чек… Обычно это занимает 10–30 секунд."
	textReceiptDraftUnavailable         = "Редактор чеков пока недоступен. Напиши суммы по людям текстом, чтобы подготовить отдельные долги."
	textReceiptDraftFailed              = "Не удалось открыть черновик чека. Ничего не записано, попробуй /split позже."
	textReceiptDraftEditorFailed        = "Чек создан, но редактор пока не удалось открыть. Попробуй позже."
	textReceiptDraftReady               = "🧾 Черновик готов."
	textReceiptDraftManual              = "🧾 Чек прочитан не полностью. Недостающие данные можно внести в редакторе."
	textReceiptDraftModes               = "\n\nКак разделить чек? Сначала выбери способ, затем людей. Перед отправкой участникам проверь позиции и суммы в редакторе."
	textReceiptModesExpired             = "Кнопки разделения устарели. Открой чек из списка или начни заново."
	textReceiptListUnavailable          = "Совместные чеки пока недоступны."
	textReceiptListFailed               = "Не удалось загрузить чеки. Попробуй /receipts позже."
	buttonReceiptListNew                = "✍️ Новый чек вручную"
	textReceiptManualOpen               = "Открой редактор, чтобы указать позиции или суммы по людям."
	textReceiptModePrompt               = "🧾 <b>Как разделить чек?</b>\nВыбери, как посчитать доли. В совместном чеке сначала проверь суммы, затем добавь людей."
	textReceiptManualEditor             = "🧾 Открой редактор кнопкой ниже и распредели суммы сам. До подтверждения расход и долги не создаются."
	textReceiptEqualAccepted            = "Ты подтвердил(а) долю %s по чеку №%s."
	textReceiptEqualDeclined            = "Ты отказался(ась) от доли по чеку №%s."
	textReceiptEqualDeclinedUndelivered = "Отказ по чеку №%s учтён, но уведомить плательщика не удалось. Сообщи ему сам."
	textReceiptEqualAcceptedUndelivered = "\nОтвет учтён, но плательщика не удалось уведомить. Сообщи ему сам."
	textReceiptEqualOwnerAccepted       = "Чек №%s: %s подтвердил(а) долю %s."
	textReceiptEqualOwnerDeclined       = "Чек №%s: %s отказался(ась) от доли."
	textReceiptEqualUnauthorized        = "Ответить может только приглашённый участник."
	textReceiptEqualAcceptedAlert       = "Доля подтверждена"
	textReceiptTrackOwnExpenses         = "\n\nХочешь вести свои расходы? Напиши сюда «кофе 350»."
	textReceiptEqualDeclinedAlert       = "Отказ отмечен"
	textReceiptEqualParticipantPending  = "\nПодтверди свою долю или откажись. До ответа долг не записан."
	textReceiptEqualParticipantDeclined = "\nТы отказался от этой доли."
	textReceiptEqualParticipantAccepted = "\nТы подтвердил свою долю. Она записана в долг плательщику."
	textReceiptEqualFinalDeclined       = "\nДолг не создан; плательщик оплачивает оставшуюся сумму."
	textReceiptFinalNoAnswer            = "\nПлательщик завершил чек без твоего ответа. Долг по чеку не записан."
	textReceiptShareChanged             = "Доля по чеку изменилась после нового ответа. Было %s, стало %s."
	buttonReceiptShareChanged           = "Открыть чек"
	textReceiptEqualOwnerConfirmed      = "подтвердил долю"
	textReceiptEqualOwnerDeclinedStatus = "отказался"
	textReceiptEqualProgress            = "\n\nПодтвердили или отклонили долю: %d из %d. Долг создаётся только после подтверждения участником."
	buttonReceiptEqualAccept            = "Подтвердить свою долю"
	buttonReceiptEqualDecline           = "✖️ Это не мой чек"
	textReceiptInviteFailed             = "Не удалось доставить приглашение участнику «%s». Нажми «Переслать в личку» и отправь ему готовое приглашение."
	textReceiptInviteShare              = "Переслать в личку"
	textReceiptInviteRetry              = "Повторить только этому участнику"
	textSettlementIncreaseIncoming      = "• %s предлагает добавить %s к существующему долгу"
	textSettlementIncreaseOutgoing      = "• Твой запрос добавить %s к существующему долгу для %s ожидает подтверждения."
	textSettlementPendingLine           = "• Твоё предложение объединить долги с %s ждёт ответа — %s"
	textSettlementOutcomeEven           = "долги взаимно погасятся и ничего не останется"
	textSettlementOutcomeOwed           = "останется один долг: тебе должны "
	textSettlementOutcomeOwe            = "останется один долг: с тебя "

	textHelpTopicsFooter    = "\n\n📖 <b>Подробнее по темам</b> 👇"
	textHelpFeedbackUser    = "💡 <b>Есть идея, как сделать бота удобнее, или нашли ошибку?</b>"
	textHelpFeedbackAdmin   = "💡 <b>Обращения пользователей</b>"
	textHelpPrivateOnly     = "Открой помощь в личном чате с ботом."
	textHelpCommandHint     = "Открой помощь командой /help."
	buttonHelpBack          = "← К помощи"
	buttonHelpBudget        = "💸 Траты и доходы"
	buttonHelpDebts         = "🤝 Долги и чеки"
	buttonHelpAccounts      = "💳 Счета и кредиты"
	buttonHelpInvest        = "📈 Инвестиции"
	buttonHelpPrivacy       = "🔒 Приватность"
	buttonHelpNotifications = "🔔 Уведомления"
	buttonHelpWidgets       = "🧩 Живые карточки"
	buttonHelpPrivacyPolicy = "📄 Политика конфиденциальности"

	textHelpHome = `❔ <b>Как пользоваться ботом</b>

Просто напиши:
• «кофе 350» — <b>расход</b>
• «зарплата 150 000» — <b>доход</b>
• «мне должен Иван 5 рублей» — <b>долг</b>
• «Вася вернул 2000» — <b>возврат долга</b>

<b>Можно голосом.</b> Чек или скрин пришли фото — бот предложит действие.`

	textHelpBudget = `📊 <b>Расходы и доходы</b>

«вчера продукты 85 лари»
«зарплата 150 000»
«сколько потратил за месяц?»

<b>Укажи сумму</b>; дату и валюту — при необходимости.
Записано по ошибке — нажми «↩️ Отменить» или «✏️ Исправить» под ответом бота (либо поставь 👎 на сообщение).
Итог недели — в «🕒 История» или по команде <b>/digest</b>.`

	textHelpDebts = `🤝 <b>Долги и совместные чеки</b>

«мне должен Иван 5 рублей»
«Володя вернул 3 лари»
Или кнопками в «🤝 Долги и чеки»: «➕ Новый долг», «📥 Мне вернули», «📤 Я вернул».
Реквизиты для возврата — кнопкой под списком долгов, должники увидят номер в сводке и скопируют его долгим нажатием.

Выбери получателя из недавних или контактов. Получатель подтверждает долг.

Общий чек: фото → «Разделить чек» → выбрать людей.
Подпись к фото «поровну» сразу открывает режим деления поровну. «На 5 человек» открывает выбор способа разделения.
Каждый отмечает своё, плательщик проверяет итог.
«🤝 Долги и чеки» → «🧾 Чеки» или <b>/receipts</b> — незавершённые чеки; <b>/split</b> — ручной ввод.`

	textHelpAccounts = `💳 <b>Счета и кредиты</b>

«стартовые накопления 250 000» — начальный остаток основного счёта
«открыл счёт TBC в лари, на нём 3200»
«потратил 20 лари со счёта TBC»
«ипотека, платёж 35 000 до 15 числа»

Если счетов несколько, <b>укажи нужный</b>.
Валюту для следующих записей можно выбрать командой <b>/currency</b> или в панели <b>Капитал → Счета</b>.
Кнопка «✅ Оплатил» в /credits или под напоминанием запишет платёж по кредиту.
<b>Проверь сумму перед подтверждением.</b>`

	textHelpInvest = `📈 <b>Инвестиции и вклады</b>

«купил 0,05 ETH за 580 долларов»
«купил 10 акций SBER по 300 рублей»
«открыл вклад 300 000 под 16% на полгода»

Для покупки укажи <b>количество, цену и валюту</b>.
Для вклада — <b>сумму, ставку и срок</b>.
Сводки открываются в «💼 Финансы».`

	textHelpPrivacy = `🔒 <b>Приватность, выгрузка и удаление</b>

• <b>Кто что видит:</b> личные траты, доходы и счета видишь только ты. В общем чеке видны позиции и доли; в долге — сумма, комментарий и реквизиты. Банковские пароли и ключи не запрашиваются.
• <b>ИИ и сроки:</b> текст, голос и фото обрабатываются сторонними ИИ-сервисами. Фото чеков хранятся 30 дней. Подробности — в политике конфиденциальности.
• <b>Выгрузка и удаление:</b> экспорт в Excel — в панели. Для удаления профиля ТратКота отправь <b>/delete_me</b> и подтверди кнопкой. Подтверждённые общие долги останутся у второй стороны без твоего имени. Данные в резервных копиях исчезнут по мере их ротации.`
)

const ()

const (
	buttonPhotoExpense      = "💸 Расход"
	buttonPhotoIncome       = "💰 Доход"
	buttonPhotoSplit        = "🧾 Разделить чек"
	buttonPhotoCancel       = "✖️ Отмена"
	buttonPhotoInspect      = "🔍 Прочитать фото"
	buttonPhotoInspectOld   = "🔍 Просто разобрать"
	buttonPhotoDebt         = "🤝 Записать долг"
	textPhotoChoose         = "Что сделать с фото? «Разделить чек» — общий счёт, «Записать долг» — долг с одним человеком."
	textPhotoChoiceExpired  = "Кнопки для фото устарели. Пришли фото ещё раз."
	textPhotoChoiceCanceled = "Выбор отменён. Ничего не записано."
	textPhotoDebtDetails    = "Напиши, кто кому и сколько должен. Например: «Самвел должен мне 5 лари» или «Я должен Володе 10 лари». Чтобы выйти, нажми «Отмена»."
	textPhotoTooLarge       = "Файл больше 2 МБ. Пришли изображение как фото или уменьши размер файла."
	textPhotoTooMany        = "Слишком много фото в обработке. Попробуй чуть позже."
	buttonPhotoInvestments  = "📈 Крипта и Акции"
	textPhotoAuthorOnly     = "Это действие доступно только автору фото в его личном чате."
	textPhotoFinishFeedback = "Сначала заверши режим предложений кнопкой меню."
)

const (
	textPhotoUnavailable            = "Распознавание фото сейчас недоступно. Для разделения чека можно открыть ручной редактор командой /split, для другой записи напиши данные текстом."
	textPhotoDownloadFailed         = "Не удалось загрузить фото. Пришли его ещё раз."
	textPhotoNotSaved               = "Ничего не записано."
	textPhotoBuy                    = "Покупка"
	textPhotoSell                   = "Продажа"
	textPhotoTradePreview           = "предпросмотр заявки"
	textPhotoTradePending           = "заявка в работе"
	textPhotoTradeFilled            = "сделка исполнена"
	textPhotoTradeClosed            = "заявка отменена или отклонена"
	textPhotoTradeUnknown           = "статус сделки не виден"
	textPhotoTradePaid              = "Списание"
	textPhotoTradeReceived          = "Получение"
	textPhotoTradeSold              = "Продано"
	textPhotoTradeSaleReceived      = "Получено"
	textPhotoTradeDate              = "Дата сделки"
	textPhotoTradeDateUnreadable    = "Не получилось распознать дату сделки на скриншоте. Укажи её вручную или пришли изображение ещё раз."
	textPhotoTradeUnitPrice         = "Цена за единицу"
	textPhotoTradeFee               = "Комиссия"
	textPhotoTradeCheck             = "Если сделка прошла, пришли скрин исполнения или напиши, сколько списали и сколько получил."
	textPhotoTradeRecord            = "Чтобы учесть сделку, напиши её текстом с фактическими суммами и датой."
	buttonPhotoTradeSave            = "✅ Записать"
	textPhotoTradeConfirm           = "Если сделка прошла с этими суммами, нажми «Записать». Если суммы изменились — напиши фактические."
	textPhotoTradePickAccount       = "Если сделка прошла с этими суммами, выбери счёт списания. Если суммы изменились — напиши фактические."
	textPhotoTradePickAccountFilled = "Выбери счёт списания, чтобы добавить покупку в портфель."
	textPhotoTradePickSaleAccount   = "Выбери счёт зачисления, чтобы записать продажу."
	textPhotoTradePickAccountText   = "Подходящих счетов несколько. Напиши «Запиши со счёта» и название."
	textPhotoSalePickAccountText    = "Подходящих счетов несколько. Напиши «Запиши на счёт» и название."
	textPhotoTradeConfirmFilled     = "Нажми «Записать», чтобы добавить покупку в портфель."
	textPhotoTradeConfirmSaleFilled = "Нажми «Записать», чтобы добавить продажу в портфель."
	textPhotoTradeSaved             = "✅ Записал покупку: %s %s за %s (счёт «%s»)."
	textPhotoTradeSavedNoAccount    = "✅ Записал покупку: %s %s за %s."
	textPhotoSaleSaved              = "✅ Записал продажу: %s %s, получено %s (счёт «%s»)."
	textPhotoSaleSavedNoAccount     = "✅ Записал продажу: %s %s, получено %s."
	textPhotoTradeCanceled          = "Запись покупки отменена, ничего не записано."
	textPhotoTradeExpired           = "Подтверждение для этого скрина устарело или уже обработано. Пришли фото ещё раз."
	textPhotoTradeDuplicate         = "Похожая покупка сегодня уже записана. Если нужна ещё одна такая же, напиши её текстом и подтверди повтор."
	textPhotoSaleCanceled           = "Запись продажи отменена, ничего не записано."
	textPhotoSaleDuplicate          = "Похожая продажа уже записана. Если нужна ещё одна такая же, напиши её текстом и подтверди повтор."
	textPhotoBalances               = "Остатки на фото"
)

const (
	textPhotoTradeJournal      = "Журнал транзакций биржи"
	textPhotoTradeContract     = "Контракт"
	textPhotoTradeDirection    = "Направление по контракту"
	textPhotoTradeCashFlow     = "Движение средств"
	textPhotoTradePosition     = "Позиция"
	textPhotoTradeExecution    = "Цена исполнения"
	textPhotoTradeJournalCheck = "Журнал не подтверждает зачисление монет. Если это покупка, напиши, сколько %s зачислили, сколько за них заплатил и когда, или пришли историю исполнений.\n\nЕсли купил сегодня и знаешь фактическую сумму в USD или ₽, могу записать приблизительное количество по текущему курсу. Для этого напиши сумму и попроси оценить количество."
	textPhotoCoins             = "монет"
	textPhotoReplyToImage      = "Ответь на нужное фото в Telegram или отправь его ещё раз. По «первому» или «второму» я могу выбрать не тот снимок. Ничего не записано."
)

const (
	buttonStartingBalances         = "Настроить остатки голосом"
	buttonStartingBalancesSave     = "Подтвердить"
	buttonStartingBalancesCancel   = "Отмена"
	textStartingBalancesAsk        = "Назови одним голосовым сообщением остатки на счетах и уже открытые вклады. Для вклада назови банк, сумму, годовую ставку, когда выплачиваются проценты и остаются ли они на вкладе. Я покажу список перед сохранением."
	textStartingBalancesExpired    = "Настройка завершена или истекла. Начни заново через справку по счетам."
	textStartingBalancesCanceled   = "Настройка отменена. Остатки и вклады не сохранены."
	textStartingBalancesSaved      = "Стартовые остатки и вклады сохранены."
	textStartingBalancesValidation = "%s. Проверь данные и начни настройку заново через справку по счетам."
	textStartingBalancesUnclear    = "Не удалось разобрать остатки или условия вкладов. Попробуй назвать их ещё раз."
	textStartingBalancesFailed     = "Не удалось завершить настройку. Проверь счета и вклады в панели или начни заново через справку."
	textStartingBalancesPreview    = "Проверь стартовые остатки и вклады"
	textStartingBalanceAccount     = "\n• %s — %s на %s"
	textStartingBalanceDeposit     = "\n• Вклад в «%s» — %s под %d,%02d%% годовых, %s, расчёт с %s"
	textStartingBalanceMaturity    = ", до %s"
	textStartingNoCapitalization   = ", без капитализации"
	textStartingCapitalization     = ", с капитализацией"
	textStartingBalancesConfirm    = "\n\nЧтобы сохранить список, нажми «Подтвердить». Если нужно исправить данные, пришли новое голосовое сообщение."
)

var startingPayoutLabels = map[domain.Payout]string{
	domain.PayoutDaily:     "ежедневно",
	domain.PayoutMonthly:   "ежемесячно",
	domain.PayoutQuarterly: "ежеквартально",
	domain.PayoutYearly:    "ежегодно",
	domain.PayoutAtEnd:     "в конце срока",
}

const (
	textBalanceChoice                = "«%s»: %s → %s (разница %s).\nКак учесть разницу?\n\nКорректировка — расход или доход в бюджете этого месяца.\nСтартовый остаток — изменит начальную сумму и историю счёта, без операции в бюджете."
	buttonBalanceCorrection          = "Корректировка · в бюджет"
	buttonBalanceOpening             = "Стартовый · без операции"
	textBalanceFirstOpening          = "«%s»: стартовые накопления ещё не заданы. Разницу %s учту как стартовую сумму; бюджет месяца не изменится."
	buttonBalanceFirstOpening        = "Учесть в стартовых"
	textBalanceFirstCorrection       = "«%s»: стартовые накопления ещё не заданы. Разницу %s запишу корректировкой в бюджет месяца."
	buttonBalanceFirstCorrection     = "Записать корректировку"
	textBalanceChoiceSendFailed      = "Не удалось показать кнопки. Баланс не менялся; повтори запрос."
	textBalanceChoiceInvalid         = "Недействительный выбор"
	textBalanceChoiceExpired         = "Выбор истёк или уже обрабатывается. Назови баланс ещё раз."
	textBalanceChoiceOperationResult = "корректировка в бюджете"
	textBalanceChoiceOpeningResult   = "исправлен стартовый остаток без операции в бюджете"
	textBalanceChoiceResult          = "«%s»: было %s, стало %s. Разница %s — %s."

	textWidgetAdminOnly      = "Доступно только администратору в личном чате."
	textWidgetLoadFailed     = "Не удалось загрузить режим карточек, попробуй ещё раз."
	textWidgetModeSame       = "Этот режим уже выбран."
	textWidgetSaveFailed     = "Не удалось сменить режим карточек, попробуй ещё раз."
	textWidgetSavedReopen    = "Режим сохранён, открой его заново."
	textWidgetRetryCleared   = "Пауза сброшена — следующая отправка проверит Telegram API."
	textWidgetModeAuto       = "авто — по WebApp API из панели и отклику клиента"
	textWidgetModeOn         = "всегда карточки"
	textWidgetModeOff        = "всегда текст"
	textWidgetGlobalAuto     = "всем авто — по устройству каждого"
	textWidgetGlobalOn       = "всем вкл — всегда карточки"
	textWidgetGlobalOff      = "всем выкл — всегда текст"
	textWidgetCurrentText    = "текст"
	textWidgetCurrentCards   = "карточки"
	textWidgetClientNever    = "панель в Telegram ещё не открывали"
	textWidgetSettingsHeader = "🧩 <b>Живые карточки</b> · видит только администратор\n\nДля всех: <b>%s</b>\nТвой режим: <b>%s</b>\nСейчас для тебя: <b>%s</b>\nWebApp API из панели: %s\nВ режиме «авто» карточки — с WebApp API %s"
	textWidgetSwitchedOff    = "\n\n⛔ На сервере включён WIDGETS_DISABLED: все получают текст."
	textWidgetAPIBlocked     = "\n\n⛔ Telegram API временно запрещает боту виджеты (%s). Пауза до %s — пока работает текст."
	textWidgetUnseenFallback = "\n\n⚠️ Клиент не подтвердил показ карточки — временно включён текст до повторного входа в панель."
	buttonWidgetModeAuto     = "Авто"
	buttonWidgetModeOn       = "Вкл"
	buttonWidgetModeOff      = "Выкл"
	buttonWidgetGlobalAuto   = "Всем авто"
	buttonWidgetGlobalOn     = "Всем вкл"
	buttonWidgetGlobalOff    = "Всем выкл"
	buttonWidgetRetry        = "🔄 Проверить снова"
)

var zoneCityLabels = map[string]string{
	"Europe/Moscow":       "Москва",
	"Europe/Simferopol":   "Симферополь",
	"Europe/Minsk":        "Минск",
	"Europe/Istanbul":     "Стамбул",
	"Europe/Kaliningrad":  "Калининград",
	"Europe/Kyiv":         "Киев",
	"Europe/Kiev":         "Киев",
	"Europe/Berlin":       "Берлин",
	"Europe/Belgrade":     "Белград",
	"Europe/Warsaw":       "Варшава",
	"Europe/Prague":       "Прага",
	"Europe/Vienna":       "Вена",
	"Europe/Paris":        "Париж",
	"Europe/Madrid":       "Мадрид",
	"Europe/Rome":         "Рим",
	"Europe/Lisbon":       "Лиссабон",
	"Europe/London":       "Лондон",
	"Europe/Samara":       "Самара",
	"Asia/Tbilisi":        "Тбилиси",
	"Asia/Yerevan":        "Ереван",
	"Asia/Baku":           "Баку",
	"Asia/Dubai":          "Дубай",
	"Asia/Yekaterinburg":  "Екатеринбург",
	"Asia/Almaty":         "Алматы",
	"Asia/Qyzylorda":      "Алматы",
	"Asia/Aqtobe":         "Актобе",
	"Asia/Aqtau":          "Актау",
	"Asia/Atyrau":         "Атырау",
	"Asia/Oral":           "Уральск",
	"Asia/Tashkent":       "Ташкент",
	"Asia/Samarkand":      "Самарканд",
	"Asia/Bishkek":        "Бишкек",
	"Asia/Omsk":           "Омск",
	"Asia/Novosibirsk":    "Новосибирск",
	"Asia/Krasnoyarsk":    "Красноярск",
	"Asia/Bangkok":        "Бангкок",
	"Asia/Ho_Chi_Minh":    "Хошимин",
	"Asia/Irkutsk":        "Иркутск",
	"Asia/Makassar":       "Бали",
	"Asia/Singapore":      "Сингапур",
	"Asia/Yakutsk":        "Якутск",
	"Asia/Tokyo":          "Токио",
	"Asia/Seoul":          "Сеул",
	"Asia/Vladivostok":    "Владивосток",
	"Asia/Sakhalin":       "Южно-Сахалинск",
	"Asia/Magadan":        "Магадан",
	"Asia/Kamchatka":      "Камчатка",
	"Asia/Jerusalem":      "Тель-Авив",
	"Asia/Tel_Aviv":       "Тель-Авив",
	"Asia/Nicosia":        "Кипр",
	"Europe/Nicosia":      "Кипр",
	"Asia/Famagusta":      "Кипр",
	"Asia/Kolkata":        "Индия",
	"America/New_York":    "Нью-Йорк",
	"America/Chicago":     "Чикаго",
	"America/Denver":      "Денвер",
	"America/Los_Angeles": "Лос-Анджелес",
}

const (
	buttonDebtNew       = "➕ Новый долг"
	buttonDebtRepaidMe  = "📥 Мне вернули"
	buttonDebtRepaidI   = "📤 Я вернул"
	buttonDebtOwed      = "📥 Мне должны"
	buttonDebtOwe       = "📤 Я должен"
	buttonDebtSplit     = "➗ Поровну"
	buttonDebtItems     = "🧾 По позициям чека"
	buttonRepayNet      = "%s · %s"
	buttonPaymentMine   = "💳 Мои реквизиты: %s"
	buttonPaymentMany   = "💳 Мои реквизиты: %d"
	buttonPaymentDelete = "🗑 %s · …%s"
	buttonPaymentMore   = "➕ Добавить ещё"
	buttonPaymentSet    = "💳 Указать реквизиты"

	buttonNewReceipt   = "🧾 Новый чек"
	textDebtsMenu      = "🤝 Запиши долг, отметь возврат или создай общий чек. Можно сразу прислать фото чека."
	textNewDebtMenu    = "➕ <b>Новый долг</b>\nКто должен вернуть деньги — ты или другой человек?"
	textDebtOwedPrompt = "📥 <b>Мне должны</b>\nНапиши, кто и сколько, можно со сроком и за что:\n" +
		"«Иван 5000»\n«Вася 3000 до 15 ноября за билеты»\n«Петя 50 долларов»"
	textDebtOwePrompt = "📤 <b>Я должен</b>\nНапиши, кому и сколько, можно со сроком и за что:\n" +
		"«Ивану 5000»\n«Маше 2000 до пятницы за такси»"
	textDebtRepaidMePrompt = "📥 <b>Мне вернули</b>\nЕсли сумма как в строке внизу — выбери её 👇\nЕсли вернули часть — напиши: «Иван вернул 2000»."
	textDebtRepaidIPrompt  = "📤 <b>Я вернул</b>\nЕсли сумма как в строке внизу — выбери её 👇\nЕсли вернул часть — напиши: «вернул Ивану 2000»."
	textDebtRepaidMeNone   = "📥 Сейчас тебе никто не должен."
	textDebtRepaidINone    = "📤 Сейчас у тебя нет долгов."

	textPaymentExamples = "«Т-Банк +7 900…»\n«Яндекс Банк 2204 …»"
	textPaymentAsk      = "💳 <b>Мои реквизиты</b>\n" +
		"Укажи карту, телефон (СБП) или IBAN, куда тебе удобно получать переводы. Друзья увидят реквизиты прямо в списке долгов и скопируют номер долгим нажатием — без вопросов «куда скинуть?» каждый раз.\n\n" +
		"Напиши банк и номер, несколько — каждые с новой строки:\nПримеры:\n" +
		textPaymentExamples
	textPaymentList   = "💳 <b>Мои реквизиты</b>\n%s\n\n"
	textPaymentMore   = "Чтобы добавить ещё, напиши банк и номер, несколько — каждые с новой строки:\nПримеры:\n" + textPaymentExamples + "\n🗑 — удалить.\n"
	textPaymentFull   = "Сохранено максимум. Чтобы добавить новые, удали лишние кнопкой 🗑.\n"
	textPaymentSeen   = "Эти реквизиты видят те, кто должен тебе деньги, прямо в списке долгов — номер копируется долгим нажатием без лишней переписки."
	textPaymentSaved  = "✅ <b>Реквизиты сохранены</b>\n%s\n\nТеперь те, кто должен тебе деньги, увидят их в списке долгов и скопируют номер долгим нажатием. Изменить или удалить — кнопкой «💳 Мои реквизиты» под списком."
	textPaymentPrompt = "💳 <b>Куда тебе переводить долги?</b>\n" +
		"Укажи банк и карту, телефон (СБП) или IBAN (можно несколько): друзья увидят реквизиты в списке долгов и скопируют номер долгим нажатием, не спрашивая каждый раз «куда скинуть?»."
	textPersonPayTo   = "💳 Вернуть: %s"
	textPersonPayToOr = "💳 или: %s"
)
