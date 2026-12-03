package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/gift"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestSavedNotificationFailureIsShownToUser(t *testing.T) {
	message := (&Handler{}).userError(domain.ErrSavedButUndelivered, 1, domain.LanguageRussian)
	if !strings.Contains(message, "сохранено") || !strings.Contains(message, "не повторяй") {
		t.Fatalf("message = %q", message)
	}
}

func TestFormatDebtsSplitsDirections(t *testing.T) {
	today := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	soon := domain.Date{Time: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)}
	late := domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}
	next := domain.Date{Time: time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)}
	text := formatDebts(domain.DebtList{
		Items: []domain.Debt{
			{Direction: domain.OwedToMe, Counterparty: "Вася <Петров>", Amount: 800000, Repaid: 300000, Remaining: 500000, DueAt: &soon},
			{Direction: domain.OwedToMe, Counterparty: "Петя", Amount: 150050, Remaining: 150050, DueAt: &late, Comment: "за билеты"},
			{Direction: domain.IOwe, Counterparty: "Мама", Amount: 300000, Remaining: 300000, DueAt: &next},
		},
		OwedToMe: 650050,
		IOwe:     300000,
		Settlements: []domain.DebtSettlement{{
			Counterparty: "Вася <Петров>",
			OwedToMeRUB:  500000,
			IOweRUB:      300000,
			NetRUB:       200000,
		}},
	}, 1, domain.LanguageRussian, today)
	if !strings.HasPrefix(text, "<b>"+textDebtsOwedToMe) {
		t.Fatalf("сводка должна начинаться с суммы долгов: %q", text)
	}
	for _, want := range []string{
		"<b>Мне должны: 6 500,50 ₽</b>\n<b>Я должен: 3 000 ₽</b>",
		"👤 <b>Вася &lt;Петров&gt;</b>\n• 5 000 ₽ из 8 000 ₽, до 15.11\n<b>Итого: мне должны 5 000 ₽</b>",
		"👤 <b>Петя</b>\n• 1 500,50 ₽, до 01.10 ⚠️ срок прошёл · за билеты\n<b>Итого: мне должны 1 500,50 ₽</b>",
		"👤 <b>Мама</b>\n• 3 000 ₽, до 10.01.27\n<b>Итого: с меня 3 000 ₽</b>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
	if !strings.HasSuffix(text, "\n\n"+textDebtsHintFolded) || strings.Contains(text, textDebtsHint) {
		t.Fatalf("hint must be folded at the end when there are debts: %q", text)
	}
	if strings.Count(text, "Итого") != 3 {
		t.Fatalf("each person must have a total: %q", text)
	}
	if got := formatDebts(domain.DebtList{Items: []domain.Debt{{Direction: domain.IOwe, Counterparty: "Мама", Remaining: 100}}, IOwe: 100}, 1, domain.LanguageRussian, today); strings.Contains(got, textDebtsOwedToMe) {
		t.Fatalf("empty direction shown: %q", got)
	}
	if formatDebts(domain.DebtList{}, 1, domain.LanguageRussian, today) != textDebtsEmpty {
		t.Fatal("empty list has no hint")
	}
	if got := formatDebts(domain.DebtList{Outgoing: []domain.Debt{{Status: domain.DebtPending, Counterparty: "Мама", Remaining: 100}}}, 1, domain.LanguageRussian, today); !strings.HasSuffix(got, "\n\n"+textDebtsHint) || strings.Contains(got, "blockquote") {
		t.Fatalf("hint must stay open while there are no debts: %q", got)
	}
}

