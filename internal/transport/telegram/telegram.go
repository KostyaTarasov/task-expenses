package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/app/gift"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/app/profile"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/app/subscription"
	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const statementProcessingTimeout = 5 * time.Minute

func formatWait(d time.Duration) string {
	if d < time.Minute {
		s := max(int(d.Round(time.Second).Seconds()), 1)
		return fmt.Sprintf("%d с", s)
	}
	return fmt.Sprintf("%d мин", int((d+time.Minute-1)/time.Minute))
}

type Handler struct {
	agent   *assistant.Agent
	media   *assistant.Media
	queue   *aiQueue
	service *budget.Service
	logger  *slog.Logger
	timeout time.Duration
	auth    *auth.Service
	panel   string

	investments       *invest.Service
	debts             *debt.Service
	credits           *credit.Service
	botUsername       string
	feedback          *feedback.Service
	feedbackDrafts    *feedbackState
	feedbackDownloads chan struct{}
	receipts          *receipt.Service
	photoChoices      *photoChoiceStore
	widgets           *widget.Service
	usage             AIUsageRecorder
	profile           *profile.Service
	subscriptions     *subscription.Service
	gifts             *gift.Service

	giftInvitesMu sync.Mutex
	giftInvites   map[int64]pendingGiftInvite
	giftInviteSeq atomic.Int32

	giftPromptsMu sync.Mutex
	giftPrompts   map[int64]pendingGiftPrompt

	invitesMu    sync.Mutex
	invites      map[int64]pendingInvite
	inviteLocks  map[int64]*inviteMutex
	invitesSwept time.Time

	receiptPicksMu sync.Mutex
	receiptPicks   map[int64]pendingReceiptPick

	debtStepsMu sync.Mutex
	debtSteps   map[int64]pendingDebtStep

	undoMu sync.Mutex
	undo   map[int64]map[int]undoEntry

	quickRepeatMu sync.Mutex
	quickRepeats  map[int64]quickRepeat

	helpBackMu sync.Mutex
	helpBack   map[int64]bool

	balanceMu      sync.Mutex
	balanceChoices map[string]*pendingBalanceChoice

	currencyMu      sync.Mutex
	currencyChoices map[string]*pendingCurrencyChoice

	startingBalancesMu sync.Mutex
	startingBalances   map[int64]*startingBalancesDraft

	investPhotoMu     sync.Mutex
	investPhotos      map[string]*pendingInvestPhoto
	investPhotoLatest map[int64]string
}

func New(a *assistant.Agent, s *budget.Service, logger *slog.Logger) *Handler {
	return &Handler{agent: a, service: s, logger: logger, timeout: 90 * time.Second, photoChoices: newPhotoChoiceStore()}
}

// WithAIQueue пускает к ИИ не больше slots сообщений сразу, ещё waiting ждут своей очереди, а остальным бот
// сразу отвечает, что ИИ занят. Без очереди каждое сообщение держит обработчик Telegram, пока ИИ не ответит,
// и при наплыве сообщений кнопки ждут вместе с ними.
func (h *Handler) WithAIQueue(slots, waiting int) *Handler {
	h.queue = newAIQueue(slots, waiting)
	return h
}

func (h *Handler) WithPanel(auth *auth.Service, panelURL string) *Handler {
	h.auth, h.panel = auth, panelURL
	return h
}

func (h *Handler) panelApp() string {
	if !strings.HasPrefix(h.panel, "https://") {
		return ""
	}
	return h.panel + "/app"
}

func (h *Handler) setMainMenuButton(ctx context.Context, b *bot.Bot, chatID int64) {
	h.setMenuButton(ctx, b, chatID, PanelButton, h.panelApp())
}

func (h *Handler) setReceiptMenuButton(ctx context.Context, b *bot.Bot, chatID int64, receiptID string) {
	h.setMenuButton(ctx, b, chatID, langText(buttonReceiptCardEdit, buttonReceiptCardEditEN, h.language(ctx, chatID)), h.receiptApp(receiptID))
}

func (h *Handler) setMenuButton(ctx context.Context, b *bot.Bot, chatID int64, text, app string) {
	if app == "" {
		return
	}
	button := models.MenuButtonWebApp{Type: models.MenuButtonTypeWebApp, Text: text, WebApp: models.WebAppInfo{URL: app}}
	if _, err := b.SetChatMenuButton(ctx, &bot.SetChatMenuButtonParams{ChatID: chatID, MenuButton: button}); err != nil {
		h.logger.Warn("не удалось поставить кнопку меню в чате", "error", err, "chat_id", chatID)
	}
}

