package assistant

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
)

const maxIterations = 5

const maxStatementOperations = 100

const maxHistoryMessages = 10

const maxHistoryChars = 6000

const maxStoredToolResultChars = 600

// historyTTL — сколько история диалога живёт без новых сообщений; раз в historySweep устаревшие истории
// удаляются из памяти, чтобы в ней оставались только те, кто писал недавно, а не все с последнего рестарта.
const (
	historyTTL   = 30 * time.Minute
	historySweep = 5 * time.Minute
)

type history struct {
	messages []llm.Message
	touched  time.Time
}

type Agent struct {
	effects     EffectStore
	client      llm.Client
	statement   llm.Client
	expenses    *budget.Service
	investments *invest.Service
	debts       *debt.Service
	credits     *credit.Service
	location    *time.Location
	now         func() time.Time
	mu          sync.Mutex
	histories   map[int64]history
	swept       time.Time
	locks       map[int64]*userTurnLock
	security    map[int64]deletionMemory
	logger      *slog.Logger
}

func New(client llm.Client, expenses *budget.Service, location *time.Location) *Agent {
	return &Agent{client: client, expenses: expenses, location: location, now: time.Now, histories: map[int64]history{}, locks: map[int64]*userTurnLock{}, security: map[int64]deletionMemory{}, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func (a *Agent) WithStatementClient(client llm.Client) *Agent {
	a.statement = client
	return a
}

func (a *Agent) WithLogger(logger *slog.Logger) *Agent {
	a.logger = logger
	return a
}

// WithInvestments включает инструменты для крипты, акций и вкладов.
func (a *Agent) WithInvestments(investments *invest.Service) *Agent {
	a.investments = investments
	return a
}

func (a *Agent) WithDebts(debts *debt.Service) *Agent {
	a.debts = debts
	return a
}

func (a *Agent) WithCredits(credits *credit.Service) *Agent {
	a.credits = credits
	return a
}

func (a *Agent) topicsFor(text string, history []llm.Message) topics {
	return topics{
		deposits: a.investments != nil && aboutDeposits(text, history),
		assets:   a.investments != nil && aboutAssets(text, history),
		debts:    a.debts != nil && aboutDebts(text, history),
		credits:  a.credits != nil && aboutCredits(text, history),
		accounts: aboutAccounts(text, history),
	}
}

func (a *Agent) userLock(id int64) (func(), uint64) {
	a.mu.Lock()
	lock := a.locks[id]
	if lock == nil {
		lock = &userTurnLock{}
		a.locks[id] = lock
	}
	lock.refs++
	a.mu.Unlock()
	lock.mu.Lock()
	a.mu.Lock()
	epoch := lock.epoch
	a.mu.Unlock()
	return func() {
		lock.mu.Unlock()
		a.mu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(a.locks, id)
		}
		a.mu.Unlock()
	}, epoch
}

func (a *Agent) Handle(ctx context.Context, userID int64, text string) (string, error) {
	answer, _, err := a.HandleWithEffects(ctx, userID, text)
	return answer, err
}

func (a *Agent) HandleWithEffects(ctx context.Context, userID int64, text string) (string, []int64, error) {
	release, epoch := a.userLock(userID)
	defer release()
	if reply, err := a.previousUpdate(ctx, userID); err != nil {
		return "", nil, err
	} else if reply != "" {
		return reply, nil, nil
	}
	started := time.Now()
	var llmTime, toolsTime time.Duration
	var topicNames string
	ctx, usage := llm.WithUsage(ctx)
	defer func() {
		a.logger.Info("агент ответил", "user_id", userID, "topics", topicNames, "ms", time.Since(started).Milliseconds(), "llm_calls", usage.Calls.Load(),
			"llm_ms", llmTime.Milliseconds(), "tools_ms", toolsTime.Milliseconds(), "prompt_tokens", usage.PromptTokens.Load(),
			"cached_tokens", usage.CachedTokens.Load(), "completion_tokens", usage.CompletionTokens.Load(),
			"llm_attempts", usage.Attempts.Load(), "llm_failed_attempts", usage.FailedAttempts.Load(), "llm_429", usage.RateLimits.Load(), "llm_timeouts", usage.Timeouts.Load(), "llm_request_bytes", usage.RequestBytes.Load(), "llm_invalid_responses", usage.InvalidResponses.Load())
	}()
	ctx = context.WithValue(ctx, effectTurnKey{}, &effectTurn{})
	ctx = withUserText(ctx, text)
	ctx = withRepayMismatches(ctx)
	now := a.now().In(a.location)
	ctx = WithLanguage(ctx, a.userLanguage(ctx, userID))
	a.mu.Lock()
	old := a.histories[userID]
	if now.Sub(old.touched) > historyTTL {
		old = history{}
	}
	a.mu.Unlock()
	ctx, security := a.beginSecurity(ctx, userID, text, now, epoch)
	defer func() { a.saveSecurity(userID, security, a.now()) }()
	if reply, handled := a.confirmTransfer(ctx, userID, text, security, old.messages, now); handled {
		return reply, nil, nil
	}
	if reply, debts, handled := a.correctCurrency(ctx, userID, text, old.messages, now); handled {
		return reply, debts, nil
	}
	ctx = withTurnText(ctx, text, old.messages, security.explicit)
	resume, currency := pendingCurrencyCall(old.messages, text)
	if currency != "" {
		ctx = withCurrency(ctx, currency)
	}
	if code := answeredCurrency(old.messages, text); code != "" {
		a.rememberInputCurrency(ctx, userID, code)
	}
	if !security.next.intent && len(security.allowed) == 0 && !pendingTopicQuestion(old.messages) {
		if reply, handled := a.repeatExpense(ctx, userID, text, old.messages, now); handled {
			return reply, nil, nil
		}
	}
	topic := photoTopics(ctx, a.topicsFor(text, routingHistory(text, old.messages)))
	topicNames = topic.names()
	prompt, err := a.turnPrompt(ctx, now, userID, topic, text)
	if err != nil {
		return "", nil, err
	}
	messages := append([]llm.Message{{Role: "system", Content: prompt}}, old.messages...)
	messages = append(messages, llm.Message{Role: "user", Content: text})
	var steps, done []string
	var createdDebts []int64
	failed, nudged := 0, false
	toolCalls := 0
	maxSteps, maxBatch, maxTurn := maxIterations, maxToolCallsPerBatch, maxToolCallsPerTurn
	if statementMode(ctx) {
		maxSteps, maxBatch, maxTurn = maxStatementOperations, maxStatementOperations, maxStatementOperations
	}
	for iteration := 0; iteration < maxSteps; iteration++ {
		chatStarted := time.Now()
		var response llm.Message
		var err error
		resumed := false
		if iteration == 0 && resume != nil {
			response = llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{*resume}}
			resumed = true
		} else {
			response, err = a.chatOnce(ctx, messages, topic)
		}
		llmTime += time.Since(chatStarted)
		if err != nil {
			return a.chatFailed(userID, messages, done, createdDebts, now, err)
		}
		if !resumed && !statementMode(ctx) {
			for i := range response.ToolCalls {
				response.ToolCalls[i].Function.Arguments = withPhraseArgument(response.ToolCalls[i], text)
			}
		}
		if len(response.ToolCalls) == 0 {
			if statementMode(ctx) && len(done) > 0 {
				intro := replyStatementSaved
				cleaned, _ := withoutReasoning(normalizedReply(response.Content))
				if failed > 0 || claimsWriteCount(cleaned) > len(done) {
					intro = replyPartial
				}
				return a.finishWithSummary(userID, messages, intro, done, now), createdDebts, nil
			}
			reply, nudge := a.answerWithoutTools(userID, security, messages, response, done, failed, nudged, now)
			if !nudge {
				return reply, createdDebts, nil
			}
			nudged = true
			messages = append(messages, llm.Message{Role: "user", Content: falseClaimNudge.For(languageFrom(ctx))})
			continue
		}
		if len(response.ToolCalls) > maxBatch || toolCalls+len(response.ToolCalls) > maxTurn {
			a.logger.Warn("модель превысила лимит инструментов", "user_id", userID, "calls", len(response.ToolCalls))
			if len(done) > 0 {
				return a.finishWithSummary(userID, messages, replyPartial, done, now), createdDebts, nil
			}
			return a.saveReply(userID, messages, replyTooComplex, now), createdDebts, nil
		}
		toolCalls += len(response.ToolCalls)
		messages = append(messages, response)
		toolsStarted := time.Now()
		results, freshCalls, freshResults := a.runCalls(ctx, userID, response.ToolCalls)
		toolsTime += time.Since(toolsStarted)
		messages = append(messages, results...)
		createdDebts = append(createdDebts, successfulDebtIDs(freshCalls, freshResults)...)
		createdDebts = append(createdDebts, offeredDebtIDs(response.ToolCalls, results)...)
		recordCreatedEntries(ctx, freshCalls, freshResults)
		done = append(done, writtenToday(freshCalls, freshResults, now)...)
		if security.transferReply != "" {
			return a.saveReply(userID, messages, withDone(done, security.transferReply), now), createdDebts, nil
		}
		if security.exchange && len(security.transfers) == 1 && len(done) == 1 {
			return a.saveReply(userID, messages, done[0], now), createdDebts, nil
		}
		if choice := balanceChoiceFrom(ctx); choice != nil && choice.Name != "" {
			return a.saveReply(userID, messages, withDone(done, "Как учесть разницу: корректировкой за этот месяц или исправлением стартового остатка?"), now), createdDebts, nil
		}
		names, failures := toolTrace(response.ToolCalls, results)
		failed += len(failures)
		steps = append(steps, strings.Join(names, ","))
		a.logStep(userID, iteration+1, names, failures)
		var questionCalls []llm.ToolCall
		var firstQuestion currencyQuestionResult
		for i, result := range freshResults {
			question := currencyQuestionFrom(result.Content)
			if !question.Ask {
				continue
			}
			if len(questionCalls) == 0 {
				firstQuestion = question
			}
			if i < len(freshCalls) {
				questionCalls = append(questionCalls, freshCalls[i])
			}
		}
		if len(questionCalls) > 0 {
			if choice := currencyChoiceFrom(ctx); choice != nil {
				*choice = CurrencyChoice{
					UserID:     userID,
					UserText:   text,
					Calls:      questionCalls,
					Currency:   firstQuestion.Currency,
					Currencies: firstQuestion.Currencies,
					Accounts:   firstQuestion.Accounts,
					Remember:   firstQuestion.Remember,
				}
			}
			reply := replyChooseCurrency
			if firstQuestion.Currency != "" && len(firstQuestion.Accounts) > 1 {
				reply = fmt.Sprintf(replyChooseCurrencyAccount, firstQuestion.Currency)
			} else if firstQuestion.Remember {
				reply = replyChooseFirstCurrency
			}
			if len(done) > 0 {
				reply = withDone(done, reply)
			}
			return a.saveReply(userID, messages, reply, now), createdDebts, nil
		}
		if toolCalls == 1 && len(done) == 1 && failed == 0 && len(security.next.pending) == 0 && !statementMode(ctx) {
			if reply := expenseReply(text, freshCalls, freshResults, now); reply != "" {
				return a.saveReply(userID, messages, reply, now), createdDebts, nil
			}
		}
	}
	a.logger.Warn("агент исчерпал лимит шагов", "user_id", userID, "steps", steps)
	if len(done) > 0 {
		return a.finishWithSummary(userID, messages, replyPartial, done, now), createdDebts, nil
	}
	return replyTooComplex, createdDebts, nil
}

