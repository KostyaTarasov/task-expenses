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
	"github.com/go-telegram/bot/models"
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
	textGreetingVoicePhoto = "🎙 Можно голосом, а чек или скрин — фото: распознаю и спрошу, что записать."
	textGreetingVoice      = "🎙 Можно голосом: «кофе триста пятьдесят»."
	textGreetingPhoto      = "📷 Чек или скрин — фото: распознаю и спрошу, что записать."

	BotDescription = "🐱 Куда уходят деньги?\nТратКот посчитает\n\n" +
		"✍️ Пиши расходы и доходы\n" +
		"🎙 Или голосом: «кофе 350»\n" +
		"📊 Бюджет, счета и долги\n" +
		"🧾 Дели чеки с друзьями по фото"
	BotShortDescription = "Учёт расходов и доходов текстом или голосом. Бюджет, счета и долги — всё под рукой."
)

var BotCommands = []models.BotCommand{
	{Command: "menu", Description: "Показать кнопки"},
}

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
	textDailyLimit         = "На сегодня исчерпан суточный лимит бесплатных запросов к ИИ. Он обновится в 00:00 UTC, данные не потеряны."
	textOverloaded         = "Все модели ИИ сейчас перегружены. Попробуй %s."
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

	textPanelNotConfigured = "Веб-панель не настроена."
	textPanelLinkFailed    = "Не удалось подготовить ссылку, попробуй позже."
	textPanelTitle         = "🌐 Вход в веб-панель"
	textPanelButton        = "Открыть панель"
	textCardDebtTitle      = "🤝 Отправить приглашение в долг"
	textCardDebt           = "🤝 <b>Долг в боте учёта расходов</b>\n"
	textCardReceiptTitle   = "🧾 Отправить приглашение в чек"
	textCardReceiptHint    = "Приглашаю разделить чек. Открой его в боте и выбери своё."
	textCardReceipt        = "🧾 <b>Приглашаю разделить чек</b>\nОткрой его в боте и выбери, что было твоим."
	textCardOpen           = "Открыть в боте"

	textUndoAsk       = "Отменить записи из этого сообщения?"
	textUndoDone      = "↩️ Отменил:"
	textUndoKept      = "Оставил как есть."
	textUndoExpired   = "Отменить уже нельзя: запись удалена или бот перезапускался. Удали её в веб-панели."
	textUndoExpense   = "расход"
	textUndoIncome    = "доход"
	buttonUndoDelete  = "🗑 Удалить"
	buttonUndoKeep    = "Оставить"
	buttonUndoReply   = "↩️ Отменить"
	buttonEditInPanel = "✏️ Исправить"
	PanelButton       = "Веб-панель"

	textBudgetTitle  = "За %s:"
	textBudgetEarned = "💰 Получено: "
	textBudgetSpent  = "💸 Потрачено: "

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

	textCreditsTitle  = "💳 <b>Кредиты</b>"
	textCreditsEmpty  = "💳 Кредитов пока нет. Напиши, например: «ипотека 35 000 рублей до 15 числа» — напомню в день платежа."
	textCreditName    = "Кредит"
	textCreditAmount  = "Платёж"
	textCreditNext    = "Когда"
	textCreditToday   = "сегодня"
	textCreditsTotal  = "В месяц: "
	textCreditsPaused = "⏸ На паузе: "
	textCreditsHint   = "В день платежа после 10:00 придёт напоминание, кнопка в нём запишет расход «кредиты»."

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
	textDebtsIOwe                  = "Мои долги: "
	textDebtsInvites               = "Ждут твоего подтверждения"
	textDebtsUnsent                = "📝 <b>Ниже — долги, которые ещё никому не отправлены.</b> Их видишь только ты, в суммы они не входят. Нажми, чтобы выбрать получателя."
	buttonDebtSendUnsent           = "📤 Отправить: %s — %s"
	textDebtsOutgoing              = "⏳ <b>Отправлены тобой — ждут подтверждения</b> (в суммы пока не входят):"
	textDebtsOutgoingLine          = "• %s — %s"
	textDebtsOutgoingLinkMark      = " · 🔗 только ссылка"
	textDebtsOutgoingLink          = "🔗 — долг только со ссылкой-приглашением: бот его никому не отправлял, ссылка сработает, если переслать её вручную."
	textDebtsInviteOwed            = ": тебе должны "
	textDebtsInviteOwe             = ": с тебя "
	textDebtsApprox                = "≈ "
	textDebtsOf                    = " из %s"
	textDebtsDue                   = ", до %s"
	textDebtsOverdue               = " ⚠️ срок прошёл"
	textDebtsUnconfirmed           = " · ⏳ возврат %s ждёт подтверждения"
	textDebtsHint                  = "──────────────\n<b>Как добавить и вернуть</b>\n" + textDebtsHintBody
	textDebtsHintFolded            = "<blockquote expandable>💡 <b>Как добавить и вернуть</b>\n" + textDebtsHintBody + "</blockquote>"
	textDebtsHintBody              = "<b>Добавить:</b> «мне должен Иван 5 рублей».\n<b>Со сроком:</b> «дал Васе в долг 5000 долларов до 15 ноября».\n<b>Возврат долга:</b> «Вася вернул 2000 долларов».\nМожно прислать <b>фото чека</b> и выбрать «Долг» или «Разделить чек».\nИли нажми <b>«➕ Новый долг»</b>, <b>«📥 Мне вернули»</b> или <b>«📤 Я вернул»</b> внизу 👇"
	textPersonOwed                 = " · тебе должны"
	textPersonOwe                  = " · твой долг"
	textPersonLineOwed             = "тебе "
	textPersonLineOwe              = "с тебя "
	textPersonTotal                = "<b>Итого: %s</b>"
	textPersonTotalOwed            = "<b>Итого: тебе должны %s</b>"
	textPersonTotalOwe             = "<b>Итого: с тебя %s</b>"
	textPersonTotalEven            = "<b>Итого: долги взаимно гасятся</b>"
	textPersonTotalUnknown         = "Итог не посчитан: для части долгов нет курса."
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
	textInviteCardHintOwe   = "Если всё верно, выбери, как это было: «мне дали деньги» — деньги пришли тебе на карту или наличными, «за меня заплатили» — за тебя оплатили покупку или счёт. Если долга нет — «Я не должен». Долг появится в разделе «🤝 Долги и чеки» и будет виден обоим."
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
	buttonSentOne           = "⏳ Ждёт ответа: %s · %s"
	buttonSentMany          = "⏳ Ждут ответа (%d)"
	buttonSentItem          = "%s · %s"
	buttonSentRemind        = "🔔 Напомнить: %s"
	buttonSentWithdraw      = "✖️ Отозвать запрос"
	buttonSentAll           = "⬅️ Все отправленные"
	textSentChoose          = "⏳ <b>Отправлены тобой — ждут подтверждения</b>\nВыбери долг, чтобы напомнить о нём или отозвать запрос."
	textSentCard            = "⏳ <b>Ждёт подтверждения</b>\n%s"
	textSentOwedToMe        = "%s тебе должен %s"
	textSentIOwe            = "Твой долг: %s — %s"
	textSentFor             = "\nЗа что: %s"
	textSentAt              = "\nОтправлено: %s"
	textSentWaiting         = "\n%s пока не ответил(а). Напомнить можно раз в 6 часов."
	textSentLinkOnly        = "\n🔗 Запрос только ссылкой: бот его никому не отправлял, напомнить некому."
	textSentWithdrawHint    = "\n\n«✖️ Отозвать запрос» не удаляет долг: он останется у тебя неотправленным, его можно исправить и отправить снова."
	textSentNone            = "Отправленных долгов, которые ждут подтверждения, нет."
	textSentGone            = "Этот долг уже не ждёт подтверждения. Посмотри его в «🤝 Долги и чеки»."
	textSentReminded        = "🔔 Напоминание отправлено: %s"
	textSentTooSoon         = "Напомнить %s можно после %s — между напоминаниями 6 часов."
	textDebtWithdrawn       = "↩️ Запрос отозван: %s · %s. Долг остался у тебя неотправленным — его можно исправить или отправить снова в «🤝 Долги и чеки»."
	buttonDuplicateDrop     = "🗑 Удалить мою запись: %s"
	buttonDuplicateKeep     = "Оставить обе"
	textDuplicateFound      = "Похоже, этот долг у тебя уже был записан отдельно: %s. Удалить твою запись, чтобы не считать долг дважды?"
	textDuplicateDropped    = "🗑 Твоя отдельная запись удалена, остался общий долг."
	textDuplicateKept       = "Хорошо, обе записи остаются."
	textRemindersTitle      = "⏰ <b>Напоминание о долгах</b>"
	textReminderDue         = "• Сегодня срок возврата. %s%s — %s."
	textReminderOverdue     = "• Срок возврата прошёл %s. %s%s — %s."

	textDigestTitle              = "📅 <b>Итог недели · %s–%s</b>"
	textDigestSpent              = "По записанным тратам: <b>%s</b> (%s)."
	textDigestTopCategory        = "Заметная категория: <b>%s</b> — %s."
	textDigestPrevWeek           = "За предыдущие 7 дней было записано: %s."
	textDigestEmpty              = "📅 <b>Итог недели</b>\n\nЗа последние 7 дней записанных трат не было — автоматическая сводка без записей не присылается."
	textDigestStatusOn           = "Еженедельная сводка: <b>включена</b> (по воскресеньям, только если за неделю были записи)."
	textDigestStatusOff          = "Еженедельная сводка: <b>отключена</b>."
	buttonDigestOff              = "🔕 Отключить сводку недели"
	buttonDigestOn               = "🔔 Включить сводку недели"
	textDigestTurnedOff          = "Еженедельная сводка отключена"
	textDigestTurnedOn           = "Еженедельная сводка включена"
	textDigestPrivateOnly        = "Управление сводкой доступно только в личном чате с ботом."
	textDigestUpdateFailed       = "Не удалось обновить настройку сводки, попробуй ещё раз."
	textExpenseWidgetUpdated     = "Записал расход: %s — %s (%s)"
	textExpenseWidgetLimitStatus = "\nЛимит «%s»: %s из %s (%d%%)"
	textDepositAdvanceCard       = "🔔 Скоро заканчивается вклад «%s» — %s.\nС процентами к окончанию срока: <b>%s</b>.\n\nВ день окончания пришлю карточку, чтобы отметить возврат денег или продление."
	textDigestSubscriptionsMonth = "Подписки в этом месяце: <b>%s</b> (%s)."
	textCreditAdvanceWarning     = "\n⚠️ Ближайший платёж через %s: <b>%s</b> — %s (%s)"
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
	textReceiptInvite              = "🧾 Тебя пригласили разделить чек №%s от %s · %s %s.\n"
	textReceiptInviteReminder      = "🔔 Напоминание: нужен твой ответ по чеку №%s от %s · %s %s.\n"
	textReceiptInvitePayer         = "Оплатил: %s.\n"
	textReceiptInviteEqual         = "Чек разделён поровну. Твоя доля уже записана долгом плательщику. Подтверждать её отдельно не нужно."
	textReceiptInviteAmounts       = "Укажи свою итоговую сумму с учётом сервиса и чаевых — после ответа она сразу запишется твоим долгом плательщику."
	textReceiptInviteItems         = "Выбери, какие блюда были твои. Общие позиции можно отметить нескольким людям. После ответа твоя доля сразу запишется долгом плательщику."
	textReceiptInviteHint          = "\nОткрой свой чек по кнопке ниже. Обычные сообщения и другие долги работают как всегда."
	textReceiptInviteOpen          = "Открыть свой чек"
	textReceiptInviteFailed        = "Не удалось доставить приглашение участнику «%s». Передай ему ссылку: открыть её сможет только выбранный человек."
	textReceiptInviteShare         = "Передать приглашение"
	textReceiptInviteRetry         = "Повторить только этому участнику"
	textSettlementIncreaseIncoming = "• %s предлагает добавить %s к существующему долгу"
	textSettlementIncreaseOutgoing = "• Твой запрос добавить %s к существующему долгу для %s ожидает подтверждения."
	textSettlementPendingLine      = "• Твоё предложение объединить долги с %s ждёт ответа — %s"
	textSettlementOutcomeEven      = "долги взаимно погасятся и ничего не останется"
	textSettlementOutcomeOwed      = "останется один долг: тебе должны "
	textSettlementOutcomeOwe       = "останется один долг: с тебя "
)
