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

	buttonDepositPaidEN        = "💸 Money received"
	buttonDepositRenewEN       = "🔁 Deposit renewed"
	buttonDepositLaterEN       = "Later"
	buttonDepositBackEN        = "← Back"
	buttonDepositSameEN        = "🔁 Same terms · "
	textDepositTitlePrefixEN   = "for "
	textDepositMaturityCardEN  = "⏰ Deposit «%s» term ended %s.\nWith interest: <b>%s</b>\n\nWhat did the bank do?"
	textDepositAlreadyClosedEN = "This deposit is already closed or renewed."
	textDepositClosedEN        = "Deposit closed"
	textDepositClosedCardEN    = "✅ Deposit «%s» closed.\nDeposit amount: <b>%s</b>\nLinked account: %s"
	textDepositAccountLabelEN  = "«%s» · %s"
	textDepositLinkedAccountEN = "failed to load"
	textDepositRateMissingEN   = "\nCredit to this account is not reflected yet. Failed to get the rate on the closing date."
	textDepositRenewQuestionEN = "🔁 What rate and term was deposit «%s» renewed for?\nWrite, for example: <i>15%% for 3 months</i>"
	textDepositRenewContextEN  = "Bank renewed deposit «%s» (id %d), term ended %s"
	textDepositRenewReplyEN    = "What rate and term was deposit «%s» renewed for? Write, for example: 15%% for 3 months"
	textDepositRenewedEN       = "Deposit renewed"
	textDepositRenewedCardEN   = "✅ Deposit «%s» renewed: <b>%s</b> at %s until %s."
	textDepositSnoozedEN       = "I'll remind tomorrow"
	textDepositSnoozedCardEN   = "⏰ Deposit «%s»: I'll remind tomorrow at 15:00."
)

var (
	textMonthForms   = [3]string{"месяц", "месяца", "месяцев"}
	textMonthFormsEN = [3]string{"month", "months", "months"}
	textDayForms     = [3]string{"день", "дня", "дней"}
	textDayFormsEN   = [3]string{"day", "days", "days"}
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
	buttonCreditsEN      = "💳 Credits"
	buttonHelp           = "❔ Помощь"
	buttonFeedback       = "💡 Предложения"
	buttonFeedbackInvite = "Предложить идею"
	buttonFeedbackAdmin  = "Предложения"
	buttonReceipts       = "🧾 Чеки"

	buttonBudgetEN         = "🕒 History"
	buttonCapitalEN        = "💰 Total"
	buttonWealthEN         = "💼 Finances"
	buttonDepositsEN       = "🏦 Deposits"
	buttonStocksEN         = "📈 Stocks"
	buttonCryptoEN         = "💎 Crypto"
	buttonDebtsEN          = "🤝 Debts & receipts"
	buttonHelpEN           = "❔ Help"
	buttonFeedbackInviteEN = "Suggest an idea"
)

const (
	textGreetingVoicePhoto = "🎙 Можно голосом, а чек или скрин — фото: распознаю и спрошу, что записать.\n" + textGreetingSplit
	textGreetingVoice      = "🎙 Можно голосом: «кофе триста пятьдесят»."
	textGreetingPhoto      = "📷 Чек или скрин — фото: распознаю и спрошу, что записать.\n" + textGreetingSplit
	textGreetingSplit      = "🧾 Чтобы разделить чек с друзьями, пришли его фото."

	textGreetingVoicePhotoEN = "🎙 You can send voice, and a receipt or screenshot as a photo: I will recognize and ask what to record.\n" + textGreetingSplitEN
	textGreetingVoiceEN      = "🎙 You can send voice: «coffee three hundred fifty»."
	textGreetingPhotoEN      = "📷 Receipt or screenshot as a photo: I will recognize and ask what to record.\n" + textGreetingSplitEN
	textGreetingSplitEN      = "🧾 To split a receipt with friends, send its photo."

	BotDescription = "🐱 Куда уходят деньги?\nТратКот посчитает\n\n" +
		"✍️ Пиши расходы и доходы\n" +
		"🎙 Или голосом: «кофе 350»\n" +
		"📊 Бюджет, счета и долги\n" +
		"🧾 Дели чеки с друзьями по фото"
	BotDescriptionEN = "🐱 Where does the money go?\nSpendCat counts\n\n" +
		"✍️ Write expenses and income\n" +
		"🎙 Or by voice: «coffee 350»\n" +
		"📊 Budget, accounts and debts\n" +
		"🧾 Split receipts with friends by photo"

	BotShortDescription   = "Учёт расходов и доходов текстом или голосом. Можно разделить чек с друзьями."
	BotShortDescriptionEN = "Expense and income tracking by text or voice. Split receipts with friends."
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

	textMonthlyHighlightsTitleEN           = "Monthly results · %s"
	textMonthlyHighlightsEmptyEN           = "No income or expenses recorded for this month."
	textMonthlyHighlightsBalanceEN         = "Income minus expenses"
	textMonthlyHighlightsIncomeEN          = "Income %s"
	textMonthlyHighlightsExpenseEN         = "Expenses %s"
	textMonthlyHighlightsCategoryEN        = "Most expenses"
	textMonthlyHighlightsCategoryDetailsEN = "%s · %s expenses"
	textMonthlyHighlightsPeakEN            = "Most expensive day"
	textMonthlyHighlightsUnderOneEN        = "less than 1%"
	textMonthlyHighlightsUsageEN           = "Send /month for last month's results or /month text for text."
	buttonMonthlyHighlightsTextEN          = "Show text"
	textMonthlyHighlightsFailedEN          = "Failed to collect monthly results. Try again via /month."
)

const (
	buttonProfileDelete        = "Удалить профиль ТратКота"
	buttonProfileCancel        = "Отмена"
	textProfileDeleteConfirm   = "Удалить профиль и личные записи из базы ТратКота? Твой аккаунт и переписка в Telegram останутся. Вход в панель будет закрыт. Подтверждённые долги останутся у второй стороны без твоего имени. Данные в резервных копиях исчезнут по мере их ротации. Подтверждение действует 5 минут."
	textProfileDeleteCancelled = "Удаление отменено."
	textProfileDeleteExpired   = "Кнопка больше не действует. Чтобы начать заново, отправь /delete_me."
	textProfileDeleteFailed    = "Не удалось удалить профиль ТратКота. Попробуй снова через /delete_me."
	textProfileDeleted         = "Профиль и личные записи удалены из ТратКота."

	buttonProfileDeleteEN        = "Delete SpendCat profile"
	buttonProfileCancelEN        = "Cancel"
	textProfileDeleteConfirmEN   = "Delete your profile and personal records from the SpendCat database? Your Telegram account and chat history will remain. Access to the web panel will be closed. Confirmed shared debts will remain with the other party without your name. Data in backups will disappear as they rotate. Confirmation is valid for 5 minutes."
	textProfileDeleteCancelledEN = "Deletion cancelled."
	textProfileDeleteExpiredEN   = "The button no longer works. To start over, send /delete_me."
	textProfileDeleteFailedEN    = "Failed to delete the SpendCat profile. Try again via /delete_me."
	textProfileDeletedEN         = "Profile and personal records deleted from SpendCat."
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

	textGiftEmptyEN           = "Collect money for a gift here. Everyone picks an amount and sends it to the organizer. You confirm the contributions that arrive."
	textGiftNamePromptEN      = "What should we call the collection? Reply to this message with a name up to 80 characters."
	textGiftTotalEN           = "Confirmed contributions: %s"
	textGiftConfirmedListEN   = "Latest confirmed contributions"
	textGiftShareEN           = "Send the link to the group. Everyone transfers any amount straight to you and marks it in the bot."
	textGiftOrganizerEN       = "Organizer: %s"
	textGiftGuestEN           = "Pick an amount in %s and send it to the organizer outside the bot. If you need payment details, ask the organizer. After the transfer, mark the amount here."
	textGiftAmountPromptEN    = "Reply with the amount you sent"
	textGiftAmountCurrencyEN  = " (%s). One number, e.g. 500 or 500.50."
	textGiftOwnPendingEN      = "Your contribution of %s is waiting for the organizer to confirm."
	textGiftOwnReceivedEN     = "The organizer confirmed your contribution of %s."
	textGiftClaimNoticeEN     = "🎁 %s\n%s marked a transfer of %s. Check whether the money arrived."
	textGiftConfirmedNoticeEN = "🎁 %s\nThe organizer confirmed your contribution of %s."
	textGiftClosedEN          = "Contributions are closed."
	textGiftUnavailableEN     = "This collection isn't available. Ask the organizer to send the link."
	textGiftFailedEN          = "Couldn't open or update the collection. Try again."
	textGiftAnonymousEN       = "Participant"
	textGiftInviteEN          = "Who should be invited to «%s»? Pick below 👇"
	textGiftInviteSentEN      = "Link to «%s» — send it to the contact you picked:\n%s"
	buttonGiftCollectionsEN   = "🎁 Gift collections"
	buttonGiftCreateEN        = "New collection"
	buttonGiftCopyEN          = "Copy link"
	buttonGiftInviteEN        = "Invite"
	buttonGiftOpenEN          = "Open collection"
	buttonGiftRefreshEN       = "Refresh"
	buttonGiftCloseEN         = "End collection"
	buttonGiftCancelEN        = "Undo my mark"
	buttonGiftClaimEN         = "I've paid"
	buttonGiftConfirmEN       = "Received · %s · %s"
)

const (
	buttonOpenReceipts        = "🧾 Открыть чеки"
	buttonOpenReceiptsWithNum = "🧾 Открыть чеки · незавершённых: %d"
	textReceiptListEmpty      = "🧾 Чеки\nНовый чек — пришли фото или нажми кнопку ниже."
	textReceiptListOpen       = "🧾 Чеки\nОткрой чек, чтобы выбрать своё или посмотреть ответы. Новый — по фото или кнопке ниже."
	textReceiptPendingOnStart = "🧾 В этих чеках ждут твоего ответа"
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

	buttonSubscriptionDeleteEN    = "Remove: %s"
	textSubscriptionHelpEN        = "To set a subscription reminder, send /subscription YYYY-MM-DD Name. Specify the next charge date. To change the date, repeat the command with the same name. Reminder comes the day before at 10:00 in your time zone if notifications are enabled in /digest. After the charge, set the next date manually."
	textSubscriptionInvalidEN     = "Check that the date is in YYYY-MM-DD format, is not in the past, and the name is no longer than 80 characters."
	textSubscriptionSavedEN       = "Saved «%s» for %s (%s)."
	textSubscriptionAlreadySentEN = "Reminder for this date was already processed."
	textSubscriptionRowEN         = "«%s» · %s (%s)"
	textSubscriptionReminderEN    = "🔔 Tomorrow, %s, subscription charge «%s»."
	textSubscriptionRemovedEN     = "Reminder removed."
	textSubscriptionStaleEN       = "Reminder changed or removed. Open /subscription."
	textSubscriptionFailedEN      = "Failed to process subscription reminder. Try again later."
)

const (
	textInputCurrencyHelp        = "Укажи валюту для следующих расходов или выбери её кнопкой ниже /currency.\n\nПоменять валюту или счёт по умолчанию можно также в разделе «Капитал → Счета»."
	textInputCurrencySaved       = "Валюта ввода — %s. Она применяется к новым суммам без валюты. Старые операции остаются на своих счетах."
	textInputCurrencyPickAccount = "Валюта ввода — %s. Выбери карту или счёт по умолчанию в разделе «Капитал → Счета» или кнопкой ниже:"
	textDefaultAccountSaved      = "По умолчанию для новых записей выбран счёт «%s» (%s). Поменять его можно в разделе «Капитал → Счета» или командой /currency."
	textDefaultAccountSavedEN    = "Default account for new entries is «%s» (%s). It can be changed in the section «Capital → Accounts» or with the command /currency."
	textInputCurrencyFailed      = "Не удалось изменить валюту ввода. Попробуй ещё раз."
	textCurrencyChoiceFirst      = "В какой валюте сумма? Запомню её по умолчанию для новых записей.\n\nПоменять валюту или счёт по умолчанию можно в разделе «Капитал → Счета» или командой /currency."
	textCurrencyChoicePrompt     = "В какой валюте сумма?\n\nВалюту и счёт по умолчанию можно закрепить в разделе «Капитал → Счета» или командой /currency."
	textCurrencyAccountPrompt    = "На какой счёт в %s записать сумму?%s\n\nПоменять счёт по умолчанию можно в разделе «Капитал → Счета» или командой /currency."
	textCurrencyAccountRemember  = " Выбранный счёт станет счётом по умолчанию."
	textCurrencyChoiceInvalid    = "Некорректная кнопка выбора валюты."
	textCurrencyChoiceExpired    = "Этот выбор валюты уже неактуален. Повтори сообщение или используй /currency."
	buttonCurrencyOther          = "Другая"
	buttonCurrencyBack           = "Назад"

	textInputCurrencyHelpEN        = "Specify the currency for the following expenses or choose it with the button below /currency.\n\nYou can also change the currency or default account in the section «Capital → Accounts»."
	textInputCurrencySavedEN       = "Input currency — %s. It applies to new amounts without a currency. Old operations remain on their accounts."
	textInputCurrencyPickAccountEN = "Input currency — %s. Choose a card or default account in the section «Capital → Accounts» or with the button below:"
	textInputCurrencyFailedEN      = "Failed to change the input currency. Try again."
	textCurrencyChoiceFirstEN      = "What currency is the amount? I will remember it by default for new records.\n\nYou can change the currency or default account in the section «Capital → Accounts» or with the command /currency."
	textCurrencyChoicePromptEN     = "What currency is the amount?\n\nYou can set the currency and default account in the section «Capital → Accounts» or with the command /currency."
	textCurrencyAccountPromptEN    = "To which account in %s record the amount?%s\n\nYou can change the default account in the section «Capital → Accounts» or with the command /currency."
	textCurrencyAccountRememberEN  = " The selected account becomes the default account."
	textCurrencyChoiceInvalidEN    = "Incorrect currency selection button."
	textCurrencyChoiceExpiredEN    = "This currency choice is no longer valid. Repeat the message or use /currency."
	buttonCurrencyOtherEN          = "Other"
	buttonCurrencyBackEN           = "Back"
)

