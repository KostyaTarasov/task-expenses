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
	return []tool{addHoldingTool, getPortfolioTool, getNetWorthTool, setOpeningTool, updateHoldingTool, setHoldingQuantityTool, deleteHoldingTool, addDepositTool, listDepositsTool, updateDepositTool, depositOperationTool, setDepositBalanceTool, deleteDepositOperationTool, deleteDepositTool}
}

func debtTools() []tool {
	return []tool{addDebtTool, splitBillTool, listDebtsTool, repayDebtTool, updateDebtTool, deleteDebtTool, deleteDebtPaymentTool}
}

func creditTools() []tool {
	return []tool{addCreditTool, listCreditsTool, updateCreditTool, deleteCreditTool}
}

func accountTools() []tool {
	return []tool{listAccountsTool, setAccountBalanceTool, addAccountTool, updateAccountTool, addTransferTool, deleteTransferTool}
}

// topics — какие группы инструментов, кроме бюджета, нужны для сообщения.
type topics struct{ investing, debts, credits, accounts bool }

// names — включённые темы для лога: по ним видно, почему запрос к модели получился большим.
func (t topics) names() string {
	var on []string
	for name, enabled := range map[string]bool{"investing": t.investing, "debts": t.debts, "credits": t.credits, "accounts": t.accounts} {
		if enabled {
			on = append(on, name)
		}
	}
	sort.Strings(on)
	return strings.Join(on, ",")
}

func (a *Agent) toolset(t topics) []tool {
	set := budgetTools()
	if t.investing && a.investments != nil {
		set = append(set, investmentTools()...)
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
	if strings.HasPrefix(call.Function.Name, "delete_") && !deletionAllowed(ctx) {
		return toolError(errDeleteNotRequested)
	}
	for _, t := range a.toolset(topics{investing: true, debts: true, credits: true, accounts: true}) {
		if t.spec.Function.Name == call.Function.Name {
			return t.run(a, ctx, userID, call.Function.Arguments)
		}
	}
	return toolError(fmt.Errorf("неизвестный инструмент"))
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

var serviceFields = []string{"user_id", "created_at", "updated_at", "deposit_id"}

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