func withTurnText(ctx context.Context, text string, history []llm.Message, deletion bool) context.Context {
	ctx = withDeletion(ctx, deletion)
	ctx = withCurrency(ctx, currencyStated(text, history))
	ctx = withRecentText(ctx, recentUserText(text, history))
	if direction, ok := debtDirectionStated(text, history); ok {
		ctx = withDebtDirection(ctx, direction)
	}
	return ctx
}

func (a *Agent) turnPrompt(ctx context.Context, now time.Time, userID int64, topic topics, text string) (string, error) {
	inputCurrency := ""
	if a.expenses != nil {
		setting, err := a.expenses.InputCurrency(ctx, userID)
		if err != nil {
			return "", err
		}
		inputCurrency = setting.Code
	}
	lang := a.userLanguage(ctx, userID)
	prompt, err := systemPrompt(now, a.location, inputCurrency, lang)
	if err != nil {
		return "", err
	}
	if topic.deposits || topic.assets {
		prompt += "\n" + investmentsPrompt.For(lang)
	}
	if topic.deposits {
		prompt += "\n" + depositsPrompt.For(lang)
	}
	if topic.assets {
		prompt += "\n" + assetsPrompt.For(lang)
	}
	if topic.debts {
		prompt += "\n" + debtsPrompt.For(lang)
	}
	if topic.credits {
		prompt += "\n" + creditsPrompt.For(lang)
	}
	if topic.accounts {
		prompt += "\n" + accountsPrompt.For(lang)
	}
	if strings.Contains(text, photoMarker) {
		prompt += "\n" + photoPrompt.For(lang)
	}
	return prompt, nil
}