func TestFormatDebtsShowsCurrencyStatusAndInvites(t *testing.T) {
	today := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	rub := domain.Money(1035000)
	text := formatDebts(domain.DebtList{
		Items: []domain.Debt{
			{CreatedBy: 1, Status: domain.DebtConfirmed, Direction: domain.OwedToMe, Counterparty: "Гиорги", Currency: "GEL", Amount: 50000, Repaid: 20000, Remaining: 30000, RemainingRUB: &rub, Unconfirmed: 10000},
		},
		Outgoing: []domain.Debt{{CreatedBy: 1, Status: domain.DebtPending, Direction: domain.IOwe, Counterparty: "Мама", Currency: "RUB", Amount: 300000, Remaining: 300000}},
		Invites:  []domain.Debt{{Direction: domain.IOwe, Counterparty: "Константин", Currency: "RUB", Amount: 500000, Remaining: 500000}},
		OwedToMe: rub,
		Warning:  "нет курса",
	}, 1, domain.LanguageRussian, today)
	for _, want := range []string{
		"<b>Ждут твоего подтверждения</b>\n• Константин: с тебя 5 000 ₽",
		"<b>Мне должны: ≈ 10 350 ₽</b>",
		"👤 <b>Гиорги</b>\n• 300 ₾ из 500 ₾ (10 350 ₽) · ⏳ возврат 100 ₾ ждёт подтверждения\n<b>Итого: мне должны 300 ₾</b> (10 350 ₽)",
		"⚠️ нет курса",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
	if strings.Contains(text, textDebtsIOwe) || strings.Count(text, "Мама") != 1 || !strings.HasSuffix(text, textDebtsOutgoing+"\n• Мама — 3 000 ₽\n\n"+textDebtsHintFolded) {
		t.Fatalf("debt awaiting confirmation must be listed only among sent ones: %q", text)
	}
}

func TestFormatDebtsSummaryUsesPairNetting(t *testing.T) {
	today := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	me, maxim := int64(1), int64(2)
	rub := func(m domain.Money) *domain.Money { return &m }
	owed := domain.Debt{ID: 1, CreatedBy: me, Status: domain.DebtConfirmed, CreditorID: &me, DebtorID: &maxim,
		Direction: domain.OwedToMe, Counterparty: "Максим", Currency: "GEL", Amount: 3200, Remaining: 3200, RemainingRUB: rub(101485), Comment: "за падл"}
	owe := domain.Debt{ID: 2, CreatedBy: maxim, Status: domain.DebtConfirmed, CreditorID: &maxim, DebtorID: &me,
		Direction: domain.IOwe, Counterparty: "Максим", Currency: "GEL", Amount: 1200, Remaining: 1200, RemainingRUB: rub(38057), Comment: "чек"}
	list := domain.DebtList{Items: []domain.Debt{owed, owe}, OwedToMe: 101485, IOwe: 38057}
	text := formatDebts(list, me, domain.LanguageRussian, today)
	for _, want := range []string{
		"<b>Мне должны: ≈ 634,28 ₽</b>",
		"<b>Я должен: ≈ 0 ₽</b>",
		"👤 <b>Максим</b>\n• мне должны 32 ₾ (1 014,85 ₽) · за падл",
		"• с меня 12 ₾ (380,57 ₽) · чек",
		"[32 ₾ − 12 ₾]\n<b>Итого: мне должны 20 ₾</b> ≈ 634,28 ₽",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
	if strings.Contains(text, "1 014,85 ₽</b>") || strings.Contains(text, "380,57 ₽</b>") {
		t.Fatalf("gross totals shown: %q", text)
	}
	if rows := debtsKeyboard(list, me, domain.LanguageRussian); len(rows) != 0 {
		t.Fatalf("rows for owed net = %+v", rows)
	}
	owed.Direction, owe.Direction = domain.IOwe, domain.OwedToMe
	owed.CreditorID, owe.CreditorID = &maxim, &me
	owed.DebtorID, owe.DebtorID = &me, &maxim
	text = formatDebts(domain.DebtList{Items: []domain.Debt{owed, owe}, OwedToMe: 38057, IOwe: 101485}, me, domain.LanguageRussian, today)
	if !strings.Contains(text, "[32 ₾ − 12 ₾]\n<b>Итого: с меня 20 ₾</b> ≈ 634,28 ₽") {
		t.Fatalf("reverse net = %q", text)
	}
	rows := debtsKeyboard(domain.DebtList{Items: []domain.Debt{owed, owe}}, me, domain.LanguageRussian)
	if len(rows) != 0 {
		t.Fatalf("unexpected debt buttons: %+v", rows)
	}
}

func TestPersonTotalIgnoresOldSettlementsInBreakdown(t *testing.T) {
	current, old := int64(9), int64(4)
	closed := func(direction domain.DebtDirection, amount domain.Money, settlement int64) domain.Debt {
		return domain.Debt{Status: domain.DebtConfirmed, Direction: direction, Counterparty: "Максим", Currency: "GEL", Amount: amount, Repaid: amount,
			Payments: []domain.DebtPayment{{Amount: amount, Confirmed: true, SettlementID: &settlement}}}
	}
	residual := domain.Debt{Status: domain.DebtConfirmed, Direction: domain.IOwe, Counterparty: "Максим", Currency: "GEL", Amount: 2000, Remaining: 2000, SettlementID: &current}
	owed := []domain.Debt{closed(domain.OwedToMe, 17382, old), closed(domain.OwedToMe, 1200, current)}
	owe := []domain.Debt{closed(domain.IOwe, 3200, current), residual}
	got := personTotal(owed, owe, domain.LanguageRussian)
	if want := "[32 ₾ − 12 ₾]\n<b>Итого: с меня 20 ₾</b>"; got != want {
		t.Fatalf("total = %q; want %q", got, want)
	}
}

func TestDebtsKeyboardOffersOnlyAllowedActions(t *testing.T) {
	list := domain.DebtList{
		Invites: []domain.Debt{{ID: 7, Direction: domain.IOwe, Counterparty: "Константин", Remaining: 500000}},
		Items: []domain.Debt{
			{ID: 1, CreatedBy: 5, Status: domain.DebtPersonal, Direction: domain.OwedToMe, Counterparty: "Вася"},
			{ID: 2, CreatedBy: 9, Status: domain.DebtConfirmed, Direction: domain.OwedToMe, Counterparty: "Петя", Payments: []domain.DebtPayment{{ID: 30, Amount: 20000}, {ID: 31, Amount: 100, Confirmed: true}}},
			{ID: 3, CreatedBy: 9, Status: domain.DebtConfirmed, Direction: domain.IOwe, Counterparty: "Мама", Payments: []domain.DebtPayment{{ID: 40, Amount: 100}}},
			{ID: 4, CreatedBy: 5, Status: domain.DebtConfirmed, Direction: domain.OwedToMe, Counterparty: "Света"},
		},
	}
	var got []string
	for _, row := range debtsKeyboard(list, 5, domain.LanguageRussian) {
		for _, button := range row {
			got = append(got, button.CallbackData)
		}
	}
	want := []string{"debt_accept:7:list", "debt_paid:7:list", "debt_reject:7:list", "pay_accept:30:list", "pay_reject:30:list"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("buttons = %v; want %v", got, want)
	}
}

func TestParseCallbackAndInviteToken(t *testing.T) {
	if action, id, list := parseCallback("debt_accept:12:list"); action != cbDebtAccept || id != 12 || !list {
		t.Fatalf("parsed = %q %d %v", action, id, list)
	}
	if action, id, list := parseCallback("credit_paid:42"); action != cbCreditPaid || id != 42 || list {
		t.Fatalf("credit callback parsed = %q %d %v", action, id, list)
	}
	for _, bad := range []string{"", "debt_accept", "debt_accept:-1", "debt_accept:x", "rm:1", "pay_accept:1:list:extra"} {
		if action, _, _ := parseCallback(bad); action != "" {
			t.Fatalf("%q parsed as %q", bad, action)
		}
	}
	if token, ok := inviteToken("/start debt_abc-_9"); !ok || token != "abc-_9" {
		t.Fatalf("token = %q, ok = %v", token, ok)
	}
	for _, text := range []string{"/start", "/start hello", "debt_abc", "/help debt_abc"} {
		if _, ok := inviteToken(text); ok {
			t.Fatalf("%q treated as invite", text)
		}
	}
}

func TestDebtsButtonReadsOwnOpenDebts(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	debts := debt.New(store, time.UTC)
	for _, in := range []domain.CreateDebt{
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000},
		{UserID: 1, Direction: domain.IOwe, Counterparty: "Вернул", Amount: 100000},
		{UserID: 2, Direction: domain.OwedToMe, Counterparty: "Чужой", Amount: 990000},
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Черновик", Amount: 700000},
	} {
		created, err := debts.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if in.Counterparty == "Вернул" {
			if _, _, err := debts.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: created.ID}); err != nil {
				t.Fatal(err)
			}
		}
		if in.Counterparty != "Черновик" {
			partner := int64(3)
			if _, err := store.SetDebtInvite(ctx, created.ID, in.UserID, domain.DebtInvite{InviteeID: &partner}); err != nil {
				t.Fatal(err)
			}
			if _, err := store.AcceptDebtInvite(ctx, created.ID, partner, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	handler := New(nil, budget.New(store, time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil))).WithDebts(debts)
	text, err := handler.menuText(ctx, 1, actionDebts)
	if err != nil || !strings.Contains(text, "👤 <b>Вася</b>\n• 5 000 ₽\n<b>Итого: мне должны 5 000 ₽</b>") || strings.Contains(text, "Чужой") || strings.Contains(text, "Вернул") || strings.Contains(text, "Черновик") || strings.Contains(text, textDebtsIOwe) {
		t.Fatalf("text = %q err = %v", text, err)
	}
	without := New(nil, budget.New(store, time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if text, err := without.menuText(ctx, 1, actionDebts); err != nil || text != textSectionUnavailable {
		t.Fatalf("text = %q err = %v", text, err)
	}
}

type telegramCall struct {
	method string
	form   map[string]string
}

type fakeTelegram struct {
	mu              sync.Mutex
	calls           []telegramCall
	forbidden       map[string]bool
	broken          map[string]bool
	privateForwards map[string]bool
	usernames       map[string]string
	richUnsupported bool
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	form := map[string]string{}
	if err := r.ParseMultipartForm(1 << 20); err == nil {
		for key, values := range r.MultipartForm.Value {
			form[key] = values[0]
		}
	}
	f.mu.Lock()
	f.calls = append(f.calls, telegramCall{method: method, form: form})
	messageID := len(f.calls)
	blocked := method == "sendMessage" && f.forbidden[form["chat_id"]]
	invalid := strings.Contains(form["reply_markup"], `"inline_keyboard":null`)
	down := method == "sendMessage" && f.broken[form["chat_id"]]
	richDown := method == "sendRichMessage" && f.richUnsupported
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case invalid:
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: field \"inline_keyboard\" must be an Array"}`))
	case blocked:
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":403,"description":"Forbidden: bot can't initiate conversation with a user"}`))
	case down:
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":500,"description":"Internal Server Error"}`))
	case richDown:
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: this message is currently not supported on Telegram Web"}`))
	case method == "savePreparedInlineMessage":
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":"prepared-invitation","expiration_date":1893456000}}`))
	case method == "savePreparedKeyboardButton":
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":"prepared-contacts"}}`))
	case method == "answerCallbackQuery" || method == "answerInlineQuery" || method == "answerWidgetQuery" || method == "editMessageWidgetData" || method == "pinChatMessage" || method == "unpinChatMessage" || method == "setMessageReaction" || method == "sendChatAction" || method == "setChatMenuButton":
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	case method == "sendMessage" || method == "sendWidget" || method == "sendRichMessage":
		_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d}}`, messageID)
	case method == "getChat":
		id := form["chat_id"]
		result := fmt.Sprintf(`{"id":%s,"type":"private","has_private_forwards":%t`, id, f.privateForwards[id])
		if name := f.usernames[id]; name != "" {
			result += fmt.Sprintf(`,"username":%q`, name)
		}
		result += "}"
		_, _ = fmt.Fprintf(w, `{"ok":true,"result":%s}`, result)
	default:
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}
}

func (f *fakeTelegram) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

func (f *fakeTelegram) find(t *testing.T, method, chatID, contains string) telegramCall {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, call := range f.calls {
		if call.method == method && (chatID == "" || call.form["chat_id"] == chatID) && strings.Contains(call.form["text"]+call.form["reply_markup"]+call.form["rich_message"], contains) {
			return call
		}
	}
	t.Fatalf("no %s to %s containing %q; calls = %+v", method, chatID, contains, f.calls)
	return telegramCall{}
}

func (f *fakeTelegram) sentTo(chatID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, call := range f.calls {
		if call.method == "sendMessage" && call.form["chat_id"] == chatID {
			count++
		}
	}
	return count
}

type debtBot struct {
	fake    *fakeTelegram
	client  *bot.Bot
	handler *Handler
	debts   *debt.Service
	credits *credit.Service
	store   *memory.Repository
}

type createDebtLLM struct {
	calls int
}

func (c *createDebtLLM) Chat(context.Context, []llm.Message, []llm.Tool) (llm.Message, error) {
	c.calls++
	if c.calls == 1 {
		return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{
			ID: "1", Function: llm.Function{Name: "add_debt", Arguments: `{"direction":"owed_to_me","counterparty":"Костя","amount":80}`},
		}}}, nil
	}
	return llm.Message{Role: "assistant", Content: "Записал долг."}, nil
}

func newDebtBot(t *testing.T) *debtBot {
	t.Helper()
	fake := &fakeTelegram{forbidden: map[string]bool{}, broken: map[string]bool{}}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	store := memory.New()
	debts := debt.New(store, time.UTC).WithNotifier(NewNotifier(client, logger))
	credits := credit.New(store, time.UTC).WithNotifier(NewNotifier(client, logger))
	handler := New(nil, budget.New(store, time.UTC), logger).WithDebts(debts).WithCredits(credits).WithBotUsername("@family_bot")
	if err := store.UpsertUser(context.Background(), 1, "Константин"); err != nil {
		t.Fatal(err)
	}
	return &debtBot{fake: fake, client: client, handler: handler, debts: debts, credits: credits, store: store}
}

func TestCreditPaymentCallbackWritesOnlyForOwnerAndOnce(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	today := time.Date(2027, time.February, 28, 0, 0, 0, 0, time.UTC)
	if _, err := d.credits.Create(ctx, domain.CreateCredit{UserID: 1, Name: "Ипотека", Amount: 3000000, DueDay: 31}); err != nil {
		t.Fatal(err)
	}
	if err := d.store.EnsureDueCreditPayments(ctx, []time.Time{today}, today.Add(10*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := d.store.SetNotificationZone(ctx, 1, "UTC"); err != nil {
		t.Fatal(err)
	}
	payments, err := d.store.ClaimDueCreditPayments(ctx, today, today, today.Add(10*time.Hour), 10)
	if err != nil || len(payments) != 1 {
		t.Fatalf("payments=%+v err=%v", payments, err)
	}
	if err := NewNotifier(d.client, slog.New(slog.NewTextHandler(io.Discard, nil))).NotifyCreditReminders(ctx, 1, payments); err != nil {
		t.Fatal(err)
	}
	d.fake.find(t, "sendMessage", "1", callback(cbCreditPaid, payments[0].ID, false))

	d.press(2, callback(cbCreditPaid, payments[0].ID, false))
	d.fake.find(t, "answerCallbackQuery", "", "платёж")
	userID := int64(1)
	expenses, err := d.store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || expenses.TotalCount != 0 {
		t.Fatalf("foreign callback created expense: %+v err=%v", expenses, err)
	}

	d.press(1, callback(cbCreditPaid, payments[0].ID, false))
	d.fake.find(t, "editMessageText", "1", "Расход 30 000 ₽ записан")
	d.press(1, callback(cbCreditPaid, payments[0].ID, false))
	expenses, err = d.store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || expenses.TotalCount != 1 || expenses.Items[0].Category != domain.CreditCategory {
		t.Fatalf("expenses=%+v err=%v", expenses, err)
	}
}

func TestNewDebtImmediatelyShowsContactPicker(t *testing.T) {
	d := newDebtBot(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := &createDebtLLM{}
	runner := assistant.New(client, budget.New(d.store, time.UTC), time.UTC).WithDebts(d.debts)
	d.handler = New(runner, budget.New(d.store, time.UTC), logger).WithDebts(d.debts).WithBotUsername("@family_bot")

	d.message(1, "Костя должен 80 рублей", nil)

	if client.calls != 2 {
		t.Fatalf("LLM calls = %d; expected tool call and response", client.calls)
	}
	d.fake.find(t, "sendMessage", "1", "Записал долг.")
	choice := d.fake.find(t, "sendMessage", "1", `"text":"👤 Из контактов"`)
	if strings.Contains(choice.form["reply_markup"], buttonRecentPartners) {
		t.Fatalf("empty recent list offered: %s", choice.form["reply_markup"])
	}
	d.fake.find(t, "sendMessage", "1", `"request_users":{"request_id":1`)
}

func TestCreditsMenuConfirmsPaymentsWithoutReminder(t *testing.T) {
	d := newDebtBot(t)
	ctx := t.Context()
	today := d.handler.service.Today()
	for _, in := range []domain.CreateCredit{
		{UserID: 1, Name: "Ипотека", Amount: 3000000, DueDay: today.Day()},
		{UserID: 1, Name: "Рассрочка", Amount: 1000000, DueDay: today.Day()},
		{UserID: 2, Name: "Чужой кредит", Amount: 200, DueDay: today.Day()},
	} {
		if _, err := d.credits.Create(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	d.message(1, "/credits", nil)
	sent := d.fake.find(t, "sendMessage", "1", "Оплатил "+today.Format("02.01"))
	if strings.Contains(sent.form["reply_markup"], "Чужой") {
		t.Fatalf("leaked another user's payment: %s", sent.form["reply_markup"])
	}
	payments, err := d.credits.PaymentsToConfirm(ctx, 1)
	if err != nil || len(payments) != 2 {
		t.Fatalf("payments=%+v err=%v", payments, err)
	}
	pay, next := callback(cbCreditPaid, payments[0].ID, true), callback(cbCreditPaid, payments[1].ID, true)
	if !strings.Contains(sent.form["reply_markup"], pay) || !strings.Contains(sent.form["reply_markup"], next) {
		t.Fatalf("payment buttons missing: %s", sent.form["reply_markup"])
	}
	d.press(1, pay)
	edited := d.fake.find(t, "editMessageText", "1", "Расход "+rubles(payments[0].Amount)+" записан")
	if strings.Contains(edited.form["reply_markup"], `"`+pay+`"`) || !strings.Contains(edited.form["reply_markup"], next) {
		t.Fatalf("remaining payment buttons: %s", edited.form["reply_markup"])
	}
}

var debtBotNames = map[int64]string{1: "Константин", 2: "Вася", 3: "Петя"}

func (d *debtBot) message(from int64, text string, shared *models.UsersShared) {
	d.handler.Handle(context.Background(), d.client, &models.Update{Message: &models.Message{
		From:        &models.User{ID: from, FirstName: debtBotNames[from]},
		Chat:        models.Chat{ID: from, Type: models.ChatTypePrivate},
		Text:        text,
		UsersShared: shared,
	}})
}

func (d *debtBot) press(from int64, data string) {
	d.handler.Handle(context.Background(), d.client, &models.Update{CallbackQuery: &models.CallbackQuery{
		ID:      "q",
		From:    models.User{ID: from, FirstName: debtBotNames[from]},
		Data:    data,
		Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: 77, Chat: models.Chat{ID: from, Type: models.ChatTypePrivate}}},
	}})
}

func TestPickedContactGetsCardAndConfirms(t *testing.T) {
	d := newDebtBot(t)
	created, err := d.debts.Create(context.Background(), domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	id := created.ID
	d.press(1, callback(cbDebtLink, id, true))
	d.fake.find(t, "sendMessage", "1", callback(cbDebtLink, id, false))
	d.press(1, callback(cbDebtLink, id, false))
	d.fake.find(t, "sendMessage", "1", `"text":"👤 Из контактов"`)
	d.fake.find(t, "sendMessage", "1", `"request_users":{"request_id":1`)
	if pending, err := d.debts.Get(context.Background(), id, 1); err != nil || pending.InviteUntil != nil {
		t.Fatalf("opening recipient selection created a link: %v", err)
	}

	d.fake.reset()
	d.message(1, "", &models.UsersShared{RequestID: int(id), Users: []models.SharedUser{{UserID: 2, FirstName: "Вася"}}})
	d.fake.find(t, "sendMessage", "2", "Константин просит подтвердить долг")
	d.fake.find(t, "sendMessage", "2", callback(cbDebtAccept, id, false))
	d.fake.find(t, "sendMessage", "1", "Запрос отправлен: Вася")

	d.fake.reset()
	d.press(2, callback(cbDebtAccept, id, false))
	d.fake.find(t, "answerCallbackQuery", "", "")
	d.fake.find(t, "editMessageText", "2", textCardAccepted)
	d.fake.find(t, "sendMessage", "1", "Долг подтверждён второй стороной: Вася")
	mine, err := d.debts.List(context.Background(), domain.DebtFilter{UserID: 2})
	if err != nil || len(mine.Items) != 1 || mine.Items[0].Direction != domain.IOwe || mine.Items[0].Counterparty != "Константин" {
		t.Fatalf("borrower list = %+v, err = %v", mine, err)
	}

	d.fake.reset()
	d.press(2, callback(cbDebtAccept, id, false))
	d.fake.find(t, "answerCallbackQuery", "", "")
	d.fake.find(t, "editMessageReplyMarkup", "2", "")
}

func TestUnreachableContactGetsLinkAndNotOtherMessages(t *testing.T) {
	d := newDebtBot(t)
	d.fake.forbidden["2"] = true
	created, err := d.debts.Create(context.Background(), domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "Вася", Amount: 300000})
	if err != nil {
		t.Fatal(err)
	}
	d.message(1, "", &models.UsersShared{RequestID: int(created.ID), Users: []models.SharedUser{{UserID: 2}}})
	d.fake.find(t, "sendMessage", "1", "Вася пока не пользуется ботом")
	share := d.fake.find(t, "sendMessage", "1", `"switch_inline_query_chosen_chat":{"query":"debt_`)
	if !strings.Contains(share.form["reply_markup"], buttonInviteShare) {
		t.Fatalf("share button = %q", share.form["reply_markup"])
	}
	d.message(1, "/debts", nil)
	d.fake.find(t, "sendMessage", "1", "• Вася — 3 000 ₽")
	query := strings.SplitN(strings.SplitN(share.form["reply_markup"], `"query":"`, 2)[1], `"`, 2)[0]
	inline := func(from int64) string {
		d.fake.reset()
		d.handler.Handle(context.Background(), d.client, &models.Update{InlineQuery: &models.InlineQuery{ID: "q", From: &models.User{ID: from}, Query: query}})
		return d.fake.find(t, "answerInlineQuery", "", "").form["results"]
	}
	if card := inline(1); !strings.Contains(card, "с меня 3 000 ₽") || !strings.Contains(card, "https://t.me/family_bot?start="+query) || !strings.Contains(card, textCardOpen) {
		t.Fatalf("invite card = %s", card)
	}
	if card := inline(3); card != "[]" {
		t.Fatalf("stranger got invite card: %s", card)
	}
	if d.fake.sentTo("3") != 0 {
		t.Fatal("message sent to an unrelated user")
	}
}

func TestInviteLinkShowsCardAndRejectNotifiesCreator(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := d.debts.CreateInvite(ctx, created.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	d.message(2, "/start debt_"+token, nil)
	d.fake.find(t, "sendMessage", "2", "Константин просит подтвердить долг")
	d.fake.find(t, "sendMessage", "2", "Твой долг: 5 000 ₽")

	d.fake.reset()
	d.message(2, "/start debt_wrong", nil)
	d.fake.find(t, "sendMessage", "2", textInviteGone)

	d.fake.reset()
	d.press(2, callback(cbDebtReject, created.ID, false))
	d.fake.find(t, "editMessageText", "2", textCardRejected)
	d.fake.find(t, "sendMessage", "1", "Долг не подтверждён: Вася")
}

func TestPaymentCardFromDebtor(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := d.debts.InviteUser(ctx, created.ID, 1, 2); err != nil {
		t.Fatal(err)
	}
	if err := d.store.UpsertUser(ctx, 2, "Вася Петров"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.debts.Accept(ctx, created.ID, 2, false); err != nil {
		t.Fatal(err)
	}
	d.fake.reset()
	payment, _, err := d.debts.Repay(ctx, domain.CreateDebtPayment{UserID: 2, DebtID: created.ID, Amount: 200000})
	if err != nil {
		t.Fatal(err)
	}
	d.fake.find(t, "sendMessage", "1", "Возврат ждёт подтверждения")
	d.fake.find(t, "sendMessage", "1", callback(cbPaymentAccept, payment.ID, false))

	d.fake.reset()
	d.press(2, callback(cbPaymentAccept, payment.ID, false))
	d.fake.find(t, "answerCallbackQuery", "", "")
	if d.fake.sentTo("1") != 0 {
		t.Fatal("debtor confirmed own payment")
	}

	d.fake.reset()
	d.press(1, callback(cbPaymentAccept, payment.ID, true))
	d.fake.find(t, "editMessageText", "1", "Мне должны: 3 000 ₽")
	d.fake.find(t, "sendMessage", "2", "Возврат подтверждён: Константин — 2 000 ₽. Осталось: 3 000 ₽ из 5 000 ₽.")
}

func TestNotifierReportsBlockedRecipient(t *testing.T) {
	d := newDebtBot(t)
	d.fake.forbidden["9"] = true
	err := NewNotifier(d.client, slog.New(slog.NewTextHandler(io.Discard, nil))).NotifyDebt(context.Background(), 9, domain.DebtEvent{Kind: domain.DebtForgiven, Debt: domain.Debt{Counterparty: "Константин", Remaining: 100}})
	if !errors.Is(err, bot.ErrorForbidden) {
		t.Fatalf("err = %v", err)
	}
}
func TestOpenBotTreatsInvitedPeopleAsRegularUsers(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	if _, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Петя", Amount: 70000}); err != nil {
		t.Fatal(err)
	}
	shared, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := d.debts.CreateInvite(ctx, shared.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	d.message(2, "/start debt_"+token, nil)
	d.fake.find(t, "sendMessage", "2", "Константин просит подтвердить долг")
	d.press(2, callback(cbDebtAccept, shared.ID, false))
	d.fake.find(t, "editMessageText", "2", textCardAccepted)

	d.fake.reset()
	d.message(2, "/debts", nil)
	screen := d.fake.find(t, "sendMessage", "2", "<b>Я должен: 5 000 ₽</b>")
	if strings.Contains(screen.form["text"], "Петя") {
		t.Fatalf("newcomer sees someone else's debt: %q", screen.form["text"])
	}

	own, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 2, Direction: domain.OwedToMe, Counterparty: "Гоша", Amount: 100000})
	if err != nil {
		t.Fatal(err)
	}
	d.fake.reset()
	d.press(2, callback(cbDebtLink, own.ID, false))
	d.fake.find(t, "sendMessage", "2", `"text":"🕒 Недавние"`)
	next, _, err := d.debts.CreateInvite(ctx, own.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	d.message(3, "/start debt_"+next, nil)
	d.press(3, callback(cbDebtAccept, own.ID, false))
	d.fake.reset()
	d.message(3, "/debts", nil)
	d.fake.find(t, "sendMessage", "3", "<b>Я должен: 1 000 ₽</b>")
}

func TestStrangerWhoTookTheLinkIsVisibleToCreator(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000, Comment: "за билеты"})
	if err != nil {
		t.Fatal(err)
	}
	d.press(1, callback(cbDebtLink, created.ID, false))
	d.fake.find(t, "sendMessage", "1", "Комментарии к долгу и возвратам увидит и второй человек")
	token, _, err := d.debts.CreateInvite(ctx, created.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	d.message(3, "/start debt_"+token, nil)
	d.fake.reset()
	d.press(3, callback(cbDebtAccept, created.ID, false))
	d.fake.find(t, "sendMessage", "1", "Долг подтверждён второй стороной: Вася (в Telegram: Петя) — 5 000 ₽")
	d.fake.reset()
	d.message(1, "/debts", nil)
	d.fake.find(t, "sendMessage", "1", "👤 <b>Петя</b>\n• 5 000 ₽ · за билеты\n<b>Итого: мне должны 5 000 ₽</b>")
}

func TestNoCommentWarningWithoutComments(t *testing.T) {
	d := newDebtBot(t)
	created, err := d.debts.Create(context.Background(), domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	d.press(1, callback(cbDebtLink, created.ID, false))
	link := d.fake.find(t, "sendMessage", "1", "Отправить долг")
	if strings.Contains(link.form["text"], "Комментарии") {
		t.Fatalf("warning without comments: %q", link.form["text"])
	}
}

func TestAcceptOffersToDropOwnDuplicate(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	if err := d.store.UpsertUser(ctx, 2, "Вася"); err != nil {
		t.Fatal(err)
	}
	own, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 2, Direction: domain.IOwe, Counterparty: "Костя", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	shared, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := d.debts.InviteUser(ctx, shared.ID, 1, 2); err != nil {
		t.Fatal(err)
	}
	d.fake.reset()
	d.press(2, callback(cbDebtAccept, shared.ID, false))
	d.fake.find(t, "sendMessage", "2", "Похоже, этот долг у тебя уже был записан отдельно: «Костя — 5 000 ₽»")
	d.fake.find(t, "sendMessage", "2", callback(cbDebtDrop, own.ID, false))

	d.fake.reset()
	d.press(2, callback(cbDebtDrop, own.ID, false))
	d.fake.find(t, "editMessageText", "2", textDuplicateDropped)
	list, err := d.debts.List(ctx, domain.DebtFilter{UserID: 2})
	if err != nil || len(list.Items) != 1 || list.Items[0].ID != shared.ID {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
}

func TestPendingDebtCanBeCancelledFromScreen(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := d.debts.InviteUser(ctx, created.ID, 1, 2); err != nil {
		t.Fatal(err)
	}
	d.fake.reset()
	d.message(1, "/debts", nil)
	screen := d.fake.find(t, "sendMessage", "1", callback(cbDebtSent, created.ID, true))
	if strings.Contains(screen.form["reply_markup"], callback(cbDebtCancel, created.ID, true)) {
		t.Fatalf("список запросов = %s", screen.form["reply_markup"])
	}
	d.press(1, callback(cbDebtSent, created.ID, true))
	card := d.fake.find(t, "sendMessage", "1", "Вася тебе должен 5 000 ₽")
	for _, want := range []string{"🔔 Напомнить: Вася", callback(cbDebtRemind, created.ID, false), "✖️ Отозвать запрос", callback(cbDebtCancel, created.ID, false)} {
		if !strings.Contains(card.form["reply_markup"], want) {
			t.Fatalf("card buttons = %s; want %q", card.form["reply_markup"], want)
		}
	}
	if !strings.Contains(card.form["text"], textSentWithdrawHint) {
		t.Fatalf("card must explain withdrawal: %s", card.form["text"])
	}
	d.press(1, callback(cbDebtCancel, created.ID, false))
	d.fake.find(t, "editMessageText", "1", "Запрос отозван: Вася · 5 000 ₽")
	got, err := d.debts.Get(ctx, created.ID, 1)
	if err != nil || got.Status != domain.DebtPersonal {
		t.Fatalf("debt = %+v, err = %v", got, err)
	}
	d.fake.reset()
	d.press(1, callback(cbDebtLink, created.ID, true))
	d.fake.find(t, "sendMessage", "1", buttonUnsentDebtSend)
	d.press(1, callback(cbDebtLink, created.ID, false))
	d.fake.find(t, "sendMessage", "1", `"text":"👤 Из контактов"`)
}

func TestInviteCardDeletesOnlyOwnUnconfirmedDebt(t *testing.T) {
	for _, status := range []domain.DebtStatus{domain.DebtPersonal, domain.DebtPending, domain.DebtConfirmed} {
		t.Run(string(status), func(t *testing.T) {
			d := newDebtBot(t)
			ctx := context.Background()
			created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
			if err != nil {
				t.Fatal(err)
			}
			var token string
			if status == domain.DebtPersonal {
				token, _, err = d.debts.CreateInvite(ctx, created.ID, 1)
			} else {
				token, _, _, err = d.debts.InviteUser(ctx, created.ID, 1, 2)
			}
			if err != nil {
				t.Fatal(err)
			}
			remove := callback(cbDebtInvitedRemove, created.ID, false)
			d.press(1, callback(cbDebtSent, created.ID, true))
			card := d.fake.find(t, "sendMessage", "1", remove)
			if !strings.Contains(card.form["reply_markup"], buttonDebtRemove) {
				t.Fatalf("карточка запроса = %s", card.form["reply_markup"])
			}
			d.press(2, remove)
			if got, err := d.debts.Get(ctx, created.ID, 1); err != nil || got.Status == domain.DebtConfirmed {
				t.Fatalf("чужая кнопка изменила долг: статус %s, ошибка %v", got.Status, err)
			}
			if status == domain.DebtConfirmed {
				if _, err := d.debts.Accept(ctx, created.ID, 2, false); err != nil {
					t.Fatal(err)
				}
				d.press(1, remove)
				if got, err := d.debts.Get(ctx, created.ID, 1); err != nil || got.Status != domain.DebtConfirmed {
					t.Fatalf("устаревшая кнопка изменила подтверждённый долг: статус %s, ошибка %v", got.Status, err)
				}
				return
			}
			d.press(1, remove)
			d.fake.find(t, "editMessageText", "1", textDebtInvitedRemoved)
			if _, err := d.debts.Get(ctx, created.ID, 1); !errors.Is(err, domain.ErrDebtNotFound) {
				t.Fatalf("долг остался после удаления: %v", err)
			}
			if _, err := d.debts.Claim(ctx, token, 2); !errors.Is(err, domain.ErrInviteNotFound) {
				t.Fatalf("ссылка осталась действующей: %v", err)
			}
		})
	}
}

func TestOldDebtCancelButtonInListStillCancelsThatDebt(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := d.debts.InviteUser(ctx, created.ID, 1, 2); err != nil {
		t.Fatal(err)
	}
	d.fake.reset()
	d.press(1, callback(cbDebtCancel, created.ID, true))
	d.fake.find(t, "answerCallbackQuery", "", "Запрос отозван")
	updated := d.fake.find(t, "editMessageText", "1", callback(cbDebtLink, created.ID, true))
	if strings.Contains(updated.form["reply_markup"], callback(cbDebtUnsentRemove, created.ID, true)) {
		t.Fatalf("обновлённая клавиатура = %s", updated.form["reply_markup"])
	}
	got, err := d.debts.Get(ctx, created.ID, 1)
	if err != nil || got.Status != domain.DebtPersonal {
		t.Fatalf("debt = %+v, err = %v", got, err)
	}
}

func TestUnsentDebtCanBeRemovedFromItsCard(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	d.fake.reset()
	d.message(1, "/debts", nil)
	screen := d.fake.find(t, "sendMessage", "1", callback(cbDebtLink, created.ID, true))
	if strings.Contains(screen.form["reply_markup"], callback(cbDebtUnsentRemove, created.ID, true)) {
		t.Fatalf("список неотправленных = %s", screen.form["reply_markup"])
	}
	d.press(1, callback(cbDebtLink, created.ID, true))
	card := d.fake.find(t, "sendMessage", "1", callback(cbDebtUnsentRemove, created.ID, false))
	if !strings.Contains(card.form["reply_markup"], buttonDebtRemove) || !strings.Contains(card.form["text"], "Вася · 5 000 ₽") {
		t.Fatalf("карточка неотправленного = %+v", card.form)
	}
	debtBeforeRemoval, err := d.debts.Get(ctx, created.ID, 1)
	if err != nil || debtBeforeRemoval.InviteUntil != nil {
		t.Fatalf("opening card created an invite: %+v, err = %v", debtBeforeRemoval, err)
	}
	d.press(1, callback(cbDebtUnsentRemove, created.ID, false))
	d.fake.find(t, "editMessageText", "1", textDebtUnsentRemoved)
	list, err := d.debts.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil || len(list.Unsent) != 0 {
		t.Fatalf("unsent = %+v, err = %v", list.Unsent, err)
	}
}

func TestDebtsScreenRichButtonsByClientVersion(t *testing.T) {
	for name, test := range map[string]struct {
		version  string
		platform string
		rich     bool
	}{
		"modern ios":     {"10.4", "ios", true},
		"modern android": {"10.3", "android", true},
		"old ios":        {"9.5", "ios", false},
		"web client":     {"10.4", "web", false},
		"unknown":        {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDebtBot(t)
			ctx := context.Background()
			created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
			if err != nil {
				t.Fatal(err)
			}
			widgets := widget.New(d.store)
			d.handler.WithWidgets(widgets)
			if test.version != "" {
				if err := widgets.RecordClient(ctx, 1, test.version, test.platform); err != nil {
					t.Fatal(err)
				}
			}
			d.fake.reset()
			d.message(1, "/debts", nil)
			menu := d.fake.find(t, "sendMessage", "1", buttonDebts)
			if !strings.Contains(menu.form["reply_markup"], `"is_persistent":true`) || !strings.Contains(menu.form["reply_markup"], buttonDebtRepay) {
				t.Fatalf("нижняя клавиатура долгов = %s", menu.form["reply_markup"])
			}
			richCalls := 0
			classic := ""
			for _, call := range d.fake.calls {
				if call.method == "sendRichMessage" {
					richCalls++
				}
				if call.method == "sendMessage" && strings.Contains(call.form["text"], textDebtsUnsent) {
					classic = call.form["text"] + call.form["reply_markup"]
				}
			}
			if !test.rich {
				if richCalls != 0 || !strings.Contains(classic, callback(cbDebtLink, created.ID, true)) {
					t.Fatalf("classic screen: rich=%d classic=%q", richCalls, classic)
				}
				return
			}
			if richCalls != 1 || classic != "" {
				t.Fatalf("rich screen: rich=%d classic=%q", richCalls, classic)
			}
			screen := d.fake.find(t, "sendRichMessage", "1", callback(cbDebtLink, created.ID, true))
			if screen.form["reply_markup"] != "" {
				t.Fatalf("сводка должна оставаться редактируемой: %s", screen.form["reply_markup"])
			}
			var rich struct {
				HTML string `json:"html"`
			}
			if err := json.Unmarshal([]byte(screen.form["rich_message"]), &rich); err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{`<tg-button-row align="right">`, `style="link"`, `data="` + callback(cbDebtUnsentRemove, created.ID, true) + `"`, "📤 Вася"} {
				if !strings.Contains(rich.HTML, want) {
					t.Fatalf("rich html = %q; want %q", rich.HTML, want)
				}
			}
		})
	}
}

func TestDebtsScreenFallsBackToClassicWhenRichUnsupported(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	widgets := widget.New(d.store)
	d.handler.WithWidgets(widgets)
	if err := widgets.RecordClient(ctx, 1, "10.4", "ios"); err != nil {
		t.Fatal(err)
	}
	d.fake.richUnsupported = true
	d.fake.reset()
	d.message(1, "/debts", nil)
	d.fake.find(t, "sendRichMessage", "1", callback(cbDebtLink, created.ID, true))
	classic := d.fake.find(t, "sendMessage", "1", callback(cbDebtLink, created.ID, true))
	if strings.Contains(classic.form["reply_markup"], callback(cbDebtUnsentRemove, created.ID, true)) {
		t.Fatalf("классическая клавиатура = %s", classic.form["reply_markup"])
	}
}

func TestRefreshDebtsUsesRichEditForModernClient(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := d.debts.InviteUser(ctx, created.ID, 1, 2); err != nil {
		t.Fatal(err)
	}
	widgets := widget.New(d.store)
	d.handler.WithWidgets(widgets)
	if err := widgets.RecordClient(ctx, 1, "10.4", "ios"); err != nil {
		t.Fatal(err)
	}
	d.fake.reset()
	d.press(1, callback(cbDebtCancel, created.ID, true))
	edit := d.fake.find(t, "editMessageText", "1", "tg-button-row")
	var rich struct {
		HTML string `json:"html"`
	}
	if err := json.Unmarshal([]byte(edit.form["rich_message"]), &rich); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rich.HTML, "style=\"link\"") {
		t.Fatalf("rich edit = %q", rich.HTML)
	}
}

func TestLongDebtsScreenKeepsFoldedHintWhole(t *testing.T) {
	text := strings.Repeat(strings.Repeat("x", 80)+"\n", 48) + textDebtsHintFolded
	parts := screenParts(text)
	if strings.Join(parts, "\n") != text {
		t.Fatalf("lost text while splitting: %d parts", len(parts))
	}
	for _, part := range parts {
		if strings.Count(part, "<blockquote") != strings.Count(part, "</blockquote>") {
			t.Fatalf("unclosed blockquote in part: %q", part)
		}
		if utf8.RuneCountInString(part) > maxScreenRunes {
			t.Fatalf("part too long: %d", utf8.RuneCountInString(part))
		}
	}
}

func TestLongDebtsScreenIsSplit(t *testing.T) {
	var lines []string
	for i := range 300 {
		lines = append(lines, fmt.Sprintf("• Человек номер %d — 1 000 ₽, до 01.01 · комментарий подлиннее", i))
	}
	text := strings.Join(lines, "\n")
	parts := screenParts(text)
	if len(parts) < 2 || strings.Join(parts, "\n") != text {
		t.Fatalf("parts = %d", len(parts))
	}
	for _, part := range parts {
		if utf8.RuneCountInString(part) > maxScreenRunes {
			t.Fatalf("part too long: %d", utf8.RuneCountInString(part))
		}
	}
	if parts := screenParts("коротко"); len(parts) != 1 || parts[0] != "коротко" {
		t.Fatalf("short parts = %q", parts)
	}
}

func TestDeletedDebtNoticeIsNeutral(t *testing.T) {
	text, _ := debtEvent(domain.DebtEvent{Kind: domain.DebtForgiven, Debt: domain.Debt{Counterparty: "Константин", Remaining: 300000, Currency: "RUB"}}, domain.LanguageRussian)
	if text != "🗑 Долг удалён второй стороной: Константин — 3 000 ₽. Возвращать больше не нужно." {
		t.Fatalf("text = %q", text)
	}
}

func TestFormatNetWorthShowsDebts(t *testing.T) {
	text := formatNetWorth(domain.NetWorth{Total: 1100000, FreeCash: 1000000, DebtsOwedToMe: 300000, DebtsIOwe: 200000}, nil, domain.DefaultLanguage())
	for _, want := range []string{"Мне должны: 3 000,00 ₽", "Мои долги: −2 000,00 ₽"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
	if strings.Contains(formatNetWorth(domain.NetWorth{Total: 100}, nil, domain.DefaultLanguage()), "должны") {
		t.Fatal("debt lines shown without debts")
	}
}

func TestReminderDigest(t *testing.T) {
	due := domain.Date{Time: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)}
	text := reminderDigest([]domain.DebtEvent{
		{Kind: domain.DebtDue, Debt: domain.Debt{Direction: domain.OwedToMe, Counterparty: "Вася", Remaining: 500000, Currency: "RUB", DueAt: &due}},
		{Kind: domain.DebtOverdue, Debt: domain.Debt{Direction: domain.IOwe, Counterparty: "Константин", Remaining: 300000, Currency: "RUB", DueAt: &due}},
	}, domain.LanguageRussian)
	want := "⏰ <b>Напоминание о долгах</b>\n• Сегодня срок возврата. Тебе должны: Вася — 5 000 ₽.\n• Срок возврата прошёл 15.11.2026. Твой долг: Константин — 3 000 ₽."
	if text != want {
		t.Fatalf("text = %q", text)
	}
}

func TestNotifierTellsBlockedFromTemporaryFailures(t *testing.T) {
	d := newDebtBot(t)
	d.fake.forbidden["7"] = true
	d.fake.broken["8"] = true
	notifier := NewNotifier(d.client, slog.New(slog.NewTextHandler(io.Discard, nil)))
	digest := []domain.DebtEvent{{Kind: domain.DebtDue, Debt: domain.Debt{Counterparty: "Вася", Remaining: 100, Currency: "RUB"}}}
	if err := notifier.NotifyReminders(context.Background(), 7, digest); !errors.Is(err, domain.ErrUnreachable) {
		t.Fatalf("blocked err = %v", err)
	}
	if err := notifier.NotifyReminders(context.Background(), 8, digest); err == nil || errors.Is(err, domain.ErrUnreachable) {
		t.Fatalf("temporary err = %v", err)
	}
	if err := notifier.NotifyReminders(context.Background(), 9, digest); err != nil {
		t.Fatal(err)
	}
	d.fake.find(t, "sendMessage", "9", "Напоминание о долгах")
}

func TestStaleDropButtonKeepsSharedDebt(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	if err := d.store.UpsertUser(ctx, 2, "Вася"); err != nil {
		t.Fatal(err)
	}
	own, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 2, Direction: domain.OwedToMe, Counterparty: "Костя", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := d.debts.InviteUser(ctx, own.ID, 2, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := d.debts.Accept(ctx, own.ID, 1, false); err != nil {
		t.Fatal(err)
	}
	d.fake.reset()
	d.press(2, callback(cbDebtDrop, own.ID, false))
	if _, err := d.debts.Get(ctx, own.ID, 1); err != nil {
		t.Fatalf("shared debt deleted by a stale button: %v", err)
	}
	if d.fake.sentTo("1") != 0 {
		t.Fatal("other side notified")
	}
	d.fake.find(t, "answerCallbackQuery", "", "")
}

func TestLongReminderDigestIsSplit(t *testing.T) {
	d := newDebtBot(t)
	due := domain.Date{Time: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)}
	var events []domain.DebtEvent
	for i := range 80 {
		events = append(events, domain.DebtEvent{Kind: domain.DebtOverdue, Debt: domain.Debt{Direction: domain.OwedToMe, Counterparty: fmt.Sprintf("Человек с длинным именем %d", i), Remaining: 100000, Currency: "RUB", DueAt: &due}})
	}
	notifier := NewNotifier(d.client, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := notifier.NotifyReminders(context.Background(), 5, events); err != nil {
		t.Fatal(err)
	}
	parts := 0
	for _, call := range d.fake.calls {
		if call.method == "sendMessage" && call.form["chat_id"] == "5" {
			parts++
			if n := utf8.RuneCountInString(call.form["text"]); n > 4096 {
				t.Fatalf("part of %d characters", n)
			}
		}
	}
	if parts < 2 {
		t.Fatalf("digest sent in %d parts", parts)
	}
	d.fake.broken["6"] = true
	if err := notifier.NotifyReminders(context.Background(), 6, events); err == nil {
		t.Fatal("failure of the first part was not reported")
	}
}

func TestShareTextFromSenderSide(t *testing.T) {
	due := domain.Date{Time: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)}
	got := shareText(domain.Debt{Direction: domain.OwedToMe, Remaining: 500000, Currency: "RUB", DueAt: &due}, domain.LanguageRussian)
	if got != "Привет! Записываю наши долги в боте учёта расходов: с тебя 5 000 ₽, вернуть до 15.11.2026. Подтверди, пожалуйста, по ссылке." {
		t.Fatalf("got %q", got)
	}
	if got := shareText(domain.Debt{Direction: domain.IOwe, Remaining: 30000, Currency: "GEL"}, domain.LanguageRussian); !strings.Contains(got, "с меня 300") || strings.Contains(got, "вернуть до") {
		t.Fatalf("got %q", got)
	}
}

func TestDebtButtonsCancelOnlySentDebts(t *testing.T) {
	rows := debtsKeyboard(domain.DebtList{
		Items:    []domain.Debt{{ID: 2, CreatedBy: 1, Status: domain.DebtConfirmed, Counterparty: "Самвел", Remaining: 1111, Currency: "RUB"}},
		Outgoing: []domain.Debt{{ID: 1, CreatedBy: 1, Status: domain.DebtPending, Counterparty: "Самвел", Remaining: 1110, Currency: "GEL"}},
		Unsent:   []domain.Debt{{ID: 3, CreatedBy: 1, Status: domain.DebtPersonal, Counterparty: "Вася", Remaining: 500, Currency: "RUB"}},
	}, 1, domain.LanguageRussian)
	if len(rows) != 2 || len(rows[0]) != 2 || rows[0][0].CallbackData != callback(cbDebtLink, 3, true) || !strings.HasPrefix(rows[0][0].Text, "📤 Вася · ") || rows[0][1].Text != buttonDebtCancelSmall || rows[0][1].CallbackData != callback(cbDebtUnsentRemove, 3, true) {
		t.Fatalf("cancel unsent = %+v", rows[0])
	}
	if len(rows[1]) != 2 || rows[1][0].Text != "⏳ Самвел · 11,10 ₾" || rows[1][0].CallbackData != callback(cbDebtSent, 1, true) {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[1][1].Text != buttonDebtCancelSmall || rows[1][1].CallbackData != callback(cbDebtCancel, 1, true) {
		t.Fatalf("cancel outgoing = %+v", rows[1][1])
	}
	if action, id, list := parseCallback(callback(cbDebtUnsentRemove, 3, true)); action != cbDebtUnsentRemove || id != 3 || !list {
		t.Fatalf("parsed unsent remove = %q %d %v", action, id, list)
	}
}

func TestLinkOnlyDebtIsMarkedInOutgoing(t *testing.T) {
	until := time.Now().Add(time.Hour)
	invitee := int64(2)
	list := domain.DebtList{Outgoing: []domain.Debt{
		{ID: 37, CreatedBy: 1, Status: domain.DebtPersonal, InviteUntil: &until, Counterparty: "Валодя", Remaining: 533, Currency: "RUB"},
		{ID: 38, CreatedBy: 1, Status: domain.DebtPending, InviteeID: &invitee, InviteUntil: &until, Counterparty: "Валодя", Remaining: 533, Currency: "GEL"},
	}}
	rows := debtsKeyboard(list, 1, domain.LanguageRussian)
	if len(rows) != 1 || rows[0][0].Text != "⏳ Ждут ответа (2)" || rows[0][0].CallbackData != sentListCallback {
		t.Fatalf("rows = %+v", rows)
	}
	if text := formatDebts(list, 1, domain.LanguageRussian, time.Now()); !strings.HasSuffix(text, "⏳ <b>Запросы на подтверждение</b> (в суммы пока не входят):\n• Валодя — 5,33 ₽ · 🔗 ссылка без получателя\n• Валодя — 5,33 ₾\n"+textDebtsOutgoingLink+"\n\n"+textDebtsHint) {
		t.Fatalf("text = %s", text)
	}
	list.Outgoing = list.Outgoing[1:]
	if text := formatDebts(list, 1, domain.LanguageRussian, time.Now()); strings.Contains(text, textDebtsOutgoingLink) {
		t.Fatalf("link note without link-only debts: %s", text)
	}
}

func TestExpiredLinkStaysInOutgoingAndCanBeRenewed(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Василий", Amount: 500})
	if err != nil {
		t.Fatal(err)
	}
	expired, err := d.store.SetDebtInvite(ctx, created.ID, 1, domain.DebtInvite{Hash: "expired", ExpiresAt: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	d.message(1, "/debts", nil)
	screen := d.fake.find(t, "sendMessage", "1", "• Василий — 5 ₽ · 🔗 ссылка без получателя (истекла)")
	if !strings.Contains(screen.form["text"], textDebtsOutgoing) || strings.Contains(screen.form["text"], textDebtsOwedToMe) {
		t.Fatalf("debt screen = %+v", screen.form)
	}
	d.press(1, callback(cbDebtSent, created.ID, true))
	d.fake.find(t, "sendMessage", "1", textSentLinkExpired)
	query := debtShareQuery(expired)
	d.handler.Handle(ctx, d.client, &models.Update{InlineQuery: &models.InlineQuery{ID: "renew", From: &models.User{ID: 1}, Query: query}})
	token := debtShareToken(d.client.Token(), 1, created.ID, expired.UpdatedAt.UnixMicro())
	if result := d.fake.find(t, "answerInlineQuery", "", "").form["results"]; !strings.Contains(result, "https://t.me/family_bot?start="+invitePrefix+token) {
		t.Fatalf("renewed link is missing from inline result: %s", result)
	}
	link, err := d.debts.OwnInvite(ctx, token, 1)
	if err != nil || link.ID != created.ID || link.InviteExpired {
		t.Fatalf("renewed link = %+v, err = %v", link, err)
	}
}

func TestLinkOnlyDebtCardShowsWhenLinkWasCreated(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Участник 1", Amount: 100})
	if err != nil {
		t.Fatal(err)
	}
	oldToken, invite, err := d.debts.CreateInvite(ctx, created.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	at, ok := debt.SentAt(invite)
	if !ok {
		t.Fatal("missing invitation time")
	}

	open := callback(cbDebtSent, created.ID, true)
	query := debtShareQuery(invite)
	d.message(1, "/debts", nil)
	d.fake.find(t, "sendMessage", "1", open)
	d.press(1, open)
	card := d.fake.find(t, "sendMessage", "1", "Ссылка создана: "+at.UTC().Format("02.01 в 15:04"))
	if !strings.Contains(card.form["text"], "Приглашение по ссылке") ||
		!strings.Contains(card.form["text"], "Бот никому не отправлял приглашение") ||
		strings.Contains(card.form["text"], "Отправлено:") ||
		strings.Contains(card.form["reply_markup"], cbDebtRemind) ||
		!strings.Contains(card.form["reply_markup"], callback(cbDebtLink, created.ID, false)) ||
		!strings.Contains(card.form["reply_markup"], query) ||
		!strings.Contains(card.form["reply_markup"], buttonInviteShare) ||
		strings.Contains(card.form["reply_markup"], cbDebtPrepareInvite) ||
		!strings.Contains(card.form["reply_markup"], callback(cbDebtCancel, created.ID, false)) {
		t.Fatalf("link-only card = %+v", card.form)
	}
	if d.handler.inviteCard(ctx, 1, invitePrefix+oldToken) == nil {
		t.Fatal("viewing the card invalidated the previous link")
	}
	d.press(1, callback(cbDebtLink, created.ID, false))
	d.fake.find(t, "sendMessage", "1", buttonPickContact)
	if d.handler.inviteCard(ctx, 1, invitePrefix+oldToken) == nil {
		t.Fatal("opening recipient selection invalidated the previous link")
	}
	inline := func(from int64) string {
		d.fake.reset()
		d.handler.Handle(ctx, d.client, &models.Update{InlineQuery: &models.InlineQuery{ID: "q", From: &models.User{ID: from}, Query: query}})
		return d.fake.find(t, "answerInlineQuery", "", "").form["results"]
	}
	if inline(2) != "[]" || d.handler.inviteCard(ctx, 1, invitePrefix+oldToken) == nil {
		t.Fatal("another user replaced the link")
	}
	ready := inline(1)
	token := debtShareToken(d.client.Token(), 1, invite.ID, invite.UpdatedAt.UnixMicro())
	if !strings.Contains(ready, d.handler.inviteLink(token)) || !strings.Contains(ready, textCardOpen) || d.handler.inviteCard(ctx, 1, invitePrefix+oldToken) != nil {
		t.Fatal("expected only the new link to be shareable")
	}
	if inline(1) != ready {
		t.Fatal("a repeated inline request changed the invitation")
	}

	d.press(1, callback(cbDebtCancel, created.ID, false))
	if inline(1) != "[]" || d.handler.inviteCard(ctx, 1, invitePrefix+token) != nil {
		t.Fatal("withdrawn link is still shareable")
	}
	d.press(1, open)
	d.fake.find(t, "sendMessage", "1", textSentGone)
}

func TestRecentPartnersAreChosenFromBottomKeyboard(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	first, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := d.debts.CreateInvite(ctx, first.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	d.message(2, "/start debt_"+token, nil)
	d.press(2, callback(cbDebtAccept, first.ID, false))
	next, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Василий", Amount: 1111})
	if err != nil {
		t.Fatal(err)
	}

	d.fake.reset()
	d.press(1, callback(cbDebtLink, next.ID, false))
	d.fake.find(t, "sendMessage", "1", `"text":"🕒 Недавние"`)
	d.message(1, buttonRecentPartners, nil)
	list := d.fake.find(t, "sendMessage", "1", "Кому отправить долг 11,11 ₽?")
	if !strings.Contains(list.form["reply_markup"], "📨 Вася") || !strings.Contains(list.form["reply_markup"], buttonBack) || strings.Contains(list.form["reply_markup"], buttonPickContact) {
		t.Fatalf("recent list = %q", list.form["reply_markup"])
	}

	d.fake.reset()
	d.message(1, buttonBack, nil)
	d.fake.find(t, "sendMessage", "1", `"text":"🕒 Недавние"`)
	d.message(1, buttonRecentPartners, nil)
	d.fake.reset()
	d.message(1, strings.Split(strings.Split(list.form["reply_markup"], `"text":"`)[1], `"`)[0], nil)
	d.fake.find(t, "sendMessage", "2", "Константин просит подтвердить долг")
	d.fake.find(t, "sendMessage", "1", "Запрос отправлен")

	if _, ok := d.handler.pendingInvite(1); ok {
		t.Fatal("finished invite step must be forgotten")
	}

	// Повторное нажатие на имя после отправки не шлёт второй запрос и не уходит к ИИ.
	d.fake.reset()
	d.message(1, strings.Split(strings.Split(list.form["reply_markup"], `"text":"`)[1], `"`)[0], nil)
	d.fake.find(t, "sendMessage", "1", textInviteStepExpired)
	if d.fake.sentTo("2") != 0 {
		t.Fatal("second tap sent the invite again")
	}
	d.message(1, buttonRecentPartners, nil)
	d.fake.find(t, "sendMessage", "1", textInviteStepExpired)
}

func TestRecentPartnersWithSameNameGetDistinctButtons(t *testing.T) {
	invite := newPendingInvite(1, "Самвел — 11 ₽", "", domain.LanguageRussian, []domain.DebtPartner{{UserID: 10, Name: "Саша"}, {UserID: 11, Name: "Саша"}, {UserID: 12, Name: "Саша · 2"}})
	if invite.labels[0] == invite.labels[1] || invite.labels[1] == invite.labels[2] || invite.labels[0] != "📨 Саша" || invite.labels[1] != "📨 Саша · 2" {
		t.Fatalf("labels = %q", invite.labels)
	}
}

func TestInviteStepIsTakenOnce(t *testing.T) {
	d := newDebtBot(t)
	d.handler.rememberInvite(1, newPendingInvite(7, "", "", domain.LanguageRussian, nil))
	if !d.handler.takeInvite(1, 7) || d.handler.takeInvite(1, 7) {
		t.Fatal("invite step must be taken exactly once")
	}
	d.handler.rememberInvite(1, newPendingInvite(8, "", "", domain.LanguageRussian, nil))
	if d.handler.takeInvite(1, 7) {
		t.Fatal("step of another debt must not be taken")
	}
}

func TestInviteButtonsAskDebtorHowMoneyCame(t *testing.T) {
	data := func(markup models.InlineKeyboardMarkup) []string {
		var got []string
		for _, row := range markup.InlineKeyboard {
			for _, button := range row {
				got = append(got, button.Text+"="+button.CallbackData)
			}
		}
		return got
	}
	owe := data(inviteButtons(domain.Debt{ID: 7, Direction: domain.IOwe}, domain.LanguageRussian))
	if strings.Join(owe, " ") != "✅ Да, мне дали деньги=debt_accept:7 ✅ Да, за меня заплатили=debt_paid:7 ✖️ Я не должен=debt_reject:7" {
		t.Fatalf("debtor buttons = %v", owe)
	}
	owed := data(inviteButtons(domain.Debt{ID: 8, Direction: domain.OwedToMe}, domain.LanguageRussian))
	if strings.Join(owed, " ") != "✅ Подтвердить=debt_accept:8 ✖️ Отклонить=debt_reject:8" {
		t.Fatalf("creditor buttons = %v", owed)
	}
}

type splitBillLLM struct{ calls int }

func (c *splitBillLLM) Chat(context.Context, []llm.Message, []llm.Tool) (llm.Message, error) {
	c.calls++
	if c.calls == 1 {
		return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{
			ID: "1", Function: llm.Function{Name: "split_bill", Arguments: `{"total":281,"people":3,"category":"транспорт","comment":"такси"}`},
		}}}, nil
	}
	return llm.Message{Role: "assistant", Content: "Поделил счёт."}, nil
}

// linkPartner делает человека недавним для пользователя 1: у них есть подтверждённый общий долг.
func (d *debtBot) linkPartner(t *testing.T, partnerID int64, label string) {
	t.Helper()
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: label, Amount: 100 * domain.Money(partnerID), AllowDuplicate: true})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := d.debts.CreateInvite(ctx, created.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	d.message(partnerID, "/start debt_"+token, nil)
	d.press(partnerID, callback(cbDebtAccept, created.ID, false))
}

func recentLabel(t *testing.T, call telegramCall, name string) string {
	t.Helper()
	for _, part := range strings.Split(call.form["reply_markup"], `"text":"`)[1:] {
		if label := strings.Split(part, `"`)[0]; strings.HasPrefix(label, "📨 "+name) {
			return label
		}
	}
	t.Fatalf("no recent %q in %s", name, call.form["reply_markup"])
	return ""
}

func TestSplitBillSendsSharesOneByOne(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	d.linkPartner(t, 2, "Вася")
	d.linkPartner(t, 3, "Петя")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	expenses := budget.New(d.store, time.UTC)
	runner := assistant.New(&splitBillLLM{}, expenses, time.UTC).WithDebts(d.debts)
	d.handler = New(runner, expenses, logger).WithDebts(d.debts).WithBotUsername("@family_bot")

	d.fake.reset()
	d.message(1, "заказал такси за 281 на троих", nil)
	first := d.fake.find(t, "sendMessage", "1", "Долг 1 из 2")
	if !strings.Contains(first.form["text"], "93,67 ₽") || strings.Contains(first.form["reply_markup"], buttonSkipInvite) {
		t.Fatalf("first step = %+v", first.form)
	}
	var keys models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(first.form["reply_markup"]), &keys); err != nil {
		t.Fatal(err)
	}
	last := keys.Keyboard[len(keys.Keyboard)-1]
	if len(last) != 1 || last[0].Text != buttonBack {
		t.Fatalf("invite buttons = %+v", last)
	}
	d.message(1, buttonRecentPartners, nil)
	list := d.fake.find(t, "sendMessage", "1", "Кому отправить долг 93,67 ₽?")
	d.fake.reset()
	d.message(1, recentLabel(t, list, "Вася"), nil)
	d.fake.find(t, "sendMessage", "2", "просит подтвердить долг")
	second := d.fake.find(t, "sendMessage", "1", "Долг 2 из 2")
	if strings.Contains(second.form["reply_markup"], buttonSkipInvite) {
		t.Fatalf("last step offers to skip: %s", second.form["reply_markup"])
	}

	d.message(1, buttonRecentPartners, nil)
	list = d.fake.find(t, "sendMessage", "1", "Кому отправить долг 93,67 ₽?")
	if strings.Contains(list.form["reply_markup"], "📨 Вася") {
		t.Fatalf("already chosen partner offered again: %s", list.form["reply_markup"])
	}
	d.fake.reset()
	d.message(1, recentLabel(t, list, "Петя"), nil)
	d.fake.find(t, "sendMessage", "3", "просит подтвердить долг")
	if _, ok := d.handler.pendingInvite(1); ok {
		t.Fatal("queue must end after the last share")
	}

	list1, err := d.debts.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	sent := map[string]domain.Money{}
	for _, debt := range list1.Outgoing {
		sent[debt.Counterparty] = debt.Amount
	}
	if len(sent) != 2 || sent["Вася"] != 9367 || sent["Петя"] != 9367 {
		t.Fatalf("outgoing shares = %+v", list1.Outgoing)
	}
	userID := int64(1)
	spent, err := d.store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || spent.TotalCount != 1 || spent.Items[0].Amount != 9366 || spent.Items[0].Category != domain.Transport {
		t.Fatalf("own share expense = %+v, err = %v", spent.Items, err)
	}
}

func TestSkippedShareMovesToNextAndBackStopsQueue(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	var ids []int64
	for _, name := range []string{domain.SplitPlaceholder(1), domain.SplitPlaceholder(2), domain.SplitPlaceholder(3)} {
		created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: name, Amount: 500})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, created.ID)
	}
	d.handler.offerInvites(ctx, d.client, 1, 1, ids)
	d.fake.find(t, "sendMessage", "1", "Долг 1 из 3")
	d.fake.reset()
	d.message(1, buttonSkipInvite, nil)
	d.fake.find(t, "sendMessage", "1", textInviteSkipped)
	d.fake.find(t, "sendMessage", "1", "Долг 2 из 3")
	if invite, ok := d.handler.pendingInvite(1); !ok || invite.debtID != ids[1] {
		t.Fatalf("pending = %+v, %v", invite, ok)
	}
	d.message(1, buttonBack, nil)
	if _, ok := d.handler.pendingInvite(1); ok {
		t.Fatal("back must stop the queue")
	}
	d.fake.reset()
	d.message(1, buttonSkipInvite, nil)
	d.fake.find(t, "sendMessage", "1", textInviteStepExpired)
}

func TestContactPickContinuesQueueAndNamesShare(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	if err := d.store.UpsertUser(ctx, 2, "Вася"); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for i := 1; i <= 2; i++ {
		created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: domain.SplitPlaceholder(i), Amount: 500})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, created.ID)
	}
	d.handler.offerInvites(ctx, d.client, 1, 1, ids)
	d.fake.reset()
	// Сам себе — ошибка, но очередь не теряется: тот же долг предлагается снова.
	d.message(1, "", &models.UsersShared{RequestID: int(ids[0]), Users: []models.SharedUser{{UserID: 1}}})
	d.fake.find(t, "sendMessage", "1", "самому себе")
	d.fake.find(t, "sendMessage", "1", "Долг 1 из 2")
	d.fake.reset()
	d.message(1, "", &models.UsersShared{RequestID: int(ids[0]), Users: []models.SharedUser{{UserID: 2}}})
	d.fake.find(t, "sendMessage", "2", "просит подтвердить долг")
	d.fake.find(t, "sendMessage", "1", "Долг 2 из 2")
	named, err := d.debts.Get(ctx, ids[0], 1)
	if err != nil || named.Counterparty != "Вася" {
		t.Fatalf("share name = %q, err = %v", named.Counterparty, err)
	}
}

