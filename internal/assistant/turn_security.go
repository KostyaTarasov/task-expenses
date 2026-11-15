package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
)

const (
	deletionTTL          = 5 * time.Minute
	maxSecurityStates    = 512
	maxToolCallsPerBatch = 16
	maxToolCallsPerTurn  = 32
)

type userTurnLock struct {
	mu    sync.Mutex
	refs  int
	epoch uint64
}
type deletionMemory struct {
	until        time.Time
	intent       bool
	intentTools  map[string]bool
	pending      map[string]bool
	choices      map[string]string
	effects      map[string]bool
	transfer     *transferDraft
	transferText string
}
type turnSecurity struct {
	explicit      bool
	prompted      bool
	questions     map[string]string
	epoch         uint64
	selector      string
	allowed       map[string]bool
	confirmed     map[string]bool
	next          deletionMemory
	replay        map[string]string
	transfer      *transferDraft
	transferText  string
	transferReply string
	exchange      bool
	transfers     map[transferKey]bool
}
type turnSecurityKey struct{}

func deletionReply(text string) bool {
	switch normalizedSelection(text) {
	case "да", "да удали", "да удаляй", "удаляй", "удали его", "подтверждаю", "подтверждаю удаление", "точно", "да точно", "да все верно", "давай", "тот", "тот самый", "этот", "его", "ее", "её", "верно":
		return true
	}
	return false
}
func normalizedSelection(text string) string {
	text = strings.NewReplacer(",", " ", "ё", "е").Replace(strings.ToLower(text))
	return strings.Join(strings.Fields(strings.Trim(text, " \n\t.!?«»\"")), " ")
}
func cancelsDeletion(text string) bool {
	text = normalizedSelection(text)
	for _, word := range []string{"нет", "отмена", "не надо", "не нужно", "не удаляй", "не удалять", "не стирай", "не трогай", "оставь"} {
		if text == word || strings.HasPrefix(text, word+" ") {
			return true
		}
	}
	return false
}
func shortSelection(text string) bool {
	normalized := normalizedSelection(text)
	for _, prefix := range []string{"нет", "не надо", "отмена", "запиши", "добавь", "купил", "потратил", "получил", "оплатил", "привет", "спасибо"} {
		if normalized == prefix || strings.HasPrefix(normalized, prefix+" ") {
			return false
		}
	}
	return text != "" && len([]rune(text)) <= 100 && len(strings.Fields(text)) <= 8 && !strings.ContainsAny(text, "\n?!")
}
func deletionToolsFor(text string) map[string]bool {
	text = normalizedSelection(text)
	tools := map[string]bool{}
	for _, item := range []struct{ stem, tool string }{
		{"кредит", "delete_credit"}, {"расход", "delete_expense"}, {"трат", "delete_expense"}, {"кофе", "delete_expense"}, {"доход", "delete_income"}, {"зарплат", "delete_income"}, {"долг", "delete_debt"}, {"возврат", "delete_debt_payment"}, {"вклад", "delete_deposit"}, {"операци", "delete_deposit_operation"}, {"акци", "delete_holding"}, {"крипт", "delete_holding"}, {"продаж", "delete_holding_sale"}, {"перевод", "delete_transfer"},
	} {
		if strings.Contains(text, item.stem) {
			tools[item.tool] = true
		}
	}
	return tools
}
func (a *Agent) beginSecurity(ctx context.Context, userID int64, text string, now time.Time, epoch uint64) (context.Context, *turnSecurity) {
	a.mu.Lock()
	old := a.security[userID]
	delete(a.security, userID)
	a.mu.Unlock()
	if !now.Before(old.until) {
		old = deletionMemory{}
	}
	own := ownWords(text)
	state := &turnSecurity{epoch: epoch, explicit: deletionRequested(own, nil) && photoToolAllowed(ctx, "delete_expense"), allowed: map[string]bool{}, confirmed: map[string]bool{}, replay: map[string]string{}, questions: map[string]string{}, next: deletionMemory{until: now.Add(deletionTTL), pending: map[string]bool{}, choices: map[string]string{}, effects: map[string]bool{}}}
	photo := strings.Contains(text, photoMarker)
	if !photo {
		state.transfer = old.transfer
		state.transferText = own
		if old.transfer == nil && old.transferText != "" && shortSelection(own) && !cancelsDeletion(own) && len(old.transferText)+len(own) <= 1000 {
			state.transferText = old.transferText + " " + own
		}
		amounts, _ := transferAmounts(state.transferText)
		state.exchange = singleExchange(state.transferText, amounts)
	}
	if !photo && deletionReply(own) && len(old.pending) == 1 {
		for key := range old.pending {
			state.allowed[key] = true
			state.confirmed[key] = true
		}
	}
	if !photo && old.intent && shortSelection(own) {
		state.selector = normalizedSelection(own)
		if deletionReply(own) && len(old.choices) == 1 {
			for key := range old.choices {
				state.allowed[key] = true
			}
		} else if !deletionReply(own) {
			var matched string
			matches := 0
			for key, label := range old.choices {
				if selectionMatches(state.selector, label) {
					matched = key
					matches++
				}
			}
			if matches == 1 {
				state.allowed[matched] = true
			}
		}
	}
	if !photo && asksToCorrect(own) {
		for key := range old.effects {
			state.allowed[key] = true
		}
	}
	state.next.intent = state.explicit || state.selector != "" && old.intent
	if state.explicit {
		state.next.intentTools = deletionToolsFor(own)
	} else if state.next.intent {
		state.next.intentTools = old.intentTools
	}
	return context.WithValue(ctx, turnSecurityKey{}, state), state
}
func (a *Agent) saveSecurity(userID int64, state *turnSecurity, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if lock := a.locks[userID]; lock == nil || lock.epoch != state.epoch {
		return
	}
	if !state.prompted {
		state.next.intent = false
		state.next.pending = map[string]bool{}
		state.next.choices = map[string]string{}
	}
	for id, item := range a.security {
		if !now.Before(item.until) {
			delete(a.security, id)
		}
	}
	if len(a.security) >= maxSecurityStates {
		return
	}
	if state.next.intent || len(state.next.pending) > 0 || len(state.next.effects) > 0 || state.next.transferText != "" {
		a.security[userID] = state.next
	}
}
func (a *Agent) securityCurrent(userID int64, state *turnSecurity) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	lock := a.locks[userID]
	return lock != nil && lock.epoch == state.epoch
}

