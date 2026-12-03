package telegram

import (
	"context"
	"errors"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type menuHTTPClient func(*http.Request) (*http.Response, error)

func (f menuHTTPClient) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestKeyboardMessageRetriesGoAwayInSameChat(t *testing.T) {
	var chats []string
	client, err := bot.New("123:test", bot.WithSkipGetMe(), bot.WithHTTPClient(time.Second, menuHTTPClient(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		chats = append(chats, r.FormValue("chat_id"))
		if len(chats) == 1 {
			return nil, errors.New("http2: Transport received Server's graceful shutdown GOAWAY")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{}}`)), Header: make(http.Header)}, nil
	})))
	if err != nil {
		t.Fatal(err)
	}
	handler := New(nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	handler.sendKeyboardMessage(context.Background(), client, 42, "Всего", "", wealthKeyboard(domain.LanguageRussian))
	if !reflect.DeepEqual(chats, []string{"42", "42"}) {
		t.Fatalf("отправки в чаты %v, ожидался повтор в том же чате", chats)
	}
}

func TestActionFor(t *testing.T) {
	cases := map[string]menuAction{
		"📊 Бюджет":                actionBudget,
		" 💰 Капитал ":             actionCapital,
		"📈 Портфель":              actionPortfolio,
		"📈 Крипта и акции":        actionPortfolio,
		"📈 Акции":                 actionStocks,
		"💎 Крипта":                actionCrypto,
		"🕒 История":               actionBudget,
		"🕒 Последние":             actionRecent,
		"💰 Всего":                 actionCapital,
		"/recent":                 actionRecent,
		"₿ Крипта":                actionCrypto,
		"🌐 Веб-панель":            actionPanel,
		"🪙 Крипта":                actionCrypto,
		"/crypto":                 actionCrypto,
		"/stocks":                 actionStocks,
		"💰 Всего денег":           actionCapital,
		"🏦 Вклады":                actionDeposits,
		"💼 Капитал":               actionWealth,
		"💼 Финансы":               actionWealth,
		"💼 Инвестиции":            actionWealth,
		"/wealth":                 actionWealth,
		"/investments":            actionWealth,
		"⬅️ Назад":                actionBack,
		"🔐 Веб-панель":            actionPanel,
		"/start":                  actionStart,
		"/start panel":            actionPanel,
		"/start web":              actionPanel,
		"/start@family_bot panel": actionPanel,
		"/menu":                   actionMenu,
		buttonHelp:                actionStart,
		"❔":                       actionStart,
		"Помощь ❔":                actionStart,
		"/budget@family_bot":      actionBudget,
		"/panel":                  actionPanel,
		"🤝 Долги":                 actionDebts,
		"/debts":                  actionDebts,
		"💳 Кредиты":               actionCredits,
		"/credits":                actionCredits,
		buttonFeedback:            actionFeedback,
		"/feedback":               actionFeedback,
		"кофе 350":                actionNone,
		"покажи бюджет":           actionNone,
		"/unknown":                actionNone,
	}
	for text, want := range cases {
		if got := actionFor(text); got != want {
			t.Fatalf("actionFor(%q) = %q; want %q", text, got, want)
		}
	}
}

func TestMoneyFormatting(t *testing.T) {
	cases := map[string]string{
		money(560144584, "RUB"): "5 601 445,84 ₽",
		money(-3872, "RUB"):     "−38,72 ₽",
		money(300000, "GEL"):    "3 000,00 ₾",
		money(25410, "USD"):     "254,10 $",
		money(100, "AMD"):       "1,00 AMD",
		percent(-1134, 26533):   "−4,2%",
		percent(1368, 56142):    "+2,4%",
		rate(885):               "8,85%",
		rate(1370):              "13,7%",
		rate(1300):              "13%",
		quantity(312084):        "0,00312084",
	}
	for got, want := range cases {
		if got != want {
			t.Fatalf("got %q; want %q", got, want)
		}
	}
}

func TestFormatDepositsShowsCurrencyAndRubles(t *testing.T) {
	maturity := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	value := domain.Money(9719340)
	text := formatDeposits([]domain.DepositView{{
		Deposit:  domain.Deposit{Bank: "Bank of Georgia", Principal: 300000, Currency: "GEL", RateBP: 885},
		State:    domain.DepositState{Balance: 300000, AccruedInterest: 4800, MaturityAt: &domain.Date{Time: maturity}},
		ValueRUB: &value,
	}}, domain.DefaultLanguage())
	for _, part := range []string{"Банк         Сумма ₾   %      До\n", "Bank of Geo…  3 048  8,85% 15.11.26", "Всего с процентами: <b>97 193,40 ₽</b>"} {
		if !strings.Contains(text, part) {
			t.Fatalf("text = %q; missing %q", text, part)
		}
	}
}

func TestFormatDepositsGroupsByCurrencyAndSortsByMaturity(t *testing.T) {
	deposit := func(bank, currency string, maturity *time.Time) domain.DepositView {
		view := domain.DepositView{Deposit: domain.Deposit{Bank: bank, Currency: currency, RateBP: 1300}, State: domain.DepositState{Balance: 10000000}}
		if maturity != nil {
			view.State.MaturityAt = &domain.Date{Time: *maturity}
		}
		return view
	}
	soon, later := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	text := formatDeposits([]domain.DepositView{deposit("Поздний", "RUB", &later), deposit("Тбилиси", "GEL", &soon), deposit("Бессрочный", "RUB", nil), deposit("Скорый", "RUB", &soon)}, domain.DefaultLanguage())
	want := "🏦 <b>Вклады</b>\n<pre>Банк       Сумма ₽  %     До\n" +
		"-------------------------------\n" +
		"Скорый     100 000 13% 01.11.26\n" +
		"Поздний    100 000 13% 01.02.27\n" +
		"Бессрочный 100 000 13%    —</pre>\n\n" +
		"<pre>Банк    Сумма ₾  %     До\n" +
		"----------------------------\n" +
		"Тбилиси 100 000 13% 01.11.26</pre>"
	if !strings.HasPrefix(text, want) {
		t.Fatalf("text:\n%s\nwant prefix:\n%s", text, want)
	}
}

func TestFormatCreditsSortsByNextPayment(t *testing.T) {
	today := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)
	text := formatCredits([]domain.Credit{
		{Name: "Ипотека", Amount: 3500000, DueDay: 15, Active: true},
		{Name: "Автокредит на машину жены", Amount: 1250050, DueDay: 31, Active: true},
		{Name: "Рассрочка", Amount: 500000, DueDay: 23, Active: true},
		{Name: "Кредитка", Amount: 100000, DueDay: 1},
	}, today, domain.DefaultLanguage())
	for _, part := range []string{
		"Рассрочка        5 000 ₽  сегодня",
		"Автокредит на…  12 500 ₽    31.10",
		"Ипотека         35 000 ₽    15.11",
		"В месяц: <b>52 500,50 ₽</b>",
		"⏸ На паузе: Кредитка",
	} {
		if !strings.Contains(text, part) {
			t.Fatalf("text = %q; missing %q", text, part)
		}
	}
	if strings.Index(text, "Рассрочка") > strings.Index(text, "Ипотека") {
		t.Fatalf("credits are not sorted by the next payment: %q", text)
	}
	if formatCredits(nil, today, domain.DefaultLanguage()) != textCreditsEmpty {
		t.Fatal("empty list must show the hint")
	}
}

func TestFormatBudgetShowsAllLines(t *testing.T) {
	text := formatBudget(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), domain.Budget{IncomeAmount: 15000000, ExpenseAmount: 5000000, Saved: 10000000, InvestedInAssets: 1000000, InvestedInCrypto: 1000000, DepositPaidOut: 50050, FreeCash: 9050050, HasStocks: true, HasDeposits: true}, domain.DefaultLanguage())
	if want := "За октябрь: +100 000,00 ₽\n💰 Получено: 150 000,00 ₽\n💸 Потрачено: 50 000,00 ₽"; text != want {
		t.Fatalf("text = %q", text)
	}
}

func TestMenuButtonIsAnsweredWithoutAI(t *testing.T) {
	var texts, markups []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			texts = append(texts, r.FormValue("text"))
			markups = append(markups, r.FormValue("reply_markup"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	handler := New(nil, budget.New(memory.New(), time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil))).WithMenu(invest.New(nil, nil, time.Hour, time.UTC))
	handler.Handle(context.Background(), client, &models.Update{Message: &models.Message{
		From: &models.User{ID: 42, FirstName: "Тест"},
		Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		Text: "/start",
	}})
	var sent int
	for i, text := range texts {
		if text == greeting {
			sent++
			if !strings.Contains(markups[i], buttonBudget) || !strings.Contains(markups[i], buttonHelp) || !strings.Contains(markups[i], `"is_persistent":true`) {
				t.Fatalf("greeting without menu keyboard: %q", markups[i])
			}
		}
	}
	if sent != 1 {
		t.Fatalf("texts = %q; want the greeting once", texts)
	}
}

func TestMenuKeyboardLayout(t *testing.T) {
	var got [][]string
	for _, row := range menuKeyboard(domain.LanguageRussian).Keyboard {
		var texts []string
		for _, button := range row {
			texts = append(texts, button.Text)
		}
		got = append(got, texts)
	}
	want := [][]string{
		{buttonBudget, buttonWealth},
		{buttonDebts, buttonHelp},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("keyboard = %q; want %q", got, want)
	}
	got = nil
	for _, row := range wealthKeyboard(domain.LanguageRussian).Keyboard {
		var texts []string
		for _, button := range row {
			texts = append(texts, button.Text)
		}
		got = append(got, texts)
	}
	want = [][]string{{buttonCapital, buttonDeposits}, {buttonStocks, buttonCrypto}, {buttonBack, buttonCredits}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("wealth keyboard = %q; want %q", got, want)
	}
}

type depositsOnlyRepo struct{ invest.Repository }

func (depositsOnlyRepo) ListDeposits(context.Context, *int64) ([]domain.Deposit, error) {
	return nil, nil
}

func (depositsOnlyRepo) ListHoldings(context.Context, *int64) ([]domain.Holding, error) {
	return nil, nil
}

func (depositsOnlyRepo) ListOpenings(context.Context, *int64) ([]domain.Opening, error) {
	return nil, nil
}

func TestInWealth(t *testing.T) {
	for _, action := range []menuAction{actionCapital, actionDeposits, actionStocks, actionCrypto, actionCredits} {
		if !inWealth(action) {
			t.Fatalf("%q must keep the «Капитал» submenu", action)
		}
	}
	for _, action := range []menuAction{actionBudget, actionRecent, actionDebts, actionStart, actionBack, actionWealth} {
		if inWealth(action) {
			t.Fatalf("%q must not keep the «Капитал» submenu", action)
		}
	}
}

func TestWealthSubmenuStaysUntilBack(t *testing.T) {
	var markups []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			markups = append(markups, r.FormValue("reply_markup"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	handler := New(nil, budget.New(memory.New(), time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil))).WithMenu(invest.New(depositsOnlyRepo{}, nil, time.Hour, time.UTC)).WithCredits(credit.New(memory.New(), time.UTC))
	press := func(text string) string {
		markups = nil
		handler.Handle(context.Background(), client, &models.Update{Message: &models.Message{
			From: &models.User{ID: 42, FirstName: "Тест"},
			Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
			Text: text,
		}})
		if len(markups) != 1 {
			t.Fatalf("%q sent %d messages, want 1", text, len(markups))
		}
		return markups[0]
	}
	if markup := press(buttonWealth); !strings.Contains(markup, buttonCapital) || !strings.Contains(markup, buttonDeposits) || !strings.Contains(markup, buttonStocks) || !strings.Contains(markup, buttonCrypto) || !strings.Contains(markup, buttonCredits) || !strings.Contains(markup, buttonBack) || strings.Contains(markup, buttonBudget) {
		t.Fatalf("«Капитал» did not open the submenu: %q", markup)
	}
	if markup := press(buttonCapital); !strings.Contains(markup, buttonBack) || strings.Contains(markup, buttonBudget) {
		t.Fatalf("«Всего» left the submenu: %q", markup)
	}
	if markup := press(buttonDeposits); !strings.Contains(markup, buttonBack) || strings.Contains(markup, buttonBudget) {
		t.Fatalf("«Вклады» left the submenu: %q", markup)
	}
	if markup := press(buttonCredits); !strings.Contains(markup, buttonBack) || !strings.Contains(markup, buttonStocks) || strings.Contains(markup, buttonBudget) {
		t.Fatalf("credits left finances menu: %q", markup)
	}
	if markup := press(buttonBack); !strings.Contains(markup, buttonWealth) || !strings.Contains(markup, buttonBudget) || strings.Contains(markup, buttonBack) {
		t.Fatalf("«Назад» did not restore the main menu: %q", markup)
	}
}

func TestMenuCommandRestoresPersistentKeyboard(t *testing.T) {
	var replyMarkup string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			replyMarkup = r.FormValue("reply_markup")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	handler := New(nil, budget.New(memory.New(), time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil))).WithMenu(invest.New(nil, nil, time.Hour, time.UTC))
	handler.Handle(context.Background(), client, &models.Update{Message: &models.Message{
		From: &models.User{ID: 42, FirstName: "Тест"},
		Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		Text: "/menu",
	}})
	if !strings.Contains(replyMarkup, buttonBudget) || !strings.Contains(replyMarkup, `"is_persistent":true`) {
		t.Fatalf("/menu did not restore the persistent keyboard: %q", replyMarkup)
	}
}

func testPortfolio() domain.Portfolio {
	money := func(v domain.Money) *domain.Money { return &v }
	price := func(v domain.Price) *domain.Price { return &v }
	updated := time.Date(2026, 10, 21, 9, 5, 0, 0, time.UTC)
	return domain.Portfolio{
		Positions: []domain.Position{
			{AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 100 * 100000000, Cost: 3000000, CostCurrency: "RUB", Price: price(31050000000), Value: money(3105000), Profit: money(105000), ValueRUB: money(3105000), PriceUpdatedAt: &updated},
			{AssetType: domain.CryptoAsset, Ticker: "BTC", Quantity: 312084, Cost: 21957, CostCurrency: "USD", Value: money(21045), Profit: money(-912), ValueRUB: money(1704645), PriceUpdatedAt: &updated},
			{AssetType: domain.CryptoAsset, Ticker: "XAUT", Quantity: 23313487, Cost: 109829, CostCurrency: "USD", Value: money(95935), Profit: money(-13894), PriceUpdatedAt: &updated},
			{AssetType: domain.CryptoAsset, Ticker: "XLM", Quantity: 150000000, Cost: 50, CostCurrency: "USD", Value: money(45), Profit: money(-5), PriceUpdatedAt: &updated},
			{AssetType: domain.CryptoAsset, Ticker: "HPOS10I", Quantity: 1234567800000, Cost: 1000, CostCurrency: "USD"},
		},
		TotalValueRUB: 4809645,
		Warning:       "котировки <MOEX> недоступны",
	}
}

func TestFormatPortfolioSplitsCryptoAndStocks(t *testing.T) {
	text := formatPortfolio(testPortfolio(), actionPortfolio, time.FixedZone("MSK", 3*60*60), domain.DefaultLanguage())
	want := []string{
		"<b>Крипта</b>\n<pre>" +
			"Монета  Сумма $ Прибыль $   %\n" +
			"-------------------------------\n" +
			"BTC       210     -9,12    -4,1\n" +
			"XAUT      959      -139   -12,6\n" +
			"XLM      0,45     -0,05   -10,0\n" +
			"HPOS10I     —         —       —\n" +
			"-------------------------------\n" +
			"Итого    1170      -148   -11,2</pre>",
		"<b>Акции</b>\n<pre>" +
			"Акция Цена Сумма ₽ Прибыль ₽   %\n" +
			"---------------------------------\n" +
			"SBER  311  31 050    +1050   +3,5</pre>",
		"Всего в рублях: <b>48 096,45 ₽</b>",
		"Цены на 21.10 12:05",
		"⚠️ котировки &lt;MOEX&gt; недоступны",
	}
	for _, part := range want {
		if !strings.Contains(text, part) {
			t.Fatalf("missing:\n%s\nin:\n%s", part, text)
		}
	}
	// На телефоне в блок <pre> влезает около 39 символов, шире — строки переносятся.
	for _, marker := range []string{"<b>Крипта</b>\n<pre>", "<b>Акции</b>\n<pre>"} {
		start := strings.Index(text, marker) + len(marker)
		end := strings.Index(text[start:], "</pre>") + start
		for _, line := range strings.Split(text[start:end], "\n") {
			if width := len([]rune(line)); width > 36 {
				t.Fatalf("table line is too wide (%d): %q", width, line)
			}
		}
	}
	if strings.Index(text, "<b>Крипта</b>") > strings.Index(text, "<b>Акции</b>") {
		t.Fatal("crypto must go first")
	}
}

func TestFormatPortfolioSeparateButtons(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	crypto := formatPortfolio(testPortfolio(), actionCrypto, msk, domain.DefaultLanguage())
	if !strings.HasPrefix(crypto, "💎 <b>Крипта</b>\n<pre>Монета") || strings.Contains(crypto, "SBER") || !strings.Contains(crypto, "Всего в рублях: <b>17 046,45 ₽</b>") {
		t.Fatalf("crypto:\n%s", crypto)
	}
	stocks := formatPortfolio(testPortfolio(), actionStocks, msk, domain.DefaultLanguage())
	if !strings.HasPrefix(stocks, "📈 <b>Акции</b>\n<pre>Акция") || strings.Contains(stocks, "BTC") || strings.Contains(stocks, "Всего в рублях") {
		t.Fatalf("stocks:\n%s", stocks)
	}
	if empty := formatPortfolio(domain.Portfolio{Positions: testPortfolio().Positions[1:]}, actionStocks, msk, domain.DefaultLanguage()); !strings.HasPrefix(empty, "📈 Акций пока нет") {
		t.Fatalf("empty stocks: %s", empty)
	}
}

func TestFormatNetWorthSplitsCryptoAndStocks(t *testing.T) {
	text := formatNetWorth(domain.NetWorth{Total: 1000000, FreeCash: 500000, AssetsValue: 300000, CryptoValue: 300000, DepositsValue: 200000}, nil, domain.DefaultLanguage())
	if !strings.Contains(text, "Крипта: 3 000,00 ₽") || strings.Contains(text, "Акции:") || !strings.Contains(text, "Вклады: 2 000,00 ₽") {
		t.Fatalf("text = %q", text)
	}
}

func TestFormatNetWorthListsAccounts(t *testing.T) {
	value := domain.Money(4290000)
	main := domain.Money(20150000)
	accounts := []domain.AccountBalance{
		{Account: domain.MainAccount(1), Balance: 20150000, ValueRUB: &main},
		{Account: domain.Account{ID: 5, Name: "TBC", Currency: "GEL"}, Balance: 130000, ValueRUB: &value},
		{Account: domain.Account{ID: 6, Name: "Старый", Currency: "USD", Archived: true}},
	}
	text := formatNetWorth(domain.NetWorth{Total: 24440000, FreeCash: 24440000, Revaluation: 390000}, accounts, domain.DefaultLanguage())
	for _, want := range []string{
		"Деньги на руках: 244 400,00 ₽\n  • Основной: 201 500,00 ₽\n  • TBC: 1 300,00 ₾ ≈ 42 900,00 ₽\n\nВклады: 0,00 ₽",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
	if strings.Contains(text, "переоценка") {
		t.Fatalf("revaluation must not be shown: %q", text)
	}
	if strings.Contains(text, "Старый") {
		t.Fatalf("text = %q; archived empty account must be hidden", text)
	}
	if only := formatNetWorth(domain.NetWorth{FreeCash: 20150000}, accounts[:1], domain.DefaultLanguage()); strings.Contains(only, "Основной") {
		t.Fatalf("text = %q; without other accounts the screen must stay as before", only)
	}
}

func TestFormatRecentGroupsByDay(t *testing.T) {
	day := func(d, h int) time.Time { return time.Date(2026, 10, d, h, 0, 0, 0, time.UTC) }
	entry := func(date, added time.Time, id int64, amount domain.Money, comment, category string) recentEntry {
		what, original := entryParts(comment, category)
		return recentEntry{date: date, added: added, id: id, amount: amount, original: original, what: what}
	}
	entries := pickRecent([]recentEntry{
		entry(day(21, 0), day(22, 9), 1, -99420, "такси", "транспорт"),
		entry(day(22, 0), day(22, 10), 2, -35000, "", "еда"),
		entry(day(22, 0), day(22, 8), 3, 15000000, "зарплата за октябрь и премия", "зарплата"),
		entry(day(19, 0), day(22, 10), 1, 120000, "<возврат>", "возврат"),
	}, day(22, 0))
	text := formatRecent(entries, day(22, 0), domain.Summary{ExpenseAmount: 125050, IncomeAmount: 15000000}, 3, true, domain.LanguageRussian)
	want := "<b>Сегодня:</b>\n" +
		"💰 Получено: 150 000 ₽\n" +
		"💸 Потрачено: −1 250,50 ₽\n<pre>" +
		"Сегодня\n" +
		"    -350,00  еда\n" +
		"+150 000,00  зарплата за\n" +
		"             октябрь и\n" +
		"             премия 🟢\n" +
		"\n" +
		"Вчера\n" +
		"    -994,20  такси\n" +
		"\n" +
		"Пн, 19 октября\n" +
		"   +1200,00  &lt;возврат&gt; 🟢\n" +
		"…</pre>"
	if text != want {
		t.Fatalf("text:\n%s\nwant:\n%s", text, want)
	}
	if formatRecent(nil, day(22, 0), domain.Summary{}, 0, true, domain.LanguageRussian) != "🕒 Записей пока нет. Напиши, например: «кофе 350»." {
		t.Fatal("empty recent")
	}
	if text := formatRecent(entries[2:], day(22, 0), domain.Summary{}, 0, true, domain.LanguageRussian); !strings.HasPrefix(text, "<b>Сегодня:</b>\n💰 Получено: 0 ₽\n💸 Потрачено: 0 ₽\n<pre>Вчера") {
		t.Fatalf("no spending text = %q", text)
	}
}

func TestPickRecentKeepsWholeToday(t *testing.T) {
	today := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	fill := func(todayCount, yesterdayCount int) []recentEntry {
		var entries []recentEntry
		for i := range todayCount {
			entries = append(entries, recentEntry{date: today, id: int64(i)})
		}
		for i := range yesterdayCount {
			entries = append(entries, recentEntry{date: today.AddDate(0, 0, -1), id: int64(100 + i)})
		}
		return entries
	}
	if got := pickRecent(fill(14, 5), today); len(got) != 14 {
		t.Fatalf("today 14: got %d", len(got))
	}
	if got := pickRecent(fill(3, 12), today); len(got) != 10 {
		t.Fatalf("today 3: got %d", len(got))
	}
	if got := pickRecent(fill(70, 0), today); len(got) != recentMax {
		t.Fatalf("today 70: got %d", len(got))
	}
}

func TestFormatRecentShowsOriginalCurrencyColumn(t *testing.T) {
	day := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	var entries []recentEntry
	for i, c := range [][2]string{
		{"азиатская володарского и вок (24.20 GEL по курсу ЦБ 31.8869)", "еда"},
		{"79.00 GEL по курсу ЦБ 31.89", "транспорт"},
		{"1.63 GEL по курсу ЦБ 31.89", "еда"},
		{"кофе", "еда"},
		{"ноутбук (1234.50 USD по курсу ЦБ 82.85)", "покупки"},
	} {
		what, original := entryParts(c[0], c[1])
		entries = append(entries, recentEntry{date: day, added: day.Add(-time.Duration(i) * time.Minute), id: int64(i), amount: -77168, original: original, what: what})
	}
	want := "<pre>Сегодня\n" +
		"-771,68    24,20₾  азиатская\n" +
		"                   володарского\n" +
		"                   и вок\n" +
		"-771,68    79,00₾  транспорт\n" +
		"-771,68     1,63₾  еда\n" +
		"-771,68            кофе\n" +
		"-771,68  1234,50$  ноутбук</pre>"
	if text := formatRecent(entries, day, domain.Summary{ExpenseAmount: 308672}, 0, true, domain.LanguageRussian); !strings.Contains(text, want) {
		t.Fatalf("text:\n%s\nwant:\n%s", text, want)
	}
}

func TestRecentButtonCountsHiddenEntries(t *testing.T) {
	expenses := budget.New(memory.New(), time.UTC)
	ctx := context.Background()
	today := expenses.Today()
	for i := range 15 {
		date := today
		if i >= 3 {
			date = today.AddDate(0, 0, -1)
		}
		if _, err := expenses.Create(ctx, domain.CreateExpense{UserID: 1, Amount: domain.Money(10000 + i*100), Category: domain.Food, SpentAt: date, Comment: "хлеб"}); err != nil {
			t.Fatal(err)
		}
	}
	handler := New(nil, expenses, slog.New(slog.NewTextHandler(io.Discard, nil)))
	text, err := handler.menuText(ctx, 1, actionRecent)
	if err != nil || !strings.Contains(text, "💸 Потрачено: −303 ₽") || !strings.HasSuffix(text, "-108,00  хлеб\n…</pre>") {
		t.Fatalf("text = %q err = %v", text, err)
	}
}

func TestRecentButtonReadsOwnEntries(t *testing.T) {
	expenses := budget.New(memory.New(), time.UTC)
	ctx := context.Background()
	for _, in := range []domain.CreateExpense{
		{UserID: 1, Amount: 35000, Category: domain.Food, SpentAt: expenses.Today(), Comment: "кофе"},
		{UserID: 2, Amount: 99900, Category: domain.Food, SpentAt: expenses.Today(), Comment: "чужое"},
	} {
		if _, err := expenses.Create(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	handler := New(nil, expenses, slog.New(slog.NewTextHandler(io.Discard, nil)))
	text, err := handler.menuText(ctx, 1, actionRecent)
	if err != nil || !strings.Contains(text, "-350,00  кофе") || strings.Contains(text, "чужое") {
		t.Fatalf("text = %q err = %v", text, err)
	}
}

func TestRecentShowsMatchingOriginalCurrencyFirst(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	settings := currencyTestInputStore{1: {Code: "GEL"}}
	service := budget.New(store, time.UTC).WithInputCurrency(settings)
	for _, in := range []domain.CreateExpense{
		{UserID: 1, Amount: 90_00, Category: domain.Food, Comment: "чай", Source: &domain.OperationSource{Amount: 3_00, Currency: "GEL"}},
		{UserID: 1, Amount: 100_00, Category: domain.Food, Comment: "кофе (1.00 USD по курсу ЦБ 100)"},
		{UserID: 1, Amount: 20_00, Category: domain.Food, Comment: "вода"},
	} {
		in.SpentAt = service.Today()
		if _, err := store.CreateExpense(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	handler := New(nil, service, slog.New(slog.NewTextHandler(io.Discard, nil)))
	text, err := handler.recentText(ctx, 1, true)
	if err != nil || !strings.Contains(text, "-3,00₾  90,00 ₽") {
		t.Fatalf("recent text = %q, err = %v", text, err)
	}
	quote, _, err := handler.recentQuote(ctx, 1, 10)
	if err != nil || !strings.Contains(quote, "−3,00₾ (90,00 ₽) · чай") ||
		!strings.Contains(quote, "−100,00 ₽ (1,00$) · кофе") || !strings.Contains(quote, "−20,00 ₽ · вода") {
		t.Fatalf("recent quote = %q, err = %v", quote, err)
	}
	settings[1] = domain.InputCurrency{Code: "RUB"}
	quote, _, err = handler.recentQuote(ctx, 1, 10)
	if err != nil || !strings.Contains(quote, "−90,00 ₽ (3,00₾) · чай") {
		t.Fatalf("recent quote = %q, err = %v", quote, err)
	}
}

func TestEntryPartsSplitsRateNote(t *testing.T) {
	cases := [][4]string{
		{"ламаджо (26.00 GEL по курсу ЦБ 31.8869)", "еда", "ламаджо", "26,00₾"},
		{"1.00 GEL по курсу ЦБ 31.89", "транспорт", "транспорт", "1,00₾"},
		{"такси (12.50 USD по курсу ЦБ 82.85)", "транспорт", "такси", "12,50$"},
		{"кофе", "еда", "кофе", ""},
		{"", "еда", "еда", ""},
	}
	for _, c := range cases {
		if what, original := entryParts(c[0], c[1]); what != c[2] || original != c[3] {
			t.Fatalf("entryParts(%q) = %q, %q; want %q, %q", c[0], what, original, c[2], c[3])
		}
	}
}

func TestBudgetButtonShowsMonthAndRecentEntries(t *testing.T) {
	expenses := budget.New(memory.New(), time.UTC)
	if _, err := expenses.Create(context.Background(), domain.CreateExpense{UserID: 42, Amount: 35000, Category: domain.Food, Comment: "кофе <латте>"}); err != nil {
		t.Fatal(err)
	}
	handler := New(nil, expenses, slog.New(slog.NewTextHandler(io.Discard, nil))).WithMenu(invest.New(depositsOnlyRepo{}, nil, time.Hour, time.UTC))
	text, err := handler.budgetScreen(context.Background(), 42)
	if err != nil {
		t.Fatal(err)
	}
	today := expenses.Today()
	from := today.AddDate(0, 0, -6)
	want := "<b>За " + months[today.Month()-1] + ": −350,00 ₽</b>\n" +
		"💰 Получено: 0,00 ₽\n" +
		"💸 Потрачено: 350,00 ₽\n\n" +
		"<b>Последние записи:</b>\n" +
		"<blockquote expandable><b>Сегодня</b>\n−350,00 ₽ · кофе &lt;латте&gt;</blockquote>\n\n" +
		"<blockquote expandable>📅 <b>Итог недели · " + from.Format("02.01") + "–" + today.Format("02.01") + "</b>\n" +
		"По записанным тратам: <b>350 ₽</b> (1 запись).\n" +
		"• продукты — 350 ₽\n" +
		"В среднем в день: 50 ₽.</blockquote>"
	if text != want {
		t.Fatalf("text = %q;\nwant = %q", text, want)
	}
}

type oneDepositRepo struct{ depositsOnlyRepo }

func (oneDepositRepo) ListDeposits(context.Context, *int64) ([]domain.Deposit, error) {
	now := time.Now().UTC()
	today := domain.Date{Time: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)}
	return []domain.Deposit{{ID: 1, UserID: 42, Bank: "Альфа", Principal: 10000000, Currency: "RUB", Payout: domain.PayoutMonthly, OpenedAt: today}}, nil
}

func TestBudgetShowsCapitalMovesAmongEntries(t *testing.T) {
	calls := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			calls[method] = r.FormValue("text") + "|" + r.FormValue("reply_markup")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	expenses := budget.New(memory.New(), time.UTC)
	if _, err := expenses.Create(context.Background(), domain.CreateExpense{UserID: 42, Amount: 35000, Category: domain.Food, Comment: "кофе"}); err != nil {
		t.Fatal(err)
	}
	handler := New(nil, expenses, slog.New(slog.NewTextHandler(io.Discard, nil))).WithMenu(invest.New(oneDepositRepo{}, nil, time.Hour, time.UTC))
	handler.Handle(context.Background(), client, &models.Update{Message: &models.Message{
		From: &models.User{ID: 42, FirstName: "Тест"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonBudget,
	}})
	sent := calls["sendMessage"]
	if !strings.Contains(sent, "−350,00 ₽ · кофе") || !strings.Contains(sent, "100 000,00 ₽ · 🏦 во вклад Альфа") || strings.Contains(sent, "Вложено") || strings.Contains(sent, cbBudgetShow) || strings.Contains(sent, "inline_keyboard") {
		t.Fatalf("budget message = %q; want the deposit among the entries and no inline buttons", sent)
	}
	handler.Handle(context.Background(), client, &models.Update{CallbackQuery: &models.CallbackQuery{
		ID: "1", From: models.User{ID: 42}, Data: cbBudgetShow,
		Message: models.MaybeInaccessibleMessage{Type: models.MaybeInaccessibleMessageTypeMessage, Message: &models.Message{ID: 7, Chat: models.Chat{ID: 42}}},
	}})
	if edited := calls["editMessageText"]; !strings.Contains(edited, "кофе") || strings.Contains(edited, "reply_markup\":{") {
		t.Fatalf("edited message = %q; an old button must redraw the budget without buttons", edited)
	}
}

func TestBudgetHistoryUsesNativeExpandableBlocksWithoutButtons(t *testing.T) {
	calls := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			calls[method] = r.FormValue("text") + "|" + r.FormValue("reply_markup")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	expenses := budget.New(memory.New(), time.UTC)
	ctx := context.Background()
	today := expenses.Today()
	cats := []domain.Category{domain.Food, domain.Cafes, domain.Transport}
	for i := range 18 {
		date := today
		if i >= 5 {
			date = today.AddDate(0, 0, -1)
		}
		if _, err := expenses.Create(ctx, domain.CreateExpense{
			UserID: 42, Amount: domain.Money(10000 + i*100), Category: cats[i%len(cats)], SpentAt: date, Comment: "трата",
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := expenses.Create(ctx, domain.CreateExpense{
		UserID: 42, Amount: 49900, Category: domain.Subscriptions, SpentAt: today, Comment: "музыка",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := expenses.Create(ctx, domain.CreateExpense{
		UserID: 42, Amount: 12300, Category: domain.Transport, SpentAt: today.AddDate(0, 0, -11), Comment: "трата",
	}); err != nil {
		t.Fatal(err)
	}
	handler := New(nil, expenses, slog.New(slog.NewTextHandler(io.Discard, nil))).WithMenu(invest.New(depositsOnlyRepo{}, nil, time.Hour, time.UTC))
	handler.Handle(ctx, client, &models.Update{Message: &models.Message{
		From: &models.User{ID: 42, FirstName: "Тест"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonBudget,
	}})

	sent := calls["sendMessage"]
	if strings.Count(sent, "<blockquote expandable>") != 2 ||
		strings.Contains(sent, "<pre>") ||
		strings.Count(sent, " ₽ · трата") != budgetRecentLimit-1 ||
		!strings.Contains(sent, "…</blockquote>") ||
		!strings.Contains(sent, "• "+string(domain.Transport)+" — ") ||
		!strings.Contains(sent, "• "+string(domain.Cafes)+" — ") ||
		!strings.Contains(sent, "• "+string(domain.Food)+" — ") ||
		!strings.Contains(sent, "В среднем в день:") ||
		!strings.Contains(sent, "За предыдущие 7 дней было записано:") ||
		!strings.Contains(sent, "Подписки в этом месяце:") ||
		strings.Contains(sent, "inline_keyboard") ||
		!strings.Contains(sent, buttonBudget) {
		t.Fatalf("unexpected expandable history message: %s", sent)
	}
}

func TestStartPinsWebPanelButtonInChat(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, "/start", false)
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	for _, call := range f.fake.calls {
		if call.method == "setChatMenuButton" && call.form["chat_id"] == "42" && strings.Contains(call.form["menu_button"], `"url":"https://panel.example/app"`) {
			return
		}
	}
	t.Fatalf("no web panel menu button: %+v", f.fake.calls)
}

func TestCapitalMovesInRecentEntries(t *testing.T) {
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	entries := []recentEntry{
		moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveStocks, Amount: 2912805, Title: "SBER"}, domain.LanguageRussian),
		moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveInterest, Amount: 123000}, domain.LanguageRussian),
		moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveSold, Amount: 500000, Title: "BTC"}, domain.LanguageRussian),
	}
	text := formatRecent(entries, day, domain.Summary{}, 0, true, domain.LanguageRussian)
	for _, want := range []string{"29 128,05  📈 покупка SBER", "+1230,00  💹 проценты\n", "5000,00  💱 продажа BTC"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
	if strings.Contains(text, "🟢") {
		t.Fatalf("text = %q; capital moves are not incomes", text)
	}
}

func TestRecentEntriesInEnglish(t *testing.T) {
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	entries := []recentEntry{
		moveEntry(domain.CapitalMove{Date: day.AddDate(0, 0, -1), Kind: domain.MoveStocks, Amount: 100000, Title: "SBER"}, domain.LanguageEnglish),
		moveEntry(domain.CapitalMove{Date: day.AddDate(0, 0, -3), Kind: domain.MoveDeposit, Amount: 100000, Title: "Bank"}, domain.LanguageEnglish),
	}
	text := formatRecent(entries, day, domain.Summary{}, 0, true, domain.LanguageEnglish)
	for _, want := range []string{"<b>Today:</b>", "💸 Spent: 0 ₽", "Yesterday\n", "📈 buy SBER", "Tue, November 3\n", "🏦 deposit Bank"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
}

func TestRecentLinesFitNarrowPhones(t *testing.T) {
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	entries := []recentEntry{
		moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveReturned, Amount: 123456789, Title: "Bank of Georgia"}, domain.LanguageRussian),
		moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveDeposit, Amount: 1500000, Title: "Яндекс Банк"}, domain.LanguageRussian),
		{date: day, amount: -36004, what: "продукты в супермаркете у дома", original: "11,45₾"},
		{date: day, amount: 1500000, what: "зарплата за октябрь и премия"},
	}
	text := formatRecent(entries, day, domain.Summary{}, 0, true, domain.LanguageRussian)
	table := text[strings.Index(text, "<pre>")+len("<pre>") : strings.Index(text, "</pre>")]
	for _, line := range strings.Split(html.UnescapeString(table), "\n") {
		if cells(line) > recentWidth {
			t.Fatalf("line %q takes %d cells; want at most %d", line, cells(line), recentWidth)
		}
	}
	for _, want := range []string{"11,45₾", "1 234 567,89", "Bank of", "Georgia", "🏦 во вклад", "Яндекс Банк"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q whole", text, want)
		}
	}
}

func TestRecentShortensTransferNotesAndLongLabels(t *testing.T) {
	cases := []struct {
		comment string
		income  bool
		want    string
	}{
		{"Обмен Основной → BOG: 8000.00 RUB → 233.00 GEL, комиссия 39.80 RUB", false, "комиссия обмена"},
		{"Обмен Основной → BOG: 8000.00 RUB → 260.00 GEL", true, "выгода обмена"},
		{"Перевод Основной → Т-Банк: 1000.00 RUB → 1000.00 RUB, комиссия 30.00 RUB", false, "комиссия перевода"},
	}
	for _, c := range cases {
		if got, ok := transferLabel(c.comment, c.income, domain.LanguageRussian); !ok || got != c.want {
			t.Fatalf("transferLabel(%q, domain.LanguageRussian) = %q, %v; want %q", c.comment, got, ok, c.want)
		}
	}
	if _, ok := transferLabel("Обмен валюты в обменнике", false, domain.LanguageRussian); ok {
		t.Fatal("a plain comment must stay as is")
	}
	lines := wrapCells("продукты в пятёрочке на неделю для всей семьи", 12)
	if len(lines) != recentMaxLines || !strings.HasSuffix(lines[len(lines)-1], "…") {
		t.Fatalf("lines = %q; want at most %d lines ending with an ellipsis", lines, recentMaxLines)
	}
}

func TestRecentMovesForeignAmountBelowWhenColumnsDoNotFit(t *testing.T) {
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	text := formatRecent([]recentEntry{
		moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveReturned, Amount: 123456789, Title: "Яндекс Банк"}, domain.LanguageRussian),
		{date: day, amount: -36004, what: "продукты", original: "11,45₾"},
	}, day, domain.Summary{}, 0, true, domain.LanguageRussian)
	want := "<pre>Сегодня\n1 234 567,89  ↩️ со вклада\n              Яндекс Банк\n     -360,04  продукты\n      11,45₾</pre>"
	if !strings.Contains(text, want) {
		t.Fatalf("text:\n%s\nwant:\n%s", text, want)
	}
}

func TestRecentSurvivesHugeAmounts(t *testing.T) {
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	text := formatRecent([]recentEntry{
		{date: day, amount: 9_000_000_000_000_000, what: "огромный доход"},
		{date: day, amount: -36004, what: "продукты", original: "11,45₾"},
	}, day, domain.Summary{}, 0, true, domain.LanguageRussian)
	if !strings.Contains(text, "огромный") || !strings.Contains(text, "🟢") {
		t.Fatalf("text = %q", text)
	}
	if lines := wrapCells("слово", 0); len(lines) == 0 {
		t.Fatal("a zero room must still wrap")
	}
}

func TestSaleResultsShowWithSign(t *testing.T) {
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	text := formatRecent([]recentEntry{
		moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveProfit, Amount: 120000, Title: "SBER"}, domain.LanguageRussian),
		moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveLoss, Amount: 80000, Title: "BTC"}, domain.LanguageRussian),
	}, day, domain.Summary{}, 0, true, domain.LanguageRussian)
	for _, want := range []string{"+1200,00  💰 прибыль SBER", "-800,00  📉 убыток BTC"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
	if strings.Contains(text, "🟢") {
		t.Fatalf("text = %q; sale results are not recorded incomes", text)
	}
}

func TestCapitalMovesOriginalCurrencyInRecent(t *testing.T) {
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		entries  []recentEntry
		wantRows []string
		noDollar bool
	}{
		{
			name: "usd crypto purchase shows dollar amount and aligns with rub entries",
			entries: []recentEntry{
				moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveCrypto, Amount: 240000, OriginalAmount: 3000, OriginalCurrency: domain.USD, Title: "NVDAX"}, domain.LanguageRussian),
				{date: day, amount: -35000, what: "кофе"},
				moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveStocks, Amount: 100000, Title: "SBER"}, domain.LanguageRussian),
			},
			wantRows: []string{
				"2400,00  30,00$  💎 покупка",
				"                 NVDAX",
				"-350,00          кофе",
				"1000,00          📈 покупка",
				"                 SBER",
			},
		},
		{
			name: "usd sale shows dollar amount in second column",
			entries: []recentEntry{
				moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveSold, Amount: 320000, OriginalAmount: 4000, OriginalCurrency: domain.USD, Title: "NVDAX"}, domain.LanguageRussian),
				{date: day, amount: -35000, what: "кофе"},
			},
			wantRows: []string{
				"3200,00  40,00$  💱 продажа",
				"                 NVDAX",
				"-350,00          кофе",
			},
		},
		{
			name: "rub move without original currency keeps second column empty",
			entries: []recentEntry{
				moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveStocks, Amount: 100000, OriginalAmount: 100000, OriginalCurrency: domain.RUB, Title: "SBER"}, domain.LanguageRussian),
				moveEntry(domain.CapitalMove{Date: day, Kind: domain.MoveCrypto, Amount: 240000, Title: "BTC"}, domain.LanguageRussian),
			},
			wantRows: []string{
				"1000,00  📈 покупка SBER",
				"2400,00  💎 покупка BTC",
			},
			noDollar: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text := formatRecent(tc.entries, day, domain.Summary{}, 0, true, domain.LanguageRussian)
			table := html.UnescapeString(text[strings.Index(text, "<pre>")+len("<pre>") : strings.Index(text, "</pre>")])
			for _, line := range strings.Split(table, "\n") {
				if cells(line) > recentWidth {
					t.Fatalf("line %q takes %d cells; want at most %d", line, cells(line), recentWidth)
				}
			}
			for _, want := range tc.wantRows {
				if !strings.Contains(table, want) {
					t.Fatalf("table:\n%s\nwant row:\n%s", table, want)
				}
			}
			if tc.noDollar && strings.Contains(table, "$") {
				t.Fatalf("table:\n%s\nmust not contain $", table)
			}
		})
	}
}

func TestEnglishButtonsRouteLikeRussian(t *testing.T) {
	for ru, en := range map[string]string{
		buttonDebtNew: buttonDebtNewEN, buttonDebtOwed: buttonDebtOwedEN, buttonDebtOwe: buttonDebtOweEN, buttonNewReceipt: buttonNewReceiptEN,
		buttonDebtRepay: buttonDebtRepayEN, buttonDebtRepaidMe: buttonDebtRepaidMeEN, buttonDebtRepaidI: buttonDebtRepaidIEN,
	} {
		if got, want := actionFor(en), actionFor(ru); got != want || want == actionNone {
			t.Errorf("actionFor(%q) = %q; want %q", en, got, want)
		}
	}
	for ru, en := range map[string]string{
		buttonHelp: buttonHelpEN, buttonHelpBudget: buttonHelpBudgetEN, buttonHelpDebts: buttonHelpDebtsEN,
		buttonHelpAccounts: buttonHelpAccountsEN, buttonHelpInvest: buttonHelpInvestEN, buttonHelpPrivacy: buttonHelpPrivacyEN,
	} {
		want, _ := helpPageFor(ru)
		if got, ok := helpPageFor(en); !ok || got != want {
			t.Errorf("helpPageFor(%q) = %q; want %q", en, got, want)
		}
	}
	for ru, en := range map[string]string{
		buttonPhotoSplit: buttonPhotoSplitEN, buttonPhotoExpense: buttonPhotoExpenseEN, buttonPhotoIncome: buttonPhotoIncomeEN,
		buttonPhotoStatement: buttonPhotoStatementEN, buttonPhotoInvestments: buttonPhotoInvestmentsEN, buttonPhotoInspect: buttonPhotoInspectEN,
		buttonPhotoDebt: buttonPhotoDebtEN, buttonPhotoCancel: buttonPhotoCancelEN,
	} {
		if got, want := photoIntentFromText(en), photoIntentFromText(ru); got != want || want == "" {
			t.Errorf("photoIntentFromText(%q) = %q; want %q", en, got, want)
		}
	}
}