func (a *Agent) chatOnce(ctx context.Context, messages []llm.Message, topic topics) (llm.Message, error) {
	tools := photoTools(ctx, a.tools(topic))
	client := a.client
	if statementMode(ctx) && a.statement != nil {
		client = a.statement
	}
	reserve := modelOutputReserveChars
	if client, ok := client.(interface{ OutputLimit() int }); ok {
		reserve = client.OutputLimit() * 2
	}
	modelInput, err := modelMessagesWithReserve(messages, tools, reserve)
	if err != nil {
		return llm.Message{}, err
	}
	return client.Chat(ctx, modelInput, tools)
}

func (a *Agent) finalText(userID int64, content string, done []string, failed int) string {
	reply := normalizedReply(content)
	cleaned, leaked := withoutReasoning(reply)
	if disclosesSelf(reply) {
		a.logger.Warn("модель рассказала о себе или своих инструкциях", "user_id", userID)
		if len(done) > 0 {
			if claimsWriteCount(cleaned) > len(done) {
				return doneList(replyPartial, done)
			}
			return doneList(replyDone, done)
		}
		return replyAboutSelf
	}
	if leaked {
		a.logger.Warn("в ответ модели попали её рассуждения", "user_id", userID)
	}
	if len(done) > 0 && claimsWriteCount(cleaned) > len(done) {
		a.logger.Warn("модель заявила больше записей, чем было сохранено", "user_id", userID)
		return doneList(replyPartial, done)
	}
	if len(done) > 0 && (leaked || failed == 0 && looksBroken(reply)) {
		a.logger.Warn("модель ответила сбоем после успешного сохранения", "user_id", userID)
		return doneList(replyDone, done)
	}
	if leaked {
		return cleaned
	}
	return reply
}

