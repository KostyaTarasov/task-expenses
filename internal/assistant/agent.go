package assistant

import (
	"context"
	"io"
	"log/slog"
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
	effects      EffectStore
	client       llm.Client
	expenses     *budget.Service
	investments  *invest.Service
	debts        *debt.Service
	credits      *credit.Service
	location     *time.Location
	now          func() time.Time
	mu           sync.Mutex
	histories    map[int64]history
	swept        time.Time
	narrowTopics bool
	locks        map[int64]*userTurnLock
	security     map[int64]deletionMemory
	logger       *slog.Logger
}

func New(client llm.Client, expenses *budget.Service, location *time.Location) *Agent {
	return &Agent{client: client, expenses: expenses, location: location, now: time.Now, histories: map[int64]history{}, locks: map[int64]*userTurnLock{}, security: map[int64]deletionMemory{}, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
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

// WithNarrowTopics включает темы по двум последним сообщениям вместо всей истории: запросы к модели короче,
// но разговор, вернувшийся к теме после нескольких других сообщений, может остаться без её инструментов.
// По умолчанию выключено, в лог «агент ответил» пишется, что изменилось бы.
func (a *Agent) WithNarrowTopics(on bool) *Agent {
	a.narrowTopics = on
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
	a.mu.Lock()
	old := a.histories[userID]
	if now.Sub(old.touched) > historyTTL {
		old = history{}
	}
	a.mu.Unlock()
	ctx, security := a.beginSecurity(ctx, userID, text, now, epoch)
	defer func() { a.saveSecurity(userID, security, a.now()) }()
	if reply, debts, handled := a.correctCurrency(ctx, userID, text, old.messages, now); handled {
		return reply, debts, nil
	}
	ctx = withDeletion(ctx, security.explicit)
	ctx = withCurrency(ctx, currencyStated(text, old.messages))
	ctx = withRecentText(ctx, recentUserText(text, old.messages))
	if direction, ok := debtDirectionStated(text, old.messages); ok {
		ctx = withDebtDirection(ctx, direction)
	}
	topic, narrow := a.topicsFor(text, routingHistory(text, old.messages)), a.topicsFor(text, recentTurns(old.messages))
	if a.narrowTopics && len(routingHistory(text, old.messages)) > 0 && !pendingTopicQuestion(old.messages) {
		topic = narrow
	}
	topic = photoTopics(ctx, topic)
	topicNames = topic.names()
	if narrow != topic {
		topicNames += " (по двум последним сообщениям было бы: " + narrow.names() + ")"
	}
	prompt, err := systemPrompt(now, a.location)
	if err != nil {
		return "", nil, err
	}
	if topic.deposits || topic.assets {
		prompt += "\n" + investmentsPrompt
	}
	if topic.deposits {
		prompt += "\n" + depositsPrompt
	}
	if topic.assets {
		prompt += "\n" + assetsPrompt
	}
	if topic.debts {
		prompt += "\n" + debtsPrompt
	}
	if topic.credits {
		prompt += "\n" + creditsPrompt
	}
	if topic.accounts {
		prompt += "\n" + accountsPrompt
	}
	if strings.Contains(text, photoMarker) {
		prompt += "\n" + photoPrompt
	}
	messages := append([]llm.Message{{Role: "system", Content: prompt}}, old.messages...)
	messages = append(messages, llm.Message{Role: "user", Content: text})
	var steps, done []string
	var createdDebts []int64
	failed, nudged := 0, false
	toolCalls := 0
	for iteration := 0; iteration < maxIterations; iteration++ {
		chatStarted := time.Now()
		tools := photoTools(ctx, a.tools(topic))
		reserve := modelOutputReserveChars
		if client, ok := a.client.(interface{ OutputLimit() int }); ok {
			reserve = client.OutputLimit() * 2
		}
		modelInput, err := modelMessagesWithReserve(messages, tools, reserve)
		var response llm.Message
		if err == nil {
			response, err = a.client.Chat(ctx, modelInput, tools)
		}
		llmTime += time.Since(chatStarted)
		if err != nil {
			if len(done) == 0 {
				return "", nil, err
			}
			a.logger.Error("модель не ответила после сохранения", "user_id", userID, "error", err)
			return a.finishWithSummary(userID, messages, replyOverloaded, done, now), createdDebts, nil
		}
		if len(response.ToolCalls) == 0 {
			if question := security.confirmationQuestion(); question != "" {
				response.Content = question
				if len(done) > 0 {
					response.Content = replyDone + "\n✅ " + strings.Join(done, "\n✅ ") + "\n\n" + question
				}
			}
		}
		if len(response.ToolCalls) == 0 && len(done) == 0 && security.confirmationQuestion() == "" && claimsWrite(response.Content) {
			if nudged {
				a.logger.Warn("модель снова сообщила о сохранении без вызова инструментов", "user_id", userID)
				a.save(userID, forHistory(messages), now)
				return replyNotSaved, createdDebts, nil
			}
			a.logger.Warn("модель сообщила о сохранении без вызова инструментов", "user_id", userID)
			nudged = true
			messages = append(messages, llm.Message{Role: "user", Content: falseClaimNudge})
			continue
		}
		if len(response.ToolCalls) == 0 {
			reply := withoutIDs(fixAmounts(humanize(withoutRepeats(strings.NewReplacer("**", "", "__", "").Replace(response.Content)))))
			cleaned, leaked := withoutReasoning(reply)
			if leaked {
				a.logger.Warn("в ответ модели попали её рассуждения", "user_id", userID)
			}
			if len(done) > 0 && (leaked || failed == 0 && looksBroken(reply)) {
				a.logger.Warn("модель ответила сбоем после успешного сохранения", "user_id", userID)
				reply = replyDone + "\n✅ " + strings.Join(done, "\n✅ ")
			} else if leaked {
				reply = cleaned
			}
			security.prompted = strings.Contains(reply, "?") || strings.Contains(strings.ToLower(reply), "уточните")
			response.Content = reply
			messages = append(messages, response)
			a.save(userID, forHistory(messages), now)
			if strings.TrimSpace(reply) == "" {
				return replyEmpty, createdDebts, nil
			}
			return reply, createdDebts, nil
		}
		if len(response.ToolCalls) > maxToolCallsPerBatch || toolCalls+len(response.ToolCalls) > maxToolCallsPerTurn {
			a.logger.Warn("модель превысила лимит инструментов", "user_id", userID, "calls", len(response.ToolCalls))
			if len(done) > 0 {
				return a.finishWithSummary(userID, messages, replyPartial, done, now), createdDebts, nil
			}
			messages = append(messages, llm.Message{Role: "assistant", Content: replyTooComplex})
			a.save(userID, forHistory(messages), now)
			return replyTooComplex, createdDebts, nil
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
		for _, write := range completedWrites(freshCalls, freshResults) {
			done = append(done, strings.TrimSuffix(write, " за "+now.Format("2006-01-02")))
		}
		if choice := balanceChoiceFrom(ctx); choice != nil && choice.Name != "" {
			reply := "Как учесть разницу: корректировкой за этот месяц или исправлением стартового остатка?"
			if len(done) > 0 {
				reply = replyDone + "\n✅ " + strings.Join(done, "\n✅ ") + "\n\n" + reply
			}
			messages = append(messages, llm.Message{Role: "assistant", Content: reply})
			a.save(userID, forHistory(messages), now)
			return reply, createdDebts, nil
		}
		names, failures := toolTrace(response.ToolCalls, results)
		failed += len(failures)
		steps = append(steps, strings.Join(names, ","))
		a.logger.Info("шаг агента", "user_id", userID, "step", iteration+1, "tools", names)
		for _, failure := range failures {
			a.logger.Warn("инструмент вернул ошибку", "user_id", userID, "step", iteration+1, "tool", failure[0], "error", failure[1])
		}
		if iteration == 0 && len(done) == 1 && failed == 0 {
			if reply := expenseReply(text, freshCalls, freshResults, now); reply != "" {
				messages = append(messages, llm.Message{Role: "assistant", Content: reply})
				a.save(userID, forHistory(messages), now)
				return reply, createdDebts, nil
			}
		}
	}
	a.logger.Warn("агент исчерпал лимит шагов", "user_id", userID, "steps", steps)
	if len(done) > 0 {
		return a.finishWithSummary(userID, messages, replyPartial, done, now), createdDebts, nil
	}
	return replyTooComplex, createdDebts, nil
}

func (a *Agent) finishWithSummary(userID int64, messages []llm.Message, intro string, done []string, now time.Time) string {
	answer := intro + "\n✅ " + strings.Join(done, "\n✅ ")
	messages = append(messages, llm.Message{Role: "assistant", Content: answer})
	a.save(userID, forHistory(messages), now)
	return answer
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