var legacyButtons = map[string]menuAction{
	"➕ Новый долг":       actionDebtNew,
	"💸 Отметить возврат": actionDebtRepay,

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
	textPhotoTruncated     = "Часть скрина не поместилась, пришли меньший фрагмент"
	textPhotoUnreadable    = "Не получилось разобрать фото. Пришли его чётче или напиши текстом"
	textVoiceNotice        = "ℹ️ Голос распознаю автоматически и могу ослышаться, особенно в числах. Если сумма не та, напиши, что исправить"
	textPhotoNotice        = "ℹ️ Фото читаю автоматически и могу ошибиться в цифрах. Сверь сумму с чеком и напиши, если нужно исправить"
	requestStatementPhoto  = "Запиши операции из выписки по фото."
	requestPhotoExpense    = "Запиши расход по фото."
	requestPhotoIncome     = "Запиши доход по фото."
	requestPhotoDebt       = "Запиши отдельный долг по фото."
	requestUserCaption     = "\nПодпись пользователя: "
	textUnavailable        = "Сервис сейчас недоступен, попробуй позже"
	textTooLarge           = "Слишком большой запрос. Попробуй прислать меньше информации за один раз или разбить его на части"
	textAIUnavailable      = "Ничего не записано. Сервис сейчас недоступен, попробуй позже."
	textDailyLimit         = "Ничего не записано. Суточный лимит бесплатных запросов к ИИ обновится в 00:00 UTC. Записать трату можно кнопками быстрых трат или в панели."
	textOverloaded         = "Ничего не записано. Все модели ИИ сейчас перегружены. Попробуй %s или запиши трату кнопками быстрых трат либо в панели."
	textAIQueued           = "⏳ Сейчас много запросов к ИИ, твоё сообщение в очереди. Отвечу, как только дойдёт очередь."
	textAIQueueFull        = "Сейчас слишком много запросов к ИИ. Это сообщение не попало в очередь и не записано. Подожди несколько минут, затем отправь его ещё раз."
	textAIUserBusy         = "⏳ Ещё разбираю твои предыдущие сообщения. Это сообщение не записано — дождись ответов по ним и отправь его после."
	textAIQueueTimeout     = "Очередь не дошла до этого сообщения — оно не записано и само не обработается. Если ты отправлял другие сообщения, дождись ответов по ним — это может занять несколько минут. Затем отправь это сообщение ещё раз."
	textRetrySoon          = "через минуту"
	textRetryIn            = "через %s"
	textMenuFailed         = "Не удалось получить данные, попробуй позже."
	textMenuRestored       = "Выбери нужный раздел на клавиатуре ниже 👇"
	textSectionUnavailable = "Раздел пока недоступен."
	textWealthMenu         = "💼 <b>Финансы</b>\nВыбери раздел 👇"
	textWarning            = "⚠️ "
	textWarningEN          = "⚠️ "

	textOnlyTextEN           = "I only understand text"
	textTextAndVoiceEN       = "I understand text and voice messages"
	textTextAndPhotoEN       = "I understand text and photos"
	textTextVoiceAndPhotoEN  = "I understand text, voice messages and photos"
	textPhotoAsFileEN        = "Send the image as a photo, not as a file"
	textRecordingTooLongEN   = "I recognize recordings up to two minutes. Record shorter or write text"
	textNotHeardEN           = "I didn't hear you. Repeat or write text"
	textPhotoTruncatedEN     = "Part of the screenshot didn't fit, send a smaller fragment"
	textPhotoUnreadableEN    = "Failed to read the photo. Send it clearer or write text"
	textVoiceNoticeEN        = "ℹ️ Voice is recognized automatically and I may mishear, especially in numbers. If the amount is wrong, write what to fix"
	textPhotoNoticeEN        = "ℹ️ Photos are read automatically and I may make mistakes in numbers. Check the amount against the receipt and write if you need to fix"
	requestStatementPhotoEN  = "Record the statement operations from the photo."
	requestPhotoExpenseEN    = "Record the expense from the photo."
	requestPhotoIncomeEN     = "Record income from the photo."
	requestPhotoDebtEN       = "Record a separate debt from the photo."
	requestUserCaptionEN     = "\nUser caption: "
	textUnavailableEN        = "The service is currently unavailable, try again later"
	textTooLargeEN           = "The request is too large. Try sending less information at once or break it into parts"
	textAIUnavailableEN      = "Nothing was recorded. The service is currently unavailable, try again later."
	textDailyLimitEN         = "Nothing was recorded. The daily limit of free AI requests resets at 00:00 UTC. You can record an expense with quick expense buttons or in the panel."
	textOverloadedEN         = "Nothing was recorded. All AI models are currently overloaded. Try %s or record an expense with quick expense buttons or in the panel."
	textAIQueuedEN           = "⏳ There are many AI requests right now, your message is in the queue. I'll answer as soon as it's your turn."
	textAIQueueFullEN        = "There are too many AI requests right now. This message did not get into the queue and was not recorded. Wait a few minutes, then send it again."
	textAIUserBusyEN         = "⏳ I'm still processing your previous messages. This message is not recorded — wait for answers to them and send it after."
	textAIQueueTimeoutEN     = "The queue did not reach this message — it was not recorded and will not be processed automatically. If you sent other messages, wait for answers to them — this may take several minutes. Then send this message again."
	textRetrySoonEN          = "in a minute"
	textRetryInEN            = "in %s"
	textMenuFailedEN         = "Failed to get data, try again later."
	textMenuRestoredEN       = "Choose the section you need on the keyboard below 👇"
	textSectionUnavailableEN = "Section is not available yet."
	textWealthMenuEN         = "💼 <b>Finances</b>\nChoose a section 👇"

	textPanelNotConfigured  = "Веб-панель не настроена."
	textPanelOpenFailed     = "Не удалось открыть панель. Попробуй /panel ещё раз."
	textPanelTitle          = "🌐 Веб-панель"
	textPanelButton         = "Открыть панель"
	textSpendCatPanelTitle  = "🌐 SpendCat web app"
	textSpendCatPanelButton = "Open SpendCat"
	textCardDebtTitle       = "🤝 Отправить приглашение в долг"
	textCardDebt            = "🤝 <b>Долг в боте учёта расходов</b>\n"
	textCardReceiptTitle    = "🧾 Отправить приглашение в чек"
	textCardReceiptHint     = "Открой чек в боте, чтобы посмотреть свою долю."
	textCardReceiptSend     = "Нажми, чтобы отправить в этот чат"
	textCardOpen            = "Открыть в боте"
	textCardDebtTitleEN     = "🤝 Send a debt invitation"
	textCardDebtEN          = "🤝 <b>Debt in the expense tracker bot</b>\n"
	textCardReceiptTitleEN  = "🧾 Send a receipt invitation"
	textCardReceiptHintEN   = "Open the receipt in the bot to see your share."
	textCardReceiptSendEN   = "Tap to send it to this chat"
	textCardOpenEN          = "Open in the bot"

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

	textUndoAskEN       = "Undo the entries from this message?"
	textUndoFailedEN    = "Couldn't undo the entry. Check whether it's in the panel and try again."
	textUndoDoneEN      = "↩️ Undone:"
	textUndoKeptEN      = "Kept as is."
	textUndoExpiredEN   = "It can't be undone anymore: the entry was deleted or the bot restarted. Delete it in the web panel."
	textUndoTooOldEN    = "Entries can be undone within two days. Delete it in the panel."
	textUndoExpenseEN   = "expense"
	textUndoIncomeEN    = "income"
	buttonUndoDeleteEN  = "🗑 Delete"
	buttonUndoKeepEN    = "Keep"
	buttonUndoReplyEN   = "↩️ Undo"
	buttonEditInPanelEN = "✏️ Edit"
	PanelButtonEN       = "Web panel"

	textBudgetTitle        = "За %s:"
	textBudgetEarned       = "💰 Получено: "
	textBudgetSpent        = "💸 Потрачено: "
	textBudgetDigestNone   = "📅 <b>Итог недели (%s–%s):</b> трат не было"
	textBudgetDigestNoneEN = "📅 <b>Weekly summary (%s–%s):</b> no expenses"

	textBudgetTitleEN  = "For %s:"
	textBudgetEarnedEN = "💰 Received: "
	textBudgetSpentEN  = "💸 Spent: "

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

	textCreditsTitleEN             = "💳 <b>Credits</b>"
	textCreditsEmptyEN             = "💳 No credits yet. Write, for example: «mortgage 35,000 rubles by the 15th»."
	textCreditNameEN               = "Credit"
	textCreditAmountEN             = "Payment"
	textCreditNextEN               = "When"
	textCreditTodayEN              = "today"
	textCreditsTotalEN             = "Per month: "
	textCreditsPausedEN            = "⏸ Paused: "
	textCreditsHintEN              = "Tap «Paid» on a payment to record the expense for the scheduled date. Automatic reminders are enabled via /digest."
	buttonCreditPayFromListEN      = "✅ Paid %s · %s · %s"
	textCreditPaymentUnavailableEN = "This payment is already processed or unavailable."
	textCreditPaymentSavedEN       = "Expense recorded"
	textCreditPaymentSavedCardEN   = "✅ Credit payment «%s» marked.\nExpense %s recorded for %s."
	textCreditRemindersTitle       = "💳 Платежи по кредитам:"
	textCreditRemindersTitleEN     = "💳 Credit payments:"
	textCreditReminderLine         = "• <b>%s</b> — %s, до %s."
	textCreditReminderLineEN       = "• <b>%s</b> — %s, due %s."
	buttonCreditPaidRemind         = "✅ Оплатил — "
	buttonCreditPaidRemindEN       = "✅ Paid — "

	textWorthTitleEN    = "💰 Total money: "
	textWorthCashEN     = "Cash: "
	textWorthCryptoEN   = "Crypto: "
	textWorthStocksEN   = "Stocks: "
	textWorthDepositsEN = "Deposits: "
	textWorthOwedToMeEN = "Owed to me: "
	textWorthIOweEN     = "My debts: "
	textWorthAccountEN  = "  • "

	textAssetsTitleEN  = "📈 <b>Crypto and stocks</b>"
	textAssetsEmptyEN  = "📈 No crypto or stocks yet. Write, for example: «I have 0.01 BTC, bought long ago»."
	textCryptoTitleEN  = "💎 <b>Crypto</b>"
	textCryptoEmptyEN  = "💎 No crypto yet. Write, for example: «I have 0.01 BTC, bought long ago»."
	textStocksTitleEN  = "📈 <b>Stocks</b>"
	textStocksEmptyEN  = "📈 No stocks yet. Write, for example: «bought 10 SBER shares at 300 rubles»."
	textCryptoGroupEN  = "Crypto"
	textStocksGroupEN  = "Stocks"
	textCryptoColumnEN = "Coin"
	textStocksColumnEN = "Stock"
	textAssetPriceEN   = "Price"
	textAssetValueEN   = "Amount"
	textAssetProfitEN  = "Profit"
	textAssetPercentEN = "%"
	textTotalEN        = "Total"
	textTotalRUBEN     = "Total in rubles: "
	textPricesAtEN     = "Prices as of "

	textDepositsTitleEN  = "🏦 <b>Deposits</b>"
	textDepositsEmptyEN  = "🏦 No open deposits yet. Write, for example: «opened a deposit at Sberbank of 300k at 16% for six months»."
	textDepositsTotalEN  = "Total with interest: "
	textDepositBankEN    = "Bank"
	textDepositAmountEN  = "Amount"
	textDepositRateEN    = "%"
	textDepositUntilEN   = "Until"
	textDepositUnnamedEN = "Deposit"
	textDepositMaturedEN = "term expired"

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

	textRecentEmptyEN        = "🕒 No entries yet. Write, for example: «coffee 350»."
	textRecentTitleEN        = "<b>Today:</b>"
	textRecentEntriesEN      = "<b>Latest entries:</b>"
	textRecentExchangeFeeEN  = "exchange fee"
	textRecentExchangeGainEN = "exchange gain"
	textRecentTransferFeeEN  = "transfer fee"
	textRecentReceivedEN     = "💰 Received: "
	textRecentSpentEN        = "💸 Spent: "
	textRecentTodayEN        = "Today"
	textRecentYesterdayEN    = "Yesterday"
	textRecentIncomeMarkEN   = " 🟢"

	textDebtsEmpty                   = "Долгов пока нет\n\n" + textDebtsHint
	textDebtsEmptyEN                 = "🕒 No debts yet\n\n" + textDebtsHintEN
	textDebtsOwedToMe                = "Мне должны: "
	textDebtsOwedToMeEN              = "Owed to me: "
	textDebtsIOwe                    = "Я должен: "
	textDebtsIOweEN                  = "I owe: "
	textDebtsInvites                 = "Ждут твоего подтверждения"
	textDebtsInvitesEN               = "Waiting for your confirmation"
	textDebtsUnsent                  = "📝 <b>Ниже — долги, которые ещё никому не отправлены.</b> Их видишь только ты, в суммы они не входят. Нажми на долг, чтобы открыть его."
	textDebtsUnsentEN                = "📝 <b>Below are debts not sent to anyone yet.</b> Only you see them, they are not included in totals. Tap a debt to open it."
	buttonDebtSendUnsent             = "📤 %s · %s"
	buttonDebtSendUnsentEN           = "📤 %s · %s"
	textDebtsOutgoing                = textSentTitle + " (в суммы пока не входят):"
	textDebtsOutgoingEN              = textSentTitleEN + " (not included in totals):"
	textDebtsOutgoingLine            = "• %s — %s"
	textDebtsOutgoingLineEN          = "• %s — %s"
	textDebtsOutgoingLinkMark        = " · 🔗 ссылка без получателя"
	textDebtsOutgoingLinkMarkEN      = " · 🔗 no recipient"
	textDebtsOutgoingLinkExpired     = " (истекла)"
	textDebtsOutgoingLinkExpiredEN   = " (expired)"
	textDebtsOutgoingLink            = "🔗 Бот не отправлял эти приглашения. Открой карточку нужного долга, чтобы продолжить отправку."
	textDebtsOutgoingLinkEN          = "🔗 The bot did not send these invitations. Open the debt card to continue sending."
	textDebtsInviteOwed              = ": тебе должны "
	textDebtsInviteOwedEN            = ": you are owed "
	textDebtsInviteOwe               = ": с тебя "
	textDebtsInviteOweEN             = ": you owe "
	textDebtsApprox                  = "≈ "
	textDebtsApproxEN                = "≈ "
	textDebtsOf                      = " из %s"
	textDebtsOfEN                    = " of %s"
	textDebtsDue                     = ", до %s"
	textDebtsDueEN                   = ", due %s"
	textDebtsOverdue                 = " ⚠️ срок прошёл"
	textDebtsOverdueEN               = " ⚠️ due date passed"
	textDebtsUnconfirmed             = " · ⏳ возврат %s ждёт подтверждения"
	textDebtsUnconfirmedEN           = " · ⏳ return %s awaiting confirmation"
	textDebtsHint                    = "──────────────\n<b>Как добавить и вернуть</b>\n" + textDebtsHintBody
	textDebtsHintEN                  = "──────────────\n<b>How to add and return</b>\n" + textDebtsHintBodyEN
	textDebtsHintFolded              = "<blockquote expandable>💡 <b>Как добавить и вернуть</b>\n" + textDebtsHintBody + "</blockquote>"
	textDebtsHintFoldedEN            = "<blockquote expandable>💡 <b>How to add and return</b>\n" + textDebtsHintBodyEN + "</blockquote>"
	textDebtsHintBody                = "Напиши в чат «Иван должен мне 500 ₽»\nДля возврата — «Иван вернул 500 ₽»\nОбщий чек — пришли фото и выбери «Разделить чек»"
	textDebtsHintBodyEN              = "Write in chat: «Ivan owes me 500»\nReturn: «Ivan returned 500»\nShared receipt: send a photo and choose «Split»"
	textPersonLineOwed               = "мне должны "
	textPersonLineOwedEN             = "owed to me "
	textPersonLineOwe                = "с меня "
	textPersonLineOweEN              = "I owe "
	textPersonTotalOwed              = "<b>Итого: мне должны %s</b>"
	textPersonTotalOwedEN            = "<b>Total: you are owed %s</b>"
	textPersonTotalOwe               = "<b>Итого: с меня %s</b>"
	textPersonTotalOweEN             = "<b>Total: you owe %s</b>"
	textPersonTotalEven              = "<b>Итого: долги взаимно гасятся</b>"
	textPersonTotalEvenEN            = "<b>Total: debts cancel each other out</b>"
	textPersonTotalUnknown           = "Итог не посчитан: для части долгов нет курса."
	textPersonTotalUnknownEN         = "Total not calculated: part of the debts has no exchange rate."
	textPersonTotalNet               = "[%s − %s]"
	textPersonTotalNetEN             = "[%s − %s]"
	textSettlementRequests           = "📨 <b>Предложения изменить долги:</b>"
	textSettlementRequestsEN         = "📨 <b>Settlement proposals:</b>"
	textSettlementIncoming           = "• %s предлагает объединить твои долги в один — %s"
	textSettlementIncomingEN         = "• %s proposes to combine your debts into one — %s"
	textSettlementIncreaseIncomingEN = "• %s proposes to add %s to the existing debt"
	textSettlementIncreaseOutgoingEN = "• Your request to add %s to the existing debt for %s is awaiting confirmation."
	textSettlementOutgoing           = "• Твоё предложение для %s ожидает подтверждения."
	textSettlementOutgoingEN         = "• Your proposal for %s is awaiting confirmation."
	textSettlementProposed           = "🧮 <b>%s предлагает объединить твои долги в один</b>%s\nЕсли согласишься, %s.\nДо твоего ответа долги не изменятся."
	textSettlementProposedEN         = "🧮 <b>%s proposes to combine your debts into one</b>%s\nIf you agree, %s.\nUntil you answer, debts will not change."
	textSettlementOwedPart           = "\n• тебе должны: %s"
	textSettlementOwedPartEN         = "\n• you are owed: %s"
	textSettlementOwePart            = "\n• с тебя: %s"
	textSettlementOwePartEN          = "\n• you owe: %s"
	textSettlementIncreaseProposed   = "🤝 <b>%s предлагает добавить %s к существующему долгу</b>\nДолг изменится только после подтверждения."
	textSettlementIncreaseProposedEN = "🤝 <b>%s proposes to add %s to the existing debt</b>\nThe debt will change only after confirmation."
	textSettlementAccepted           = "✅ %s: долги объединены в один."
	textSettlementAcceptedEN         = "✅ %s: debts combined into one."
	textSettlementIncreaseAccepted   = "✅ %s подтвердил добавление %s к существующему долгу."
	textSettlementIncreaseAcceptedEN = "✅ %s confirmed adding %s to the existing debt."
	textSettlementRejected           = "✖️ %s: предложение объединить долги отклонено, долги не изменены."
	textSettlementRejectedEN         = "✖️ %s: proposal to combine debts rejected, debts not changed."
	textSettlementIncreaseRejected   = "✖️ %s отклонил добавление %s к существующему долгу. Сумма не изменена."
	textSettlementIncreaseRejectedEN = "✖️ %s rejected adding %s to the existing debt. Amount not changed."
	textSettlementStale              = "Долги изменились после отправки запроса. Создай новое предложение."
	textSettlementNotFound           = "Это предложение уже обработано или не найдено."
	textSettlementNotFoundEN         = "This offer has already been processed or not found."
	textSettlementPending            = "По этим долгам уже ждёт ответа другое предложение."
	textSettlementPendingEN          = "Another offer is already awaiting a reply for these debts."
	textSavedUndelivered             = "; не повторяй действие"
	textSavedUndeliveredEN           = "Saved, but the notification was not delivered; do not repeat the action"
	textSettlementStaleEN            = "Debts changed after the request was sent. Create a new proposal."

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
	textRecentPartnerHint   = "\n\nКнопка внизу отправляет запрос."
	textInviteStepExpired   = "Этот выбор устарел. Запиши долг ещё раз, чтобы отправить его."
	buttonBack              = "⬅️ Назад"
	buttonBackEN            = "⬅️ Back"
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
	textBackEN              = "Menu is below 👇"
	textInviteHowNoPick     = "🔗 <b>Отправить долг: %s — %s</b>"
	textInviteQuick         = "🔗 <b>Отправить долг: %s — %s</b>\nЧастые — одним нажатием, 📤 — приглашением в любой чат:"
	textInviteQuickDone     = "🔗 <b>Отправить долг: %s — %s</b>\n✅ Отправлено: %s"
	buttonQuickSend         = "📨 %s"
	textPartnerTitleDup     = "%s · %d"
	textInviteShareTitle    = "🔗 <b>Отправить долг: %s — %s</b>\n📤 Приглашение уйдёт сообщением от тебя в выбранный чат, ссылка действует 7 дней."

	buttonSettlementAcceptEN  = "✅ Combine"
	buttonSettlementRejectEN  = "✖️ Do not combine"
	buttonIncreaseAcceptEN    = "✅ Add %s"
	buttonIncreaseRejectEN    = "✖️ Do not add"
	buttonDebtAcceptEN        = "✅ %s, %s"
	buttonDebtRejectEN        = "✖️ Reject"
	buttonDebtBorrowedEN      = "✅ Gave money: %s, %s"
	buttonPaymentAcceptEN     = "✅ Return %s: %s"
	buttonPaymentRejectEN     = "✖️ No"
	buttonPickContactEN       = "👤 From contacts"
	buttonRecentPartnersEN    = "🕒 Recent"
	textInviteChooseEN        = "🔗 <b>Send debt: %s — %s</b>\nTo whom? Choose below 👇"
	textInviteChooseRecentEN  = "\n🕒 Recent — the request goes straight to their bot chat."
	textInviteChooseContactEN = "\n👤 From contacts — if the person uses the bot, the request goes to their bot chat; if not, I'll offer to send an invitation."
	textRecentPartnersEN      = "🕒 Who should get the debt %s?"
	textRecentPartnerHintEN   = "\n\nThe button below sends the request."
	textInviteStepExpiredEN   = "This choice has expired. Record the debt again to send it."
	buttonSkipInviteEN        = "⏭ Skip"
	textInviteBatchEN         = "👥 <b>Debt %d of %d</b> — once it's sent, I'll offer the next one.\n"
	textInviteSkippedEN       = "Skipped: this debt was not sent to anyone, you can cancel it in the section «🤝 Debts & receipts»."
	buttonCardAcceptEN        = "✅ Confirm"
	buttonCardRejectEN        = "✖️ Reject"
	buttonCardBorrowedEN      = "✅ Yes, I got the money"
	buttonCardPaidForEN       = "✅ Yes, they paid for me"
	buttonCardNotOweEN        = "✖️ I don't owe"
	buttonPaymentsAcceptEN    = "✅ Money received: %s"
	buttonPaymentsListOKEN    = "✅ Repaid %s: %s at once"
	textPaymentsCardEN        = "💸 <b>Return awaiting confirmation</b>\n%s: %s immediately for several debts:\n%s\nConfirm if you received the money."
	textPaymentsPartEN        = "• %s of %s%s — %s"
	textPaymentsClosedEN      = "debt closed"
	textPaymentsLeftEN        = "remaining %s"
	textEventPaymentsEN       = "💸 Return marked: %s — %s for several debts:\n%s"
	textEventPaymentsOKEN     = "✅ Return confirmed: %s — %s for several debts:\n%s"
	textEventPaymentsNoEN     = "✖️ Return not confirmed: %s — %s for several debts. Check with the other party."
	textCardPaysAcceptedEN    = "✅ Repayment of %s across %d debts confirmed."
	textCardPaysRejectedEN    = "✖️ Return %s rejected."
	buttonCardPayAcceptEN     = "✅ Confirm"
	buttonCardPayRejectEN     = "✖️ No"
	textInviteHowNoPickEN     = "🔗 <b>Send debt: %s — %s</b>"
	textInviteQuickEN         = "🔗 <b>Send debt: %s — %s</b>\nFrequent contacts — one tap, 📤 — invite via any chat:"
	textInviteQuickDoneEN     = "🔗 <b>Send debt: %s — %s</b>\n✅ Sent: %s"
	buttonQuickSendEN         = "📨 %s"
	textPartnerTitleDupEN     = "%s · %d"
	textInviteShareTitleEN    = "🔗 <b>Send debt: %s — %s</b>\n📤 The invitation goes as a message from you to the chat you pick; the link works for 7 days."
	textInviteSent            = "✅ Запрос отправлен: %s. Когда долг подтвердят, он появится у обоих, а я пришлю уведомление."
	textInviteSentEN          = "✅ Request sent: %s. Once the debt is confirmed, you'll both see it and I'll let you know."
	textInviteNotSent         = "%s пока не пользуется ботом, поэтому запрос не дошёл."
	textInviteNotSentEN       = "%s is not using the bot yet, so the request did not go through."
	textInviteShare           = "📤 Нажми кнопку ниже и выбери чат с этим человеком — уйдёт сообщение от тебя со ссылкой, по которой можно подтвердить долг."
	textInviteShareEN         = "📤 Tap the button below and pick a chat with this person — they'll get a message from you with a link to confirm the debt."
	buttonInviteShare         = "📤 Отправить приглашение"
	buttonInviteShareEN       = "📤 Send invitation"
	textShareOwedToMe         = "Привет! Записываю наши долги в боте учёта расходов: с тебя %s%s. Подтверди, пожалуйста, по ссылке."
	textShareOwedToMeEN       = "Hi! I am recording our debts in the expense tracker bot: you owe %s%s. Please confirm via the link."
	textShareIOwe             = "Привет! Записываю наши долги в боте учёта расходов: с меня %s%s. Подтверди, пожалуйста, по ссылке."
	textShareIOweEN           = "Hi! I am recording our debts in the expense tracker bot: I owe you %s%s. Please confirm via the link."
	textShareDue              = ", вернуть до %s"
	textShareDueEN            = ", repay by %s"
	textInviteNoLink          = "\nПопроси открыть бота и запиши долг ещё раз, чтобы отправить его."
	textInviteNoLinkEN        = "\nAsk them to open the bot and record the debt again to send it."
	textInviteGone            = "Приглашение не найдено или устарело. Попроси прислать новую ссылку."
	textInviteGoneEN          = "Invitation not found or expired. Ask for a new link."
	textPaymentGone           = "Этот возврат уже обработан или удалён."
	textPaymentGoneEN         = "This return has already been processed or deleted."
	textInviteCard            = "🤝 <b>%s просит подтвердить долг</b>"
	textInviteCardEN          = "🤝 <b>%s asks to confirm the debt</b>"
	textInviteCardOwed        = "Тебе должны: "
	textInviteCardOwedEN      = "You are owed: "
	textInviteCardOwe         = "Твой долг: "
	textInviteCardOweEN       = "Your debt: "
	textInviteCardDue         = "Вернуть до %s"
	textInviteCardDueEN       = "Repay by %s"
	textInviteCardNote        = "Комментарий: %s"
	textInviteCardNoteEN      = "Comment: %s"
	textInviteCardHint        = "Если всё верно, подтверди — долг появится в разделе «🤝 Долги и чеки» и будет виден обоим."
	textInviteCardHintEN      = "If everything is correct, confirm — the debt will appear in the «Debts & receipts» section and be visible to both."
	textInviteCardHintOwe     = "Если всё верно, выбери, как это было:\n• «мне дали деньги» — деньги пришли тебе на карту или наличными\n• «за меня заплатили» — за тебя оплатили покупку или счёт\nЕсли долга нет — «Я не должен».\nДолг появится в разделе «🤝 Долги и чеки» и будет виден обоим."
	textInviteCardHintOweEN   = "If everything is correct, choose how it was:\n• «they gave me money» — money came to you via card or cash\n• «they paid for me» — they paid for the purchase or invoice\nIf there is no debt — «I don't owe».\nThe debt will appear in the «Debts & receipts» section and be visible to both."
	textPaymentCard           = "💸 <b>Возврат ждёт подтверждения</b>\n%s: %s по долгу %s\nПодтверди, если деньги получены."
	textPaymentCardEN         = "💸 <b>Return awaiting confirmation</b>\n%s: %s for debt %s\nConfirm if money is received."
	textCardAccepted          = "✅ Долг подтверждён. Он есть в разделе «🤝 Долги и чеки»."
	textCardAcceptedEN        = "✅ Debt confirmed. It is in the «Debts & receipts» section."
	textCardRejected          = "✖️ Долг отклонён."
	textCardRejectedEN        = "✖️ Debt rejected."
	textCardPayAccepted       = "✅ Возврат подтверждён."
	textCardPayAcceptedEN     = "✅ Return confirmed."
	textCardPayRejected       = "✖️ Возврат отклонён."
	textCardPayRejectedEN     = "✖️ Return rejected."
	textEventAccepted         = "✅ Долг подтверждён второй стороной: %s — %s"
	textEventAcceptedEN       = "✅ Debt confirmed by the other party: %s — %s"
	textEventRejected         = "✖️ Долг не подтверждён: %s — %s. Проверь запись и при необходимости отправь снова."
	textEventRejectedEN       = "✖️ Debt not confirmed: %s — %s. Check the record and send again if needed."
	textEventChanged          = "✏️ Долг изменён: %s — теперь %s"
	textEventChangedEN        = "✏️ Debt changed: %s — now %s"
	textEventForgiven         = "🗑 Долг удалён второй стороной: %s — %s. Возвращать больше не нужно."
	textEventForgivenEN       = "🗑 Debt deleted by the other party: %s — %s. No need to return anymore."
	textEventPayment          = "💸 Возврат отмечен: %s — %s. %s"
	textEventPaymentEN        = "💸 Return marked: %s — %s. %s"
	textEventPayOK            = "✅ Возврат подтверждён: %s — %s. %s"
	textEventPayOKEN          = "✅ Return confirmed: %s — %s. %s"
	textEventPayNo            = "✖️ Возврат не подтверждён: %s — %s. Уточни у второй стороны."
	textEventPayNoEN          = "✖️ Return not confirmed: %s — %s. Check with the other party."
	textEventPayRemoved       = "✏️ Возврат удалён: %s — %s. %s"
	textEventPayRemovedEN     = "✏️ Return deleted: %s — %s. %s"
	textEventLeft             = "Осталось: %s."
	textEventLeftEN           = "Remaining: %s."
	textEventClosed           = "Долг закрыт."
	textEventClosedEN         = "Debt closed."
	textEventAccount          = " (в Telegram: %s)"
	textEventAccountEN        = " (in Telegram: %s)"
	textInviteComments        = "\n\n⚠️ Комментарии к долгу и возвратам увидит и второй человек."
	textInviteCommentsEN      = "\n\n⚠️ Comments on the debt and returns will be seen by the other person."
	buttonSentOne             = "⏳ %s · %s"
	buttonSentOneEN           = "⏳ %s · %s"
	buttonSentMany            = "⏳ Ждут ответа (%d)"
	buttonSentManyEN          = "⏳ No reply yet (%d)"
	buttonSentItem            = "%s · %s"
	buttonSentItemEN          = "%s · %s"
	buttonSentLink            = "🔗 "
	buttonSentRemind          = "🔔 Напомнить: %s"
	buttonSentRemindEN        = "🔔 Remind: %s"
	buttonSentWithdraw        = "✖️ Отозвать запрос"
	buttonSentWithdrawEN      = "✖️ Withdraw request"
	buttonDebtCancelSmall     = "✖️"
	buttonDebtCancelSmallEN   = "✖️"
	buttonSentAll             = "⬅️ Все запросы"
	buttonSentAllEN           = "⬅️ All"
	textSentTitle             = "⏳ <b>Запросы на подтверждение</b>"
	textSentTitleEN           = "⏳ <b>Requests for confirmation</b>"
	textSentChoose            = textSentTitle + "\nВыбери долг, чтобы открыть карточку."
	textSentChooseEN          = textSentTitleEN + "\nChoose a debt to open its card."
	textSentCard              = "⏳ <b>Ждёт подтверждения</b>\n%s"
	textSentCardEN            = "⏳ <b>Waiting for confirmation</b>\n%s"
	textSentLinkCard          = "🔗 <b>Приглашение по ссылке</b>\n%s"
	textSentLinkCardEN        = "🔗 <b>Invite by link</b>\n%s"
	textSentOwedToMe          = "%s тебе должен %s"
	textSentOwedToMeEN        = "%s owes you %s"
	textSentIOwe              = "Твой долг: %s — %s"
	textSentIOweEN            = "Your debt: %s — %s"
	textSentFor               = "\nЗа что: %s"
	textSentForEN             = "\nFor what: %s"
	textSentAt                = "\nОтправлено: %s"
	textSentAtEN              = "\nSent: %s"
	textSentLinkCreatedAt     = "\nСсылка создана: %s"
	textSentLinkCreatedAtEN   = "\nLink created: %s"
	textSentWaiting           = "\n%s пока не ответил(а). Напомнить можно раз в 6 часов."
	textSentWaitingEN         = "\n%s hasn't replied yet. You can remind once in 6 hours."
	textSentLinkOnly          = "\nБот никому не отправлял приглашение."
	textSentLinkOnlyEN        = "\nThe bot did not send this invitation to anyone."
	textSentLinkExpired       = "\nСрок ссылки истёк. Кнопка «Отправить приглашение» создаст новую."
	textSentLinkExpiredEN     = "\nThe link has expired. The «Send invitation» button will create a new one."
	textSentWithdrawHint      = "\n\n«Отозвать запрос» вернёт долг в неотправленные. «Удалить долг» удалит запись и отменит приглашение."
	textSentWithdrawHintEN    = "\n\n«Withdraw» returns the debt to unsent. «Delete debt» will delete the record and cancel the invitation."
	textSentNone              = "Нет запросов на подтверждение долга."
	textSentNoneEN            = "No debt requests for confirmation."
	textSentGone              = "Этот долг уже не ждёт подтверждения. Посмотри его в «🤝 Долги и чеки»."
	textSentGoneEN            = "This debt is no longer waiting for confirmation. Look at it in «Debts & receipts»."
	textSentReminded          = "🔔 Напоминание отправлено: %s"
	textSentRemindedEN        = "🔔 Reminder sent: %s"
	textSentTooSoon           = "Напомнить %s можно после %s — между напоминаниями 6 часов."
	textSentTooSoonEN         = "You can remind about %s after %s — reminders are sent once in 6 hours."
	textDebtWithdrawn         = "↩️ Запрос отозван: %s · %s. Долг остался у тебя неотправленным — его можно исправить или отправить снова в «🤝 Долги и чеки»."
	textDebtWithdrawnEN       = "↩️ Request withdrawn: %s · %s. The debt remains unsent — it can be fixed or sent again in «Debts & receipts»."
	textDebtUnsentRemoved     = "🗑 Неотправленный долг удалён."
	textDebtUnsentRemovedEN   = "🗑 Unsent debt deleted."
	buttonDuplicateDrop       = "🗑 Удалить мою запись: %s"
	buttonDuplicateKeep       = "Оставить обе"
	textDuplicateFound        = "Похоже, этот долг у тебя уже был записан отдельно: %s. Удалить твою запись, чтобы не считать долг дважды?"
	textDuplicateFoundEN      = "Looks like you already recorded this debt separately: %s. Delete your record to avoid counting it twice?"
	textDuplicateDropped      = "🗑 Твоя отдельная запись удалена, остался общий долг."
	textDuplicateKept         = "Хорошо, обе записи остаются."
	textRemindersTitle        = "⏰ <b>Напоминание о долгах</b>"
	textRemindersTitleEN      = "⏰ <b>Debt reminders</b>"
	textReminderDue           = "• Сегодня срок возврата. %s%s — %s."
	textReminderDueEN         = "• Due date today. %s%s — %s."
	textReminderOverdue       = "• Срок возврата прошёл %s. %s%s — %s."
	textReminderOverdueEN     = "• Due date passed %s. %s%s — %s."

	textDebtWithdrawnNote    = "Запрос отозван"
	textDebtWithdrawnNoteEN  = "Request withdrawn"
	textUnsentDebtCard       = "📝 <b>Неотправленный долг</b>\n%s · %s"
	textUnsentDebtCardEN     = "📝 <b>Unsent debt</b>\n%s · %s"
	textUnsentDebtGone       = "Этого долга уже нет среди неотправленных. Открой раздел «🤝 Долги и чеки» ещё раз."
	textUnsentDebtGoneEN     = "This debt is no longer among unsent. Open the «Debts & receipts» section again."
	buttonUnsentDebtSend     = "📤 Выбрать получателя"
	buttonDebtRemove         = "🗑 Удалить долг"
	textDebtInvitedRemoved   = "🗑 Долг удалён. Приглашение больше не действует."
	textDebtInvitedRemovedEN = "🗑 Debt deleted. The invitation no longer works."

	textSentLinkChoose   = "\nЧтобы отправить запрос через бота, выбери получателя."
	textSentLinkShare    = "\nДля ручной отправки нажми «Отправить приглашение». После выбора чата прежняя ссылка будет заменена."
	textSentLinkReady    = "\nНажми «Отправить приглашение», выбери чат и отправь карточку. Получатель сможет открыть её в боте и подтвердить долг."
	textSentLinkReadyEN  = "\nPress «Send invitation», choose a chat and send the card. The recipient will be able to open it in the bot and confirm the debt."
	textSentLinkChooseEN = "\nTo send the request via the bot, choose a recipient."
	textSentLinkShareEN  = "\nFor manual sending, press «Send invitation». After choosing a chat, the previous link will be replaced."
	textSentCardStale    = "Эта карточка устарела. Открой запрос в «Долги и чеки» ещё раз."
	textSentCardStaleEN  = "This card is outdated. Open the request in «Debts & receipts» again."

	textSettlementProposalSent         = "Предложение объединить долги отправлено."
	textSettlementIncreaseAcceptedCard = "✅ Добавление к существующему долгу подтверждено."
	textSettlementIncreaseAcceptedNote = "Изменение долга подтверждено."
	textSettlementAcceptedCard         = "✅ Долги объединены в один."
	textSettlementAcceptedNote         = "Долги объединены."
	textSettlementRejectedCard         = "✖️ Предложение объединить долги отклонено. Долги не изменены."
	textSettlementRejectedNote         = "Предложение отклонено."

	textDigestTitle        = "📅 <b>Итог недели · %s–%s</b>"
	textDigestSpent        = "По записанным тратам: <b>%s</b> (%s)."
	textDigestCategoryLine = "• %s — %s"
	textDigestTopCategory  = "Заметная категория: <b>%s</b> — %s."
	textDigestDailyAverage = "В среднем в день: %s."
	textDigestPrevWeek     = "За предыдущие 7 дней было записано: %s."
	textDigestActionPrefix = "👉 "
	textDigestEmpty        = "📅 <b>Итог недели</b>\n\nЗа последние 7 дней записанных трат не было — автоматическая сводка без записей не присылается."
	textDigestStatusOn     = "Автоматические уведомления <b>включены</b>: сводка, напоминания об учёте, долгах, кредитах, вкладах, общих чеках и подписках, а также предупреждения о лимитах."
	textDigestStatusOff    = "Автоматические уведомления <b>отключены</b>. Приглашения и запросы подтверждения от других участников будут приходить."
	buttonDigestOff        = "🔕 Отключить уведомления"
	buttonDigestOn         = "🔔 Включить уведомления"

	textDigestTitleEN               = "📅 <b>Weekly summary · %s–%s</b>"
	textDigestSpentEN               = "By recorded expenses: <b>%s</b> (%s)."
	textDigestCategoryLineEN        = "• %s — %s"
	textDigestTopCategoryEN         = "Notable category: <b>%s</b> — %s."
	textDigestDailyAverageEN        = "Per day on average: %s."
	textDigestPrevWeekEN            = "For the previous 7 days, %s was recorded."
	textDigestActionPrefixEN        = "👉 "
	textDigestEmptyEN               = "📅 <b>Weekly summary</b>\n\nNo expenses were recorded in the last 7 days — an automatic summary without entries is not sent."
	textDigestStatusOnEN            = "Automatic notifications <b>enabled</b>: summary, accounting reminders, debts, credits, deposits, shared receipts and subscriptions, as well as limit warnings."
	textDigestStatusOffEN           = "Automatic notifications <b>disabled</b>. Invitations and confirmation requests from other participants will still arrive."
	buttonDigestOffEN               = "🔕 Notifications off"
	buttonDigestOnEN                = "🔔 Notifications on"
	textDigestTurnedOff             = "Автоматические уведомления отключены"
	textDigestTurnedOn              = "Уведомления включены"
	textDigestTurnedOffEN           = "Automatic notifications turned off"
	textDigestTurnedOnEN            = "Notifications turned on"
	textDigestPrivateOnly           = "Управление уведомлениями доступно только в личном чате с ботом."
	textDigestPrivateOnlyEN         = "Notification management is available only in a private chat with the bot."
	textDigestUpdateFailed          = "Не удалось обновить настройку уведомлений. Попробуй ещё раз."
	textDigestUpdateFailedEN        = "Failed to update the notification setting. Try again."
	textNotificationsTitle          = "🔔 <b>Уведомления</b>"
	textNotificationsOn             = "Автоматические уведомления <b>включены</b>."
	textNotificationsEnabledList    = "Сейчас тебе приходят:\n• ежедневные напоминания записать траты — если за день нет записей;\n• еженедельный итог расходов за 7 дней;\n• напоминания о долгах, кредитах, вкладах и подписках;\n• уведомления по общим чекам и лимитам категорий."
	textNotificationsOff            = "Автоматические уведомления <b>отключены</b>."
	textNotificationsDisabledList   = "Сейчас выключены:\n• ежедневные напоминания записать траты — если за день нет записей;\n• еженедельный итог расходов за 7 дней;\n• напоминания о долгах, кредитах, вкладах и подписках;\n• предупреждения по лимитам категорий и общим чекам.\n\nПриглашения и запросы подтверждения от других участников всё равно приходят.\nНажми <b>«🔔 Включить уведомления»</b> — и все эти напоминания начнут приходить вовремя."
	textEntryReminder               = "Сегодня ещё нет записей. Если были траты, их можно записать сейчас."
	textEntryReminderEN             = "No entries today yet. If you had expenses, you can record them now."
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
	textDigestSubscriptionsMonthEN  = "Subscriptions this month: <b>%s</b> (%s)."
	textCreditAdvanceWarning        = "\n⚠️ Ближайший платёж через %s: <b>%s</b> — %s (%s)"

	textNotificationsTitleEN          = "🔔 <b>Notifications</b>"
	textNotificationsOnEN             = "Automatic notifications <b>enabled</b>."
	textNotificationsEnabledListEN    = "You currently receive:\n• daily reminders to record expenses — if there are no entries for the day;\n• weekly expense summary for 7 days;\n• reminders about debts, credits, deposits and subscriptions;\n• notifications about shared receipts and category limits."
	textNotificationsOffEN            = "Automatic notifications <b>disabled</b>."
	textNotificationsDisabledListEN   = "Currently off:\n• daily reminders to record expenses — if there are no entries for the day;\n• weekly expense summary for 7 days;\n• reminders about debts, credits, deposits and subscriptions;\n• warnings about category limits and shared receipts.\n\nInvitations and confirmation requests from other participants will still arrive.\nTap <b>«🔔 Notifications on»</b> — and all these reminders will start arriving on time."
	textExpenseWidgetUpdatedEN        = "Expense recorded: %s — %s (%s)"
	textExpenseWidgetLegacyCatEN      = "To change the category, open the expense in the panel"
	textExpenseWidgetLegacyUndoEN     = "Cancel the entry with the button under the message."
	textExpenseWidgetUndoMissingEN    = "Expense already deleted or unavailable"
	textExpenseWidgetLimitStatusEN    = "\nLimit «%s»: %s of %s (%d%%)"
	textLimitAlmostTitleEN            = "⚠️ Category limit almost exhausted"
	textLimitExhaustedTitleEN         = "🚨 Category limit exhausted"
	textLimitNoticeEN                 = "%s\n\n<b>%s</b> · %s\nSpent: %s of %s."
	textLimitSpentRUBEN               = " (≈ %s)"
	textLimitLeftEN                   = "\nRemaining: "
	textLimitOverEN                   = "\nOverrun: "
	textLimitPersonalEN               = "\nThis is your personal monthly limit."
	textDashboardCaptionSpentEN       = "By recorded expenses: today %s · month %s"
	buttonDashboardLimitsEN           = "Limits"
	textDashboardLimitInvalidEN       = "Specify an amount greater than zero"
	textDashboardLimitRateFailedEN    = "Failed to check the rate for this currency"
	textDashboardLimitSavedEN         = "Limit saved"
	textDashboardLimitRemovedEN       = "Limit removed"
	textDashboardStreakEN             = "\n🔥 Entries %s in a row"
	textDashboardQuickPromptEN        = "Quick entry in one tap:"
	textDashboardWidgetTitleDayEN     = "By recorded expenses today"
	textDashboardWidgetSubDayEN       = "For the month: %s"
	buttonDashboardRefreshEN          = "🔄 Refresh"
	textDashboardRefreshedEN          = "Updated"
	textInvalidButtonEN               = "Incorrect button"
	textQuickSpendFailedEN            = "Failed to record expense"
	textQuickSpendChangedEN           = "The list has been updated. Tap again"
	textQuickRepeatAskEN              = "This expense was already recorded: %s. Record another one?"
	textQuickRepeatExpiredEN          = "Confirmation expired or already used."
	buttonQuickRepeatEN               = "Record again"
	textQuickSpendDuplicateEN         = "This expense was already recorded"
	textQuickSpendLegacyWidgetEN      = "Use buttons under the panel"
	textQuickSpendSavedWithoutPanelEN = "Expense recorded. Failed to update the panel"
	textQuickSpendRecordedEN          = "Expense recorded: %s (%s)"
	textWidgetActionFailedEN          = "Didn't work, try again"
	textDepositAdvanceCardEN          = "🔔 Deposit «%s» ends soon — %s.\nWith interest by the end of the term: <b>%s</b>.\n\nOn the expiration day I'll send a card to mark the return of money or renewal."
	textCreditAdvanceWarningEN        = "\n⚠️ Nearest payment in %s: <b>%s</b> — %s (%s)"
)

