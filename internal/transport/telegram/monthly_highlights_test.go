package telegram

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestMonthlyHighlightsUsesPrivateWidgetAndFullTextFallback(t *testing.T) {
	for _, tc := range []struct {
		name, version, command string
		off, rejected, widget  bool
	}{
		{name: "supported", version: "10.4", widget: true},
		{name: "supported 9.6", version: "9.6", widget: true},
		{name: "old client", version: "9.5"},
		{name: "unknown client"},
		{name: "disabled", version: "10.4", off: true},
		{name: "text command", version: "10.4", command: "/month text"},
		{name: "widget refused", version: "10.4", rejected: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFeedbackBot(t)
			ctx := t.Context()
			widgets := widget.New(f.store)
			f.handler.WithWidgets(widgets)
			if err := widgets.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
				t.Fatal(err)
			}
			if tc.version != "" {
				if err := widgets.RecordClient(ctx, 7, tc.version, "android"); err != nil {
					t.Fatal(err)
				}
			}
			if tc.off {
				if err := widgets.SetMode(ctx, 7, domain.WidgetModeOff); err != nil {
					t.Fatal(err)
				}
			}
			if tc.rejected {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasSuffix(r.URL.Path, "/sendWidget") {
						w.WriteHeader(http.StatusBadRequest)
						_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Unsupported widget"}`))
						return
					}
					f.fake.ServeHTTP(w, r)
				}))
				t.Cleanup(server.Close)
				client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
				if err != nil {
					t.Fatal(err)
				}
				f.client = client
			}
			today := f.handler.service.Today()
			day := time.Date(today.Year(), today.Month()-1, 15, 0, 0, 0, 0, time.UTC)
			for _, item := range []struct {
				user     int64
				amount   domain.Money
				category domain.Category
				date     time.Time
			}{{7, 4200_00, domain.Food, day}, {7, 900_00, domain.Transport, day},
				{7, 100_00, domain.Cafes, today}, {8, 9999_00, domain.Cafes, day}} {
				if _, err := f.store.CreateExpense(ctx, domain.CreateExpense{
					UserID: item.user, Amount: item.amount, Category: item.category, SpentAt: item.date,
				}); err != nil {
					t.Fatal(err)
				}
			}
			command := tc.command
			if command == "" {
				command = "/month"
			}
			f.message(1, 7, command, false)
			var summary string
			sentWidgets, messages := callsOf(f.fake, "sendWidget"), callsOf(f.fake, "sendMessage")
			if tc.widget {
				if len(sentWidgets) != 1 || len(messages) != 0 {
					t.Fatalf("expected only a widget, got %d widgets and %d messages", len(sentWidgets), len(messages))
				}
				form := sentWidgets[0].form
				summary = form["caption"]
				var card monthlyHighlightsCard
				if err := json.Unmarshal([]byte(form["chat_data"]), &card); err != nil {
					t.Fatal(err)
				}
				if len(card.Slides) != 3 || card.text(domain.DefaultLanguage()) != summary || form["public_data"] != "" || form["allow_queries"] != "" || form["chat_id"] != "7" {
					t.Fatalf("invalid widget payload: %+v", form)
				}
				if !strings.Contains(form["reply_markup"], monthlyHighlightsTextCallback) {
					t.Fatal("под виджетом нет кнопки текстовых итогов")
				}
				f.handler.Handle(ctx, f.client, &models.Update{CallbackQuery: &models.CallbackQuery{
					ID: "month-text", Data: monthlyHighlightsTextCallback, From: models.User{ID: 7},
					Message: models.MaybeInaccessibleMessage{Message: &models.Message{
						Caption: summary, Chat: models.Chat{ID: 7, Type: models.ChatTypePrivate},
					}},
				}})
				if replies := callsOf(f.fake, "sendMessage"); len(replies) != 1 || replies[0].form["text"] != summary {
					t.Fatalf("кнопка должна отправить те же итоги обычным сообщением: %+v", replies)
				}
			} else {
				if len(sentWidgets) != 0 || len(messages) != 1 || messages[0].form["chat_id"] != "7" {
					t.Fatalf("expected a text fallback, got %d widgets and %d messages", len(sentWidgets), len(messages))
				}
				summary = messages[0].form["text"]
			}
			for _, part := range []string{textMonthlyHighlightsBalance, textMonthlyHighlightsCategory, textMonthlyHighlightsPeak, shortRubles(5100_00), "82%"} {
				if !strings.Contains(summary, part) {
					t.Fatalf("summary missing %q: %q", part, summary)
				}
			}
			if len(f.chat.asks) != 0 {
				t.Fatalf("summary used LLM: %+v", f.chat.asks)
			}
		})
	}
}

func TestMonthlyHighlightsDoesNotReplyInGroup(t *testing.T) {
	f := newFeedbackBot(t)
	message := &models.Message{
		ID: 1, Text: "/month", From: &models.User{ID: 7},
		Chat: models.Chat{ID: -123, Type: models.ChatTypeGroup},
	}
	f.handler.Handle(t.Context(), f.client, &models.Update{Message: message})
	if len(f.fake.calls) != 0 || len(f.chat.asks) != 0 {
		t.Fatal("monthly summary was processed in a group")
	}
}

func TestMonthlyHighlightsWidgetSize(t *testing.T) {
	compressed, err := compressedWidgetLen(monthlyHighlightsWidgetHTML)
	if err != nil {
		t.Fatal(err)
	}
	if len(monthlyHighlightsWidgetHTML) > 32768 || compressed > maxWidgetCompressedGuard {
		t.Fatalf("widget too large: %d bytes, %d compressed", len(monthlyHighlightsWidgetHTML), compressed)
	}
}
