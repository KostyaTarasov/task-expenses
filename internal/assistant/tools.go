package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type jsonSchema struct {
	Type                 string                `json:"type"`
	Description          string                `json:"description,omitempty"`
	Enum                 []string              `json:"enum,omitempty"`
	Properties           map[string]jsonSchema `json:"properties,omitempty"`
	Items                *jsonSchema           `json:"items,omitempty"`
	Required             []string              `json:"required,omitempty"`
	AdditionalProperties *bool                 `json:"additionalProperties,omitempty"`
}

func objectSchema(properties map[string]jsonSchema, required ...string) jsonSchema {
	disallowAdditionalProperties := false
	return jsonSchema{
		Type:                 "object",
		Properties:           properties,
		Required:             required,
		AdditionalProperties: &disallowAdditionalProperties,
	}
}

type tool struct {
	spec llm.Tool
	run  func(a *Agent, ctx context.Context, userID int64, raw string) string
}

func function(name, description string, parameters jsonSchema) llm.Tool {
	return llm.Tool{Type: "function", Function: llm.ToolFunction{Name: name, Description: description, Parameters: parameters}}
}

func names[T ~string](values []T) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, string(value))
	}
	return out
}

func budgetTools() []tool {
	return []tool{addExpenseTool, addIncomeTool, listExpensesTool, listIncomesTool, updateExpenseTool, updateIncomeTool, deleteExpenseTool, deleteIncomeTool, getBalanceTool}
}

func investmentTools() []tool {
	return append(assetTools(), depositTools()[1:]...)
}

func assetTools() []tool {
	return []tool{getNetWorthTool, addHoldingTool, getPortfolioTool, setOpeningTool, updateHoldingTool, setHoldingQuantityTool, deleteHoldingTool, sellHoldingTool, deleteHoldingSaleTool}
}

func depositTools() []tool {
	return []tool{getNetWorthTool, addDepositTool, listDepositsTool, updateDepositTool, depositOperationTool, setDepositBalanceTool, deleteDepositOperationTool, deleteDepositTool, prolongDepositTool}
}

func debtTools() []tool {
	return []tool{addDebtTool, splitBillTool, listDebtsTool, sendDebtTool, repayDebtTool, updateDebtTool, deleteDebtTool, deleteDebtPaymentTool}
}

func creditTools() []tool {
	return []tool{addCreditTool, listCreditsTool, updateCreditTool, deleteCreditTool}
}

func accountTools() []tool {
	return []tool{listAccountsTool, setAccountBalanceTool, addAccountTool, updateAccountTool, addTransferTool, deleteTransferTool}
}

// topics — какие группы инструментов, кроме бюджета, нужны для сообщения.
type topics struct{ deposits, assets, debts, credits, accounts bool }

// names — включённые темы для лога: по ним видно, почему запрос к модели получился большим.
func (t topics) names() string {
	var on []string
	for name, enabled := range map[string]bool{"deposits": t.deposits, "assets": t.assets, "debts": t.debts, "credits": t.credits, "accounts": t.accounts} {
		if enabled {
			on = append(on, name)
		}
	}
	sort.Strings(on)
	return strings.Join(on, ",")
}

func (a *Agent) toolset(t topics) []tool {
	set := budgetTools()
	if a.investments != nil {
		switch {
		case t.deposits && t.assets:
			set = append(set, investmentTools()...)
		case t.deposits:
			set = append(set, depositTools()...)
		case t.assets:
			set = append(set, assetTools()...)
		}
	}
	if t.debts && a.debts != nil {
		set = append(set, debtTools()...)
	}
	if t.credits && a.credits != nil {
		set = append(set, creditTools()...)
	}
	if t.accounts {
		set = append(set, accountTools()...)
	}
	return set
}

func (a *Agent) tools(t topics) []llm.Tool {
	set := a.toolset(t)
	specs := make([]llm.Tool, 0, len(set))
	for _, t := range set {
		specs = append(specs, t.spec)
	}
	return specs
}

// errDeleteNotRequested возвращается модели вместо удаления, если пользователь не просил удалять.
var errDeleteNotRequested = errors.New("ничего не удалено: пользователь не просил удалять. Удаляй только по прямой просьбе пользователя; если запись, по-твоему, лишняя, спроси его")

func (a *Agent) execute(ctx context.Context, userID int64, call llm.ToolCall) string {
	result, _ := a.executeOnce(ctx, userID, call)
	return result
}