func normalizedReply(content string) string {
	return withoutIDs(fixAmounts(humanize(withoutRepeats(strings.NewReplacer("**", "", "__", "").Replace(content)))))
}

func writtenToday(calls []llm.ToolCall, results []llm.Message, _ time.Time) []string {
	return completedWrites(calls, results)
}

func (a *Agent) logStep(userID int64, step int, names []string, failures [][2]string) {
	a.logger.Info("шаг агента", "user_id", userID, "step", step, "tools", names)
	for _, failure := range failures {
		a.logger.Warn("инструмент вернул ошибку", "user_id", userID, "step", step, "tool", failure[0], "error", failure[1])
	}
}

func doneList(intro string, done []string) string {
	var b strings.Builder
	b.WriteString(intro)
	byDay := map[string][]string{}
	var days []string
	for _, item := range done {
		base, day := popDay(item)
		if day != "" && (strings.Contains(base, "записан расход") || strings.Contains(base, "записан доход")) {
			if _, seen := byDay[day]; !seen {
				days = append(days, day)
			}
			byDay[day] = append(byDay[day], base)
			continue
		}
		b.WriteString("\n✅ " + item)
	}
	sort.Strings(days)
	for _, day := range days {
		b.WriteString("\n\nза " + day + ":")
		for _, item := range byDay[day] {
			b.WriteString("\n✅ " + item)
		}
	}
	return b.String()
}

