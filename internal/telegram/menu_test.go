package telegram

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/KostyaTarasov/task-expenses/internal/evalrepo"
	"github.com/KostyaTarasov/task-expenses/internal/service"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestActionFor(t *testing.T) {
	cases := map[string]menuAction{
		"📊 Бюджет":           actionBudget,
		" 💰 Капитал ":        actionCapital,
		"📈 Портфель":         actionPortfolio,
		"📈 Крипта и акции":   actionPortfolio,
		"💰 Всего денег":      actionCapital,
		"🏦 Вклады":           actionDeposits,
		"🔐 Веб-панель":       actionPanel,
		"/start":             actionStart,
		"/budget@family_bot": actionBudget,
		"/panel":             actionPanel,
		"кофе 350":           actionNone,
		"покажи бюджет":      actionNone,
		"/unknown":           actionNone,
	}
	for text, want := range cases {
		if got := actionFor(text); got != want {
			t.Fatalf("actionFor(%q) = %q; want %q", text, got, want)
		}
	}
}

func TestMoneyFormatting(t *testing.T) {
	cases := map[string]string{
		money(560144584, "RUB"):  "5 601 445,84 ₽",
		money(-3872, "RUB"):      "−38,72 ₽",
		money(300000, "GEL"):     "3 000,00 ₾",
		money(25410, "USD"):      "254,10 $",
		money(100, "AMD"):        "1,00 AMD",
		signedMoney(1368, "USD"): "+13,68 $",
		percent(-1134, 26533):    "−4,2%",
		percent(1368, 56142):     "+2,4%",
		rate(885):                "8,85%",
		rate(1370):               "13,7%",
		rate(1300):               "13%",
		quantity(312084):         "0,00312084",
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
		State:    domain.DepositState{Balance: 300000, AccruedInterest: 4800, MaturityAt: &maturity},
		ValueRUB: &value,
	}})
	for _, part := range []string{"Банк              Сумма  Ставка        До", "Bank of Geo…  3 048 GEL   8,85%  15.11.26", "Всего с процентами: <b>97 193,40 ₽</b>"} {
		if !strings.Contains(text, part) {
			t.Fatalf("text = %q; missing %q", text, part)
		}
	}
}

func TestFormatBudgetHidesEmptyInvestmentLines(t *testing.T) {
	text := formatBudget(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), domain.Budget{IncomeAmount: 15000000, ExpenseAmount: 5000000, Saved: 10000000, InvestedInAssets: 1000000, FreeCash: 9000000})
	if !strings.HasPrefix(text, "📊 Бюджет за октябрь 2026") || !strings.Contains(text, "— в акции и крипту: 10 000,00 ₽") || strings.Contains(text, "во вклады") || !strings.Contains(text, "Осталось: 90 000,00 ₽") {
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
	handler := New(nil, service.New(evalrepo.New(), time.UTC), nil, slog.New(slog.NewTextHandler(io.Discard, nil))).WithMenu(service.NewInvestments(nil, nil, time.Hour, time.UTC))
	handler.Handle(context.Background(), client, &models.Update{Message: &models.Message{
		From: &models.User{ID: 42, FirstName: "Тест"},
		Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		Text: "/start",
	}})
	var sent int
	for i, text := range texts {
		if text == greeting {
			sent++
			if !strings.Contains(markups[i], buttonBudget) || !strings.Contains(markups[i], `"is_persistent":true`) {
				t.Fatalf("greeting without menu keyboard: %q", markups[i])
			}
		}
	}
	if sent != 1 {
		t.Fatalf("texts = %q; want the greeting once", texts)
	}
}

func TestFormatPortfolioIsAlignedTable(t *testing.T) {
	value, profit := domain.Money(12345678), domain.Money(-1234567)
	sber, sberProfit := domain.Money(3105000), domain.Money(105000)
	updated := time.Date(2026, 10, 21, 9, 5, 0, 0, time.UTC)
	text := formatPortfolio(domain.Portfolio{
		Positions: []domain.Position{
			{Ticker: "BTC", Cost: 13691245, CostCurrency: "USD", Value: &value, Profit: &profit, PriceUpdatedAt: &updated},
			{Ticker: "SBER", Cost: 3000000, CostCurrency: "RUB", Value: &sber, Profit: &sberProfit, PriceUpdatedAt: &updated},
			{Ticker: "HPOS10I", Cost: 1000, CostCurrency: "USD"},
		},
		TotalValueRUB: 1234567890,
		Warning:       "котировки <MOEX> недоступны",
	}, time.FixedZone("MSK", 3*60*60))

	start, end := strings.Index(text, "<pre>"), strings.Index(text, "</pre>")
	if start < 0 || end < start {
		t.Fatalf("no table:\n%s", text)
	}
	rows := strings.Split(text[start+len("<pre>"):end], "\n")
	want := []string{
		"Актив         Стоимость  Прибыль",
		"--------------------------------",
		"BTC      123 456,78 USD    -9,0%",
		"SBER      31 050,00 RUB    +3,5%",
		"HPOS10I               —        —",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("table:\n%s\nwant:\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
	for _, line := range []string{"Итого: <b>12 345 678,90 ₽</b>", "Цены на 21.10 12:05", "⚠️ котировки &lt;MOEX&gt; недоступны"} {
		if !strings.Contains(text, line) {
			t.Fatalf("missing %q in:\n%s", line, text)
		}
	}
}