var months = []string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"}

var monthsEN = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}

var monthsGenitive = []string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}

var monthsGenitiveEN = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}

var weekdays = []string{"Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"}

var weekdaysEN = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

var (
	textSecondForms  = [3]string{"секунду", "секунды", "секунд"}
	textMinuteForms  = [3]string{"минуту", "минуты", "минут"}
	textHourForms    = [3]string{"час", "часа", "часов"}
	textExpenseForms = [3]string{"запись", "записи", "записей"}

	textExpenseFormsEN = [3]string{"entry", "entries", "entries"}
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
	textReceiptCardNeedsPeople          = "\n\nЧек готов. Дальше:\n1. Добавь участников: «" + buttonReceiptCardRecent + "» или «" + buttonReceiptCardContacts + "» внизу.\n2. Нажми «" + buttonReceiptContinue + "»."
	textReceiptCardSetup                = "\n\nЧек готов. Нажми «" + buttonReceiptSend + "»."
	textReceiptEqualSendHint            = " Каждый подтвердит свою долю или откажется."
	textReceiptItemsSendHint            = " Каждый отметит свои позиции."
	textReceiptAmountsSendHint          = " Каждый укажет свою сумму."
	buttonReceiptCardRecent             = "Недавние"
	buttonReceiptCardContacts           = "Из контактов"
	textReceiptRecentUnavailable        = "Выбери участников из контактов."
	textReceiptRecentLoadFailed         = "Не удалось загрузить недавних участников."
	textReceiptRecentEmpty              = "Недавних участников нет. Выбери человека из контактов."
	textReceiptRecentPrompt             = "%s\n\nКого добавить в чек? Приглашения отправятся после проверки и отдельного нажатия."
	textReceiptRecentChoose             = "%s\n\nКого добавить в чек? «Недавние» покажет людей, с которыми уже были долги. Приглашения пока не отправляются."
	textReceiptRecentHint               = "\n\nНажми имя внизу, чтобы добавить участника. «Назад» — к выбору."
	textReceiptPickExpired              = "Выбор участников чека устарел. Открой карточку чека ещё раз."
	textReceiptCardPanel                = "Добавляй участников кнопками."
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
	textReceiptPersonalList             = "Не удалось доставить приглашения. Перешли их участникам в личку.\n\n"
	textReceiptForwardTapHint           = "В личном чате нажми на карточку над полем ввода."
	textReceiptForwardLegacyLink        = "Нажми кнопку ниже и выбери карточку в личном чате. Если кнопка не открывается, отправь участнику эту ссылку:\n%s"
	textReceiptForwardTap               = "\n\n" + textReceiptForwardTapHint
	textReceiptForwardDate              = "🧾 Чек · %s"
	textReceiptForwardPlace             = "%s · «%s»"
	textReceiptForwardPayer             = "\nОплатил: %s"
	textReceiptForwardShare             = "Твоя доля — %s. Открой чек и подтверди."
	textReceiptForwardItems             = "Открой чек и отметь свои позиции."
	textReceiptForwardAmounts           = "Открой чек и укажи свою сумму с учётом сервиса, чаевых и скидки."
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
	textReceiptParticipantExists        = "Этот человек уже в чеке."
	textReceiptParticipantsAdded        = "Участники добавлены. Приглашения пока не отправлены."
	buttonReceiptContinue               = "Продолжить чек ➡️"
	textReceiptPhotoOpenInPanel         = "Этот чек уже открыт в панели. Нажми «Разделить чек», чтобы вернуться к нему."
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
	textReceiptInvite                   = "%s\nТебя пригласили разделить чек.\n"
	textReceiptInviteReminder           = "%s\n🔔 Ждём твоего ответа по чеку.\n"
	textReceiptExpiryReminder           = "🔔 Срок сбора ответов по чеку истекает в течение суток. Открой чек, чтобы завершить расчёт."
	buttonReceiptExpiryReminder         = "Завершить сейчас"
	textReceiptTitlePlace               = "%s · «%s»"
	textReceiptTitle                    = "🧾 Чек · %s · %s"
	textReceiptReminded                 = "🔔 Напоминание отправлено: %s. Когда участник ответит, его долг запишется сам."
	textReceiptRemindChoose             = "%s\n\nКому напомнить? Здесь только те, кто ещё не ответил."
	textReceiptContactsPrompt           = "%s\n\nВыбери людей для чека. Пока приглашения не отправляются. Вернуться к этому чеку можно по его карточке."
	textReceiptInvitePayer              = "Оплатил: %s.\n"
	textReceiptInviteEqual              = "Твоя доля — %s"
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
	textReceiptInvitationsSent          = "%s\nОтправлено новых приглашений — %d. Долг каждого запишется сразу после его ответа, без ожидания остальных."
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
	textReceiptEqualAccepted            = "%s\nТы подтвердил(а) долю %s."
	textReceiptEqualDeclined            = "%s\nТы отказался(ась) от доли по чеку."
	textReceiptEqualDeclinedUndelivered = "%s\nОтказ учтён, но уведомить плательщика не удалось. Сообщи ему сам."
	textReceiptEqualAcceptedUndelivered = "\nОтвет учтён, но плательщика не удалось уведомить. Сообщи ему сам."
	textReceiptEqualOwnerAccepted       = "%s\n%s подтвердил(а) долю %s."
	textReceiptEqualOwnerDeclined       = "%s\n%s отказался(ась) от доли."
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
	textReceiptInviteFailed             = "Не удалось доставить приглашение участнику «%s»."
	textReceiptInviteShare              = "Переслать в личку"
	textReceiptInviteRetry              = "Повторить только этому участнику"
	textSettlementIncreaseIncoming      = "• %s предлагает добавить %s к существующему долгу"
	textSettlementIncreaseOutgoing      = "• Твой запрос добавить %s к существующему долгу для %s ожидает подтверждения."
	textSettlementPendingLine           = "• Твоё предложение объединить долги с %s ждёт ответа — %s"
	textSettlementPendingLineEN         = "• Your proposal to combine debts with %s awaits your answer — %s"
	textSettlementOutcomeEven           = "долги взаимно погасятся и ничего не останется"
	textSettlementOutcomeEvenEN         = "debts cancel each other out and nothing will remain"
	textSettlementOutcomeOwed           = "останется один долг: тебе должны "
	textSettlementOutcomeOwedEN         = "one debt remains: you are owed "
	textSettlementOutcomeOwe            = "останется один долг: с тебя "
	textSettlementOutcomeOweEN          = "one debt remains: you owe "

	textHelpTopicsHeader    = "\n\n📖 <b>Подробнее по темам</b>"
	textHelpFeedbackUser    = "💡 <b>Есть идея, как сделать бота удобнее, или нашли ошибку?</b>"
	textHelpFeedbackAdmin   = "💡 <b>Обращения пользователей</b>"
	textHelpPrivateOnly     = "Открой помощь в личном чате с ботом."
	textHelpCommandHint     = "Открой помощь командой /help."
	buttonHelpBudget        = "Траты/доходы"
	buttonHelpDebts         = "Долги и чеки"
	buttonHelpAccounts      = "Счета и кредиты"
	buttonHelpInvest        = "Инвестиции"
	buttonHelpPrivacy       = "Приватность"
	buttonHelpNotifications = "🔔 Уведомления"
	buttonNotificationsOff  = "🔕 Уведомления"
	buttonHelpSettings      = "⚙️ Админ-настройки"
	buttonHelpCurrency      = "💵 Валюта"
	buttonHelpWidgets       = "🧩 Живые карточки"
	buttonHelpPrivacyPolicy = "📄 Политика конфиденциальности"
	buttonLanguage          = "🌐 Язык"
	buttonLanguageRussian   = "Русский"
	buttonLanguageEnglish   = "English"
	textLanguagePicker      = "🌐"

	textHelpTopicsHeaderEN    = "\n\n📖 <b>More by topic</b>"
	textHelpFeedbackUserEN    = "💡 <b>Have an idea to make the bot better, or found a bug?</b>"
	textHelpFeedbackAdminEN   = "💡 <b>User messages</b>"
	textHelpPrivateOnlyEN     = "Open help in a private chat with the bot."
	textHelpCommandHintEN     = "Open help with the /help command."
	buttonHelpBudgetEN        = "Expenses / income"
	buttonHelpDebtsEN         = "Debts & receipts"
	buttonHelpAccountsEN      = "Accounts & credits"
	buttonHelpInvestEN        = "Investments"
	buttonHelpPrivacyEN       = "Privacy"
	buttonHelpNotificationsEN = "🔔 Notifications"
	buttonNotificationsOffEN  = "🔕 Notifications"
	buttonHelpSettingsEN      = "⚙️ Admin settings"
	buttonHelpCurrencyEN      = "💵 Currency"
	buttonHelpWidgetsEN       = "🧩 Live cards"
	buttonHelpPrivacyPolicyEN = "📄 Privacy policy"
	buttonLanguageEN          = "🌐 Language"

	textHelpHome = `❔ <b>Как пользоваться ботом</b>

Напиши:
• «кофе 350» — расход
• «зарплата 150 000» — доход
• «мне должен Иван 5 рублей» — долг
• «Вася вернул 2000» — возврат долга

🎙 Можно голосом
📷 Чек или скрин — фото, бот предложит действие
🌐 Панель — слева от поля ввода`

	textHelpHomeEN = `❔ <b>How to use the bot</b>

Write:
• «coffee 350» — expense
• «salary 150000» — income
• «Ivan owes me 5 rubles» — debt
• «Vasya returned 2000» — debt repayment

🎙 You can send voice
📷 Receipt or screenshot — photo, the bot will suggest an action
🌐 Panel — to the left of the input field`

	textHelpBudget = "📊 <b>Расходы и доходы</b>\n\n«вчера продукты 85 лари»\n«зарплата 150 000»\n«сколько потратил за месяц»\n\nУкажи сумму, дату и валюту по желанию\nОшибку отмени «↩️ Отменить» или «✏️ Исправить» под ответом, или\u00a0👎\u200b\nИтог недели — «🕒 История» или /digest\nПодписки и лимиты — в панели"

	textHelpBudgetEN = "📊 <b>Expenses and income</b>\n\n«groceries yesterday 85 lari»\n«salary 150000»\n«how much spent this month»\n\nSpecify amount, date and currency if needed\nCancel a mistake with «↩️ Undo» or «✏️ Edit» under the reply, or\u00a0👎\u200b\nWeekly summary — «🕒 History» or /digest\nSubscriptions and limits — in the panel"

	textHelpDebts = `🤝 <b>Долги и совместные чеки</b>

«мне должен Иван 5 рублей»
«Володя вернул 3 лари»

В «🤝 Долги и чеки»: «Добавить долг» или «Возврат»
Реквизиты для возврата — кнопка под списком долгов
Выбери получателя из недавних или контактов, он подтвердит долг

Общий чек: фото → «Разделить чек» → выбрать людей
Подпись «поровну» сразу делит поровну
«На 5 человек» открывает выбор способа
Каждый отмечает своё, плательщик проверяет итог
Незавершённые чеки — «🧾 Чеки» или /receipts
Ручной ввод — /split
Сборы на подарки — в «🤝 Долги и чеки»`

	textHelpDebtsEN = `🤝 <b>Debts and shared receipts</b>

«Ivan owes me 5 rubles»
«Volodya returned 3 lari»

In «🤝 Debts & receipts»: «Add debt» or «Repay»
Repayment details — button under the debts list
Choose a recipient from recent or contacts, they will confirm the debt

Shared receipt: photo → «Split receipt» → choose people
The caption «evenly» splits evenly right away
«For 5 people» opens the split method choice
Each marks their own, the payer checks the total
Unfinished receipts — «🧾 Receipts» or /receipts
Manual entry — /split
Gift collections — in «🤝 Debts & receipts»`

	textHelpAccounts = `💳 <b>Счета и кредиты</b>

«стартовые накопления 250 000» — начальный остаток
«открыл счёт TBC в лари, на нём 3200»
«потратил 20 лари со счёта TBC»
«ипотека, платёж 35 000 до 15 числа»

Если счетов несколько, укажи нужный
Валюта ввода — /currency или панель Капитал → Счета
Кредиты — «✅ Оплатил» в /credits или под напоминанием
Проверь сумму перед подтверждением`

	textHelpAccountsEN = `💳 <b>Accounts and credits</b>

«starting savings 250000» — opening balance
«opened TBC account in lari, 3200 on it»
«spent 20 lari from TBC account»
«mortgage, payment 35000 by the 15th»

If there are several accounts, specify the needed one
Input currency — /currency or panel Capital → Accounts
Credits — «✅ Paid» in /credits or under a reminder
Check the amount before confirming`

	textHelpInvest = `📈 <b>Инвестиции и вклады</b>

«купил 0,05 ETH за 580 долларов»
«купил 10 акций SBER по 300 рублей»
«открыл вклад 300 000 под 16% на полгода»

Укажи количество, цену и валюту
Для вклада — сумму, ставку и срок
Сводки — в «💼 Финансы»`

	textHelpInvestEN = `📈 <b>Investments and deposits</b>

«bought 0.05 ETH for 580 dollars»
«bought 10 SBER shares for 300 rubles»
«opened a deposit of 300000 at 16% for six months»

Specify quantity, price and currency
For a deposit — amount, rate and term
Summaries — in «💼 Finances»`

	textHelpPrivacy = `🔒 <b>Приватность, выгрузка и удаление</b>

Кто что видит
Личные траты, доходы и счета видишь только ты
В общем чеке видны позиции и доли, в долге — сумма, комментарий и реквизиты
Банковские пароли и ключи не запрашиваются

ИИ и сроки
Текст, голос и фото обрабатываются сторонними ИИ-сервисами
Фото чеков хранятся 30 дней

Выгрузка и удаление
Экспорт в Excel — в панели
Удалить профиль — /delete_me и подтвердить кнопкой
Подтверждённые общие долги останутся у второй стороны без твоего имени`

	textHelpPrivacyEN = `🔒 <b>Privacy, export and deletion</b>

Who sees what
Personal expenses, income and accounts are visible only to you
In a shared receipt, items and shares are visible; in a debt — amount, comment and details
Bank passwords and keys are not requested

AI and retention
Text, voice and photos are processed by third-party AI services
Receipt photos are stored for 30 days

Export and deletion
Excel export — in the panel
Delete profile — /delete_me and confirm with the button
Confirmed shared debts remain with the other party without your name`
)

