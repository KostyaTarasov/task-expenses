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

	BotDescription = "Помогу записать расход или разделить общий чек прямо в Telegram.\n\n" +
		"• Пришлите фото чека — каждый участник выберет своё и увидит, сколько вернуть\n" +
		"• Пишите траты, доходы и долги своими словами: «кофе 350», «вчера такси 12$»\n" +
		"• Веб-панель для проверки чеков, таблиц и счетов\n\n" +
		"Нажмите «Старт» 👇"
	BotShortDescription = "Личные и общие расходы в Telegram: разделите общий чек по фото или запишите трату одной фразой."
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
	textPhotoAsFile        = "Пришлите картинку как фото, а не файлом"
	textRecordingTooLong   = "Распознаю записи до двух минут. Запишите короче или напишите текстом"
	textNotHeard           = "Не расслышал. Повторите или напишите текстом"
	textPhotoUnreadable    = "Не получилось разобрать фото. Пришлите его чётче или напишите текстом"
	textVoiceNotice        = "ℹ️ Голос распознаю автоматически и могу ослышаться, особенно в числах. Если сумма не та, напишите, что исправить"
	textPhotoNotice        = "ℹ️ Фото читаю автоматически и могу ошибиться в цифрах. Сверьте сумму с чеком и напишите, если нужно исправить"
	textUnavailable        = "Сервис сейчас недоступен, попробуйте позже"
	textDailyLimit         = "На сегодня исчерпан суточный лимит бесплатных запросов к ИИ. Он обновится в 00:00 UTC, данные не потеряны."
	textOverloaded         = "Все модели ИИ сейчас перегружены. Попробуйте %s."
	textAIQueued           = "⏳ Сейчас много запросов к ИИ, ваше сообщение в очереди. Отвечу, как только дойдёт очередь."
	textAIQueueFull        = "Сейчас слишком много запросов к ИИ. Сообщение не записано — отправьте его ещё раз через минуту."
	textAIUserBusy         = "⏳ Ещё разбираю ваши предыдущие сообщения. Это не записано — отправьте его после ответа."
	textAIQueueTimeout     = "Очередь к ИИ не дошла до вашего сообщения, оно не записано. Отправьте его ещё раз через минуту."
	textRetrySoon          = "через минуту"
	textRetryIn            = "через %s"
	textMenuFailed         = "Не удалось получить данные, попробуйте позже."
	textMenuRestored       = "Выберите нужный раздел на клавиатуре ниже 👇"
	textSectionUnavailable = "Раздел пока недоступен."
	textWealthMenu         = "💼 <b>Финансы</b>\nВыберите раздел 👇"
	textWarning            = "⚠️ "

	textPanelNotConfigured = "Веб-панель не настроена."
	textPanelLinkFailed    = "Не удалось подготовить ссылку, попробуйте позже."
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
	textUndoExpired   = "Отменить уже нельзя: запись удалена или бот перезапускался. Удалите её в веб-панели."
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
	textAssetsEmpty  = "📈 Крипты и акций пока нет. Напишите, например: «у меня 0,01 BTC, купил давно»."
	textCryptoTitle  = "💎 <b>Крипта</b>"
	textCryptoEmpty  = "💎 Крипты пока нет. Напишите, например: «у меня 0,01 BTC, купил давно»."
	textStocksTitle  = "📈 <b>Акции</b>"
	textStocksEmpty  = "📈 Акций пока нет. Напишите, например: «купил 10 акций Сбера по 300 ₽»."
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
	textDepositsEmpty  = "🏦 Открытых вкладов нет. Напишите, например: «открыл вклад в Сбере 300к под 16% на полгода»."
	textDepositsTotal  = "Всего с процентами: "
	textDepositBank    = "Банк"
	textDepositAmount  = "Сумма"
	textDepositRate    = "%"
	textDepositUntil   = "До"
	textDepositUnnamed = "Вклад"
	textDepositMatured = "срок истёк"

	textCreditsTitle  = "💳 <b>Кредиты</b>"
	textCreditsEmpty  = "💳 Кредитов пока нет. Напишите, например: «ипотека 35 000 рублей до 15 числа» — напомню в день платежа."
	textCreditName    = "Кредит"
	textCreditAmount  = "Платёж"
	textCreditNext    = "Когда"
	textCreditToday   = "сегодня"
	textCreditsTotal  = "В месяц: "
	textCreditsPaused = "⏸ На паузе: "
	textCreditsHint   = "В день платежа после 10:00 придёт напоминание, кнопка в нём запишет расход «кредиты»."

	textRecentEmpty        = "🕒 Записей пока нет. Напишите, например: «кофе 350»."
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
	textDebtsInvites               = "Ждут вашего подтверждения"
	textDebtsUnsent                = "📝 <b>Ниже — долги, которые вы ещё никому не отправили.</b> Их видите только вы, в суммы они не входят. Нажмите, чтобы выбрать получателя."
	buttonDebtSendUnsent           = "📤 Отправить: %s — %s"
	textDebtsOutgoing              = "⏳ <b>Вы отправили — ждут подтверждения</b> (в суммы пока не входят):"
	textDebtsOutgoingLine          = "• %s — %s"
	textDebtsOutgoingLinkMark      = " · 🔗 только ссылка"
	textDebtsOutgoingLink          = "🔗 — долг только со ссылкой-приглашением: бот его никому не отправлял, ссылка сработает, если вы сами её переслали."
	textDebtsInviteOwed            = ": вам должны "
	textDebtsInviteOwe             = ": вы должны "
	textDebtsApprox                = "≈ "
	textDebtsOf                    = " из %s"
	textDebtsDue                   = ", до %s"
	textDebtsOverdue               = " ⚠️ срок прошёл"
	textDebtsUnconfirmed           = " · ⏳ возврат %s ждёт подтверждения"
	textDebtsHint                  = "──────────────\n<b>Как добавить и вернуть</b>\n" + textDebtsHintBody
	textDebtsHintFolded            = "<blockquote expandable>💡 <b>Как добавить и вернуть</b>\n" + textDebtsHintBody + "</blockquote>"
	textDebtsHintBody              = "<b>Добавить:</b> «мне должен Иван 5 рублей».\n<b>Со сроком:</b> «дал Васе в долг 5000 долларов до 15 ноября».\n<b>Возврат долга:</b> «Вася вернул 2000 долларов».\nМожно прислать <b>фото чека</b> и выбрать «Долг» или «Разделить чек».\nИли нажмите <b>«➕ Новый долг»</b>, <b>«📥 Мне вернули»</b> или <b>«📤 Я вернул»</b> внизу 👇"
	textPersonOwed                 = " · вам должны"
	textPersonOwe                  = " · вы должны"
	textPersonLineOwed             = "вам "
	textPersonLineOwe              = "вы должны "
	textPersonTotal                = "<b>Итого: %s</b>"
	textPersonTotalOwed            = "<b>Итого: вам должны %s</b>"
	textPersonTotalOwe             = "<b>Итого: вы должны %s</b>"
	textPersonTotalEven            = "<b>Итого: долги взаимно гасятся</b>"
	textPersonTotalUnknown         = "Итог не посчитан: для части долгов нет курса."
	textSettlementRequests         = "📨 <b>Предложения изменить долги:</b>"
	textSettlementIncoming         = "• %s предлагает объединить ваши долги в один — %s"
	textSettlementOutgoing         = "• Ваше предложение для %s ожидает подтверждения."
	textSettlementProposed         = "🧮 <b>%s предлагает объединить ваши долги в один</b>%s\nЕсли согласитесь, %s.\nДо вашего ответа долги не изменятся."
	textSettlementOwedPart         = "\n• вам должны: %s"
	textSettlementOwePart          = "\n• вы должны: %s"
	textSettlementIncreaseProposed = "🤝 <b>%s предлагает добавить %s к существующему долгу</b>\nДолг изменится только после подтверждения."
	textSettlementAccepted         = "✅ %s: долги объединены в один."
	textSettlementIncreaseAccepted = "✅ %s подтвердил добавление %s к существующему долгу."
	textSettlementRejected         = "✖️ %s: предложение объединить долги отклонено, долги не изменены."
	textSettlementIncreaseRejected = "✖️ %s отклонил добавление %s к существующему долгу. Сумма не изменена."
	textSettlementStale            = "Долги изменились после отправки запроса. Создайте новое предложение."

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
	textInviteChoose        = "🔗 <b>Отправить долг: %s — %s</b>\nКому? Выберите внизу 👇"
	textInviteChooseRecent  = "\n🕒 Недавние — запрос придёт сразу в бот."
	textInviteChooseContact = "\n👤 Из контактов — если человек пользуется ботом, запрос придёт ему в бот, если нет — предложу отправить приглашение."
	textRecentPartners      = "🕒 Кому отправить долг %s?"
	textInviteStepExpired   = "Этот выбор устарел. Запишите долг ещё раз, чтобы отправить его."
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
	textPaymentsCard        = "💸 <b>Возврат ждёт подтверждения</b>\n%s: %s сразу по нескольким долгам:\n%s\nПодтвердите, если деньги получены."
	textPaymentsPart        = "• %s из %s%s — %s"
	textPaymentsClosed      = "долг закрыт"
	textPaymentsLeft        = "осталось %s"
	textEventPayments       = "💸 Возврат отмечен: %s — %s по нескольким долгам:\n%s"
	textEventPaymentsOK     = "✅ Возврат подтверждён: %s — %s по нескольким долгам:\n%s"
	textEventPaymentsNo     = "✖️ Возврат не подтверждён: %s — %s по нескольким долгам. Уточните у второй стороны."
	textCardPaysAccepted    = "✅ Вы подтвердили возврат %s по %d долгам."
	textCardPaysRejected    = "✖️ Вы отклонили возврат %s."
	buttonCardPayAccept     = "✅ Подтвердить"
	buttonCardPayReject     = "✖️ Не было"
	textBack                = "Меню на месте 👇"
	textInviteHowNoPick     = "🔗 <b>Отправить долг: %s — %s</b>"
	textInviteQuick         = "🔗 <b>Отправить долг: %s — %s</b>\nЧастые — одним нажатием, 📤 — приглашением в любой чат:"
	textInviteQuickDone     = "🔗 <b>Отправить долг: %s — %s</b>\n✅ Отправлено: %s"
	buttonQuickSend         = "📨 %s"
	textInviteShareTitle    = "🔗 <b>Отправить долг: %s — %s</b>\n📤 Приглашение уйдёт сообщением от вас в выбранный чат, ссылка действует 7 дней."
	textInviteSent          = "✅ Запрос отправлен: %s. Когда долг подтвердят, он появится у обоих, а я пришлю уведомление."
	textInviteNotSent       = "%s пока не пользуется ботом, поэтому запрос не дошёл."
	textInviteShare         = "📤 Нажмите кнопку ниже и выберите чат с этим человеком — уйдёт сообщение от вас со ссылкой, по которой можно подтвердить долг."
	buttonInviteShare       = "📤 Отправить приглашение"
	textShareOwedToMe       = "Привет! Записываю наши долги в боте учёта расходов: с тебя %s%s. Подтверди, пожалуйста, по ссылке."
	textShareIOwe           = "Привет! Записываю наши долги в боте учёта расходов: с меня %s%s. Подтверди, пожалуйста, по ссылке."
	textShareDue            = ", вернуть до %s"
	textInviteNoLink        = "\nПопросите открыть бота и запишите долг ещё раз, чтобы отправить его."
	textInviteGone          = "Приглашение не найдено или устарело. Попросите прислать новую ссылку."
	textPaymentGone         = "Этот возврат уже обработан или удалён."
	textInviteCard          = "🤝 <b>%s просит подтвердить долг</b>"
	textInviteCardOwed      = "Вам должны: "
	textInviteCardOwe       = "Вы должны: "
	textInviteCardDue       = "Вернуть до %s"
	textInviteCardNote      = "Комментарий: %s"
	textInviteCardHint      = "Если всё верно, подтвердите — долг появится в разделе «🤝 Долги и чеки» и будет виден обоим."
	textInviteCardHintOwe   = "Если всё верно, выберите, как это было: «мне дали деньги» — деньги пришли вам на карту или наличными, «за меня заплатили» — за вас оплатили покупку или счёт. Если вы не должны — «Я не должен». Долг появится в разделе «🤝 Долги и чеки» и будет виден обоим."
	textPaymentCard         = "💸 <b>Возврат ждёт подтверждения</b>\n%s: %s по долгу %s\nПодтвердите, если деньги получены."
	textCardAccepted        = "✅ Вы подтвердили долг. Он есть в разделе «🤝 Долги и чеки»."
	textCardRejected        = "✖️ Вы отклонили долг."
	textCardPayAccepted     = "✅ Вы подтвердили возврат."
	textCardPayRejected     = "✖️ Вы отклонили возврат."
	textEventAccepted       = "✅ Долг подтверждён второй стороной: %s — %s"
	textEventRejected       = "✖️ Долг не подтверждён: %s — %s. Проверьте запись и при необходимости отправьте снова."
	textEventChanged        = "✏️ Долг изменён: %s — теперь %s"
	textEventForgiven       = "🗑 Долг удалён второй стороной: %s — %s. Возвращать больше не нужно."
	textEventPayment        = "💸 Возврат отмечен: %s — %s. %s"
	textEventPayOK          = "✅ Возврат подтверждён: %s — %s. %s"
	textEventPayNo          = "✖️ Возврат не подтверждён: %s — %s. Уточните у второй стороны."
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
	textSentChoose          = "⏳ <b>Вы отправили — ждут подтверждения</b>\nВыберите долг, чтобы напомнить о нём или отозвать запрос."
	textSentCard            = "⏳ <b>Ждёт подтверждения</b>\n%s"
	textSentOwedToMe        = "%s вам должен %s"
	textSentIOwe            = "Вы должны %s %s"
	textSentFor             = "\nЗа что: %s"
	textSentAt              = "\nОтправлено: %s"
	textSentWaiting         = "\n%s пока не ответил(а). Напомнить можно раз в 6 часов."
	textSentLinkOnly        = "\n🔗 Запрос только ссылкой: бот его никому не отправлял, напомнить некому."
	textSentWithdrawHint    = "\n\n«✖️ Отозвать запрос» не удаляет долг: он останется у вас неотправленным, его можно исправить и отправить снова."
	textSentNone            = "Отправленных долгов, которые ждут подтверждения, нет."
	textSentGone            = "Этот долг уже не ждёт подтверждения. Посмотрите его в «🤝 Долги и чеки»."
	textSentReminded        = "🔔 Напоминание отправлено: %s"
	textSentTooSoon         = "Напомнить %s можно после %s — между напоминаниями 6 часов."
	textDebtWithdrawn       = "↩️ Запрос отозван: %s · %s. Долг остался у вас неотправленным — его можно исправить или отправить снова в «🤝 Долги и чеки»."
	buttonDuplicateDrop     = "🗑 Удалить мою запись: %s"
	buttonDuplicateKeep     = "Оставить обе"
	textDuplicateFound      = "Похоже, этот долг у вас уже был записан отдельно: %s. Удалить вашу запись, чтобы не считать долг дважды?"
	textDuplicateDropped    = "🗑 Ваша отдельная запись удалена, остался общий долг."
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
	textDigestUpdateFailed       = "Не удалось обновить настройку сводки, попробуйте ещё раз."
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
	textReceiptInvite         = "🧾 Вас пригласили разделить чек №%s от %s · %s %s.\n"
	textReceiptInviteReminder = "🔔 Напоминание: вы ещё не ответили по чеку №%s от %s · %s %s.\n"
	textReceiptInvitePayer    = "Оплатил: %s.\n"
	textReceiptInviteEqual    = "Чек разделён поровну. Ваша доля уже записана долгом плательщику. Подтверждать её отдельно не нужно."
	textReceiptInviteAmounts  = "Укажите вашу итоговую сумму с учётом сервиса и чаевых — после ответа она сразу запишется вашим долгом плательщику."
	textReceiptInviteItems    = "Выберите, какие блюда были ваши. Общие позиции можно отметить нескольким людям. После ответа ваша доля сразу запишется долгом плательщику."
	textReceiptInviteHint     = "\nОткройте свой чек по кнопке ниже. Обычные сообщения и другие долги работают как всегда."
	textReceiptInviteOpen     = "Открыть свой чек"
	textReceiptInviteFailed   = "Не удалось доставить приглашение участнику «%s». Передайте ему ссылку: открыть её сможет только выбранный человек."
	textReceiptInviteShare    = "Передать приглашение"
	textReceiptInviteRetry    = "Повторить только этому участнику"
)