func (a *Agent) ClearPending(userID int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.security, userID)
	if lock := a.locks[userID]; lock != nil {
		lock.epoch++
	}
}

func securityFrom(ctx context.Context) *turnSecurity {
	state, _ := ctx.Value(turnSecurityKey{}).(*turnSecurity)
	return state
}
func deletionKeyFor(call llm.ToolCall) string {
	var args struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil || args.ID <= 0 {
		return ""
	}
	return call.Function.Name + ":" + strconv.FormatInt(args.ID, 10)
}
func selectionMatches(selector, label string) bool {
	return selector != "" && strings.Contains(" "+normalizedSelection(label)+" ", " "+selector+" ")
}
func (s *turnSecurity) authorize(call llm.ToolCall) bool {
	key := deletionKeyFor(call)
	return key != "" && (s.explicit || s.allowed[key])
}
func canonicalCall(call llm.ToolCall) string {
	decoder := json.NewDecoder(strings.NewReader(call.Function.Arguments))
	decoder.UseNumber()
	var args any
	if decoder.Decode(&args) != nil {
		return call.Function.Name + ":" + call.Function.Arguments
	}
	var normalize func(any) any
	normalize = func(value any) any {
		switch value := value.(type) {
		case json.Number:
			if number, ok := new(big.Rat).SetString(string(value)); ok {
				return number.RatString()
			}
		case map[string]any:
			for key, item := range value {
				if key == "confirm_duplicate" {
					delete(value, key)
				} else {
					value[key] = normalize(item)
				}
			}
		case []any:
			for i := range value {
				value[i] = normalize(value[i])
			}
		}
		return value
	}
	raw, _ := json.Marshal(normalize(args))
	return call.Function.Name + ":" + string(raw)
}
func withoutDebtConfirmation(call llm.ToolCall, confirmed bool) llm.ToolCall {
	if call.Function.Name != "delete_debt" {
		return call
	}
	var args map[string]json.RawMessage
	if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil || args == nil {
		return call
	}
	args["confirm"] = json.RawMessage(strconv.FormatBool(confirmed))
	raw, _ := json.Marshal(args)
	call.Function.Arguments = string(raw)
	return call
}
func resultObject(result string) map[string]any {
	decoder := json.NewDecoder(strings.NewReader(result))
	decoder.UseNumber()
	var object map[string]any
	if decoder.Decode(&object) != nil || object["error"] != nil {
		return nil
	}
	return object
}
func recordID(record map[string]any) string {
	if id, ok := record["id"].(json.Number); ok {
		if n, err := id.Int64(); err == nil && n > 0 {
			return strconv.FormatInt(n, 10)
		}
	}
	return ""
}
func recordLabel(record map[string]any) string {
	var fields []string
	for _, name := range []string{"name", "counterparty", "comment", "category", "bank", "ticker", "amount", "principal"} {
		if value := record[name]; value != nil {
			fields = append(fields, fmt.Sprint(value))
		}
	}
	return strings.Join(fields, " ")
}
func recordsIn(value any) []map[string]any {
	switch value := value.(type) {
	case []any:
		var records []map[string]any
		for _, item := range value {
			records = append(records, recordsIn(item)...)
		}
		return records
	case map[string]any:
		if recordID(value) != "" {
			return []map[string]any{value}
		}
		var records []map[string]any
		for _, key := range []string{"items", "positions", "lots", "debts", "debt", "deposit", "holding", "expense", "income", "payment", "operation"} {
			if item := value[key]; item != nil {
				records = append(records, recordsIn(item)...)
			}
		}
		return records
	}
	return nil
}
func (s *turnSecurity) observe(call llm.ToolCall, result string) {
	var pending struct {
		Needs bool `json:"needs_confirmation"`
	}
	if call.Function.Name == "delete_debt" && json.Unmarshal([]byte(result), &pending) == nil && pending.Needs {
		if key := deletionKeyFor(call); key != "" {
			s.next.pending[key] = true
			var details struct {
				Counterparty string `json:"counterparty"`
			}
			_ = json.Unmarshal([]byte(result), &details)
			label := "общий долг"
			if details.Counterparty != "" {
				label += " с «" + details.Counterparty + "»"
			}
			s.questions[key] = "Ничего не удалено. Этот долг видит и второй человек. Точно удалить " + label + "? Ответь «да» или «нет»."
		}
	}
	object := resultObject(result)
	if object == nil {
		if strings.HasPrefix(result, "[") {
			decoder := json.NewDecoder(strings.NewReader(result))
			decoder.UseNumber()
			var items []any
			if decoder.Decode(&items) == nil {
				object = map[string]any{"items": items}
			}
		}
		if object == nil {
			return
		}
	}
	if strings.HasPrefix(call.Function.Name, "delete_") {
		s.next.intent = false
		s.next.choices = map[string]string{}
		delete(s.next.pending, deletionKeyFor(call))
		delete(s.next.effects, deletionKeyFor(call))
	}
	reads := map[string]string{"list_expenses": "delete_expense", "list_incomes": "delete_income", "list_credits": "delete_credit", "list_debts": "delete_debt", "list_deposits": "delete_deposit", "get_portfolio": "delete_holding", "list_transfers": "delete_transfer"}
	if tool := reads[call.Function.Name]; tool != "" && s.next.intent && (len(s.next.intentTools) == 0 || s.next.intentTools[tool]) {
		for _, record := range recordsIn(object) {
			key := tool + ":" + recordID(record)
			label := recordLabel(record)
			if len(s.next.choices) < 64 {
				s.next.choices[key] = label
			}
			if s.selector != "" && !deletionReply(s.selector) && selectionMatches(s.selector, label) {
				s.allowed[key] = true
			}
		}
	}
	created := map[string]string{"add_expense": "delete_expense", "add_income": "delete_income", "add_debt": "delete_debt", "add_credit": "delete_credit", "add_holding": "delete_holding", "sell_holding": "delete_holding_sale", "add_deposit": "delete_deposit", "add_transfer": "delete_transfer"}
	if tool := created[call.Function.Name]; tool != "" {
		var value any = object
		if call.Function.Name == "add_transfer" {
			value = object["transfer"]
			var transfer recordedTransfer
			if json.Unmarshal([]byte(result), &transfer) == nil && transfer.Transfer.ID > 0 {
				if s.transfers == nil {
					s.transfers = map[transferKey]bool{}
				}
				s.transfers[savedTransferKey(transfer.Transfer)] = true
			}
		}
		for _, record := range recordsIn(value) {
			s.next.effects[tool+":"+recordID(record)] = true
		}
	}
	if call.Function.Name == "repay_debt" {
		if payment, ok := object["payment"].(map[string]any); ok {
			if id := recordID(payment); id != "" {
				s.next.effects["delete_debt_payment:"+id] = true
			}
		}
	}
	if call.Function.Name == "split_bill" {
		if expense, ok := object["expense"].(map[string]any); ok {
			if id := recordID(expense); id != "" {
				s.next.effects["delete_expense:"+id] = true
			}
		}
		for _, record := range recordsIn(object["debts"]) {
			s.next.effects["delete_debt:"+recordID(record)] = true
		}
	}
}
func (a *Agent) runCalls(ctx context.Context, userID int64, calls []llm.ToolCall) ([]llm.Message, []llm.ToolCall, []llm.Message) {
	results := make([]llm.Message, len(calls))
	var freshCalls []llm.ToolCall
	var freshResults []llm.Message
	state := securityFrom(ctx)
	for i := 0; i < len(calls); {
		if state != nil && state.transferReply != "" {
			for j := i; j < len(calls); j++ {
				results[j] = llm.Message{Role: "tool", ToolCallID: calls[j].ID, Content: toolError(errors.New(state.transferReply))}
			}
			break
		}
		if choice := balanceChoiceFrom(ctx); choice != nil && choice.Name != "" {
			for j := i; j < len(calls); j++ {
				results[j] = llm.Message{Role: "tool", ToolCallID: calls[j].ID, Content: toolError(errors.New("сначала выбери способ изменения баланса"))}
			}
			break
		}
		if _, write := writeTools[calls[i].Function.Name]; write {
			if state != nil && state.exchange && (calls[i].Function.Name != "add_transfer" || len(state.transfers) != 0) {
				results[i] = llm.Message{Role: "tool", ToolCallID: calls[i].ID, Content: encoded(map[string]bool{"transfer_only": true})}
				i++
				continue
			}
			result, replayed := a.executeOnce(ctx, userID, calls[i])
			results[i] = llm.Message{Role: "tool", ToolCallID: calls[i].ID, Content: result}
			if !replayed {
				freshCalls = append(freshCalls, calls[i])
				freshResults = append(freshResults, results[i])
			}
			i++
			continue
		}
		end := i
		for end < len(calls) {
			if _, write := writeTools[calls[end].Function.Name]; write {
				break
			}
			end++
		}
		var wg sync.WaitGroup
		for j := i; j < end; j++ {
			wg.Add(1)
			go func(j int) {
				defer wg.Done()
				results[j] = llm.Message{Role: "tool", ToolCallID: calls[j].ID, Content: a.runTool(ctx, userID, calls[j])}
			}(j)
		}
		wg.Wait()
		if state != nil {
			for j := i; j < end; j++ {
				state.observe(calls[j], results[j].Content)
			}
		}
		i = end
	}
	return results, freshCalls, freshResults
}