const ()

const (
	buttonPhotoExpense      = "💸 Расход"
	buttonPhotoIncome       = "💰 Доход"
	buttonPhotoStatement    = "🏦 Расходы/доходы из истории банка"
	buttonPhotoSplit        = "🧾 Разделить чек"
	buttonPhotoCancel       = "✖️ Отмена"
	buttonPhotoInspect      = "🔍 Прочитать фото"
	buttonPhotoDebt         = "🤝 Записать долг"
	textPhotoChoose         = "Что сделать с фото?"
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
	buttonPhotoTradeSave            = "Сохранить"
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

	buttonStartingBalancesEN         = "Set balances by voice"
	buttonStartingBalancesSaveEN     = "Confirm"
	buttonStartingBalancesCancelEN   = "Cancel"
	textStartingBalancesAskEN        = "In one voice message, tell me your account balances and any deposits you already have. For each deposit, name the bank, amount, annual rate, when interest is paid and whether it stays on the deposit. I'll show the list before saving."
	textStartingBalancesExpiredEN    = "Setup is finished or has expired. Start again from the accounts help."
	textStartingBalancesCanceledEN   = "Setup canceled. Balances and deposits were not saved."
	textStartingBalancesSavedEN      = "Starting balances and deposits saved."
	textStartingBalancesValidationEN = "%s. Check the details and start again from the accounts help."
	textStartingBalancesUnclearEN    = "Couldn't make out the balances or deposit terms. Try saying them again."
	textStartingBalancesFailedEN     = "Couldn't finish the setup. Check accounts and deposits in the panel or start again from the help."
	textStartingBalancesPreviewEN    = "Check your starting balances and deposits"
	textStartingBalanceAccountEN     = "\n• %s — %s as of %s"
	textStartingBalanceDepositEN     = "\n• Deposit at «%s» — %s at %d.%02d%% a year, %s, from %s"
	textStartingBalanceMaturityEN    = ", until %s"
	textStartingNoCapitalizationEN   = ", no compounding"
	textStartingCapitalizationEN     = ", compounding"
	textStartingBalancesConfirmEN    = "\n\nTo save the list, tap «Confirm». To fix something, send a new voice message."
)