func TestFormatDebtsShowsTotalsAndWhatIsSettled(t *testing.T) {
	today := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	me, sarik, samvel := int64(1), int64(2), int64(3)
	rub := func(m domain.Money) *domain.Money { return &m }
	owedBy := func(id, debtor int64, label string, amount domain.Money) domain.Debt {
		return domain.Debt{ID: id, CreatedBy: me, CreditorID: &me, DebtorID: &debtor, Status: domain.DebtConfirmed, Direction: domain.OwedToMe,
			Counterparty: label, Account: map[int64]string{2: "Saribekyan", 3: "Some_well_boy"}[debtor], Currency: "GEL", Amount: amount, Remaining: amount, RemainingRUB: rub(amount * 31)}
	}
	oweTo := owedBy(9, samvel, "Самвел", 533)
	oweTo.CreditorID, oweTo.DebtorID, oweTo.Direction = &samvel, &me, domain.IOwe
	list := domain.DebtList{
		Items: []domain.Debt{
			owedBy(1, sarik, "Saribekyan", 645), owedBy(2, sarik, "Сарибекян", 1110), owedBy(3, sarik, "Володя", 1121),
			owedBy(4, samvel, "Самвел", 2231), owedBy(5, samvel, "Самвел", 1625), oweTo, owedBy(6, 4, "Имран", 835),
		},
		Settlements: []domain.DebtSettlement{{Counterparty: "Some_well_boy", OtherUserID: samvel, NetRUB: (2231 + 1625 - 533) * 31, CanPropose: true}},
	}
	list.Items[6].Account = ""
	text := formatDebts(list, me, domain.LanguageRussian, today)
	for _, want := range []string{
		"👤 <b>Saribekyan</b>\n• 6,45 ₾ (199,95 ₽)\n• 11,10 ₾ (344,10 ₽)\n• 11,21 ₾ (347,51 ₽)\n<b>Итого: мне должны 28,76 ₾</b> (891,56 ₽)",
		"👤 <b>Some_well_boy</b>\n• мне должны 22,31 ₾",
		"• с меня 5,33 ₾",
		"[38,56 ₾ − 5,33 ₾]\n<b>Итого: мне должны 33,23 ₾</b> ≈ 1 030,13 ₽",
		"👤 <b>Имран</b>\n• 8,35 ₾ (258,85 ₽)\n<b>Итого: мне должны 8,35 ₾</b> (258,85 ₽)\n\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %s\nwant %q", text, want)
		}
	}
	if strings.Count(text, "Итого") != 3 {
		t.Fatalf("each person must have a total: %s", text)
	}
	if rows := debtsKeyboard(list, me, domain.LanguageRussian); len(rows) != 0 {
		t.Fatalf("кнопки копирования быть не должно: %+v", rows)
	}
	if rows := debtsKeyboard(domain.DebtList{Items: []domain.Debt{oweTo}}, me, domain.LanguageRussian); len(rows) != 0 {
		t.Fatalf("unexpected debt buttons: %+v", rows)
	}

	card, _ := debtEvent(domain.DebtEvent{Kind: domain.SettlementProposed, Settlement: &domain.DebtSettlementRequest{
		ID: 6, Kind: "net", Counterparty: "Самвел", ResidualAmount: 3323, ResidualCurrency: "GEL", ResidualDirection: domain.IOwe,
		Debts: []domain.Debt{
			{Direction: domain.IOwe, Currency: "GEL", Remaining: 2231}, {Direction: domain.IOwe, Currency: "GEL", Remaining: 1625},
			{Direction: domain.OwedToMe, Currency: "GEL", Remaining: 533},
		},
	}}, domain.LanguageRussian)
	for _, want := range []string{"Самвел предлагает объединить твои долги в один", "• тебе должны: 5,33 ₾", "• с тебя: 22,31 ₾ + 16,25 ₾", "Если согласишься, останется один долг: с тебя 33,23 ₾."} {
		if !strings.Contains(card, want) {
			t.Fatalf("card = %s\nwant %q", card, want)
		}
	}
}