func (h *Handler) sendPanel(ctx context.Context, b *bot.Bot, chatID int64, text, app string) {
	h.sendNamedPanel(ctx, b, chatID, text, app, textPanelButton)
}

func (h *Handler) sendNamedPanel(ctx context.Context, b *bot.Bot, chatID int64, text, app, label string) {
	if app == "" {
		h.send(ctx, b, chatID, textPanelNotConfigured)
		return
	}
	button := models.InlineKeyboardButton{Text: label, WebApp: &models.WebAppInfo{URL: app}}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{button}}},
	}); err != nil {
		h.logger.Warn("не удалось отправить кнопку веб-панели", "error", withoutURL(err))
		h.send(ctx, b, chatID, textPanelOpenFailed)
	}
}

// language — язык пользователя, по умолчанию русский.
func (h *Handler) language(ctx context.Context, userID int64) string {
	if h.service == nil {
		return domain.DefaultLanguage()
	}
	lang, err := h.service.Language(ctx, userID)
	if err != nil {
		h.logger.Warn("не удалось прочитать язык пользователя", "user_id", userID, "error", err)
		return domain.DefaultLanguage()
	}
	return lang
}

// startLanguage распознаёт глубокую ссылку /start en|ru и возвращает код языка.
func startLanguage(text string) (string, bool) {
	fields := strings.Fields(text)
	if len(fields) != 2 {
		return "", false
	}
	code := strings.ToLower(strings.SplitN(fields[1], "@", 2)[0])
	if code == domain.LanguageEnglish || code == domain.LanguageRussian {
		return code, true
	}
	return "", false
}

func (h *Handler) setLanguage(ctx context.Context, userID int64, lang string) {
	if h.service == nil {
		return
	}
	if _, err := h.service.SetLanguage(ctx, userID, lang); err != nil {
		h.logger.Warn("не удалось сохранить язык пользователя", "user_id", userID, "error", err)
	}
}