func (a *Agent) depositEventSnapshot(ctx context.Context, userID int64, call llm.ToolCall) map[int64]bool {
	if call.Function.Name != "deposit_operation" || a.investments == nil {
		return nil
	}
	var args struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil {
		return nil
	}
	deposits, err := a.investments.ListDeposits(ctx, &userID)
	if err != nil {
		return nil
	}
	for _, deposit := range deposits {
		if deposit.ID == args.ID {
			seen := map[int64]bool{}
			for _, event := range deposit.Events {
				seen[event.ID] = true
			}
			return seen
		}
	}
	return nil
}
func (s *turnSecurity) observeDepositEffect(before map[int64]bool, result string) {
	if before == nil {
		return
	}
	object := resultObject(result)
	if object == nil {
		return
	}
	var added []string
	for _, event := range recordsIn(object["events"]) {
		id := recordID(event)
		n, err := strconv.ParseInt(id, 10, 64)
		if err == nil && !before[n] {
			added = append(added, id)
		}
	}
	if len(added) == 1 {
		s.next.effects["delete_deposit_operation:"+added[0]] = true
	}
}

func (s *turnSecurity) confirmationQuestion() string {
	if len(s.next.pending) != 1 {
		return ""
	}
	for key := range s.next.pending {
		return s.questions[key]
	}
	return ""
}