func TestRepaymentOfAllDebtsIsConfirmedWithOneButton(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	d.linkPartner(t, 2, "Вася")
	d.linkPartner(t, 2, "Вася")
	list, err := d.debts.List(ctx, domain.DebtFilter{UserID: 2})
	if err != nil || len(list.Items) != 2 {
		t.Fatalf("debts = %+v, err = %v", list.Items, err)
	}
	d.fake.reset()
	result, err := d.debts.RepayAll(ctx, domain.RepayAll{UserID: 2, DebtID: list.Items[0].ID})
	if err != nil || len(result.Payments) != 2 {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if d.fake.sentTo("1") != 1 {
		t.Fatalf("creditor got %d messages; want one card", d.fake.sentTo("1"))
	}
	ids := []int64{result.Payments[0].ID, result.Payments[1].ID}
	card := d.fake.find(t, "sendMessage", "1", "сразу по нескольким долгам")
	data := batchCallback(cbPaymentsAccept, ids, false)
	if !strings.Contains(card.form["reply_markup"], data) || !strings.Contains(card.form["text"], "долг закрыт") {
		t.Fatalf("card = %+v", card.form)
	}

	d.fake.reset()
	d.press(2, data)
	d.fake.find(t, "answerCallbackQuery", "", "ждут твоего подтверждения")
	d.press(1, data)
	d.fake.find(t, "editMessageText", "1", "Возврат 4 ₽ по 2 долгам подтверждён")
	d.fake.find(t, "sendMessage", "2", "Возврат подтверждён")
	if d.fake.sentTo("2") != 1 {
		t.Fatalf("debtor got %d messages; want one", d.fake.sentTo("2"))
	}
	after, err := d.debts.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, debt := range after.Items {
		if debt.Remaining != 0 {
			t.Fatalf("debt not closed: %+v", debt)
		}
	}
}

func TestPendingPaymentsOfOnePersonShareListButtons(t *testing.T) {
	me, vasya := int64(1), int64(2)
	debt := func(id, paymentID int64) domain.Debt {
		return domain.Debt{ID: id, CreatedBy: me, CreditorID: &me, DebtorID: &vasya, Status: domain.DebtConfirmed, Direction: domain.OwedToMe,
			Counterparty: "Вася", Currency: "GEL", Amount: 500, Remaining: 500, Payments: []domain.DebtPayment{{ID: paymentID, Amount: 500}}}
	}
	rows := debtsKeyboard(domain.DebtList{Items: []domain.Debt{debt(1, 10), debt(2, 11)}}, me, domain.LanguageRussian)
	if len(rows) != 1 || rows[0][0].CallbackData != "pays_ok:10,11:list" || rows[0][1].CallbackData != "pays_no:10,11:list" || rows[0][0].Text != "✅ Возврат Вася: 10 ₾ сразу" {
		t.Fatalf("rows = %+v", rows)
	}
	rows = debtsKeyboard(domain.DebtList{Items: []domain.Debt{debt(1, 10)}}, me, domain.LanguageRussian)
	if len(rows) != 1 || rows[0][0].CallbackData != callback(cbPaymentAccept, 10, true) {
		t.Fatalf("single payment rows = %+v", rows)
	}
}

func TestBatchCallbackFitsTelegramLimit(t *testing.T) {
	ids := make([]int64, 0, 20)
	for i := int64(0); i < 20; i++ {
		ids = append(ids, 1000000+i)
	}
	if data := batchCallback(cbPaymentsAccept, ids, true); data != "" {
		t.Fatalf("callback longer than 64 bytes: %d", len(data))
	}
	if _, parsed, list, ok := parseBatchCallback("pays_ok:3,4:list"); !ok || !list || len(parsed) != 2 {
		t.Fatal("batch callback not parsed")
	}
	for _, bad := range []string{"pays_ok:", "pays_ok:1,-2", "pays_ok:1:x", "pay_accept:1"} {
		if _, _, _, ok := parseBatchCallback(bad); ok {
			t.Fatalf("%q parsed", bad)
		}
	}
}

func TestIncreaseRequestHasItsOwnButtons(t *testing.T) {
	increase := domain.DebtSettlementRequest{ID: 9, Kind: "increase", Incoming: true, Counterparty: "Константин", AdditionalAmount: 900, Currency: "GEL"}
	rows := debtsKeyboard(domain.DebtList{SettlementRequests: []domain.DebtSettlementRequest{increase}}, 2, domain.LanguageRussian)
	if len(rows) != 1 || rows[0][0].Text != "✅ Добавить 9 ₾" || rows[0][1].Text != buttonIncreaseReject {
		t.Fatalf("rows = %+v", rows)
	}
	increase.Kind = "net"
	if rows := debtsKeyboard(domain.DebtList{SettlementRequests: []domain.DebtSettlementRequest{increase}}, 2, domain.LanguageRussian); rows[0][0].Text != buttonSettlementAccept {
		t.Fatalf("net rows = %+v", rows)
	}
}

func TestRecentPartnerProfilesMatchUniqueButtons(t *testing.T) {
	invite := newPendingInvite(1, "Долг", "Выбери", domain.LanguageRussian, []domain.DebtPartner{{UserID: 7, Name: "Самвел"}, {UserID: 8, Name: "Самвел"}, {UserID: 9, Name: "<Иван>"}})
	text := recentPartnerChoicesText(invite)
	for i, partner := range invite.partners {
		want := fmt.Sprintf("href=\"tg://user?id=%d\">%s</a>", partner.UserID, html.EscapeString(invite.labels[i]))
		if !strings.Contains(text, want) {
			t.Fatalf("profile mismatches button: %s", text)
		}
	}
	if strings.Contains(text, "<Иван>") {
		t.Fatal("unescaped contact label")
	}
}

type scriptedLLM struct {
	replies []llm.Message
}

func (s *scriptedLLM) Chat(context.Context, []llm.Message, []llm.Tool) (llm.Message, error) {
	reply := s.replies[0]
	s.replies = s.replies[1:]
	return reply, nil
}

func TestCorrectedDebtShowsRecipientChoiceAgain(t *testing.T) {
	d := newDebtBot(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := &scriptedLLM{replies: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_debt", Arguments: `{"direction":"owed_to_me","counterparty":"Костя","amount":80}`}}}},
		{Role: "assistant", Content: "Записал долг."},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "2", Function: llm.Function{Name: "update_debt", Arguments: `{"id":1,"amount":60}`}}}},
		{Role: "assistant", Content: "Исправил долг."},
		{Role: "assistant", Content: "Понял."},
	}}
	runner := assistant.New(client, budget.New(d.store, time.UTC), time.UTC).WithDebts(d.debts)
	d.handler = New(runner, budget.New(d.store, time.UTC), logger).WithDebts(d.debts).WithBotUsername("@family_bot")

	d.message(1, "Костя должен 80 рублей", nil)
	d.fake.find(t, "sendMessage", "1", "80 ₽")
	d.fake.reset()
	d.message(1, "ой, не 80, а 60", nil)
	d.fake.find(t, "sendMessage", "1", "Исправил долг.")
	d.fake.find(t, "sendMessage", "1", "60 ₽")
	d.fake.find(t, "sendMessage", "1", `"request_users":{"request_id":1`)
	if invite, ok := d.handler.pendingInvite(1); !ok || invite.debtID != 1 {
		t.Fatal("corrected debt must stay ready to send")
	}

	d.fake.reset()
	d.message(1, "как дела", nil)
	if _, ok := d.handler.pendingInvite(1); ok {
		t.Fatal("unrelated message must close the recipient choice")
	}
	d.fake.mu.Lock()
	defer d.fake.mu.Unlock()
	for _, call := range d.fake.calls {
		if strings.Contains(call.form["reply_markup"], "request_users") {
			t.Fatal("unrelated message offered the debt again")
		}
	}
}