func (h *Handler) Handle(ctx context.Context, b *bot.Bot, update *models.Update) {
	started := time.Now()
	var menuUserID int64
	if update.Message != nil && update.Message.From != nil {
		menuUserID = update.Message.From.ID
	} else if update.CallbackQuery != nil {
		menuUserID = update.CallbackQuery.From.ID
	}
	if menuUserID > 0 {
		ctx = assistant.WithLanguage(ctx, h.language(ctx, menuUserID))
		defer func(userID int64) {
			if pick, ok := h.pendingReceiptPick(userID); !ok || !pick.card {
				h.setMainMenuButton(ctx, b, userID)
			}
		}(menuUserID)
	}
	if wq := widgetQueryFromContext(ctx); wq != nil {
		h.handleWidgetQuery(ctx, b, wq)
		return
	}
	if update.InlineQuery != nil {
		h.handleInlineQuery(ctx, b, update.InlineQuery)
		return
	}
	if update.MessageReaction != nil {
		h.handleReaction(ctx, b, update.MessageReaction)
		return
	}
	if q := update.CallbackQuery; q != nil {
		if h.handleProfileDeletionCallback(ctx, b, q) {
			return
		}
		if h.subscriptionReminderCallback(ctx, b, q) || h.giftCallback(ctx, b, q) {
			return
		}
		if h.handleStartingBalancesCallback(ctx, b, q) || h.handleBalanceChoice(ctx, b, q) || h.handleCurrencyChoice(ctx, b, q) || h.handleInvestmentPhotoCallback(ctx, b, q) {
			return
		}
		if h.handleUndoCallback(ctx, b, q) || h.handleExpenseCategoryCallback(ctx, b, q) {
			return
		}
		if h.handleLanguageCallback(ctx, b, q) {
			return
		}
		if h.handleHelpCallback(ctx, b, q) {
			return
		}
		h.rememberHelpTopic(q.From.ID, false)
		if h.handleAdminFeedbackCallback(ctx, b, q) {
			return
		}
		if h.handleWidgetCallback(ctx, b, q) || h.handleMonthlyHighlightsCallback(ctx, b, q) {
			return
		}
		if h.handleDigestCallback(ctx, b, q) {
			return
		}
		if h.handleDashboardCallback(ctx, b, q) {
			return
		}
		h.clearPendingForCallback(q.From.ID)
		if h.handlePhotoCallback(ctx, b, q) {
			return
		}
		if h.handleReceiptCollaborationCallback(ctx, b, q) {
			return
		}
		if h.handleReceiptListCallback(ctx, b, q) || h.handleNewReceiptCallback(ctx, b, q) || h.handleSentListCallback(ctx, b, q) || h.handlePaymentCallback(ctx, b, q) || h.handleDepositCallback(ctx, b, q) {
			return
		}
		h.handleCallback(ctx, b, q)
		h.logger.Info("нажатие кнопки обработано", "user_id", q.From.ID, "data", q.Data, "ms", time.Since(started).Milliseconds())
		return
	}
	if update.Message == nil || update.Message.From == nil {
		return
	}
	m := update.Message
	if m.Chat.Type != models.ChatTypePrivate {
		return
	}
	if h.handleProfileDeletion(ctx, b, m) {
		return
	}
	if h.subscriptionReminderCommand(ctx, b, m) {
		return
	}
	if h.handleMonthlyHighlights(ctx, b, m) {
		return
	}
	firstStart := h.recordProductStart(ctx, m)
	if m.Location != nil {
		return
	}
	if h.giftMessage(ctx, b, m) {
		return
	}
	if h.widgets != nil && m.Chat.ID == m.From.ID {
		if disabled, err := h.widgets.OnUserMessage(ctx, m.From.ID, m.ID); err != nil {
			h.logger.Warn("не удалось проверить показ виджета", "user_id", m.From.ID, "error", err)
		} else if disabled {
			h.syncDashboard(ctx, b, m.Chat.ID, m.From.ID, false)
			h.recordWidgetEvent(ctx, domain.WidgetEventAutoFallback)
		}
	}
	if h.handleHelpAction(ctx, b, m) {
		return
	}
	if page, ok := helpPageFor(m.Text); m.Text != "" && ok {
		h.clearPending(m.From.ID)
		h.sendHelp(ctx, b, m.Chat.ID, page)
		h.logger.Info("помощь обработана", "user_id", m.From.ID, "page", page, "ms", time.Since(started).Milliseconds(),
			"telegram_delay_s", int64(started.Sub(time.Unix(int64(m.Date), 0)).Seconds()))
		return
	}
	h.rememberHelpTopic(m.From.ID, false)
	if h.handleFeedback(ctx, b, m) {
		h.clearPending(m.From.ID)
		return
	}
	if h.receiptListCommand(ctx, b, m) {
		return
	}
	if h.inputCurrencyCommand(ctx, b, m) {
		return
	}
	if m.UsersShared != nil {
		requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
		defer cancel()
		if h.giftContactsShared(requestCtx, b, m) {
			return
		}
		h.clearPending(m.From.ID)
		if h.receiptContactsShared(requestCtx, b, m) {
			return
		}
		h.inviteShared(requestCtx, b, m)
		return
	}
	if m.ForwardOrigin != nil && h.receipts != nil && m.Chat.Type == models.ChatTypePrivate {
		if pick, ok := h.pendingReceiptPick(m.From.ID); ok && pick.card {
			requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
			defer cancel()
			if h.receiptPickStep(requestCtx, b, m) {
				return
			}
		}
	}
	if h.handlePhotoMessage(ctx, b, m, started) {
		return
	}
	if token, ok := inviteToken(m.Text); ok {
		h.clearPending(m.From.ID)
		requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
		defer cancel()
		h.claimInvite(requestCtx, b, m, token)
		return
	}
	file, hasFile := h.attachmentOf(m)
	if strings.TrimSpace(m.Text) == "" && !hasFile {
		h.clearPending(m.From.ID)
		h.send(ctx, b, m.Chat.ID, h.unsupportedText(m))
		return
	}
	if hasFile && file.duration > maxRecording {
		h.clearInvestPhotoText(m.From.ID)
		h.send(ctx, b, m.Chat.ID, textRecordingTooLong)
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	if err := h.service.UpsertUser(requestCtx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.logger.Error("не удалось сохранить данные пользователя Telegram", "error", err)
		h.send(ctx, b, m.Chat.ID, langText(textUnavailable, textUnavailableEN, h.language(ctx, m.From.ID)))
		return
	}
	if hasFile {
		h.clearInvestPhotoText(m.From.ID)
		h.askAgent(ctx, b, m, &file, started)
		return
	}
	if draft := h.startingBalancesInput(m.From.ID, 0); draft != nil && (strings.EqualFold(strings.TrimSpace(m.Text), buttonStartingBalancesCancel) || strings.EqualFold(strings.TrimSpace(m.Text), buttonStartingBalancesCancelEN)) {
		h.send(requestCtx, b, m.Chat.ID, langText(textStartingBalancesCanceled, textStartingBalancesCanceledEN, h.language(requestCtx, m.From.ID)))
		return
	}
	if h.receipts != nil && h.receiptPickStep(requestCtx, b, m) {
		return
	}
	if h.receiptModesInput(requestCtx, b, m) {
		return
	}
	if h.photoIntentInput(requestCtx, b, m) {
		return
	}
	if h.debts != nil && h.inviteStep(requestCtx, b, m) {
		return
	}
	if action := actionFor(m.Text); action != actionNone {
		step := h.clearPending(m.From.ID)
		h.forgetInvite(m.From.ID)
		lang, langPayload := startLanguage(m.Text)
		if langPayload {
			h.setLanguage(requestCtx, m.From.ID, lang)
		}
		if action == actionStart && firstStart && !langPayload {
			h.sendLanguagePicker(requestCtx, b, m.Chat.ID)
			return
		}
		if !h.debtMenu(requestCtx, b, m, action, step) {
			h.runMenu(requestCtx, b, m.Chat.ID, m.From.ID, action)
			if action == actionStart {
				fields := strings.Fields(m.Text)
				if len(fields) == 1 && strings.EqualFold(strings.SplitN(fields[0], "@", 2)[0], "/start") {
					h.showPendingReceiptsOnStart(requestCtx, b, m.Chat.ID, m.From.ID)
				}
			}
		}
		if action == actionStart && firstStart && langPayload {
			h.offerCurrencyMenu(requestCtx, b, m.Chat.ID, m.From.ID)
		}
		return
	}
	if h.debts != nil && h.paymentInput(requestCtx, b, m) {
		return
	}
	if h.debts != nil && h.repayByButton(requestCtx, b, m) {
		return
	}
	if h.handleInvestmentPhotoText(requestCtx, b, m) {
		return
	}
	h.askAgent(ctx, b, m, nil, started)
}

func (h *Handler) clearPending(userID int64) debtStep {
	return h.clearPendingState(userID, true)
}

func (h *Handler) clearPendingKeepPhoto(userID int64) debtStep {
	h.startingBalancesInput(userID, 0)
	pending := h.takeDebtPending(userID)
	if s := h.photoChoices; s != nil {
		s.mu.Lock()
		delete(s.awaiting, userID)
		s.mu.Unlock()
	}
	h.clearInvestPhotoText(userID)
	h.forgetReceiptPick(userID)
	h.forgetGiftInvite(userID)
	h.forgetGiftPrompt(userID)
	if h.agent != nil {
		h.agent.ClearPending(userID)
	}
	return pending.step
}

func (h *Handler) clearPendingForCallback(userID int64) {
	h.clearPendingState(userID, false)
}

func (h *Handler) clearPendingState(userID int64, withReceiptPick bool) debtStep {
	h.startingBalancesInput(userID, 0)
	pending := h.takeDebtPending(userID)
	if s := h.photoChoices; s != nil {
		s.mu.Lock()
		choice := s.choices[pending.photoToken]
		if choice == nil {
			choice = s.awaiting[userID]
		}
		s.mu.Unlock()
		if choice != nil {
			h.discardPhotoChoice(choice)
		}
	}
	h.clearInvestPhotoText(userID)
	if withReceiptPick {
		h.forgetReceiptPick(userID)
	}
	h.forgetGiftInvite(userID)
	h.forgetGiftPrompt(userID)
	if h.agent != nil {
		h.agent.ClearPending(userID)
	}
	return pending.step
}

func (h *Handler) askAgent(ctx context.Context, b *bot.Bot, m *models.Message, file *attachment, started time.Time) (result string) {
	caller := ctx
	statement := assistant.IsStatement(ctx)
	turnTimeout := h.timeout
	if statement {
		turnTimeout = statementProcessingTimeout
	}
	replyCtx, stopReply := context.WithTimeout(context.WithoutCancel(ctx), 2*turnTimeout)
	defer stopReply()
	ctx = replyCtx
	var draft *startingBalancesDraft
	if file != nil && file.voice && m.Chat.ID == m.From.ID {
		draft = h.startingBalancesInput(m.From.ID, m.ID)
	}
	h.acknowledgeAI(ctx, b, m)
	var waited, reading, thinking time.Duration
	var failure error
	defer func() {
		h.logger.Info("сообщение к ИИ обработано", "user_id", m.From.ID, "ms", time.Since(started).Milliseconds(),
			"telegram_delay_s", int64(started.Sub(time.Unix(int64(m.Date), 0)).Seconds()), "queue_ms", waited.Milliseconds(),
			"media_ms", reading.Milliseconds(), "agent_ms", thinking.Milliseconds(), "error", errText(failure))
	}()
	release := func() {}
	if h.queue != nil {
		waitCtx, cancel := context.WithTimeout(caller, turnTimeout)
		waitStarted := time.Now()
		queueEnter := h.queue.enter
		if statement {
			queueEnter = h.queue.enterStatement
		}
		enterRelease, err := queueEnter(waitCtx, m.From.ID, func() {
			h.logger.Info("сообщение ждёт очереди к ИИ", "user_id", m.From.ID)
			message := textAIQueued
			if statement {
				message = textStatementQueued
			}
			h.send(ctx, b, m.Chat.ID, message)
		})
		cancel()
		waited = time.Since(waitStarted)
		if err != nil {
			failure = err
			h.logger.Warn("сообщение не попало к ИИ из-за очереди", "user_id", m.From.ID, "error", err)
			h.rejectAIQueue(ctx, b, m, err)
			result = "failed"
			return
		}
		release = enterRelease
	}
	requestCtx, cancel := context.WithTimeout(caller, turnTimeout)
	defer cancel()
	requestCtx, usage := llm.WithUsage(requestCtx)
	usageKind := domain.AIUsageText
	if file != nil && file.voice {
		usageKind = domain.AIUsageVoice
	} else if file != nil {
		usageKind = domain.AIUsagePhoto
	}
	usageOK := false
	defer func() {
		h.recordAIUsage(ctx, m.From.ID, usageKind, usage, usageOK)
	}()
	text, quote := m.Text, ""
	if file != nil {
		readStarted := time.Now()
		var err error
		text, quote, err = h.read(requestCtx, b, m, *file)
		reading = time.Since(readStarted)
		if err != nil || text == "" {
			release()
			failure = err
			h.logger.Warn("не удалось перевести голосовое или фото в текст", "error", err, "user_id", m.From.ID, "voice", file.voice)
			switch {
			case err != nil:
				h.sendFailure(ctx, b, m, err)
			case file.voice:
				h.send(ctx, b, m.Chat.ID, textNotHeard)
			default:
				h.send(ctx, b, m.Chat.ID, langText(textPhotoUnreadable, textPhotoUnreadableEN, h.language(ctx, m.From.ID)))
			}
			result = "failed"
			return
		}
		if photo, ok := assistant.TradeJournalFromPhoto(text); !file.voice && ok {
			release()
			read := investmentPhotoText(photo, false, false, h.language(ctx, m.From.ID))
			usageOK = read != ""
			if !usageOK {
				read = langText(textPhotoUnreadable, textPhotoUnreadableEN, h.language(ctx, m.From.ID))
			}
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoNotSaved, textPhotoNotSavedEN, h.language(ctx, m.From.ID))+"\n"+read)
			return
		}
	}
	if draft != nil {
		agentStarted := time.Now()
		err := h.previewStartingBalances(requestCtx, b, m, draft, text)
		thinking = time.Since(agentStarted)
		release()
		usageOK = err == nil
		if err != nil {
			h.send(ctx, b, m.Chat.ID, startingBalancesError(err, h.language(ctx, m.From.ID)))
		}
		return
	}
	if file == nil || file.voice {
		text = debtStepPrefixes[h.takeDebtStep(m.From.ID)] + text
	}
	invite, terms := h.pendingDebtTerms(requestCtx, m.From.ID)
	agentCtx, created := assistant.WithCreatedEntries(requestCtx)
	agentCtx, balanceChoice := assistant.WithBalanceChoice(agentCtx)
	agentCtx, currencyChoice := assistant.WithCurrencyChoice(agentCtx)
	agentStarted := time.Now()
	if statement {
		answer, token, err := h.prepareBankReview(agentCtx, b, m, text)
		thinking = time.Since(agentStarted)
		release()
		if err != nil {
			failure = err
			if errors.Is(err, assistant.ErrStatementResponse) {
				notice := langText(textBankDraftUnreadable, textBankDraftUnreadableEN, h.language(ctx, m.From.ID))
				if run := photoRunResultFrom(ctx); run != nil {
					run.text = notice
				}
				h.sendWithMenu(ctx, b, m.Chat.ID, notice)
			} else {
				h.sendFailure(ctx, b, m, err)
			}
			return "failed"
		}
		usageOK = true
		if run := photoRunResultFrom(ctx); run != nil {
			run.text = answer
			if token != "" {
				run.editToken = "review:" + token
			}
		}
		h.sendBankReview(ctx, b, m, answer, token)
		if token == "" {
			return "failed"
		}
		return "ready"
	}
	answer, createdDebts, err := h.agent.HandleWithEffects(agentCtx, m.From.ID, text)
	thinking = time.Since(agentStarted)
	release()
	if err != nil {
		failure = err
		h.logger.Error("не удалось обработать запрос пользователя", "error", err, "user_id", m.From.ID)
		h.sendFailure(ctx, b, m, err)
		result = "failed"
		return
	}
	usageOK = true
	if balanceChoice.Name != "" {
		expenses, incomes := created.IDs()
		if len(expenses)+len(incomes)+len(createdDebts) > 0 || strings.HasPrefix(answer, "Готово.") {
			h.sendEntryReply(ctx, b, m.Chat.ID, answer, expenses, incomes)
			if len(expenses)+len(incomes) > 0 {
				h.syncDashboard(ctx, b, m.Chat.ID, m.From.ID, true)
			}
			h.offerInvites(ctx, b, m.Chat.ID, m.From.ID, createdDebts)
		}
		h.offerBalanceChoice(ctx, b, m.Chat.ID, m.From.ID, *balanceChoice)
		result = statementOutcome(answer)
		return
	}
	if len(currencyChoice.Calls) > 0 {
		expenses, incomes := created.IDs()
		if len(expenses)+len(incomes)+len(createdDebts) > 0 || strings.HasPrefix(answer, "Готово.") {
			h.sendEntryReply(ctx, b, m.Chat.ID, answer, expenses, incomes)
			if len(expenses)+len(incomes) > 0 {
				h.syncDashboard(ctx, b, m.Chat.ID, m.From.ID, true)
			}
			h.offerInvites(ctx, b, m.Chat.ID, m.From.ID, createdDebts)
		}
		h.offerCurrencyChoice(ctx, b, m.Chat.ID, m.From.ID, *currencyChoice)
		result = statementOutcome(answer)
		return
	}
	reply := quote + answer
	switch {
	case file != nil && file.voice:
		reply += "\n\n" + textVoiceNotice
	case file != nil:
		reply += "\n\n" + textPhotoNotice
	}
	expenses, incomes := created.IDs()
	h.sendEntryReply(ctx, b, m.Chat.ID, reply, expenses, incomes)
	if len(expenses)+len(incomes) > 0 {
		h.syncDashboard(ctx, b, m.Chat.ID, m.From.ID, true)
	}
	if len(createdDebts) == 0 {
		h.reofferChangedInvite(ctx, b, m.Chat.ID, m.From.ID, invite, terms)
	}
	h.offerInvites(ctx, b, m.Chat.ID, m.From.ID, createdDebts)
	result = statementOutcome(answer)
	return
}

