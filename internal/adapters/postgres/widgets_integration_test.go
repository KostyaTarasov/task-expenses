//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestWidgetSettings(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	user, missing := time.Now().UnixNano(), time.Now().UnixNano()+1
	if err := p.UpsertUser(ctx, user, "widgets"); err != nil {
		t.Fatal(err)
	}
	if globalMode, err := p.GlobalWidgetMode(ctx); err != nil || globalMode != domain.WidgetModeOff {
		t.Fatalf("default global mode %q %v", globalMode, err)
	}
	if err := p.SetGlobalWidgetMode(ctx, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}
	if globalMode, err := p.GlobalWidgetMode(ctx); err != nil || globalMode != domain.WidgetModeAuto {
		t.Fatalf("saved global mode %q %v", globalMode, err)
	}
	if err := p.SetGlobalWidgetMode(ctx, domain.WidgetModeOff); err != nil {
		t.Fatal(err)
	}
	if settings, err := p.WidgetSettings(ctx, user); err != nil || settings.Mode != domain.WidgetModeAuto || !settings.SeenAt.IsZero() {
		t.Fatalf("defaults %+v %v", settings, err)
	}
	seen := time.Now().Truncate(time.Second)
	if err := p.SaveTelegramClient(ctx, user, "10.4", "ios", seen); err != nil {
		t.Fatal(err)
	}
	if err := p.SetWidgetMode(ctx, user, domain.WidgetModeOff); err != nil {
		t.Fatal(err)
	}
	settings, err := p.WidgetSettings(ctx, user)
	if err != nil || settings.Mode != domain.WidgetModeOff || settings.TelegramVersion != "10.4" || settings.TelegramPlatform != "ios" || !settings.SeenAt.Equal(seen) {
		t.Fatalf("saved %+v %v", settings, err)
	}
	if err := p.SaveTelegramClient(ctx, missing, "10.4", "ios", seen); err != nil {
		t.Fatal(err)
	}
	if settings, err := p.WidgetSettings(ctx, missing); err != nil || settings.TelegramVersion != "" {
		t.Fatalf("unknown user stored %+v %v", settings, err)
	}
	if err := p.SetWidgetMode(ctx, missing, domain.WidgetModeOn); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown user mode: %v", err)
	}
	if err := p.SetWidgetMode(ctx, user, domain.WidgetModeOn); err != nil {
		t.Fatal(err)
	}
	if err := p.RecordWidgetSent(ctx, user, 100, seen); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveDashboardMessage(ctx, user, 108, true); err != nil {
		t.Fatal(err)
	}
	if disabled, err := p.RecordWidgetIncoming(ctx, user, 110, seen); err != nil || disabled {
		t.Fatalf("disable unseen in on mode: %v %v", disabled, err)
	}
	settings, err = p.WidgetSettings(ctx, user)
	if err != nil || settings.UnseenFallback || !settings.AwaitingWidgetSeen || settings.Mode != domain.WidgetModeOn || settings.DashboardMessageID != 108 || !settings.DashboardIsWidget {
		t.Fatalf("after disable unseen: %+v %v", settings, err)
	}
	if err := p.SetWidgetMode(ctx, user, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}
	if err := p.RecordWidgetSent(ctx, user, 120, seen); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		id        int
		threshold time.Time
		want      bool
	}{
		{121, seen, false}, {121, seen, false}, {122, seen.Add(-time.Second), false}, {123, seen, true},
	} {
		if disabled, err := p.RecordWidgetIncoming(ctx, user, check.id, check.threshold); err != nil || disabled != check.want {
			t.Fatalf("сообщение %d: fallback=%v, ожидалось %v, err=%v", check.id, disabled, check.want, err)
		}
	}
	if err := p.ConfirmWidgetSeen(ctx, user, 120); err != nil {
		t.Fatal(err)
	}
	if disabled, err := p.RecordWidgetIncoming(ctx, user, 124, seen); err != nil || disabled {
		t.Fatalf("disable after confirmed seen: %v %v", disabled, err)
	}
	settings, err = p.WidgetSettings(ctx, user)
	if err != nil || settings.UnseenFallback || settings.AwaitingWidgetSeen {
		t.Fatalf("after confirm seen: %+v %v", settings, err)
	}
	if err := p.ConfirmWidgetSeen(ctx, user, 130); err != nil {
		t.Fatal(err)
	}
	if err := p.RecordWidgetSent(ctx, user, 130, seen); err != nil {
		t.Fatal(err)
	}
	if settings, err := p.WidgetSettings(ctx, user); err != nil || settings.AwaitingWidgetSeen {
		t.Fatalf("запоздалая запись отправки сбросила seen: %+v %v", settings, err)
	}
	if err := p.RecordWidgetSent(ctx, user, 132, seen); err != nil {
		t.Fatal(err)
	}
	if err := p.ConfirmWidgetSeen(ctx, user, 131); err != nil {
		t.Fatal(err)
	}
	if settings, err := p.WidgetSettings(ctx, user); err != nil || !settings.AwaitingWidgetSeen {
		t.Fatalf("старая карточка подтвердила новую: %+v %v", settings, err)
	}
}

func TestWidgetDailyCounts(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	at := time.Date(2001, 1, 1, 23, 59, 0, 0, time.UTC)
	defer func() {
		if _, err := p.db(ctx).Exec(ctx, `DELETE FROM widget_daily_counts WHERE day=$1`, at.Format(time.DateOnly)); err != nil {
			t.Error(err)
		}
	}()
	for _, event := range []domain.WidgetEvent{domain.WidgetEventDashboardSent, domain.WidgetEventDashboardSent, domain.WidgetEventDashboardSeen} {
		if err := p.RecordWidgetEvent(ctx, event, at); err != nil {
			t.Fatal(err)
		}
	}
	for event, want := range map[domain.WidgetEvent]int{domain.WidgetEventDashboardSent: 2, domain.WidgetEventDashboardSeen: 1} {
		var count int
		err := p.db(ctx).QueryRow(ctx, `SELECT count FROM widget_daily_counts WHERE day=$1 AND kind=$2`, at.Format(time.DateOnly), string(event)).Scan(&count)
		if err != nil || count != want {
			t.Fatalf("%s: count=%d want=%d (%v)", event, count, want, err)
		}
	}
}