var startingPayoutLabels = map[domain.Payout]string{
	domain.PayoutDaily:     "ежедневно",
	domain.PayoutMonthly:   "ежемесячно",
	domain.PayoutQuarterly: "ежеквартально",
	domain.PayoutYearly:    "ежегодно",
	domain.PayoutAtEnd:     "в конце срока",
}

var startingPayoutLabelsEN = map[domain.Payout]string{
	domain.PayoutDaily:     "daily",
	domain.PayoutMonthly:   "monthly",
	domain.PayoutQuarterly: "quarterly",
	domain.PayoutYearly:    "yearly",
	domain.PayoutAtEnd:     "at maturity",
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
	textHelpSettingsHeader   = "⚙️ <b>Админ-настройки</b>"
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

	textWidgetAdminOnlyEN      = "Available only to admin in private chat."
	textWidgetLoadFailedEN     = "Failed to load card mode, try again."
	textWidgetModeSameEN       = "This mode is already selected."
	textWidgetSaveFailedEN     = "Failed to change card mode, try again."
	textWidgetSavedReopenEN    = "Mode saved, open it again."
	textWidgetRetryClearedEN   = "Pause cleared — next send will check Telegram API."
	textWidgetModeAutoEN       = "auto — by WebApp API from panel and client response"
	textWidgetModeOnEN         = "always cards"
	textWidgetModeOffEN        = "always text"
	textWidgetGlobalAutoEN     = "everyone auto — by each device"
	textWidgetGlobalOnEN       = "everyone on — always cards"
	textWidgetGlobalOffEN      = "everyone off — always text"
	textWidgetCurrentTextEN    = "text"
	textWidgetCurrentCardsEN   = "cards"
	textWidgetClientNeverEN    = "panel in Telegram not opened yet"
	textHelpSettingsHeaderEN   = "⚙️ <b>Admin settings</b>"
	textWidgetSettingsHeaderEN = "🧩 <b>Live cards</b> · admin only\n\nFor everyone: <b>%s</b>\nYour mode: <b>%s</b>\nNow for you: <b>%s</b>\nWebApp API from panel: %s\nIn «auto» mode cards — from WebApp API %s"
	textWidgetSwitchedOffEN    = "\n\n⛔ WIDGETS_DISABLED is enabled on server: everyone gets text."
	textWidgetAPIBlockedEN     = "\n\n⛔ Telegram API temporarily blocks widgets for the bot (%s). Pause until %s — text for now."
	textWidgetUnseenFallbackEN = "\n\n⚠️ Client did not confirm card display — text temporarily enabled until next panel open."
	buttonWidgetModeAutoEN     = "Auto"
	buttonWidgetModeOnEN       = "On"
	buttonWidgetModeOffEN      = "Off"
	buttonWidgetGlobalAutoEN   = "All auto"
	buttonWidgetGlobalOnEN     = "All on"
	buttonWidgetGlobalOffEN    = "All off"
	buttonWidgetRetryEN        = "🔄 Check again"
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
	buttonDebtNew       = "➕ Добавить долг"
	buttonDebtRepay     = "💸 Возврат"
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
	textNewDebtMenu    = "Кто должен вернуть деньги?"
	textDebtRepayMenu  = "Кто вернул деньги?"
	textDebtOwedPrompt = "📥 <b>Мне должны</b>\nНапиши, кто и сколько, можно со сроком и за что:\n" +
		"«Иван 5000»\n«Вася 3000 до 15 ноября за билеты»\n«Петя 50 долларов»"
	textDebtOwePrompt = "📤 <b>Я должен</b>\nНапиши, кому и сколько, можно со сроком и за что:\n" +
		"«Ивану 5000»\n«Маше 2000 до пятницы за такси»"
	textDebtRepaidMePrompt = "📥 <b>Мне вернули</b>\nЕсли сумма как в строке внизу — выбери её 👇\nЕсли вернули часть — напиши: «Иван вернул 2000»"
	textDebtRepaidIPrompt  = "📤 <b>Я вернул</b>\nЕсли сумма как в строке внизу — выбери её 👇\nЕсли вернул часть — напиши: «вернул Ивану 2000»"
	textDebtRepaidMeNone   = "📥 Сейчас тебе никто не должен"
	textDebtRepaidINone    = "📤 Сейчас у тебя нет долгов"
	textDebtRepaidDone     = "Возврат записан: %s — %s"

	textPaymentAsk         = "💳 <b>Шаг 1 из 2</b>\nОтправь номер карты или телефон для СБП"
	textPaymentBankAsk     = "Шаг 2 из 2: теперь отправь название банка"
	textPaymentBankInvalid = "Не удалось определить банк. Отправь только его название, без номера"
	textPaymentEmpty       = "💳 <b>Мои реквизиты</b>\nПока ничего не сохранено"
	textPaymentList        = "💳 <b>Мои реквизиты</b>\n%s\n\n"
	textPaymentMore        = "🗑 — удалить\n"
	textPaymentFull        = "Сохранено максимум. Чтобы добавить новые, удали лишние кнопкой 🗑\n"
	textPaymentSeen        = "Эти реквизиты видны тем, кто должен тебе деньги, в списке долгов"
	textPaymentSaved       = "✅ <b>Реквизиты сохранены</b>\n%s"
	textPaymentPrompt      = "💳 <b>Куда тебе переводить долги?</b>\n" +
		"Укажи номер карты или телефон для СБП. Друзья увидят их в списке долгов"
	textPersonPayTo   = "💳 Вернуть: %s"
	textPersonPayToOr = "💳 или: %s"
)

