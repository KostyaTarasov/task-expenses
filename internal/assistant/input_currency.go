package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type currencyQuestionResult struct {
	Ask        bool             `json:"needs_currency"`
	Currency   string           `json:"currency,omitempty"`
	Currencies []string         `json:"currencies,omitempty"`
	Accounts   []domain.Account `json:"accounts,omitempty"`
	Remember   bool             `json:"remember_currency"`
}

type CurrencyChoice struct {
	UserID     int64
	UserText   string
	Calls      []llm.ToolCall
	Currency   string
	Currencies []string
	Accounts   []domain.Account
	Remember   bool
}

type currencyChoiceKey struct{}
type currencyAccountKey struct{}

func WithCurrencyChoice(ctx context.Context) (context.Context, *CurrencyChoice) {
	choice := &CurrencyChoice{}
	return context.WithValue(ctx, currencyChoiceKey{}, choice), choice
}

func currencyChoiceFrom(ctx context.Context) *CurrencyChoice {
	choice, _ := ctx.Value(currencyChoiceKey{}).(*CurrencyChoice)
	return choice
}

func withCurrencyAccount(ctx context.Context, accountID int64) context.Context {
	return context.WithValue(ctx, currencyAccountKey{}, accountID)
}

func currencyAccountFrom(ctx context.Context) *int64 {
	accountID, ok := ctx.Value(currencyAccountKey{}).(int64)
	if !ok {
		return nil
	}
	return &accountID
}

func currencyQuestionFrom(result string) currencyQuestionResult {
	var question currencyQuestionResult
	if err := json.Unmarshal([]byte(result), &question); err != nil {
		return currencyQuestionResult{}
	}
	return question
}

func pendingCurrencyCall(history []llm.Message, text string) (*llm.ToolCall, string) {
	code, _ := currencyFollowup(text)
	if code == "" {
		code = strings.ToUpper(strings.TrimSpace(text))
	}
	if !budget.ValidCurrency(code) {
		return nil, ""
	}
	if len(history) == 0 || history[len(history)-1].Role != "assistant" {
		return nil, ""
	}
	last := history[len(history)-1].Content
	if !strings.HasSuffix(last, replyChooseFirstCurrency) && !strings.HasSuffix(last, replyChooseCurrency) {
		return nil, ""
	}
	var waiting string
	var resume *llm.ToolCall
	questions := 0
	for i := len(history) - 2; i >= 0 && history[i].Role != "user"; i-- {
		message := history[i]
		if message.Role == "tool" && currencyQuestionFrom(message.Content).Ask {
			questions++
			waiting = message.ToolCallID
		}
		for _, call := range message.ToolCalls {
			if waiting != "" && call.ID == waiting {
				call.ID += "-currency"
				resume = &call
			}
		}
	}
	if questions != 1 {
		return nil, code
	}
	return resume, code
}

func (a *Agent) ApplyCurrencyChoice(ctx context.Context, userID int64, choice CurrencyChoice, code string, remember bool, accountID *int64) (string, []int64, error) {
	if userID <= 0 || choice.UserID != userID || len(choice.Calls) == 0 {
		return "", nil, fmt.Errorf("%w: выбор валюты больше неактуален", domain.ErrValidation)
	}
	release, epoch := a.userLock(userID)
	defer release()
	if remember {
		if accountID != nil {
			if _, err := a.expenses.SetDefaultAccount(ctx, userID, *accountID); err != nil {
				return "", nil, err
			}
		} else {
			if _, err := a.expenses.SetInputCurrency(ctx, userID, code, false); err != nil {
				return "", nil, err
			}
		}
	}
	now := a.now().In(a.location)
	a.mu.Lock()
	old := a.histories[userID]
	if now.Sub(old.touched) > historyTTL {
		old = history{}
	}
	a.mu.Unlock()
	execCtx := context.WithValue(ctx, effectTurnKey{}, &effectTurn{})
	execCtx = context.WithValue(execCtx, currencyChoiceKey{}, (*CurrencyChoice)(nil))
	execCtx = withUserText(execCtx, choice.UserText)
	execCtx = withRepayMismatches(execCtx)
	execCtx, security := a.beginSecurity(execCtx, userID, choice.UserText, now, epoch)
	defer func() { a.saveSecurity(userID, security, a.now()) }()
	execCtx = withTurnText(execCtx, choice.UserText, old.messages, security.explicit)
	execCtx = withCurrency(execCtx, code)
	if accountID != nil {
		execCtx = withCurrencyAccount(execCtx, *accountID)
	}
	calls := make([]llm.ToolCall, len(choice.Calls))
	for i, call := range choice.Calls {
		call.ID += "-currency"
		calls[i] = call
	}
	results, freshCalls, freshResults := a.runCalls(execCtx, userID, calls)
	recordCreatedEntries(execCtx, freshCalls, freshResults)
	createdDebts := append(successfulDebtIDs(freshCalls, freshResults), offeredDebtIDs(calls, results)...)
	done := writtenToday(freshCalls, freshResults, now)
	messages := append(append([]llm.Message(nil), old.messages...), llm.Message{Role: "assistant", ToolCalls: calls})
	messages = append(messages, results...)
	if len(done) == 1 && len(freshCalls) == 1 {
		if reply := expenseReply(choice.UserText, freshCalls, freshResults, now); reply != "" {
			return a.saveReply(userID, messages, reply, now), createdDebts, nil
		}
	}
	if len(done) > 0 {
		return a.finishWithSummary(userID, messages, replyDone, done, now), createdDebts, nil
	}
	var failure struct {
		Error     string `json:"error"`
		Duplicate bool   `json:"duplicate"`
	}
	if len(results) > 0 && json.Unmarshal([]byte(results[0].Content), &failure) == nil {
		if failure.Duplicate {
			return a.saveReply(userID, messages, replyRepeatExpenseDuplicate, now), createdDebts, nil
		}
		if failure.Error != "" {
			return a.saveReply(userID, messages, failure.Error, now), createdDebts, nil
		}
	}
	return a.saveReply(userID, messages, replyNotSaved, now), createdDebts, nil
}