func TestThumbsDownUndoesOnlyEntriesFromThatReply(t *testing.T) {
	d := newDebtBot(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := &scriptedLLM{replies: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":120,"category":"продукты","comment":"хлеб"}`}}}},
	}}
	expenses := budget.New(d.store, time.UTC)
	runner := assistant.New(client, expenses, time.UTC).WithDebts(d.debts)
	d.handler = New(runner, expenses, logger).WithDebts(d.debts).WithBotUsername("@family_bot")
	d.message(1, "хлеб 12", nil)
	reply := d.fake.find(t, "sendMessage", "1", "<b>−120 ₽ хлеб</b>\n( Продукты ) Проверь сумму: она отличается от указанной.")
	d.fake.mu.Lock()
	replyID := 0
	for i, call := range d.fake.calls {
		if call.method == reply.method && call.form["text"] == reply.form["text"] {
			replyID = i + 1
		}
	}
	d.fake.mu.Unlock()
	thumbsDown := []models.ReactionType{{Type: models.ReactionTypeTypeEmoji, ReactionTypeEmoji: &models.ReactionTypeEmoji{Type: models.ReactionTypeTypeEmoji, Emoji: "👎"}}}
	react := func(from int64) {
		d.handler.Handle(context.Background(), d.client, &models.Update{MessageReaction: &models.MessageReactionUpdated{
			Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate}, MessageID: replyID, User: &models.User{ID: from}, NewReaction: thumbsDown,
		}})
	}
	d.fake.reset()
	react(2)
	if d.fake.sentTo("1") != 0 {
		t.Fatal("stranger reaction offered undo")
	}
	react(1)
	d.fake.find(t, "sendMessage", "1", "«хлеб»")
	ask := d.fake.find(t, "sendMessage", "1", fmt.Sprintf(`"callback_data":"undo:%d"`, replyID))
	if !strings.Contains(ask.form["reply_markup"], `"style":"danger"`) {
		t.Fatalf("undo button is not marked as dangerous: %s", ask.form["reply_markup"])
	}
	userID := int64(1)
	if list, err := d.store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: &userID}); err != nil || list.TotalCount != 1 {
		t.Fatalf("reaction deleted before confirmation: %+v %v", list, err)
	}
	d.handler.Handle(context.Background(), d.client, &models.Update{CallbackQuery: &models.CallbackQuery{ID: "undo", From: models.User{ID: 1}, Data: fmt.Sprintf("undo:%d", replyID),
		Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: 99, Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate}}}}})
	d.fake.find(t, "editMessageText", "1", "↩️ Отменил")
	if list, err := d.store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: &userID}); err != nil || list.TotalCount != 0 {
		t.Fatalf("expense not undone: %+v %v", list, err)
	}
	d.handler.Handle(context.Background(), d.client, &models.Update{CallbackQuery: &models.CallbackQuery{ID: "again", From: models.User{ID: 1}, Data: fmt.Sprintf("undo:%d", replyID),
		Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: 99, Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate}}}}})
	d.fake.find(t, "answerCallbackQuery", "", "Отменить уже нельзя")
}