const (
	buttonDebtNewEN        = "➕ Add debt"
	buttonNewReceiptEN     = "🧾 New receipt"
	buttonDebtRepayEN      = "💸 Repay"
	buttonDuplicateKeepEN  = "Keep both"
	buttonUnsentDebtSendEN = "📤 Choose recipient"
	buttonDebtRemoveEN     = "🗑 Delete debt"
	buttonDebtRepaidMeEN   = "📥 Got it back"
	buttonDebtRepaidIEN    = "📤 I paid back"
	buttonDebtOwedEN       = "📥 They owe me"
	buttonDebtOweEN        = "📤 I owe"
	buttonRepayNetEN       = "%s · %s"
	buttonPaymentMineEN    = "💳 My details: %s"
	buttonPaymentManyEN    = "💳 My details: %d"
	buttonPaymentDeleteEN  = "🗑 %s · …%s"
	buttonPaymentMoreEN    = "➕ Add more"
	buttonPaymentSetEN     = "💳 Specify details"
	textNewDebtMenuEN      = "Who should return the money?"
	textDebtRepayMenuEN    = "Who returned the money?"
	textDebtOwedPromptEN   = "📥 <b>They owe me</b>\nWrite who and how much, you can add a due date and what it is for:\n" +
		"For example: «Ivan owes me 500 by Friday for dinner»"
	textDebtOwePromptEN = "📤 <b>I owe</b>\nWrite who and how much, you can add a due date and what it is for:\n" +
		"For example: «I owe Ivan 500 by Friday for dinner»"
	textDebtRepaidMePromptEN = "📥 <b>Got it back</b>\nIf the amount matches a line below, choose it 👇\nIf they paid back part, write: «Ivan paid back 2000»"
	textDebtRepaidMeNoneEN   = "📥 Nobody owes you right now"
	textDebtRepaidIPromptEN  = "📤 <b>I paid back</b>\nIf the amount matches a line below, choose it 👇\nIf you paid back part, write: «paid Ivan back 2000»"
	textDebtRepaidINoneEN    = "📤 You have no debts right now"
	textDebtRepaidDoneEN     = "Repayment recorded: %s — %s"
	textPersonPayToEN        = "💳 Return: %s"
	textPersonPayToOrEN      = "💳 or: %s"
	textPaymentAskEN         = "💳 <b>Step 1 of 2</b>\nSend card number or phone for SBP"
	textPaymentBankAskEN     = "Step 2 of 2: now send the bank name"
	textPaymentBankInvalidEN = "Could not determine the bank. Send only its name, without the number"
	textPaymentEmptyEN       = "💳 <b>My details</b>\nNothing saved yet"
	textPaymentListEN        = "💳 <b>My details</b>\n%s\n\n"
	textPaymentMoreEN        = "🗑 — delete\n"
	textPaymentFullEN        = "Maximum saved. To add new ones, remove extras with the 🗑 button\n"
	textPaymentSeenEN        = "These details are visible to those who owe you money, in the debts list"
	textPaymentSavedEN       = "✅ <b>Details saved</b>\n%s"
	textPaymentPromptEN      = "💳 <b>Where should they send your debts?</b>\n" +
		"Specify card number or phone for SBP. Friends will see them in the debts list"
)

const (
	textStatementProcessing   = "Начал разбирать историю банка. Это может занять несколько минут. Результат пришлю в этот чат."
	textStatementProcessingEN = "Started parsing your bank history. This may take a few minutes. I'll send the result to this chat."
)

const (
	textStatementQueued = "⏳ Выписка в очереди на разбор. Отвечу, как только дойдёт очередь."
	textStatementRetry  = "⏳ Модели сейчас перегружены лимитами. Жду %s и продолжаю разбор; уже сохранённое не повторяю."
)

// langText возвращает английский вариант текста для пользователей с языком en, иначе русский.
func langText(ru, en string, lang string) string {
	if lang == domain.LanguageEnglish {
		return en
	}
	return ru
}

