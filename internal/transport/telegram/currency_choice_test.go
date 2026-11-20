package telegram

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type currencyRoundTripper struct {
	handler http.Handler
}

func (rt currencyRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	rt.handler.ServeHTTP(w, r)
	res := w.Result()
	res.Request = r
	return res, nil
}

type currencyTestLLM struct {
	reply llm.Message
}

func (c *currencyTestLLM) Chat(context.Context, []llm.Message, []llm.Tool) (llm.Message, error) {
	return c.reply, nil
}

type currencyTestInputStore map[int64]domain.InputCurrency

func (s currencyTestInputStore) InputCurrency(_ context.Context, userID int64, _ bool) (domain.InputCurrency, error) {
	return s[userID], nil
}

func (s currencyTestInputStore) SetInputCurrency(_ context.Context, userID int64, setting domain.InputCurrency) error {
	s[userID] = setting
	return nil
}

type currencyTestRates struct{}

func (currencyTestRates) Rate(_ context.Context, _ string, _ time.Time) (domain.Price, error) {
	return 3_000_000_000, nil
}

type currencyTestAccounts struct {
	budget.AccountRepository
	accounts []domain.AccountTotals
}

func (a *currencyTestAccounts) ListAccounts(_ context.Context, userID *int64) ([]domain.AccountTotals, error) {
	var out []domain.AccountTotals
	for _, item := range a.accounts {
		if userID == nil || item.UserID == *userID {
			out = append(out, item)
		}
	}
	return out, nil
}

func (a *currencyTestAccounts) GetAccount(_ context.Context, id int64, userID *int64) (domain.Account, error) {
	for _, item := range a.accounts {
		if item.ID == id && (userID == nil || item.UserID == *userID) {
			return item.Account, nil
		}
	}
	return domain.Account{}, domain.ErrAccountNotFound
}

func (a *currencyTestAccounts) CreateAccount(_ context.Context, in domain.CreateAccount) (domain.Account, error) {
	acc := domain.Account{ID: int64(len(a.accounts) + 1), UserID: in.UserID, Name: in.Name, Currency: in.Currency}
	a.accounts = append(a.accounts, domain.AccountTotals{Account: acc})
	return acc, nil
}

type currencyTestEnv struct {
	fake     *fakeTelegram
	client   *bot.Bot
	handler  *Handler
	expenses *budget.Service
	settings currencyTestInputStore
	accounts *currencyTestAccounts
}

func newCurrencyTestEnv(t *testing.T, initial domain.InputCurrency) *currencyTestEnv {
	t.Helper()
	fake := &fakeTelegram{forbidden: map[string]bool{}, broken: map[string]bool{}}
	client, err := bot.New(
		"123:test",
		bot.WithServerURL("http://telegram.test"),
		bot.WithSkipGetMe(),
		bot.WithHTTPClient(time.Minute, &http.Client{Transport: currencyRoundTripper{handler: fake}}),
	)
	if err != nil {
		t.Fatal(err)
	}
	userID := int64(7)
	accounts := &currencyTestAccounts{
		accounts: []domain.AccountTotals{
			{Account: domain.Account{ID: 1, UserID: userID, Name: "TBC", Currency: "GEL"}},
			{Account: domain.Account{ID: 2, UserID: userID, Name: "BOG", Currency: "GEL"}},
		},
	}
	settings := currencyTestInputStore{userID: initial}
	store := memory.New()
	expenses := budget.New(store, time.UTC).WithRates(currencyTestRates{}).WithAccounts(accounts).WithInputCurrency(settings)
	model := &currencyTestLLM{
		reply: llm.Message{
			Role: "assistant",
			ToolCalls: []llm.ToolCall{{
				ID:       "call-1",
				Type:     "function",
				Function: llm.Function{Name: "add_expense", Arguments: `{"amount":5,"category":"продукты","comment":"кофе"}`},
			}},
		},
	}
	handler := New(assistant.New(model, expenses, time.UTC), expenses, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return &currencyTestEnv{
		fake:     fake,
		client:   client,
		handler:  handler,
		expenses: expenses,
		settings: settings,
		accounts: accounts,
	}
}

func (e *currencyTestEnv) sendMessage(userID int64, text string) {
	e.handler.Handle(context.Background(), e.client, &models.Update{
		Message: &models.Message{
			ID:   len(e.fake.calls) + 1,
			From: &models.User{ID: userID, FirstName: "Test"},
			Chat: models.Chat{ID: userID, Type: models.ChatTypePrivate},
			Text: text,
		},
	})
}

func (e *currencyTestEnv) click(userID int64, messageID int, data string) {
	e.handler.Handle(context.Background(), e.client, &models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-" + data,
			From: models.User{ID: userID, FirstName: "Test"},
			Message: models.MaybeInaccessibleMessage{
				Message: &models.Message{
					ID:   messageID,
					Chat: models.Chat{ID: userID, Type: models.ChatTypePrivate},
				},
			},
			Data: data,
		},
	})
}