func (h *Handler) reactToMessage(ctx context.Context, b *bot.Bot, m *models.Message, emoji string) bool {
	if m.ID <= 0 {
		return false
	}
	reactionCtx, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
	defer cancel()
	applied, err := b.SetMessageReaction(reactionCtx, &bot.SetMessageReactionParams{
		ChatID: m.Chat.ID, MessageID: m.ID,
		Reaction: []models.ReactionType{{Type: models.ReactionTypeTypeEmoji, ReactionTypeEmoji: &models.ReactionTypeEmoji{Type: models.ReactionTypeTypeEmoji, Emoji: emoji}}},
	})
	if err != nil {
		h.logger.Debug("не удалось поставить реакцию", "error", err)
	}
	return err == nil && applied
}

func (h *Handler) rejectAIQueue(ctx context.Context, b *bot.Bot, m *models.Message, err error) {
	if errors.Is(err, errAIQueueFull) || errors.Is(err, errAIUserBusy) {
		h.reactToMessage(ctx, b, m, "✍️")
	}
	h.send(ctx, b, m.Chat.ID, aiQueueText(err))
}

func (h *Handler) acknowledgeAI(ctx context.Context, b *bot.Bot, m *models.Message) {
	if h.reactToMessage(ctx, b, m, "👀") {
		return
	}
	typingCtx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if _, err := b.SendChatAction(typingCtx, &bot.SendChatActionParams{ChatID: m.Chat.ID, Action: models.ChatActionTyping}); err != nil {
		h.logger.Debug("не удалось показать начало обработки", "error", err)
	}
}