const (
	textFeedbackNoDraft              = "Черновика нет. Открой «❔ Помощь» → «Предложить идею», чтобы написать новое предложение."
	textFeedbackNoDraftEN            = "There's no draft. Open «❔ Help» → «Suggest an idea» to write a new suggestion."
	textFeedbackCheckFailed          = "Не удалось проверить режим предложения. Сообщение не обработано, попробуй позже."
	textFeedbackCheckFailedEN        = "Couldn't check suggestion mode. The message wasn't processed, try again later."
	textFeedbackDraftCloseFailed     = "Не удалось закрыть черновик предложения. Попробуй ещё раз."
	textFeedbackDraftCloseFailedEN   = "Couldn't close the suggestion draft. Try again."
	textFeedbackAdminClosed          = "Режим отправки закрыт. Открываю обращения пользователей."
	textFeedbackAdminClosedEN        = "Suggestion mode closed. Opening user requests."
	textFeedbackOpenFailed           = "Не удалось открыть режим предложения. Сообщения не будут обработаны как расходы; попробуй ещё раз или выйди кнопкой меню."
	textFeedbackOpenFailedEN         = "Couldn't open suggestion mode. Messages won't be recorded as expenses; try again or leave with a menu button."
	textFeedbackBusyMenu             = " Нажми любую кнопку меню для обычного учёта."
	textFeedbackBusyMenuEN           = " Tap any menu button to keep tracking as usual."
	textFeedbackCloseFailed          = "Не удалось закрыть режим предложения. Попробуй ещё раз; сообщение не передано в учёт."
	textFeedbackCloseFailedEN        = "Couldn't close suggestion mode. Try again; the message wasn't recorded."
	textFeedbackClosedUncertain      = "Режим закрыт. Если отправка уже началась, предложение могло сохраниться у администратора; закрытие режима его не удаляет."
	textFeedbackClosedUncertainEN    = "Mode closed. If sending had already started, the suggestion may have reached the admin; closing the mode doesn't delete it."
	textFeedbackCanceled             = "Предложение отменено. Можно снова вести учёт."
	textFeedbackCanceledEN           = "Suggestion canceled. You can keep tracking again."
	textFeedbackClosed               = "Режим предложения завершён. Уже отправленные предложения сохраняются у администратора."
	textFeedbackClosedEN             = "Suggestion mode closed. Suggestions you already sent stay with the admin."
	textFeedbackSending              = "Отправка уже начата. Нажми «Отправить предложение» для повторной попытки или «Отмена». Содержимое этого черновика больше не меняется."
	textFeedbackSendingEN            = "Sending has already started. Tap «Send suggestion» to retry or «Cancel». This draft can no longer change."
	textFeedbackTooManyMessages      = "В черновике уже много сообщений. Отправь его или отмени и начни заново."
	textFeedbackTooManyMessagesEN    = "The draft already has many messages. Send it, or cancel and start over."
	textFeedbackTooLong              = "В предложении может быть не больше 4000 символов. Последнее сообщение не добавлено."
	textFeedbackTooLongEN            = "A suggestion can be up to 4000 characters. The last message wasn't added."
	textFeedbackUnsupported          = "Для предложения подходят текст и скриншоты JPEG/PNG до 1 МБ. Голосовые и другие файлы не распознаются."
	textFeedbackUnsupportedEN        = "Suggestions accept text and JPEG/PNG screenshots up to 1 MB. Voice messages and other files aren't supported."
	textFeedbackTooManyScreenshots   = "К предложению можно приложить до 3 скриншотов. Последний не добавлен."
	textFeedbackTooManyScreenshotsEN = "You can attach up to 3 screenshots. The last one wasn't added."
	textFeedbackScreenshotFailed     = "Не удалось загрузить скриншот. Отправь его ещё раз."
	textFeedbackScreenshotFailedEN   = "Couldn't upload the screenshot. Send it again."
	textFeedbackScreenshotRetry      = "Не удалось загрузить скриншот. Пришли JPEG/PNG до 1 МБ ещё раз."
	textFeedbackScreenshotRetryEN    = "Couldn't upload the screenshot. Send a JPEG/PNG up to 1 MB again."
	textFeedbackScreenshotInvalid    = "Нужен скриншот JPEG/PNG до 1 МБ и 16 мегапикселей. Последний файл не добавлен."
	textFeedbackScreenshotInvalidEN  = "A screenshot must be a JPEG/PNG up to 1 MB and 16 megapixels. The last file wasn't added."
	textFeedbackNoSpace              = "Сейчас недостаточно места для скриншота. Отправь предложение текстом или попробуй позже. Последнее сообщение не добавлено."
	textFeedbackNoSpaceEN            = "There's no room for the screenshot right now. Send the suggestion as text or try later. The last message wasn't added."
	textFeedbackAdded                = "Добавлено в черновик: %d символов, скриншотов %d из 3. Можно дописать текст, приложить ещё скриншот или нажать «Отправить предложение»."
	textFeedbackAddedEN              = "Added to the draft: %d characters, %d of 3 screenshots. You can add text, attach another screenshot or tap «Send suggestion»."
	textFeedbackEmpty                = "Сначала напиши предложение или приложи скриншот."
	textFeedbackEmptyEN              = "Write a suggestion or attach a screenshot first."
	textFeedbackSendFailed           = "Не удалось отправить предложение. Черновик сохранён, попробуй ещё раз."
	textFeedbackSendFailedEN         = "Couldn't send the suggestion. The draft is saved, try again."
	textFeedbackRateLimit            = "Можно отправить не больше 5 предложений в час. Черновик сохранён до окончания его 15 минут."
	textFeedbackRateLimitEN          = "You can send up to 5 suggestions an hour. The draft is kept until its 15 minutes run out."
	textFeedbackSubmitUncertain      = "Предложение могло сохраниться, но режим отправки не удалось закрыть. Нажми «Отправить предложение» ещё раз: повторная запись не создастся."
	textFeedbackSubmitUncertainEN    = "The suggestion may have been saved, but the mode couldn't be closed. Tap «Send suggestion» again: it won't be saved twice."
	textFeedbackSaved                = "Спасибо! Предложение сохранено для администратора. Можно снова вести учёт."
	textFeedbackSavedEN              = "Thanks! The suggestion is saved for the admin. You can keep tracking again."
)

const (
	buttonFeedbackSend   = "Отправить предложение"
	buttonFeedbackCancel = "Отмена"
	textFeedbackStart    = `💡 <b>Предложения и ошибки</b>

<b>Опиши идею или проблему</b>: что делаешь, чего ждёшь и что получается.
Можно приложить <b>до 3 скриншотов JPEG/PNG по 1 МБ</b>, по одному или альбомом, и дописать текст отдельными сообщениями.
<b>Не прикладывай пароли и другие секретные данные.</b>

Когда всё готово, нажми <b>«Отправить предложение»</b>.
Его увидит <b>только администратор</b> в веб-панели. Расходы и долги из этих сообщений не создаются.

Черновик хранится <b>15 минут</b>; до отправки он может потеряться при перезапуске бота.
<b>«Отмена»</b> возвращает к обычному учёту.`
	textFeedbackExpired    = "Режим предложения завершился, это сообщение не записано и не отправлено на распознавание. Открой «❔ Помощь» → «Предложить идею», чтобы начать заново, или любую кнопку меню, чтобы вернуться к учёту."
	textFeedbackBusy       = "Сейчас слишком много черновиков. Попробуй отправить предложение чуть позже."
	buttonFeedbackSendEN   = "Send suggestion"
	buttonFeedbackCancelEN = "Cancel"
	textFeedbackStartEN    = `💡 <b>Ideas and bugs</b>

<b>Describe the idea or problem</b>: what you do, what you expect and what happens.
You can attach <b>up to 3 JPEG/PNG screenshots, 1 MB each</b>, one by one or as an album, and add text in separate messages.
<b>Don't attach passwords or other secrets.</b>

When you're done, tap <b>«Send suggestion»</b>.
<b>Only the admin</b> will see it in the web panel. No expenses or debts are created from these messages.

The draft is kept for <b>15 minutes</b>; before sending it may be lost if the bot restarts.
<b>«Cancel»</b> takes you back to regular tracking.`
	textFeedbackExpiredEN = "Suggestion mode has ended; this message wasn't saved or sent for recognition. Open «❔ Help» → «Suggest an idea» to start again, or tap any menu button to go back to tracking."
	textFeedbackBusyEN    = "There are too many drafts right now. Try sending your suggestion a bit later."
)

const (
	buttonDuplicateDropEN                = "🗑 Delete my entry: %s"
	buttonOpenReceiptsEN                 = "🧾 Open receipts"
	buttonOpenReceiptsWithNumEN          = "🧾 Open receipts · unfinished: %d"
	textDuplicateDroppedEN               = "🗑 Your separate entry was deleted; the shared debt remains."
	textDuplicateKeptEN                  = "OK, both entries stay."
	textSettlementAcceptedCardEN         = "✅ The debts were combined into one."
	textSettlementAcceptedNoteEN         = "Debts combined."
	textSettlementIncreaseAcceptedCardEN = "✅ The addition to the existing debt is confirmed."
	textSettlementIncreaseAcceptedNoteEN = "Debt change confirmed."
	textSettlementProposalSentEN         = "Offer to combine the debts sent."
	textSettlementRejectedCardEN         = "✖️ The offer to combine debts was declined. The debts are unchanged."
	textSettlementRejectedNoteEN         = "Offer declined."
	textTimeLayout                       = "02.01 в 15:04"
	textTimeLayoutEN                     = "Jan 2 at 15:04"
)

const (
	buttonReceiptsEN                      = "🧾 Receipts"
	buttonReceiptCardAnswersEN            = "Answers and shares"
	buttonReceiptCardChooseEN             = "Pick mine"
	buttonReceiptCardContactsEN           = "From contacts"
	buttonReceiptCardEditEN               = "✏️ Edit receipt"
	buttonReceiptCardInviteMoreEN         = "📨 Invite the rest (%d)"
	buttonReceiptCardOpenEN               = "Open receipt"
	buttonReceiptCardRecentEN             = "Recent"
	buttonReceiptCardRemindEN             = "🔔 Send a reminder"
	buttonReceiptCardViewEN               = "View receipt"
	buttonReceiptCardViewOwnEN            = "View my receipt"
	buttonReceiptChooseContactsEN         = "Pick participants"
	buttonReceiptChooseDebtRecipientEN    = "Send to · %s"
	buttonReceiptContinueEN               = "Continue ➡️"
	buttonReceiptDebtAllEN                = "📤 Send debts to all (%d)"
	buttonReceiptEqualAcceptEN            = "Confirm my share"
	buttonReceiptEqualDeclineEN           = "✖️ Not my receipt"
	buttonReceiptExpiryReminderEN         = "Finish now"
	buttonReceiptListNewEN                = "✍️ Manual receipt"
	buttonReceiptManualEN                 = "Split it myself"
	buttonReceiptModeAmountsEN            = "Each sets an amount"
	buttonReceiptModeEqualEN              = "Split equally"
	buttonReceiptModeItemsEN              = "Each picks items"
	buttonReceiptRestoreInviteEN          = "Forward · %s"
	buttonReceiptSendEN                   = "Send to everyone"
	buttonReceiptSendPreviousEN           = "Send to members"
	buttonReceiptSendSelectedEN           = "Send to selected"
	buttonReceiptSendViaBotEN             = "Send via the bot"
	buttonReceiptShareChangedEN           = "Open receipt"
	buttonReceiptSendDebt                 = "Отправить долг: %s · %s"
	buttonReceiptSendDebtEN               = "Send debt: %s · %s"
	buttonReceiptProfile                  = "Профиль"
	buttonReceiptProfileEN                = "Profile"
	textReceiptAmountsSendHintEN          = " Each person will enter their amount."
	textReceiptCallbackOwnerEN            = "Only the payer can do this."
	textReceiptCallbackPrivateEN          = "Open the receipt in a private chat with the bot."
	textReceiptCallbackStaleEN            = "This button is outdated. Open the receipt via /receipts."
	textReceiptCardAnsweredEN             = "answered"
	textReceiptCardAutomaticEN            = "\n\nShares are saved automatically; no extra confirmation is needed."
	textReceiptCardChangedEN              = "The receipt has changed. Check the current card below."
	textReceiptCardDeliveryUnknownEN      = "delivery not confirmed"
	textReceiptCardExpiredEN              = "\n\nAnswers are closed. Open the receipt to finish or cancel the split."
	textReceiptCardGuestDebtEN            = "\nYour share is recorded as a debt right after you answer, regardless of the others."
	textReceiptCardGuestDoneEN            = " Your share of this receipt is already calculated and recorded."
	textReceiptCardMyShareEN              = "My share"
	textReceiptCardNeedsEditEN            = "\n\nNext: %s. Open «" + buttonReceiptCardEditEN + "»."
	textReceiptCardNeedsPeopleEN          = "\n\nThe receipt is ready. Next:\n1. Add people: «" + buttonReceiptCardRecentEN + "» or «" + buttonReceiptCardContactsEN + "» below.\n2. Tap «" + buttonReceiptContinueEN + "»."
	textReceiptCardNoAnswerEN             = "no answer"
	textReceiptCardNotDeliveredEN         = "invitation not delivered"
	textReceiptCardNotSentEN              = "invitation not sent"
	textReceiptCardOwnerDebtsEN           = "\n\nEach person's debt is recorded after they answer. You can set your own share via «" + buttonReceiptCardAnswersEN + "»."
	textReceiptCardPanelEN                = "Add people with the buttons."
	textReceiptCardPanelExpiredEN         = "The receipt buttons are outdated. Open the receipt from the list again."
	textReceiptCardPayerEN                = "\nPaid by: "
	textReceiptCardSetupEN                = "\n\nThe receipt is ready. Tap «" + buttonReceiptSendEN + "»."
	textReceiptCardWaitingEN              = "waiting for an answer"
	textReceiptCardYouEN                  = "You"
	textReceiptCardYouPaidEN              = "payer"
	textReceiptCommittedUnavailableEN     = "The saved shared receipt isn't available."
	textReceiptContactsExpiredEN          = "Contact selection is outdated or the receipt was already sent. Open the receipt from the list again."
	textReceiptContactsFullEN             = "The receipt already has the maximum number of people. No more can be added."
	textReceiptContactsPromptEN           = "%s\n\nPick people for the receipt. No invitations are sent yet. You can return to this receipt from its card."
	textReceiptContactsUnavailableEN      = "This participant selection is no longer available."
	textReceiptDebtAlreadyInvitedEN       = "The debt was already sent and is awaiting confirmation. If needed, give the recipient the link."
	textReceiptDebtAnsweredEN             = "The recipient has already answered this debt. Check it in the debts section."
	textReceiptDebtChangedEN              = "The debt changed after the receipt was split. Check the entry and recipient in the debts section."
	textReceiptDebtMissingEN              = "There's no separate debt from the receipt for this person."
	textReceiptDebtNotFinishedEN          = "A share counts as soon as the person answers. Check the entry in the debts section."
	textReceiptDebtProcessedEN            = "This debt has already been handled."
	textReceiptDebtRecipientChangedEN     = "The debt's recipient has changed. Check the entry in the debts section."
	textReceiptDebtsAlreadySentEN         = "\nRequests already prepared: %s."
	textReceiptDebtsForForwardingEN       = "Requests are ready to forward."
	textReceiptDebtsReadyEN               = "🧾 Receipt saved. Recipients are already chosen: send the debts to everyone at once or one by one."
	textReceiptDebtsRecordedEN            = "Debts already recorded"
	textReceiptDebtsSentEN                = "✅ Sent for confirmation:\n• %s"
	textReceiptDeletedEN                  = "Receipt deleted."
	textReceiptDraftEditorFailedEN        = "The receipt was created, but the editor couldn't open yet. Try again later."
	textReceiptDraftModesEN               = "\n\nHow should the receipt be split? Pick a method first, then people. Before sending, check the items and amounts in the editor."
	textReceiptDraftReadyEN               = "🧾 Draft ready."
	textReceiptDraftUnavailableEN         = "The receipt editor isn't available yet. Write the amounts per person as text to create separate debts."
	textReceiptEqualAcceptedEN            = "%s\nYou confirmed a share of %s."
	textReceiptEqualAcceptedAlertEN       = "Share confirmed"
	textReceiptEqualAcceptedUndeliveredEN = "\nYour answer is saved, but the payer couldn't be notified. Let them know yourself."
	textReceiptEqualDeclinedEN            = "%s\nYou declined your share of the receipt."
	textReceiptEqualDeclinedAlertEN       = "Declined"
	textReceiptEqualDeclinedUndeliveredEN = "%s\nYour refusal is saved, but the payer couldn't be notified. Let them know yourself."
	textReceiptEqualFinalDeclinedEN       = "\nNo debt was created; the payer covers the rest."
	textReceiptEqualOwnerAcceptedEN       = "%s\n%s confirmed a share of %s."
	textReceiptEqualOwnerConfirmedEN      = "confirmed"
	textReceiptEqualOwnerDeclinedEN       = "%s\n%s declined their share."
	textReceiptEqualOwnerDeclinedStatusEN = "declined"
	textReceiptEqualParticipantAcceptedEN = "\nYou confirmed your share. It's recorded as a debt to the payer."
	textReceiptEqualParticipantDeclinedEN = "\nYou declined this share."
	textReceiptEqualParticipantPendingEN  = "\nConfirm your share or decline it. No debt is recorded until you answer."
	textReceiptEqualProgressEN            = "\n\nConfirmed or declined: %d of %d. A debt is created only after the person confirms."
	textReceiptEqualSendHintEN            = " Each person will confirm or decline their share."
	textReceiptEqualUnauthorizedEN        = "Only an invited participant can answer."
	textReceiptExpiryReminderEN           = "🔔 Answers for the receipt close within a day. Open the receipt to finish the split."
	textReceiptFinalNoAnswerEN            = "\nThe payer finished the receipt without your answer. No debt was recorded."
	textReceiptForwardAmountsEN           = "Open the receipt and enter your amount, including service, tips and discounts."
	textReceiptForwardDateEN              = "🧾 Receipt · %s"
	textReceiptForwardItemsEN             = "Open the receipt and mark your items."
	textReceiptForwardLegacyLinkEN        = "Tap the button below and pick the card in a private chat. If the button doesn't open, send the person this link:\n%s"
	textReceiptForwardPayerEN             = "\nPaid by: %s"
	textReceiptForwardShareEN             = "Your share is %s. Open the receipt and confirm."
	textReceiptForwardTapHintEN           = "In the private chat, tap the card above the message field."
	textReceiptForwardTapEN               = "\n\n" + textReceiptForwardTapHintEN
	textReceiptForwardUnavailableEN       = "The request has changed. Open the receipt card again."
	textReceiptInvitationsSentEN          = "%s\nNew invitations sent: %d. Each person's debt is recorded right after they answer, without waiting for the others."
	textReceiptInviteEN                   = "%s\nYou've been invited to split a receipt.\n"
	textReceiptInviteEqualEN              = "Your share is %s"
	textReceiptInviteFailedEN             = "Couldn't deliver the invitation to «%s»."
	textReceiptInviteOpenEN               = "Open my receipt"
	textReceiptInvitePayerEN              = "Paid by: %s.\n"
	textReceiptInviteReminderEN           = "%s\n🔔 Waiting for your answer on the receipt.\n"
	textReceiptInviteRetryEN              = "Retry for this person"
	textReceiptInviteShareEN              = "Forward privately"
	textReceiptItemsSendHintEN            = " Each person will mark their items."
	textReceiptListEmptyEN                = "🧾 Receipts\nNew receipt: send a photo or tap the button below."
	textReceiptListFailedEN               = "Couldn't load receipts. Try /receipts later."
	textReceiptListOpenEN                 = "🧾 Receipts\nOpen a receipt to pick your items or see the answers. For a new one, send a photo or tap the button below."
	textReceiptListUnavailableEN          = "Shared receipts aren't available yet."
	textReceiptManualDraftEN              = "🧾 Split saved. Check the recipients and send the requests."
	textReceiptManualOpenEN               = "Open the editor to assign items or amounts to people."
	textReceiptManualPeopleEN             = "\n\nOpen «" + buttonReceiptCardEditEN + "» to assign items or amounts to people and calculate the shares."
	textReceiptManualReviewEN             = "\n\nShares are calculated. Open the editor to check and save the split."
	textReceiptManualWaitingEN            = "🧾 Requests prepared. Waiting for confirmation."
	textReceiptModeStaleEN                = "This choice is outdated. Open the receipt again."
	textReceiptModesExpiredEN             = "The split buttons are outdated. Open the receipt from the list or start again."
	textReceiptNoNewDebtsEN               = "No new debts to send."
	textReceiptNoRemindersEN              = "No delivered invitations are waiting for an answer."
	textReceiptOpenCurrentEN              = "Open the current receipt card."
	textReceiptOwnerCancelledEN           = "Collecting answers was canceled. The receipt is a draft again."
	textReceiptParticipantAddedEN         = "Person added; the invitation isn't sent yet."
	textReceiptParticipantExistsEN        = "This person is already in the receipt."
	textReceiptParticipantUnavailableEN   = "This person isn't available."
	textReceiptParticipantsAddedEN        = "People added. Invitations aren't sent yet."
	textReceiptPendingOnStartEN           = "🧾 These receipts are waiting for your answer"
	textReceiptPersonalListEN             = "Couldn't deliver the invitations. Forward them to people privately.\n\n"
	textReceiptPickExpiredEN              = "Participant selection is outdated. Open the receipt card again."
	textReceiptRecentChooseEN             = "%s\n\nWho should join the receipt? «Recent» shows people you've had debts with. No invitations are sent yet."
	textReceiptRecentEmptyEN              = "No recent people. Pick someone from contacts."
	textReceiptRecentHintEN               = "\n\nTap a name below to add them. «Back» returns to the choice."
	textReceiptRecentLoadFailedEN         = "Couldn't load recent people."
	textReceiptRecentPromptEN             = "%s\n\nWho should join the receipt? Invitations go out only after you check and send them."
	textReceiptRecentUnavailableEN        = "Pick people from contacts."
	textReceiptRemindChooseEN             = "%s\n\nWho should get a reminder? Only people who haven't answered are listed."
	textReceiptRemindedEN                 = "🔔 Reminder sent: %s. Once they answer, their debt is recorded automatically."
	textReceiptSavedDebtsEN               = "🧾 Receipt saved, debts recorded:\n• "
	textReceiptSavedNoDebtsEN             = "Receipt saved. No debts to send."
	textReceiptSendOnCardEN               = "Open the receipt and tap «" + buttonReceiptSendEN + "» on its card."
	textReceiptShareChangedEN             = "Your share of the receipt changed after a new answer. It was %s, now %s."
	textReceiptSharePendingEN             = "Shares count as soon as people answer. Check the entries in the debts section."
	textReceiptTitleEN                    = "🧾 Receipt · %s · %s"
	textReceiptTrackOwnExpensesEN         = "\n\nWant to track your own expenses? Write «coffee 350» here."
	textReceiptButtonStale                = "Кнопка устарела. Открой /receipts."
	textReceiptButtonStaleEN              = "This button is outdated. Open /receipts."
	textReceiptButtonOld                  = "Кнопка устарела."
	textReceiptButtonOldEN                = "This button is outdated."
	textReceiptChoiceStale                = "Выбор устарел."
	textReceiptChoiceStaleEN              = "This choice is outdated."
	textReceiptPickFromContacts           = "Выбери человека из контактов."
	textReceiptPickFromContactsEN         = "Pick a person from contacts."
	textReceiptPartnerGone                = "Этого человека больше нет среди недавних. Выбери его из контактов."
	textReceiptPartnerGoneEN              = "This person is no longer among recent ones. Pick them from contacts."
	textReceiptCollectingDone             = "Сбор ответов уже завершён."
	textReceiptCollectingDoneEN           = "Collecting answers is already finished."
	textReceiptResendFailed               = "Не удалось доставить — ниже ссылка, чтобы передать её вручную."
	textReceiptResendFailedEN             = "Couldn't deliver it; below is a link to pass on manually."
	textReceiptReminderSent               = "🔔 Напоминание отправлено: "
	textReceiptReminderSentEN             = "🔔 Reminder sent: "
	textReceiptDateLayout                 = "02.01.2006"
	textReceiptDateLayoutEN               = "Jan 2, 2006"
)

