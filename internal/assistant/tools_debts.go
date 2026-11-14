package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var debtDirections = names([]domain.DebtDirection{domain.OwedToMe, domain.IOwe})

var addDebtTool = tool{
	spec: function("add_debt", "Записать долг: пользователь дал в долг или сам взял в долг", objectSchema(map[string]jsonSchema{
		"direction":         {Type: "string", Enum: debtDirections, Description: "owed_to_me — пользователь дал в долг, ему должны; i_owe — пользователь взял в долг, должен он"},
		"counterparty":      {Type: "string", Description: "С кем долг, в именительном падеже: «Васе», «у Васи» — Вася; «маме» — Мама"},
		"amount":            {Type: "number", Description: "Сумма долга в валюте currency"},
		"currency":          {Type: "string", Description: "Код явно указанной валюты долга: RUB, GEL для лари, USD, EUR… Если валюту не назвали, пропусти поле"},
		"lent_at":           {Type: "string", Description: "Когда дали или взяли в долг, YYYY-MM-DD"},
		"due_at":            {Type: "string", Description: "До какого числа обещали вернуть, YYYY-MM-DD; только если пользователь назвал срок"},
		"comment":           {Type: "string", Description: "За что или на что долг, если сказано"},
		"money_account":     {Type: "string", Description: "Счёт или карта, через которые прошли деньги долга и пойдут возвраты, только если пользователь назвал («на TBC», «с основной»); иначе не передавай — выберется по валюте долга"},
		"confirm_duplicate": {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
		"same_person":       {Type: "boolean", Description: "Передавай только после ответа пользователя на вопрос, тот ли это человек, с которым уже есть общий долг: true — тот же, false — другой"},
	}, "direction", "counterparty", "amount")),
	run: (*Agent).addDebt,
}

var splitBillTool = tool{
	spec: function("split_bill", "Поделить поровну счёт, который заплатил пользователь: его доля записывается расходом, на каждого другого участника — долг, который пользователь отправит ему кнопками", objectSchema(map[string]jsonSchema{
		"total":             {Type: "number", Description: "Вся сумма чека в валюте currency"},
		"people":            {Type: "integer", Description: "Сколько человек делят счёт вместе с пользователем: «на троих» — 3, «пополам» — 2"},
		"shared":            {Type: "number", Description: "Только если поровну делится не весь чек: часть, которую делят все people («ещё 8 лари на троих» — 8)"},
		"extra":             {Type: "array", Items: &jsonSchema{Type: "number"}, Description: "Только если у остальных участников есть свои суммы сверх равной доли («Володя и Самвел должны по 9» — [9, 9]): по числу на каждого, без пользователя"},
		"currency":          {Type: "string", Description: "Код явно указанной валюты счёта: RUB, GEL для лари, USD, EUR… Если валюту не назвали, пропусти поле"},
		"category":          {Type: "string", Enum: expenseCategories, Description: "Категория доли пользователя"},
		"comment":           {Type: "string", Description: "За что счёт: «такси»"},
		"spent_at":          {Type: "string", Description: "YYYY-MM-DD"},
		"account":           accountParameter,
		"confirm_duplicate": {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
	}, "total", "people", "category")),
	run: (*Agent).splitBill,
}

var listDebtsTool = tool{
	spec: function("list_debts", "Долги пользователя с полными итогами. Для поиска укажи counterparty; страницы limit/offset. Подробности и возвраты одного долга — id, страницы возвратов payment_offset", objectSchema(map[string]jsonSchema{
		"include_closed": {Type: "boolean", Description: "true — также возвращённые долги"},
		"counterparty":   {Type: "string", Description: "Имя человека или его имя Telegram; фильтр проверяет все записи"},
		"id":             {Type: "integer", Description: "Детали конкретного долга с возвратами"},
		"limit":          {Type: "integer", Description: "Размер страницы, по умолчанию 20, максимум 50"},
		"offset":         {Type: "integer", Description: "Смещение следующей страницы из next_offset"},
		"payment_offset": {Type: "integer", Description: "Для id: смещение страницы возвратов, по умолчанию последние"},
	})),
	run: (*Agent).listDebts,
}

var repayDebtTool = tool{
	spec: function("repay_debt", "Отметить возврат долга целиком или частично; id бери из list_debts", objectSchema(map[string]jsonSchema{
		"id":                {Type: "integer"},
		"amount":            {Type: "number", Description: "Сколько вернули в валюте долга; не передавай, если вернули весь остаток"},
		"all_debts":         {Type: "boolean", Description: "true — вернули сразу по всем долгам этого человека (id — любой из них): сумма гасит его долги от старых к новым"},
		"paid_at":           {Type: "string", Description: "Когда вернули, YYYY-MM-DD"},
		"comment":           {Type: "string"},
		"confirm_duplicate": {Type: "boolean", Description: "true только после подтверждения пользователя, что нужен ещё один такой же возврат"},
	}, "id")),
	run: (*Agent).repayDebt,
}

var updateDebtTool = tool{
	spec: function("update_debt", "Изменить долг текущего пользователя: с кем, сумму, дату, срок возврата, комментарий", objectSchema(map[string]jsonSchema{
		"id":            {Type: "integer"},
		"counterparty":  {Type: "string", Description: "Как пользователь называет второго человека, в именительном падеже; меняет только его собственное название"},
		"amount":        {Type: "number", Description: "Полная сумма долга в валюте долга или в currency"},
		"currency":      {Type: "string", Description: "Исправить ошибочно указанную валюту: суммы не пересчитываются; нельзя, если уже были возвраты"},
		"lent_at":       {Type: "string", Description: "YYYY-MM-DD"},
		"due_at":        {Type: "string", Description: "YYYY-MM-DD"},
		"comment":       {Type: "string"},
		"money_account": {Type: "string", Description: "Перенести деньги долга на счёт с этим названием, если пользователь просит; «Основной» — на основной"},
	}, "id")),
	run: (*Agent).updateDebt,
}

var deleteDebtTool = tool{
	spec: function("delete_debt", "Удалить долг текущего пользователя вместе с его возвратами", objectSchema(map[string]jsonSchema{
		"id":      {Type: "integer"},
		"confirm": {Type: "boolean", Description: "true только после того, как пользователь подтвердил удаление общего долга, который видит и второй человек"},
	}, "id")),
	run: (*Agent).deleteDebt,
}

var sendDebtTool = tool{
	spec: function("send_debt", "Снова показать кнопки выбора, кому отправить сохранённый, но ещё не отправленный долг: id бери из unsent в list_debts", objectSchema(map[string]jsonSchema{
		"id": {Type: "integer"},
	}, "id")),
	run: (*Agent).sendDebt,
}

func offeredDebtIDs(calls []llm.ToolCall, results []llm.Message) []int64 {
	var ids []int64
	for i, call := range calls {
		if call.Function.Name != "send_debt" || i >= len(results) {
			continue
		}
		var result struct {
			ID     int64             `json:"id"`
			Status domain.DebtStatus `json:"status"`
		}
		if json.Unmarshal([]byte(results[i].Content), &result) == nil && result.ID > 0 && result.Status == domain.DebtPersonal {
			ids = append(ids, result.ID)
		}
	}
	return ids
}

func (a *Agent) sendDebt(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	d, err := a.debts.Get(ctx, in.ID, userID)
	if err != nil {
		return toolError(err)
	}
	if d.Status != domain.DebtPersonal || d.CreatedBy != userID {
		return toolError(fmt.Errorf("%w: этот долг уже отправлен или его записал другой человек", domain.ErrValidation))
	}
	return encoded(d)
}

var deleteDebtPaymentTool = tool{
	spec: function("delete_debt_payment", "Удалить ошибочно записанный возврат долга; id возврата бери из payments в list_debts", objectSchema(map[string]jsonSchema{
		"id": {Type: "integer"},
	}, "id")),
	run: (*Agent).deleteDebtPayment,
}

type addDebtArgs struct {
	ConfirmDuplicate bool                 `json:"confirm_duplicate"`
	SamePerson       *bool                `json:"same_person"`
	Direction        domain.DebtDirection `json:"direction"`
	Counterparty     string               `json:"counterparty"`
	Amount           json.RawMessage      `json:"amount"`
	Currency         string               `json:"currency"`
	LentAt           *string              `json:"lent_at"`
	DueAt            *string              `json:"due_at"`
	Comment          string               `json:"comment"`
	MoneyAccount     string               `json:"money_account"`
}

func (a *Agent) addDebt(ctx context.Context, userID int64, raw string) string {
	var in addDebtArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	amount, err := domain.ParseMoneyJSON(in.Amount)
	if err != nil {
		return toolError(err)
	}
	lent, err := parseToolDate(in.LentAt, a.expenses)
	if err != nil {
		return toolError(err)
	}
	due, err := a.optionalDate(in.DueAt)
	if err != nil {
		return toolError(err)
	}
	if in.Currency, err = a.operationCurrency(ctx, userID, in.Currency, in.MoneyAccount); err != nil {
		return currencyError(err)
	}
	if direction, ok := debtDirection(ctx); ok {
		in.Direction = direction
	}
	account, err := a.accountID(ctx, userID, in.MoneyAccount)
	if err != nil {
		return toolError(err)
	}
	d, err := a.debts.Create(ctx, domain.CreateDebt{UserID: userID, Direction: in.Direction, Counterparty: in.Counterparty, Amount: amount, Currency: in.Currency, LentAt: lent, DueAt: due, Comment: in.Comment, AllowDuplicate: in.ConfirmDuplicate, SamePerson: in.SamePerson, AccountID: account})
	if err != nil {
		return writeError(err)
	}
	return encoded(d)
}

type splitBillArgs struct {
	ConfirmDuplicate bool              `json:"confirm_duplicate"`
	Total            json.RawMessage   `json:"total"`
	People           int               `json:"people"`
	Shared           json.RawMessage   `json:"shared"`
	Extra            []json.RawMessage `json:"extra"`
	Currency         string            `json:"currency"`
	Category         domain.Category   `json:"category"`
	Comment          string            `json:"comment"`
	SpentAt          *string           `json:"spent_at"`
	Account          string            `json:"account"`
}

type splitBillResult struct {
	Expense  domain.Expense `json:"expense"`
	People   int            `json:"people"`
	Shares   []domain.Money `json:"shares"`
	OwnShare domain.Money   `json:"own_share"`
	Currency string         `json:"currency"`
	Debts    []domain.Debt  `json:"debts"`
	Next     string         `json:"next"`
}

const splitNext = "Расход в expense записан в рублях по курсу, own_share — доля пользователя в валюте счёта. Скажи коротко: его доля записана расходом, остальные должны суммы из shares (по одной на человека); долги нужно отправить каждому по очереди кнопками внизу «🕒 Недавние» или «👤 Из контактов», и они появятся после подтверждения. Ничего не пересчитывай сам."

// splitBill записывает долю пользователя расходом и долги остальных участников. Если что-то не записалось,
// уже созданные записи удаляются: счёт делится целиком или не делится совсем.
func (a *Agent) splitBill(ctx context.Context, userID int64, raw string) string {
	if a.debts == nil {
		return toolError(fmt.Errorf("долги недоступны"))
	}
	var in splitBillArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	total, err := domain.ParseMoneyJSON(in.Total)
	if err != nil {
		return toolError(err)
	}
	var shared domain.Money
	if len(in.Shared) > 0 && string(in.Shared) != "null" {
		if shared, err = domain.ParseMoneyOrZeroJSON(in.Shared); err != nil {
			return toolError(err)
		}
	}
	extra := make([]domain.Money, 0, len(in.Extra))
	for _, raw := range in.Extra {
		value, err := domain.ParseMoneyOrZeroJSON(raw)
		if err != nil {
			return toolError(err)
		}
		extra = append(extra, value)
	}
	shares, own, err := domain.SplitBill(total, shared, in.People, extra)
	if err != nil {
		return toolError(err)
	}
	date, err := parseToolDate(in.SpentAt, a.expenses)
	if err != nil {
		return toolError(err)
	}
	if in.Currency, err = a.operationCurrency(ctx, userID, in.Currency, in.Account); err != nil {
		return currencyError(err)
	}
	account, err := a.accountID(ctx, userID, in.Account)
	if err != nil {
		return toolError(err)
	}
	result := splitBillResult{People: in.People, Shares: shares, OwnShare: own, Currency: in.Currency}
	separate := false
	// Доли называются «Участник N», пока их не отправят: после отправки долг называется по тому, кто его
	// получил, поэтому порядок выбора людей не важен и имена не перепутаются.
	err = a.expenses.Atomic(ctx, func(txCtx context.Context) error {
		e, err := a.expenses.Create(txCtx, domain.CreateExpense{UserID: userID, Amount: own, Category: in.Category, SpentAt: date, Comment: in.Comment, Currency: in.Currency, AccountID: account, AllowDuplicate: in.ConfirmDuplicate})
		if err != nil {
			return err
		}
		result.Expense = e
		for i := 1; i < in.People; i++ {
			d, err := a.debts.Create(txCtx, domain.CreateDebt{UserID: userID, Direction: domain.OwedToMe, Counterparty: domain.SplitPlaceholder(i), Amount: shares[i-1], Currency: in.Currency, LentAt: date, Comment: in.Comment, AllowDuplicate: in.ConfirmDuplicate, SamePerson: &separate, AccountID: account})
			if err != nil {
				return err
			}
			result.Debts = append(result.Debts, d)
			result.Currency = d.Currency
		}
		return nil
	})
	if err != nil {
		if !a.expenses.Transactional() && result.Expense.ID != 0 {
			a.undoSplit(ctx, userID, result.Expense.ID, result.Debts)
		}
		return writeError(err)
	}
	result.Next = splitNext
	return encoded(result)
}

func (a *Agent) undoSplit(ctx context.Context, userID, expenseID int64, debts []domain.Debt) {
	for _, d := range debts {
		if _, err := a.debts.Delete(ctx, d.ID, userID); err != nil {
			a.logger.Error("не удалось откатить долг поделённого счёта", "user_id", userID, "debt_id", d.ID, "error", err)
		}
	}
	if _, err := a.expenses.Delete(ctx, expenseID, &userID); err != nil {
		a.logger.Error("не удалось откатить расход поделённого счёта", "user_id", userID, "expense_id", expenseID, "error", err)
	}
}

func (a *Agent) listDebts(ctx context.Context, userID int64, raw string) string {
	var in debtListArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	if in.Limit == 0 {
		in.Limit = 20
	}
	if in.ID < 0 || in.Limit < 1 || in.Limit > 50 || in.Offset < 0 || in.Offset > 1_000_000 || in.PaymentOffset != nil && *in.PaymentOffset < 0 {
		return toolError(fmt.Errorf("неверная страница долгов"))
	}
	if in.ID > 0 {
		d, err := a.debts.Get(ctx, in.ID, userID)
		if err != nil {
			return toolError(err)
		}
		start := max(0, len(d.Payments)-in.Limit)
		if in.PaymentOffset != nil {
			start = min(*in.PaymentOffset, len(d.Payments))
		}
		end := min(start+in.Limit, len(d.Payments))
		out := map[string]any{"debt": debtView(d), "payments": d.Payments[start:end], "payments_total_count": len(d.Payments), "payments_more": start > 0 || end < len(d.Payments), "payment_offset": start}
		if end < len(d.Payments) {
			out["next_payment_offset"] = end
		}
		if start > 0 {
			out["previous_payment_offset"] = max(0, start-in.Limit)
		}
		return encoded(out)
	}
	list, err := a.debts.List(ctx, domain.DebtFilter{UserID: userID, IncludeClosed: in.IncludeClosed})
	if err != nil {
		return toolError(err)
	}
	aliases, err := a.personAliases(ctx, userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(debtListView(list, in, userID, aliases))
}

type repayDebtArgs struct {
	ConfirmDuplicate bool            `json:"confirm_duplicate"`
	ID               int64           `json:"id"`
	Amount           json.RawMessage `json:"amount"`
	AllDebts         bool            `json:"all_debts"`
	PaidAt           *string         `json:"paid_at"`
	Comment          string          `json:"comment"`
}

func (a *Agent) repayDebt(ctx context.Context, userID int64, raw string) string {
	var in repayDebtArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	var amount domain.Money
	if len(in.Amount) > 0 && string(in.Amount) != "null" {
		value, err := domain.ParseMoneyOrZeroJSON(in.Amount)
		if err != nil {
			return toolError(err)
		}
		amount = value
	}
	paid, err := parseToolDate(in.PaidAt, a.expenses)
	if err != nil {
		return toolError(err)
	}
	anchor, names, err := a.debtPerson(ctx, userID, in.ID)
	if err != nil {
		return toolError(err)
	}
	if stated, ok := statedRepayment(userText(ctx), recentText(ctx), anchor.Currency, names...); ok && stated != amount {
		if repeatedMismatch(ctx, anchor, userID) {
			return toolError(fmt.Errorf("ничего не записано: сумма для «%s» снова не совпала с названной пользователем (%s %s). Не вызывай repay_debt для этого человека ещё раз: спроси пользователя, сколько он вернул «%s», а остальное из сообщения запиши как обычно", anchor.Counterparty, stated, anchor.Currency, anchor.Counterparty))
		}
		return toolError(fmt.Errorf("ничего не записано: для «%s» пользователь назвал сумму %s %s. Повтори repay_debt с amount=%s, а если у этого человека несколько долгов — ещё и с all_debts=true", anchor.Counterparty, stated, anchor.Currency, stated))
	}
	if !in.AllDebts && amount == 0 && saysAllRepaid(recentText(ctx)) && !mentionsName(recentText(ctx), commentWords(anchor.Comment)...) {
		count, err := a.openDebtsWith(ctx, userID, anchor)
		if err != nil {
			return toolError(err)
		}
		in.AllDebts = count > 1
	}
	if in.AllDebts {
		if !mentionsName(recentText(ctx), names...) {
			return toolError(fmt.Errorf("ничего не записано: долг %d — это долг «%s», а пользователь этого человека не называл. Найди через list_debts долг того, кого назвал пользователь, и повтори с его id", in.ID, anchor.Counterparty))
		}
		result, err := a.debts.RepayAll(ctx, domain.RepayAll{UserID: userID, DebtID: in.ID, Amount: amount, Currency: mentionedCurrency(userText(ctx)), PaidAt: paid, Comment: in.Comment, AllowDuplicate: in.ConfirmDuplicate})
		if err != nil {
			return writeError(err)
		}
		return encoded(result)
	}
	payment, d, err := a.debts.Repay(ctx, domain.CreateDebtPayment{UserID: userID, DebtID: in.ID, Amount: amount, Currency: mentionedCurrency(userText(ctx)), PaidAt: paid, Comment: in.Comment, AllowDuplicate: in.ConfirmDuplicate})
	if err != nil {
		return writeError(err)
	}
	return encoded(map[string]any{"debt": d, "payment": payment})
}

type repayMismatchesKey struct{}

// repayMismatches — по каким людям в этом сообщении проверка суммы возврата уже отказывала.
type repayMismatches struct {
	mu     sync.Mutex
	people map[string]bool
}

func withRepayMismatches(ctx context.Context) context.Context {
	return context.WithValue(ctx, repayMismatchesKey{}, &repayMismatches{people: map[string]bool{}})
}

// repeatedMismatch отмечает отказ по человеку из долга и говорит, был ли такой отказ раньше в этом сообщении.
func repeatedMismatch(ctx context.Context, d domain.Debt, userID int64) bool {
	seen, ok := ctx.Value(repayMismatchesKey{}).(*repayMismatches)
	if !ok {
		return false
	}
	person := strings.ToLower(d.Counterparty)
	if other := d.Other(userID); other != 0 {
		person = strconv.FormatInt(other, 10)
	}
	seen.mu.Lock()
	defer seen.mu.Unlock()
	repeated := seen.people[person]
	seen.people[person] = true
	return repeated
}

func (a *Agent) debtPerson(ctx context.Context, userID, id int64) (domain.Debt, []string, error) {
	anchor, err := a.debts.Get(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, nil, err
	}
	aliases, err := a.personAliases(ctx, userID)
	if err != nil {
		return domain.Debt{}, nil, err
	}
	names := append([]string{anchor.Counterparty, anchor.Account}, aliases[anchor.Other(userID)]...)
	return anchor, names, nil
}

func (a *Agent) personAliases(ctx context.Context, userID int64) (map[int64][]string, error) {
	list, err := a.debts.List(ctx, domain.DebtFilter{UserID: userID, IncludeClosed: true})
	if err != nil {
		return nil, err
	}
	aliases := map[int64][]string{}
	seen := map[int64]map[string]bool{}
	for _, d := range append(append(append([]domain.Debt(nil), list.Items...), list.Outgoing...), list.Invites...) {
		other := d.Other(userID)
		if other == 0 {
			continue
		}
		if seen[other] == nil {
			seen[other] = map[string]bool{}
		}
		for _, name := range []string{d.Counterparty, d.Account} {
			key := strings.ToLower(strings.TrimSpace(name))
			if key != "" && !seen[other][key] {
				seen[other][key] = true
				aliases[other] = append(aliases[other], strings.TrimSpace(name))
			}
		}
	}
	return aliases, nil
}

func (a *Agent) openDebtsWith(ctx context.Context, userID int64, anchor domain.Debt) (int, error) {
	other := anchor.Other(userID)
	if other == 0 || anchor.Status != domain.DebtConfirmed {
		return 0, nil
	}
	list, err := a.debts.List(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		return 0, err
	}
	count := 0
	for _, d := range list.Items {
		if d.Other(userID) == other && d.Status == domain.DebtConfirmed && d.Direction == anchor.Direction && d.Currency == anchor.Currency && d.Remaining-d.Unconfirmed > 0 {
			count++
		}
	}
	return count, nil
}

func commentWords(comment string) []string {
	var words []string
	for _, word := range strings.FieldsFunc(strings.ToLower(comment), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(word)) >= 5 && word != "сумма" && word != "сумму" {
			words = append(words, word)
		}
	}
	return words
}

type updateDebtArgs struct {
	ID           int64           `json:"id"`
	Counterparty *string         `json:"counterparty"`
	Amount       json.RawMessage `json:"amount"`
	Currency     string          `json:"currency"`
	LentAt       *string         `json:"lent_at"`
	DueAt        *string         `json:"due_at"`
	Comment      *string         `json:"comment"`
	MoneyAccount string          `json:"money_account"`
}

func (a *Agent) updateDebt(ctx context.Context, userID int64, raw string) string {
	var in updateDebtArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	update := domain.UpdateDebt{Counterparty: in.Counterparty, Comment: in.Comment, Currency: in.Currency}
	if len(in.Amount) > 0 && string(in.Amount) != "null" {
		amount, err := domain.ParseMoneyJSON(in.Amount)
		if err != nil {
			return toolError(err)
		}
		update.Amount = &amount
	}
	var err error
	if update.LentAt, err = a.optionalDate(in.LentAt); err != nil {
		return toolError(err)
	}
	if update.DueAt, err = a.optionalDate(in.DueAt); err != nil {
		return toolError(err)
	}
	account, err := a.accountID(ctx, userID, in.MoneyAccount)
	if err != nil {
		return toolError(err)
	}
	var d domain.Debt
	// Счёт стороны меняется отдельным изменением: он касается только денег пользователя.
	if account != nil {
		if d, err = a.debts.Update(ctx, in.ID, userID, domain.UpdateDebt{AccountID: account}); err != nil {
			return toolError(err)
		}
	}
	if update != (domain.UpdateDebt{}) || account == nil {
		if d, err = a.debts.Update(ctx, in.ID, userID, update); err != nil {
			return toolError(err)
		}
	}
	return encoded(d)
}

func (a *Agent) deleteDebt(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID      int64 `json:"id"`
		Confirm bool  `json:"confirm"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	if !in.Confirm {
		current, err := a.debts.Get(ctx, in.ID, userID)
		if err != nil {
			return toolError(err)
		}
		if current.Status == domain.DebtConfirmed {
			return encoded(map[string]any{
				"error":              "долг «" + current.Counterparty + "» общий, удаление нужно подтвердить",
				"needs_confirmation": true,
				"counterparty":       current.Counterparty,
				"account":            current.Account,
				"action":             deleteSharedInstruction,
			})
		}
	}
	d, err := a.debts.Delete(ctx, in.ID, userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"deleted": true, "debt": d})
}

func (a *Agent) deleteDebtPayment(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	payment, d, err := a.debts.DeletePayment(ctx, in.ID, userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"deleted": true, "debt": d, "payment": payment})
}

func (a *Agent) optionalDate(value *string) (*time.Time, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}
	date, err := a.expenses.ParseDate(strings.TrimSpace(*value))
	if err != nil {
		return nil, err
	}
	return &date, nil
}