func (h *Handler) sendFailure(ctx context.Context, b *bot.Bot, m *models.Message, err error) {
	text := textAIUnavailable
	switch {
	case errors.Is(err, assistant.ErrRequestTooLarge):
		text = textTooLarge
	case errors.Is(err, llm.ErrDailyLimit):
		text = textDailyLimit
	case errors.Is(err, llm.ErrRateLimited):
		text = fmt.Sprintf(textOverloaded, retryText(err))
	}
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	params := &bot.SendMessageParams{ChatID: m.Chat.ID, Text: text}
	if m.ID > 0 {
		params.ReplyParameters = &models.ReplyParameters{MessageID: m.ID, AllowSendingWithoutReply: true}
	}
	if _, err := b.SendMessage(requestCtx, params); err != nil {
		h.logger.Warn("не удалось сообщить об ошибке ИИ", "error", err)
	}
}

func (h *Handler) sendWithMenu(ctx context.Context, b *bot.Bot, chatID int64, text string) []int {
	return h.sendMenuMessage(ctx, b, chatID, h.language(ctx, chatID), text, "")
}

func (h *Handler) sendMenuMessage(ctx context.Context, b *bot.Bot, chatID int64, lang string, text string, mode models.ParseMode) []int {
	if h.investments == nil && mode == "" {
		return h.send(ctx, b, chatID, text)
	}
	return h.sendKeyboardMessage(ctx, b, chatID, text, mode, menuKeyboard(lang))
}