const (
	textPhotoBuyEN                    = "Purchase"
	textPhotoSellEN                   = "Sale"
	textPhotoTradePreviewEN           = "order preview"
	textPhotoTradePendingEN           = "order in progress"
	textPhotoTradeFilledEN            = "deal executed"
	textPhotoTradeClosedEN            = "order canceled or rejected"
	textPhotoTradeUnknownEN           = "deal status unknown"
	textPhotoTradePaidEN              = "Debit"
	textPhotoTradeReceivedEN          = "Received"
	textPhotoTradeSoldEN              = "Sold"
	textPhotoTradeSaleReceivedEN      = "Received"
	textPhotoTradeDateEN              = "Deal date"
	textPhotoTradeDateUnreadableEN    = "Couldn't read the deal date from the screenshot. Enter it manually or send the image again."
	textPhotoTradeUnitPriceEN         = "Unit price"
	textPhotoTradeFeeEN               = "Fee"
	textPhotoTradeCheckEN             = "If the deal went through, send the execution screenshot or write how much was debited and received."
	textPhotoTradeRecordEN            = "To record the deal, write it as text with actual amounts and date."
	buttonPhotoTradeSaveEN            = "Save"
	textPhotoTradeConfirmEN           = "If the deal went through with these amounts, tap «Save». If the amounts changed — write the actual ones."
	textPhotoTradePickAccountEN       = "If the deal went through with these amounts, choose the account to debit. If the amounts changed — write the actual ones."
	textPhotoTradePickAccountFilledEN = "Choose the account to debit to add the purchase to the portfolio."
	textPhotoTradePickSaleAccountEN   = "Choose the account to credit to record the sale."
	textPhotoTradePickAccountTextEN   = "Several accounts fit. Write «Save from» and the account name."
	textPhotoSalePickAccountTextEN    = "Several accounts fit. Write «Save to» and the account name."
	textPhotoTradeConfirmFilledEN     = "Tap «Save» to add the purchase to the portfolio."
	textPhotoTradeConfirmSaleFilledEN = "Tap «Save» to add the sale to the portfolio."
	textPhotoTradeSavedEN             = "✅ Saved purchase: %s %s for %s (account «%s»)."
	textPhotoTradeSavedNoAccountEN    = "✅ Saved purchase: %s %s for %s."
	textPhotoSaleSavedEN              = "✅ Saved sale: %s %s, received %s (account «%s»)."
	textPhotoSaleSavedNoAccountEN     = "✅ Saved sale: %s %s, received %s."
	textPhotoTradeCanceledEN          = "Purchase canceled, nothing recorded."
	textPhotoSaleCanceledEN           = "Sale canceled, nothing recorded."
	textPhotoTradeExpiredEN           = "The confirmation for this screenshot is outdated or already processed. Send the photo again."
	textPhotoTradeDuplicateEN         = "A similar purchase was already recorded today. If you need another one like this, write it as text and confirm the repeat."
	textPhotoSaleDuplicateEN          = "A similar sale was already recorded. If you need another one like this, write it as text and confirm the repeat."
	textPhotoBalancesEN               = "Balances on the photo"
	textPhotoTradeJournalEN           = "Exchange journal"
	textPhotoTradeContractEN          = "Contract"
	textPhotoTradeDirectionEN         = "Direction by contract"
	textPhotoTradeCashFlowEN          = "Funds movement"
	textPhotoTradePositionEN          = "Position"
	textPhotoTradeExecutionEN         = "Execution price"
	textPhotoTradeJournalCheckEN      = "The journal doesn't confirm crediting. If it's a purchase, write how many %s were credited, what was paid for them and when, or send the execution history.\n\nIf you bought today and know the actual amount in USD or RUB, I can record an approximate quantity at the current rate. To do that, write the amount and ask to estimate the quantity."
	textPhotoCoinsEN                  = "coins"
)

const (
	buttonPhotoExpenseEN          = "💸 Expense"
	buttonPhotoIncomeEN           = "💰 Income"
	buttonPhotoStatementEN        = "🏦 Bank history entries"
	buttonPhotoSplitEN            = "🧾 Split receipt"
	buttonPhotoCancelEN           = "✖️ Cancel"
	buttonPhotoInspectEN          = "🔍 Read photo"
	buttonPhotoDebtEN             = "🤝 Record debt"
	buttonPhotoInvestmentsEN      = "📈 Crypto & stocks"
	textPhotoChooseEN             = "What should I do with the photo?"
	textPhotoChoiceExpiredEN      = "The photo buttons are outdated. Send the photo again."
	textPhotoChoiceCanceledEN     = "Choice canceled. Nothing was recorded."
	textPhotoDebtDetailsEN        = "Write who owes whom and how much. For example: «Sam owes me 5 dollars» or «I owe Bob 10 dollars». To leave, tap «Cancel»."
	textPhotoTooLargeEN           = "The file is over 2 MB. Send the image as a photo or make the file smaller."
	textPhotoTooManyEN            = "Too many photos are being processed. Try again a bit later."
	textPhotoAuthorOnlyEN         = "Only the photo's author can do this, in their private chat."
	textPhotoFinishFeedbackEN     = "First leave suggestion mode with a menu button."
	textPhotoUnavailableEN        = "Photo recognition isn't available right now. To split a receipt, open the manual editor with /split; for other entries, write the details as text."
	textPhotoDownloadFailedEN     = "Couldn't download the photo. Send it again."
	textPhotoNotSavedEN           = "Nothing was recorded."
	textPhotoReplyToImageEN       = "Reply to the photo you mean in Telegram or send it again. With «first» or «second» I may pick the wrong one. Nothing was recorded."
	textReceiptDraftFailedEN      = "Couldn't open the receipt draft. Nothing was recorded; try /split later."
	textReceiptDraftManualEN      = "🧾 The receipt wasn't read completely. You can fill in the missing data in the editor."
	textReceiptDraftReadingEN     = "🧾 Reading the receipt… This usually takes 10–30 seconds."
	textReceiptForwardAccessEN    = "This invitation is no longer available or is meant for someone else."
	textReceiptModePromptEN       = "🧾 <b>How should the receipt be split?</b>\nChoose how to count the shares. In a shared receipt, check the amounts first, then add people."
	textReceiptPhotoOpenInPanelEN = "This receipt is already open in the panel. Tap «Split receipt» to get back to it."
	textReceiptNotFound           = "Чек не найден или недоступен."
	textReceiptNotFoundEN         = "The receipt wasn't found or isn't available."
	textReceiptNotYours           = "Чек не найден, истёк или принадлежит другому пользователю."
	textReceiptNotYoursEN         = "The receipt wasn't found, has expired or belongs to another user."
	textReceiptUnconfirmed        = "Чек ещё не подтверждён. Заверши его в редакторе."
	textReceiptUnconfirmedEN      = "The receipt isn't confirmed yet. Finish it in the editor."
	textReceiptCheckShares        = "Чек ещё не подтверждён. Проверь доли в редакторе."
	textReceiptCheckSharesEN      = "The receipt isn't confirmed yet. Check the shares in the editor."
	textReceiptSeparateDebts      = "Чек сохранён. Подготовлены отдельные долги:\n%s\nВыбери получателя для каждой суммы. Старые долги не объединяются."
	textReceiptSeparateDebtsEN    = "Receipt saved. Separate debts are prepared:\n%s\nPick a recipient for each amount. Older debts aren't merged."
)

const (
	textBankDraftReady        = "Распознал операции. Проверьте черновик и нажмите «Сохранить». Пока ничего не записано."
	textBankDraftReadyEN      = "Review the recognized operations, then tap Save. Nothing has been recorded yet."
	textBankDraftEmpty        = "Не нашёл операций для проверки. Ничего не записано."
	textBankDraftEmptyEN      = "No operations to review. Nothing has been recorded."
	textBankDraftUnreadable   = "Фото прочитано, но разобрать операции не удалось. Ничего не записано. Попробуйте один скриншот с датами и суммами."
	textBankDraftUnreadableEN = "The photo was read, but the transactions could not be parsed. Nothing was recorded. Try one screenshot showing dates and amounts."
	textBankDraftPrivate      = "Для проверки операций откройте личный чат с ботом. Ничего не записано."
	textBankDraftPrivateEN    = "Open your private chat with the bot to review the operations. Nothing has been recorded."
	buttonBankDraftReview     = "Проверить операции"
	buttonBankDraftReviewEN   = "Review operations"
)

const textCoinMarketCapAttribution = `<a href="https://coinmarketcap.com/">Data provided by CoinMarketCap.com</a>`