func popDay(item string) (base, day string) {
	idx := strings.LastIndex(item, " за ")
	if idx < 0 {
		return item, ""
	}
	day = item[idx+len(" за "):]
	if len(day) == 10 && day[4] == '-' && day[7] == '-' && strings.Trim(day, "0123456789-") == "" {
		return strings.TrimRight(item[:idx], " \n"), day
	}
	return item, ""
}

func (a *Agent) finishWithSummary(userID int64, messages []llm.Message, intro string, done []string, now time.Time) string {
	return a.saveReply(userID, messages, doneList(intro, done), now)
}

func (a *Agent) saveReply(userID int64, messages []llm.Message, reply string, now time.Time) string {
	messages = append(messages, llm.Message{Role: "assistant", Content: reply})
	a.save(userID, forHistory(messages), now)
	return reply
}

func (a *Agent) replyWithoutTools(userID int64, security *turnSecurity, messages []llm.Message, response llm.Message, done []string, failed int, now time.Time) string {
	reply := a.finalText(userID, response.Content, done, failed)
	security.prompted = strings.Contains(reply, "?") || strings.Contains(strings.ToLower(reply), "уточни")
	response.Content = reply
	messages = append(messages, response)
	a.save(userID, forHistory(messages), now)
	if strings.TrimSpace(reply) == "" {
		return replyEmpty
	}
	return reply
}

func (a *Agent) chatFailed(userID int64, messages []llm.Message, done []string, createdDebts []int64, now time.Time, err error) (string, []int64, error) {
	if len(done) == 0 {
		return "", nil, err
	}
	a.logger.Error("модель не ответила после сохранения", "user_id", userID, "error", err)
	intro := replyOverloaded
	if errors.Is(err, ErrRequestTooLarge) {
		intro = replyTooLarge
	}
	return a.finishWithSummary(userID, messages, intro, done, now), createdDebts, nil
}

func (a *Agent) answerWithoutTools(userID int64, security *turnSecurity, messages []llm.Message, response llm.Message, done []string, failed int, nudged bool, now time.Time) (string, bool) {
	question := security.confirmationQuestion()
	if question != "" {
		response.Content = withDone(done, question)
	}
	if len(done) == 0 && question == "" && claimsWrite(response.Content) {
		if nudged {
			a.logger.Warn("модель снова сообщила о сохранении без вызова инструментов", "user_id", userID)
			a.save(userID, forHistory(messages), now)
			return replyNotSaved, false
		}
		a.logger.Warn("модель сообщила о сохранении без вызова инструментов", "user_id", userID)
		return "", true
	}
	return a.replyWithoutTools(userID, security, messages, response, done, failed, now), false
}

func withDone(done []string, text string) string {
	if len(done) > 0 {
		return doneList(replyDone, done) + "\n\n" + text
	}
	return text
}

func (a *Agent) Remember(userID int64, said, asked string) {
	now := a.now().In(a.location)
	a.mu.Lock()
	old := a.histories[userID]
	a.mu.Unlock()
	if now.Sub(old.touched) > historyTTL {
		old = history{}
	}
	messages := append(append([]llm.Message(nil), old.messages...), llm.Message{Role: "user", Content: said}, llm.Message{Role: "assistant", Content: asked})
	a.save(userID, messages, now)
}

func (a *Agent) save(userID int64, messages []llm.Message, now time.Time) {
	messages = compactHistory(trimHistory(messages, maxHistoryMessages), maxStoredToolResultChars, maxHistoryChars)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.histories[userID] = history{messages: messages, touched: now}
	if now.Sub(a.swept) < historySweep {
		return
	}
	a.swept = now
	for id, old := range a.histories {
		if now.Sub(old.touched) > historyTTL {
			delete(a.histories, id)
		}
	}
}
