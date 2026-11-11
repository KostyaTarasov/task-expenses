package telegram

import (
	"context"
	"strings"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

func TestWidgetModeSwitchIsAdminOnly(t *testing.T) {
	f := newFeedbackBot(t)
	widgets := widget.New(f.store)
	f.handler.WithPanel(auth.New(nil, map[int64]struct{}{42: {}}), "").WithWidgets(widgets)
	ctx := context.Background()

	if rows := f.handler.helpButtons("home", 7); len(rows) != 2 {
		t.Fatalf("user sees admin buttons: %+v", rows)
	}
	if rows := f.handler.helpButtons("home", 42); rows[len(rows)-1][0].CallbackData != widgetShowCallback {
		t.Fatalf("admin has no widget button: %+v", rows)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, "wg:on")
	if settings, err := widgets.Settings(ctx, 7); err != nil || settings.Mode != domain.WidgetModeAuto {
		t.Fatalf("user changed mode: %+v %v", settings, err)
	}
	if calls := callsOf(f.fake, "answerCallbackQuery"); len(calls) != 1 || calls[0].form["show_alert"] != "true" {
		t.Fatalf("user was not refused: %+v", calls)
	}

	feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, widgetShowCallback)
	sent := callsOf(f.fake, "sendMessage")
	if len(sent) != 1 || !strings.Contains(sent[0].form["text"], "Живые карточки") || !strings.Contains(sent[0].form["text"], "ещё не открывали") {
		t.Fatalf("status not shown: %+v", sent)
	}

	feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, "wg:on")
	settings, err := widgets.Settings(ctx, 42)
	if err != nil || settings.Mode != domain.WidgetModeOn || !settings.Enabled {
		t.Fatalf("admin mode not saved: %+v %v", settings, err)
	}
	edits := callsOf(f.fake, "editMessageText")
	if len(edits) != 1 || !strings.Contains(edits[0].form["text"], "всегда карточки") || !strings.Contains(edits[0].form["reply_markup"], "✓ Вкл") {
		t.Fatalf("status not updated: %+v", edits)
	}

	feedbackAdminClick(f, 42, 100, models.ChatTypeGroup, "wg:off")
	if settings, err := widgets.Settings(ctx, 42); err != nil || settings.Mode != domain.WidgetModeOn {
		t.Fatalf("mode changed from a group: %+v %v", settings, err)
	}
}

func callsOf(f *fakeTelegram, method string) []telegramCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var calls []telegramCall
	for _, call := range f.calls {
		if call.method == method {
			calls = append(calls, call)
		}
	}
	return calls
}