func extractInlineCallbacks(t *testing.T, replyMarkupJSON string) []string {
	t.Helper()
	var markup models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(replyMarkupJSON), &markup); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, row := range markup.InlineKeyboard {
		for _, btn := range row {
			out = append(out, btn.CallbackData)
		}
	}
	return out
}

func TestCurrencyAndAccountInlineButtonsFlow(t *testing.T) {
	env := newCurrencyTestEnv(t, domain.InputCurrency{Pending: true})
	userID := int64(7)

	env.sendMessage(userID, "кофе 5")
	sent := callsOf(env.fake, "sendMessage")
	if len(sent) != 1 || !strings.Contains(sent[0].form["text"], "Капитал → Счета") {
		t.Fatalf("prompt = %+v", sent)
	}
	callbacks := extractInlineCallbacks(t, sent[0].form["reply_markup"])
	var gelCB string
	for _, cb := range callbacks {
		if strings.Contains(cb, ":GEL:1") {
			gelCB = cb
		}
	}
	if gelCB == "" {
		t.Fatalf("no GEL button in %v", callbacks)
	}

	msgID := len(env.fake.calls)
	env.click(99, msgID, gelCB)
	if calls := callsOf(env.fake, "editMessageText"); len(calls) != 0 {
		t.Fatalf("foreign user edited prompt: %+v", calls)
	}

	env.click(userID, msgID, gelCB)
	edits := callsOf(env.fake, "editMessageText")
	if len(edits) != 1 || !strings.Contains(edits[0].form["text"], "GEL") || !strings.Contains(edits[0].form["reply_markup"], "TBC (GEL)") || !strings.Contains(edits[0].form["reply_markup"], "BOG (GEL)") {
		t.Fatalf("card picker edit = %+v", edits)
	}
	var tbcCB string
	for _, cb := range extractInlineCallbacks(t, edits[0].form["reply_markup"]) {
		if strings.HasSuffix(cb, ":1") && strings.HasPrefix(cb, "curacc:") {
			tbcCB = cb
		}
	}
	if tbcCB == "" {
		t.Fatalf("no TBC callback in %s", edits[0].form["reply_markup"])
	}

	env.click(userID, msgID, tbcCB)
	if len(env.accounts.accounts) != 2 {
		t.Fatalf("extra wallet created: %+v", env.accounts.accounts)
	}
	if env.settings[userID].Code != "GEL" || env.settings[userID].AccountID == nil || *env.settings[userID].AccountID != 1 {
		t.Fatalf("setting = %+v", env.settings[userID])
	}
	sent = callsOf(env.fake, "sendMessage")
	if len(sent) < 2 || !strings.Contains(sent[len(sent)-1].form["text"], "<b>−5 ₾ кофе</b>\n( Продукты )") {
		t.Fatalf("final reply = %+v", sent)
	}
	list, err := env.expenses.List(context.Background(), domain.ExpenseFilter{UserID: &userID})
	if err != nil || list.TotalCount != 1 || list.Items[0].AccountID == nil || *list.Items[0].AccountID != 1 {
		t.Fatalf("expenses = %+v, %v", list, err)
	}
}