func TestDebtButtonsShortenNameButKeepAmount(t *testing.T) {
	d := domain.Debt{ID: 5, Direction: domain.IOwe, Counterparty: "Some_well_boy", Currency: "GEL", Amount: 6167, Remaining: 6167}
	rows := debtsKeyboard(domain.DebtList{Invites: []domain.Debt{d}}, 1, domain.LanguageRussian)
	got := rows[0][0].Text
	if !strings.HasPrefix(got, "✅ Дали деньги: Some_") || !strings.HasSuffix(got, "61,67 ₾") || !strings.Contains(got, "…") || len([]rune(got)) > maxButtonRunes {
		t.Fatalf("button = %q", got)
	}
	d.Counterparty = "Самвел"
	if got := debtsKeyboard(domain.DebtList{Invites: []domain.Debt{d}}, 1, domain.LanguageRussian)[0][0].Text; got != "✅ Дали деньги: Самвел, 61,67 ₾" {
		t.Fatalf("short name changed: %q", got)
	}
}

func TestMergedDebtAloneShowsTotal(t *testing.T) {
	me, maksim, imran := int64(1), int64(5), int64(6)
	settlement := int64(9)
	merged := domain.Debt{ID: 1, CreatedBy: maksim, CreditorID: &maksim, DebtorID: &me, SettlementID: &settlement, Status: domain.DebtConfirmed, Direction: domain.IOwe,
		Counterparty: "Maksim", Currency: "GEL", Amount: 6965, Remaining: 6965, Comment: "🧮 объединено: 61,67 ₾ за группу ребят + 10,50 ₾ − 2,52 ₾ такси до биржи"}
	single := domain.Debt{ID: 2, CreatedBy: me, CreditorID: &me, DebtorID: &imran, Status: domain.DebtConfirmed, Direction: domain.OwedToMe,
		Counterparty: "Имран", Currency: "GEL", Amount: 252, Remaining: 252}
	text := formatDebts(domain.DebtList{Items: []domain.Debt{merged, single}}, me, domain.LanguageRussian, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	if !strings.Contains(text, "такси до биржи\n<b>Итого: с меня 69,65 ₾</b>") ||
		!strings.Contains(text, "👤 <b>Имран</b>\n• 2,52 ₾\n<b>Итого: мне должны 2,52 ₾</b>") ||
		strings.Count(text, "Итого") != 2 {
		t.Fatalf("text = %s", text)
	}
}

func TestNewDebtOffersMatchingProfileAndContacts(t *testing.T) {
	for _, mode := range []domain.WidgetMode{domain.WidgetModeOff, domain.WidgetModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			checkMatchingDebtChoice(t, mode)
		})
	}
}