func (a *Agent) executeOnce(ctx context.Context, userID int64, call llm.ToolCall) (string, bool) {
	if !photoToolAllowed(ctx, call.Function.Name) {
		return toolError(errors.New("выбрано другое действие для фото; ничего не изменено")), false
	}
	if call.Function.Name == "set_account_balance" && balanceChoiceFrom(ctx) != nil {
		return a.runTool(ctx, userID, call), false
	}
	state := securityFrom(ctx)
	if strings.HasPrefix(call.Function.Name, "delete_") {
		allowed := deletionAllowed(ctx)
		if state != nil {
			allowed = a.securityCurrent(userID, state) && state.authorize(call)
		}
		if !allowed {
			return toolError(errDeleteNotRequested), false
		}
		confirmed := state != nil && state.confirmed[deletionKeyFor(call)]
		call = withoutDebtConfirmation(call, confirmed)
	}
	key := canonicalCall(call)
	if state != nil {
		if result, ok := state.replay[key]; ok {
			return result, true
		}
	}
	before := a.depositEventSnapshot(ctx, userID, call)
	result := a.persistentEffect(ctx, userID, key, func(effectCtx context.Context) string { return a.runTool(effectCtx, userID, call) })
	if state != nil {
		state.observeDepositEffect(before, result)
		state.observe(call, result)
		if _, write := writeTools[call.Function.Name]; write {
			state.replay[key] = compactToolResult(result, 4000)
		}
	}
	return result, false
}

func (a *Agent) runTool(ctx context.Context, userID int64, call llm.ToolCall) string {
	if !photoToolAllowed(ctx, call.Function.Name) {
		return toolError(errors.New("выбрано другое действие для фото; ничего не изменено"))
	}
	for _, t := range a.toolset(topics{deposits: true, assets: true, debts: true, credits: true, accounts: true}) {
		if t.spec.Function.Name == call.Function.Name {
			return t.run(a, ctx, userID, call.Function.Arguments)
		}
	}
	return toolError(fmt.Errorf("неизвестный инструмент"))
}

func (a *Agent) updateValues(ctx context.Context, userID int64, rawAmount json.RawMessage, account string, rawDate *string) (*domain.Money, *int64, *time.Time, error) {
	var amount *domain.Money
	if rawAmount != nil {
		value, err := domain.ParseMoneyJSON(rawAmount)
		if err != nil {
			return nil, nil, nil, err
		}
		amount = &value
	}
	accountID, err := a.accountID(ctx, userID, account)
	if err != nil {
		return nil, nil, nil, err
	}
	if rawDate == nil {
		return amount, accountID, nil, nil
	}
	date, err := parseToolDate(rawDate, a.expenses)
	if err != nil {
		return nil, nil, nil, err
	}
	return amount, accountID, &date, nil
}

func parseToolDate(v *string, expenses *budget.Service) (time.Time, error) {
	if v == nil {
		return time.Time{}, nil
	}
	return expenses.ParseDate(*v)
}

func writeError(err error) string {
	var match *domain.PersonMatchError
	if errors.As(err, &match) {
		return encoded(map[string]any{
			"error":              err.Error(),
			"needs_confirmation": true,
			"counterparty":       match.Counterparty,
			"account":            match.Account,
			"action":             samePersonInstruction,
		})
	}
	if !errors.Is(err, domain.ErrDuplicate) {
		return toolError(err)
	}
	return encoded(map[string]any{
		"error":     err.Error(),
		"duplicate": true,
		"action":    duplicateInstruction,
	})
}

func toolError(err error) string {
	if errors.Is(err, domain.ErrSavedButUndelivered) {
		return encoded(map[string]any{"saved": true, "warning": err.Error(), "action": "Действие уже выполнено. Сообщи пользователю, что уведомление второй стороне не доставлено; не повторяй запись."})
	}
	b, _ := json.Marshal(map[string]string{"error": err.Error()})
	return string(b)
}

func encoded(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return toolError(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return string(b)
	}
	slim, err := json.Marshal(withoutServiceFields(value))
	if err != nil {
		return string(b)
	}
	return string(slim)
}

var serviceFields = []string{"user_id", "updated_at", "deposit_id"}

func withoutServiceFields(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for _, key := range serviceFields {
			delete(v, key)
		}
		for key, item := range v {
			v[key] = withoutServiceFields(item)
		}
	case []any:
		for i, item := range v {
			v[i] = withoutServiceFields(item)
		}
	}
	return value
}