func TestCurrencyButtonsWithFlagsAndOtherList(t *testing.T) {
	env := newCurrencyTestEnv(t, domain.InputCurrency{Pending: true})
	userID := int64(7)
	env.sendMessage(userID, "кофе 5")
	sent := callsOf(env.fake, "sendMessage")
	if len(sent) != 1 {
		t.Fatalf("prompt = %+v", sent)
	}
	markup := sent[0].form["reply_markup"]
	for _, label := range []string{"🇷🇺 RUB", "🇺🇸 USD", "🇬🇪 GEL", buttonCurrencyOther} {
		if !strings.Contains(markup, label) {
			t.Fatalf("missing %q in %s", label, markup)
		}
	}
	callbacks := extractInlineCallbacks(t, markup)
	if len(callbacks) != 4 {
		t.Fatalf("main callbacks = %v", callbacks)
	}
	var moreCB string
	for _, cb := range callbacks {
		if strings.HasPrefix(cb, "curmore:") {
			moreCB = cb
		}
	}
	msgID := len(env.fake.calls)
	env.click(99, msgID, moreCB)
	if edits := callsOf(env.fake, "editMessageReplyMarkup"); len(edits) != 0 {
		t.Fatalf("foreign user changed the list: %+v", edits)
	}
	env.click(userID, msgID, moreCB)
	edits := callsOf(env.fake, "editMessageReplyMarkup")
	if len(edits) != 1 || !strings.Contains(edits[0].form["reply_markup"], "🇦🇲 AMD") || !strings.Contains(edits[0].form["reply_markup"], buttonCurrencyBack) {
		t.Fatalf("full list = %+v", edits)
	}
	var amdCB, backCB string
	for _, cb := range extractInlineCallbacks(t, edits[0].form["reply_markup"]) {
		if strings.Contains(cb, ":AMD:") {
			amdCB = cb
		}
		if strings.HasPrefix(cb, "curback:") {
			backCB = cb
		}
	}
	env.click(userID, msgID, backCB)
	edits = callsOf(env.fake, "editMessageReplyMarkup")
	if len(edits) != 2 || !strings.Contains(edits[1].form["reply_markup"], "🇷🇺 RUB") {
		t.Fatalf("back = %+v", edits)
	}
	env.click(userID, msgID, amdCB)
	if env.settings[userID].Code != "AMD" {
		t.Fatalf("currency from full list not saved: %+v", env.settings[userID])
	}
}

func TestCurrencyChoiceSetsDefaultAndCommand(t *testing.T) {
	env := newCurrencyTestEnv(t, domain.InputCurrency{Code: ""})
	userID := int64(7)

	env.sendMessage(userID, "кофе 5")
	sent := callsOf(env.fake, "sendMessage")
	if len(sent) != 1 || strings.Contains(sent[0].form["reply_markup"], "Всегда") || !strings.Contains(sent[0].form["text"], "Капитал → Счета") {
		t.Fatalf("prompt = %+v", sent)
	}
	var defaultCB string
	for _, cb := range extractInlineCallbacks(t, sent[0].form["reply_markup"]) {
		if strings.Contains(cb, ":GEL:1") {
			defaultCB = cb
		}
	}
	if defaultCB == "" {
		t.Fatalf("missing default GEL button in %s", sent[0].form["reply_markup"])
	}

	msgID := len(env.fake.calls)
	env.click(userID, msgID, defaultCB)
	edits := callsOf(env.fake, "editMessageText")
	if len(edits) != 1 {
		t.Fatalf("expected card picker edit, got %+v", edits)
	}
	var bogCB string
	for _, cb := range extractInlineCallbacks(t, edits[0].form["reply_markup"]) {
		if strings.HasSuffix(cb, ":2") && strings.HasPrefix(cb, "curacc:") {
			bogCB = cb
		}
	}
	env.click(userID, msgID, bogCB)
	if env.settings[userID].Code != "GEL" || env.settings[userID].AccountID == nil || *env.settings[userID].AccountID != 2 {
		t.Fatalf("first choice did not set default: %+v", env.settings[userID])
	}

	env.fake.reset()
	env.sendMessage(userID, "/currency GEL")
	sent = callsOf(env.fake, "sendMessage")
	if len(sent) != 1 || !strings.Contains(sent[0].form["text"], "Валюта ввода — GEL") {
		t.Fatalf("/currency GEL = %+v", sent)
	}
}

func TestCurrencyCommandAllowsUSDAndUSDTAccounts(t *testing.T) {
	env := newCurrencyTestEnv(t, domain.InputCurrency{Code: ""})
	userID := int64(7)
	env.accounts.accounts = append(env.accounts.accounts,
		domain.AccountTotals{Account: domain.Account{ID: 3, UserID: userID, Name: "IBKR", Currency: "USD"}},
		domain.AccountTotals{Account: domain.Account{ID: 4, UserID: userID, Name: "Bybit", Currency: "USDT"}},
	)

	env.sendMessage(userID, "/currency USD")
	sent := callsOf(env.fake, "sendMessage")
	if len(sent) != 1 || !strings.Contains(sent[0].form["reply_markup"], "IBKR (USD)") || !strings.Contains(sent[0].form["reply_markup"], "Bybit (USDT)") {
		t.Fatalf("/currency USD cards = %+v", sent)
	}
	msgID := len(env.fake.calls)
	for _, cb := range extractInlineCallbacks(t, sent[0].form["reply_markup"]) {
		if strings.HasSuffix(cb, ":4") {
			env.click(userID, msgID, cb)
		}
	}
	if env.settings[userID].Code != "USD" || env.settings[userID].AccountID == nil || *env.settings[userID].AccountID != 4 {
		t.Fatalf("setting = %+v; want USD + account 4", env.settings[userID])
	}
}