func checkMatchingDebtChoice(t *testing.T, mode domain.WidgetMode) {
	t.Helper()
	d := newDebtBot(t)
	ctx := context.Background()
	for id, name := range map[int64]string{2: "Some_well_boy", 3: "Вася"} {
		if err := d.store.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, partner := range []struct {
		id    int64
		label string
	}{{2, "Самвел"}, {3, "Вася"}} {
		created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: partner.label, Amount: 100})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := d.debts.InviteUser(ctx, created.ID, 1, partner.id); err != nil {
			t.Fatal(err)
		}
		if _, err := d.debts.Accept(ctx, created.ID, partner.id, false); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	client := &scriptedLLM{replies: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_debt", Arguments: `{"direction":"owed_to_me","counterparty":"Самвел","amount":5,"comment":"за обед <3"}`}}}},
		{Role: "assistant", Content: "Выбери получателя ниже."},
	}}
	service := budget.New(d.store, time.UTC)
	d.handler = New(assistant.New(client, service, time.UTC).WithDebts(d.debts), service, slog.New(slog.NewTextHandler(io.Discard, nil))).WithDebts(d.debts).WithBotUsername("@family_bot")
	settings := widget.New(d.store)
	if err := settings.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetMode(ctx, 1, mode); err != nil {
		t.Fatal(err)
	}
	d.handler.WithWidgets(settings)
	if mode == domain.WidgetModeOn {
		d.message(1, buttonDebts, nil)
		d.fake.find(t, "sendMessage", "1", buttonDebts)
	}
	d.fake.reset()
	d.message(1, "Самвел мне должен 5 рублей за обед <3", nil)
	list := d.fake.find(t, "sendMessage", "1", "Кому отправить долг 5 ₽?")
	if !strings.Contains(list.form["text"], "за обед &lt;3") || !strings.Contains(list.form["text"], `href="tg://user?id=2">📨 Самвел (Some_well_boy)</a>`) {
		t.Fatalf("choice text = %q", list.form["text"])
	}
	var keyboard models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(list.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	if len(keyboard.Keyboard) < 3 || !strings.Contains(keyboard.Keyboard[0][0].Text, "Самвел") || keyboard.Keyboard[len(keyboard.Keyboard)-1][0].Text != buttonBack {
		t.Fatalf("keyboard = %+v", keyboard.Keyboard)
	}
	for _, row := range keyboard.Keyboard {
		for _, key := range row {
			if key.Text == buttonPickContact {
				t.Fatalf("contact picker in the recent list: %+v", keyboard.Keyboard)
			}
		}
	}
	invite, ok := d.handler.pendingInvite(1)
	if !ok {
		t.Fatal("invite missing")
	}
	invite.listing = false
	contact := models.KeyboardButton{}
	for _, row := range chooseKeyboard(invite).Keyboard {
		for _, key := range row {
			if key.Text == buttonPickContact {
				contact = key
			}
		}
	}
	if contact.RequestUsers == nil || contact.RequestUsers.RequestID <= 0 {
		t.Fatal("contact picker missing from the main invite keyboard")
	}
	if d.fake.sentTo("2") != 0 || d.fake.sentTo("3") != 0 || len(callsOf(d.fake, "sendWidget")) != 0 {
		t.Fatal("the picker should be a chat message and await explicit selection")
	}
	recipient := int64(2)
	if mode == domain.WidgetModeOff {
		d.message(1, keyboard.Keyboard[0][0].Text, nil)
		d.fake.find(t, "sendMessage", "2", "просит подтвердить долг")
		if d.fake.sentTo("3") != 0 {
			t.Fatal("request sent to someone else")
		}
	} else {
		recipient = 3
		d.message(1, "", &models.UsersShared{RequestID: int(contact.RequestUsers.RequestID), Users: []models.SharedUser{{UserID: 3}}})
		d.fake.find(t, "sendMessage", "3", "просит подтвердить долг")
		if d.fake.sentTo("2") != 0 {
			t.Fatal("suggested recipient received the request despite contact selection")
		}
	}
	requested, err := d.debts.Get(ctx, invite.debtID, 1)
	if err != nil || requested.Status != domain.DebtPending || requested.Amount != 500 || requested.InviteeID == nil || *requested.InviteeID != recipient {
		t.Fatalf("запрос долга = %+v, ошибка = %v", requested, err)
	}
	d.press(recipient, callback(cbDebtAccept, invite.debtID, false))
	confirmed, err := d.debts.Get(ctx, invite.debtID, recipient)
	if err != nil || confirmed.Status != domain.DebtConfirmed || confirmed.Direction != domain.IOwe || confirmed.Remaining != 500 {
		t.Fatalf("подтверждённый долг = %+v, ошибка = %v", confirmed, err)
	}
}