func (h *Handler) sendKeyboardMessage(ctx context.Context, b *bot.Bot, chatID int64, text string, mode models.ParseMode, keyboard models.ReplyKeyboardMarkup) []int {
	var ids []int
	for len(text) > 0 {
		part, rest := nextMessageChunk(text)
		if mode != "" {
			part, rest = text, ""
		}
		params := &bot.SendMessageParams{ChatID: chatID, Text: part, ParseMode: mode}
		if rest == "" && h.investments != nil {
			params.ReplyMarkup = keyboard
		}
		sent, err := b.SendMessage(ctx, params)
		if err != nil && ctx.Err() == nil && strings.Contains(err.Error(), "GOAWAY") {
			h.logger.Warn("повтор отправки сообщения после разрыва HTTP/2")
			sent, err = b.SendMessage(ctx, params)
		}
		if err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			return ids
		}
		ids = append(ids, sent.ID)
		text = rest
	}
	return ids
}

func (h *Handler) send(ctx context.Context, b *bot.Bot, chatID int64, text string) []int {
	var ids []int
	for len(text) > 0 {
		part, rest := nextMessageChunk(text)
		params := &bot.SendMessageParams{ChatID: chatID, Text: part}
		if strings.Contains(part, "<b>") {
			params.ParseMode = models.ParseModeHTML
		}
		sent, err := b.SendMessage(ctx, params)
		if err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			return ids
		}
		ids = append(ids, sent.ID)
		text = rest
	}
	return ids
}

func nextMessageChunk(text string) (string, string) {
	const maxRunes = 4096

	runeCount, end, lastNewline := 0, 0, 0
	for index, char := range text {
		if runeCount == maxRunes {
			break
		}
		_, size := utf8.DecodeRuneInString(text[index:])
		runeCount++
		end = index + size
		if char == '\n' {
			lastNewline = end
		}
	}
	if end == len(text) {
		return text, ""
	}
	if lastNewline > 0 {
		end = lastNewline
	}
	return text[:end], text[end:]
}

func statementOutcome(answer string) string {
	if assistant.StatementPartial(answer) {
		return "partial"
	}
	return "ready"
}
