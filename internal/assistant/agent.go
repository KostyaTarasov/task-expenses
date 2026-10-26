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
	client      llm.Client
	expenses    *budget.Service
	investments *invest.Service
	debts       *debt.Service
	credits     *credit.Service
	location    *time.Location
	now         func() time.Time
	mu          sync.Mutex
	histories   map[int64]history
	swept       time.Time
	locks       map[int64]*sync.Mutex
	logger      *slog.Logger
}

func New(client llm.Client, expenses *budget.Service, location *time.Location) *Agent {
	return &Agent{client: client, expenses: expenses, location: location, now: time.Now, histories: map[int64]history{}, locks: map[int64]*sync.Mutex{}, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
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

func (a *Agent) userLock(id int64) *sync.Mutex {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.locks[id] == nil {
		a.locks[id] = &sync.Mutex{}
	}
	return a.locks[id]
}

func (a *Agent) Handle(ctx context.Context, userID int64, text string) (string, error) {
	answer, _, err := a.HandleWithEffects(ctx, userID, text)
	return answer, err
}

func (a *Agent) HandleWithEffects(ctx context.Context, userID int64, text string) (string, []int64, error) {
	lock := a.userLock(userID)
	lock.Lock()
	defer lock.Unlock()
	started := time.Now()
	var llmTime, toolsTime time.Duration
	ctx, usage := llm.WithUsage(ctx)
	defer func() {
		a.logger.Info("агент ответил", "user_id", userID, "ms", time.Since(started).Milliseconds(), "llm_calls", usage.Calls.Load(),
			"llm_ms", llmTime.Milliseconds(), "tools_ms", toolsTime.Milliseconds(), "prompt_tokens", usage.PromptTokens.Load(),
			"cached_tokens", usage.CachedTokens.Load(), "completion_tokens", usage.CompletionTokens.Load())
	}()
	ctx = withUserText(ctx, text)
	now := a.now().In(a.location)
	a.mu.Lock()
	old := a.histories[userID]
	if now.Sub(old.touched) > historyTTL {
		old = history{}
	}
	a.mu.Unlock()
	ctx = withDeletion(ctx, deletionRequested(text, old.messages))
	ctx = withCurrency(ctx, currencyStated(text, old.messages))
	ctx = withRecentText(ctx, recentUserText(text, old.messages))
	if direction, ok := debtDirectionStated(text, old.messages); ok {
		ctx = withDebtDirection(ctx, direction)
	}
	topic := topics{
		investing: a.investments != nil && aboutInvestments(text, old.messages),
		debts:     a.debts != nil && aboutDebts(text, old.messages),
		credits:   a.credits != nil && aboutCredits(text, old.messages),
		accounts:  aboutAccounts(text, old.messages),
	}
	prompt, err := systemPrompt(now, a.location)
	if err != nil {
		return "", nil, err
	}
	if topic.investing {
		prompt += "\n" + investmentsPrompt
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
	messages := append([]llm.Message{{Role: "system", Content: prompt}}, old.messages...)
	messages = append(messages, llm.Message{Role: "user", Content: text})
	var steps, done []string
	var createdDebts []int64
	succeeded, failed, nudged := 0, 0, false
	for iteration := 0; iteration < maxIterations; iteration++ {
		chatStarted := time.Now()
		response, err := a.client.Chat(ctx, messages, a.tools(topic))
		llmTime += time.Since(chatStarted)
		if err != nil {
			if len(done) == 0 {
				return "", nil, err
			}
			a.logger.Error("модель не ответила после сохранения", "user_id", userID, "error", err)
			return a.finishWithSummary(userID, messages, done, now), createdDebts, nil
		}
		if len(response.ToolCalls) == 0 && len(done) == 0 && succeeded == 0 && claimsWrite(response.Content) {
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
			reply := fixAmounts(humanize(withoutRepeats(strings.NewReplacer("**", "", "__", "").Replace(response.Content))))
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
			response.Content = reply
			messages = append(messages, response)
			a.save(userID, forHistory(messages), now)
			if strings.TrimSpace(reply) == "" {
				return replyEmpty, createdDebts, nil
			}
			return reply, createdDebts, nil
		}
		messages = append(messages, response)
		results := make([]llm.Message, len(response.ToolCalls))
		toolsStarted := time.Now()
		var wg sync.WaitGroup
		for i, call := range response.ToolCalls {
			wg.Add(1)
			go func(i int, call llm.ToolCall) {
				defer wg.Done()
				result := a.execute(ctx, userID, call)
				results[i] = llm.Message{Role: "tool", ToolCallID: call.ID, Content: result}
			}(i, call)
		}
		wg.Wait()
		toolsTime += time.Since(toolsStarted)
		messages = append(messages, results...)
		createdDebts = append(createdDebts, successfulDebtIDs(response.ToolCalls, results)...)
		done = append(done, completedWrites(response.ToolCalls, results)...)
		names, failures := toolTrace(response.ToolCalls, results)
		succeeded += len(names) - len(failures)
		failed += len(failures)
		steps = append(steps, strings.Join(names, ","))
		a.logger.Info("шаг агента", "user_id", userID, "step", iteration+1, "tools", names)
		for _, failure := range failures {
			a.logger.Warn("инструмент вернул ошибку", "user_id", userID, "step", iteration+1, "tool", failure[0], "error", failure[1])
		}
	}
	a.logger.Warn("агент исчерпал лимит шагов", "user_id", userID, "steps", steps)
	if len(done) > 0 {
		return a.finishWithSummary(userID, messages, done, now), createdDebts, nil
	}
	return replyTooComplex, createdDebts, nil
}

func (a *Agent) finishWithSummary(userID int64, messages []llm.Message, done []string, now time.Time) string {
	answer := replyOverloaded + "\n✅ " + strings.Join(done, "\n✅ ")
	messages = append(messages, llm.Message{Role: "assistant", Content: answer})
	a.save(userID, forHistory(messages), now)
	return answer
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