func TestSentDebtsListOpensCardAndRemindRespectsInterval(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	var ids []int64
	for _, to := range []struct {
		id   int64
		name string
	}{{2, "Вася"}, {3, "Петя"}} {
		created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: to.name, Amount: 22400, Comment: "такси"})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := d.debts.InviteUser(ctx, created.ID, 1, to.id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, created.ID)
	}
	d.fake.reset()
	d.message(1, "/debts", nil)
	d.fake.find(t, "sendMessage", "1", sentListCallback)
	d.press(1, sentListCallback)
	list := d.fake.find(t, "sendMessage", "1", "Выбери долг")
	if !strings.Contains(list.form["reply_markup"], "Вася · 224 ₽ · такси") || !strings.Contains(list.form["reply_markup"], callback(cbDebtSent, ids[1], false)) {
		t.Fatalf("sent list = %s", list.form["reply_markup"])
	}
	d.press(1, callback(cbDebtSent, ids[1], false))
	card := d.fake.find(t, "editMessageText", "1", "Петя тебе должен 224 ₽")
	if !strings.Contains(card.form["text"], "За что: такси") ||
		!strings.Contains(card.form["text"], "Отправлено:") ||
		strings.Contains(card.form["text"], "Ссылка создана:") ||
		!strings.Contains(card.form["reply_markup"], sentListEditCallback) ||
		!strings.Contains(card.form["reply_markup"], callback(cbDebtRemind, ids[1], false)) {
		t.Fatalf("card = %+v", card.form)
	}
	before := d.fake.sentTo("3")
	d.press(1, callback(cbDebtRemind, ids[1], false))
	d.fake.find(t, "answerCallbackQuery", "", "Напомнить Петя можно после")
	if d.fake.sentTo("3") != before {
		t.Fatal("reminder ignored the 6 hour interval")
	}
	d.press(2, callback(cbDebtRemind, ids[1], false))
	if d.fake.sentTo("3") != before {
		t.Fatal("someone else reminded the debt")
	}
}

func TestDebtsScreenTopButtonsOrderAndStyle(t *testing.T) {
	d := newDebtBot(t)
	d.handler.WithReceipts(receipt.New(d.store)).WithGifts(gift.New(&giftFlowRepo{}))
	ctx := context.Background()
	if _, err := d.debts.AddPaymentDetails(ctx, 1, "Т-Банк +79001234567"); err != nil {
		t.Fatal(err)
	}

	_, rows, err := d.handler.debtsScreen(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("without debts expected 3 rows, got %d: %+v", len(rows), rows)
	}

	if _, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 50000, Currency: "RUB"}); err != nil {
		t.Fatal(err)
	}
	_, rows, err = d.handler.debtsScreen(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 4 {
		t.Fatalf("expected top 3 + debt rows, got %d: %+v", len(rows), rows)
	}
	wantTop := []struct {
		text string
		data string
	}{
		{buttonOpenReceipts, receiptListCallback},
		{buttonGiftCollections, giftCallbackPrefix + "owner"},
		{fmt.Sprintf(buttonPaymentMine, "Т-Банк"), paymentCallback},
	}
	for i, want := range wantTop {
		if len(rows[i]) != 1 {
			t.Fatalf("row %d = %+v", i, rows[i])
		}
		btn := rows[i][0]
		if btn.Text != want.text || btn.CallbackData != want.data || btn.Style != "" {
			t.Fatalf("row %d = %+v, want text=%q data=%q style=default", i, btn, want.text, want.data)
		}
	}
	if rows[3][0].Style != "" {
		t.Fatalf("debt row should stay unstyled, got %+v", rows[3][0])
	}

}

func TestDebtsScreenKeepsConfirmedPairSeparateWithNetTotal(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	if err := d.store.UpsertUser(ctx, 2, "Максим"); err != nil {
		t.Fatal(err)
	}
	owed, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Максим", Amount: 1200, Currency: "RUB", Comment: "чек"})
	if err != nil {
		t.Fatal(err)
	}
	owe, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "Максим", Amount: 3200, Currency: "RUB", Comment: "за падл"})
	if err != nil {
		t.Fatal(err)
	}
	for _, debt := range []domain.Debt{owed, owe} {
		invitee := int64(2)
		if _, err := d.store.SetDebtInvite(ctx, debt.ID, 1, domain.DebtInvite{InviteeID: &invitee}); err != nil {
			t.Fatal(err)
		}
		if _, err := d.store.AcceptDebtInvite(ctx, debt.ID, invitee, false); err != nil {
			t.Fatal(err)
		}
	}
	text, rows, err := d.handler.debtsScreen(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"• мне должны 12 ₽ · чек",
		"• с меня 32 ₽ · за падл",
		"[32 ₽ − 12 ₽]\n<b>Итого: с меня 20 ₽</b>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
	if strings.Contains(text, "0 ₽ из") || strings.Count(text, "•") != 2 {
		t.Fatalf("unexpected debt lines: %q", text)
	}
	for _, row := range rows {
		for _, button := range row {
			if button.CopyText != nil {
				t.Fatalf("unexpected copy button: %+v", button)
			}
		}
	}
}
