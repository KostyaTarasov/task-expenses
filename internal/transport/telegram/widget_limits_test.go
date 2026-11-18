package telegram

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const maxWidgetCompressedGuard = 3900

func TestWidgetHTMLSizeGuardAndTelegramGuideCompliance(t *testing.T) {
	cases := []struct {
		name        string
		html        string
		destructive bool
	}{
		{name: "dashboard", html: dashboardWidgetHTML, destructive: false},
		{name: "expense", html: expenseWidgetHTML, destructive: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.html) == 0 || len(tc.html) > 32768 {
				t.Fatalf("raw widget html size = %d, want 1..32768", len(tc.html))
			}
			compressed, err := compressedWidgetLen(tc.html)
			if err != nil {
				t.Fatal(err)
			}
			if compressed > maxWidgetCompressedGuard {
				t.Fatalf("zlib-9 widget html size = %d, want <= %d", compressed, maxWidgetCompressedGuard)
			}
			for _, want := range []string{
				"var(--tg-text-font-size",
				"system-ui,sans-serif",
				"light-dark(#146544,#83D3A4)",
				"light-dark(#A5263A,#FFA5B0)",
				"color-mix(in srgb,var(--tg-theme-button-color",
				"prefers-reduced-motion:reduce",
				"Сохраняю…",
				"Слишком часто",
				textWidgetActionFailed,
			} {
				if !strings.Contains(tc.html, want) {
					t.Fatalf("widget html %s missing %q", tc.name, want)
				}
			}
			if !tc.destructive && !strings.Contains(tc.html, `ov.className="err"`) {
				t.Fatalf("widget html %s missing limit overrun styling", tc.name)
			}
			for _, forbidden := range []string{
				"-apple-system",
				"13px",
				"opacity:",
				"🔥",
			} {
				if strings.Contains(tc.html, forbidden) {
					t.Fatalf("widget html %s contains forbidden token %q", tc.name, forbidden)
				}
			}
			if tc.destructive && !strings.Contains(tc.html, "--tg-theme-destructive-text-color") {
				t.Fatalf("widget html %s missing destructive theme variable", tc.name)
			}
		})
	}
}

func TestWidgetChatDataLongestCyrillicCategoriesAndComment(t *testing.T) {
	sorted := slices.Clone(domain.Categories)
	slices.SortFunc(sorted, func(a, b domain.Category) int {
		return len(b) - len(a)
	})
	longComment := strings.Repeat("Большая закупка продуктов и бытовых мелочей для дома ", 12)
	dash := domain.DailyDashboard{
		MonthSpent: 87654321_99,
		TodaySpent: 9876543_21,
		Limits: []domain.DashboardLimit{
			{Category: sorted[0], Spent: 4567890_50, SpentRUB: 150740386_50, Limit: 5000000_00, Currency: "GEL", Percent: 91},
			{Category: sorted[1], Spent: 3456789_25, SpentRUB: 114074045_25, Limit: 3000000_00, Currency: "GEL", Percent: 115},
			{Category: sorted[2], Spent: 2345678_10, SpentRUB: 2345678_10, Limit: 2500000_00, Currency: "RUB", Percent: 93},
		},
		QuickExpenses: []domain.QuickExpense{
			{Label: longComment + " 12 345,67 ₽", Category: sorted[0], Amount: 12345_67},
			{Label: longComment + " 23 456,78 ₽", Category: sorted[1], Amount: 23456_78},
			{Label: longComment + " 34 567,89 ₽", Category: sorted[2], Amount: 34567_89},
			{Label: longComment + " 45 678,90 ₽", Category: sorted[3], Amount: 45678_90},
			{Label: longComment + " 56 789,01 ₽", Category: sorted[4], Amount: 56789_01},
			{Label: longComment + " 67 890,12 ₽", Category: sorted[5], Amount: 67890_12},
		},
	}
	chatData, err := dashboardChatData(dash, "✓ "+longComment)
	if err != nil {
		t.Fatal(err)
	}
	if len(chatData) > maxWidgetChatData {
		t.Fatalf("dashboard chat_data = %d bytes, want <= %d", len(chatData), maxWidgetChatData)
	}
	var parsedDash map[string]any
	if err := json.Unmarshal([]byte(chatData), &parsedDash); err != nil {
		t.Fatalf("invalid dashboard chat_data json: %v", err)
	}
	if _, hasDeadStreak := parsedDash["s"]; hasDeadStreak {
		t.Fatalf("dead streak key present in dashboard chat_data: %s", chatData)
	}

	f := newFeedbackBot(t)
	ctx := context.Background()
	if err := f.store.UpsertUser(ctx, 7, "Костя"); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for _, cat := range sorted {
		exp, err := f.handler.service.Create(ctx, domain.CreateExpense{
			UserID:   7,
			Amount:   1234567_89,
			Category: cat,
			Comment:  longComment,
			SpentAt:  today,
		})
		if err != nil {
			t.Fatal(err)
		}
		payload := expenseReplyPayload(exp)
		payload.Toast = "✓ " + string(cat)
		expData, err := marshalExpenseWidgetPayload(payload)
		if err != nil {
			t.Fatalf("marshalExpenseWidgetPayload(%q): %v", cat, err)
		}
		if len(expData) > maxWidgetChatData {
			t.Fatalf("expense chat_data(%q) = %d bytes, want <= %d", cat, len(expData), maxWidgetChatData)
		}
		var parsedExp map[string]any
		if err := json.Unmarshal([]byte(expData), &parsedExp); err != nil {
			t.Fatalf("invalid expense chat_data json(%q): %v", cat, err)
		}
	}
}

func TestWidgetQueryErrorsReturnVisibleErrorPayload(t *testing.T) {
	f := newFeedbackBot(t)
	widgets := widget.New(f.store)
	f.handler.WithWidgets(widgets)
	ctx := context.Background()
	if err := widgets.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}

	if err := f.store.UpsertUser(ctx, 7, "Костя"); err != nil {
		t.Fatal(err)
	}
	if err := widgets.RecordClient(ctx, 7, "10.4", "ios"); err != nil {
		t.Fatal(err)
	}

	f.fake.reset()
	f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
		ID:   "wq-bad-qe",
		From: models.User{ID: 7},
		Data: "qe:",
	}), f.client, &models.Update{})
	answers := callsOf(f.fake, "answerWidgetQuery")
	if len(answers) != 1 || !strings.Contains(answers[0].form["data"], `"e":"`+textWidgetActionFailed+`"`) {
		t.Fatalf("expected error payload for failed quick spend, got %+v", answers)
	}

	f.fake.reset()
	f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
		ID:   "wq-bad-cat",
		From: models.User{ID: 7},
		Data: expenseWidgetCatPrefix + "99999:0",
	}), f.client, &models.Update{})
	answers = callsOf(f.fake, "answerWidgetQuery")
	if len(answers) != 1 || !strings.Contains(answers[0].form["data"], `"e":"`+textWidgetActionFailed+`"`) {
		t.Fatalf("expected error payload for failed category switch, got %+v", answers)
	}
}

func TestWidgetCallErrorHidesBotToken(t *testing.T) {
	b, err := bot.New("123:secret-token", bot.WithServerURL("http://127.0.0.1:1"), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	err = callBotMultipart(context.Background(), b, "sendWidget", map[string]string{"chat_id": "7"}, nil)
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("widget call error leaks token: %v", err)
	}
}
