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
	for _, part := range []string{"Bank of Georgia — 3 000,00 ₾ (≈ 97 193,40 ₽)", "8,85%, до 15.11.2026, начислено 48,00 ₾", "Всего с процентами: 97 193,40 ₽"} {
		if !strings.Contains(text, part) {
			t.Fatalf("text = %q; missing %q", text, part)
		}
	}
}

func TestFormatBudgetHidesEmptyInvestmentLines(t *testing.T) {
	text := formatBudget(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), domain.Budget{IncomeAmount: 15000000, ExpenseAmount: 5000000, Saved: 10000000, InvestedInAssets: 1000000, FreeCash: 9000000})
	if !strings.HasPrefix(text, "📊 Бюджет за октябрь 2026") || !strings.Contains(text, "— в акции и крипту: 10 000,00 ₽") || strings.Contains(text, "во вклады") || !strings.Contains(text, "Осталось деньгами: 90 000,00 ₽") {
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
