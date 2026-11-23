package widget

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestSettingsEnableWidgetsByTelegramVersionAndMode(t *testing.T) {
	ctx := context.Background()
	for name, test := range map[string]struct {
		version     string
		mode        domain.WidgetMode
		switchedOff bool
		want        bool
	}{
		"never opened":       {"", domain.WidgetModeAuto, false, false},
		"old app":            {"9.1", domain.WidgetModeAuto, false, false},
		"patch below":        {"9.5.9", domain.WidgetModeAuto, false, false},
		"exact":              {"9.6", domain.WidgetModeAuto, false, true},
		"higher":             {"10.4", domain.WidgetModeAuto, false, true},
		"two digit minor":    {"10.10", domain.WidgetModeAuto, false, true},
		"next major":         {"11", domain.WidgetModeAuto, false, true},
		"admin on":           {"9.1", domain.WidgetModeOn, false, true},
		"admin off":          {"10.4", domain.WidgetModeOff, false, false},
		"server switch":      {"10.4", domain.WidgetModeAuto, true, false},
		"server switch wins": {"10.4", domain.WidgetModeOn, true, false},
	} {
		service := New(memory.New()).WithSwitchedOff(test.switchedOff)
		if err := service.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if test.version != "" {
			if err := service.RecordClient(ctx, 7, test.version, "ios"); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if err := service.SetMode(ctx, 7, test.mode); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		settings, err := service.Settings(ctx, 7)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if settings.Enabled != test.want || settings.SwitchedOff != test.switchedOff {
			t.Fatalf("%s: %+v; want enabled %v", name, settings, test.want)
		}
	}
}

func TestSupportsRichMessagesByVersionAndPlatform(t *testing.T) {
	ctx := context.Background()
	for name, test := range map[string]struct {
		version  string
		platform string
		want     bool
	}{
		"never opened":   {"", "", false},
		"below_ui":       {"9.5", "ios", false},
		"below_buttons":  {"10.2", "ios", false},
		"exact_buttons":  {"10.3", "ios", true},
		"higher":         {"10.5", "android", true},
		"android_x":      {"10.4", "android_x", true},
		"desktop":        {"10.4", "tdesktop", true},
		"web":            {"10.4", "web", false},
		"weba":           {"10.4", "weba", false},
		"macos":          {"10.4", "macos", false},
		"unknown_client": {"10.4", "unigram", false},
	} {
		service := New(memory.New())
		if test.version != "" {
			if err := service.RecordClient(ctx, 7, test.version, test.platform); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if got := service.SupportsRichMessages(ctx, 7); got != test.want {
			t.Fatalf("%s: got %v, want %v", name, got, test.want)
		}
	}
}

func TestRecordClientRejectsUntrustedInput(t *testing.T) {
	service := New(memory.New())
	for name, input := range map[string][3]string{
		"empty version":  {"7", "", "ios"},
		"text version":   {"7", "10.4<b>", "ios"},
		"long version":   {"7", "10.4.1.2.3", "ios"},
		"empty platform": {"7", "10.4", ""},
		"html platform":  {"7", "10.4", "<i>ios</i>"},
		"no user":        {"0", "10.4", "ios"},
	} {
		userID := int64(7)
		if input[0] == "0" {
			userID = 0
		}
		if err := service.RecordClient(context.Background(), userID, input[1], input[2]); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%s: err %v", name, err)
		}
	}
	if err := service.SetMode(context.Background(), 7, "always"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown mode accepted: %v", err)
	}
	if err := service.SetGlobalMode(context.Background(), "always"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown global mode accepted: %v", err)
	}
}

func TestUnseenWidgetFallsBackToTextAndRecoversOnClientRefresh(t *testing.T) {
	ctx := context.Background()
	service := New(memory.New())
	if err := service.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	service.now = func() time.Time { return now }
	if err := service.RecordClient(ctx, 7, "10.4", "ios"); err != nil {
		t.Fatal(err)
	}
	if err := service.RecordSent(ctx, 7, 42); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveDashboard(ctx, 7, 42, true); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		id   int
		wait time.Duration
		want bool
	}{
		{40, 0, false}, {43, 0, false}, {44, time.Minute, false}, {44, 9 * time.Minute, false}, {45, 0, true},
	} {
		now = now.Add(check.wait)
		disabled, err := service.OnUserMessage(ctx, 7, check.id)
		if err != nil || disabled != check.want {
			t.Fatalf("message %d: fallback=%v, want %v, err=%v", check.id, disabled, check.want, err)
		}
	}
	settings, err := service.Settings(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Enabled || !settings.UnseenFallback || settings.AwaitingWidgetSeen || settings.DashboardMessageID != 42 || !settings.DashboardIsWidget {
		t.Fatalf("after fallback: %+v", settings)
	}

	if err := service.RecordClient(ctx, 7, "10.4.1", "ios"); err != nil {
		t.Fatal(err)
	}
	settings, err = service.Settings(ctx, 7)
	if err != nil || !settings.Enabled || settings.UnseenFallback {
		t.Fatalf("after client refresh: %+v %v", settings, err)
	}

	if err := service.RecordSent(ctx, 7, 46); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfirmSeen(ctx, 7, 46); err != nil {
		t.Fatal(err)
	}
	if disabled, err := service.OnUserMessage(ctx, 7, 47); err != nil || disabled {
		t.Fatalf("after confirm seen: disabled=%v err=%v", disabled, err)
	}
}

func TestUnseenWidgetKeepsExplicitModes(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		mode    domain.WidgetMode
		enabled bool
	}{
		"on":  {domain.WidgetModeOn, true},
		"off": {domain.WidgetModeOff, false},
	} {
		t.Run(name, func(t *testing.T) {
			service := New(memory.New())
			if err := service.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
				t.Fatal(err)
			}
			if err := service.SetMode(ctx, 7, tc.mode); err != nil {
				t.Fatal(err)
			}
			if err := service.RecordSent(ctx, 7, 1); err != nil {
				t.Fatal(err)
			}
			if disabled, err := service.OnUserMessage(ctx, 7, 2); err != nil || disabled {
				t.Fatalf("disabled=%v err=%v", disabled, err)
			}
			settings, err := service.Settings(ctx, 7)
			if err != nil || settings.Mode != tc.mode || settings.Enabled != tc.enabled || settings.UnseenFallback {
				t.Fatalf("mode changed: %+v %v", settings, err)
			}
		})
	}
}

func TestWidgetSeenOrdering(t *testing.T) {
	ctx := context.Background()
	service := New(memory.New())
	for _, step := range []struct {
		operation func(context.Context, int64, int) error
		messageID int
		wantWait  bool
	}{
		{service.ConfirmSeen, 10, false},
		{service.RecordSent, 10, false},
		{service.RecordSent, 12, true},
		{service.ConfirmSeen, 11, true},
		{service.ConfirmSeen, 12, false},
		{service.RecordSent, 12, false},
	} {
		if err := step.operation(ctx, 7, step.messageID); err != nil {
			t.Fatal(err)
		}
		settings, err := service.Settings(ctx, 7)
		if err != nil || settings.AwaitingWidgetSeen != step.wantWait {
			t.Fatalf("message %d: got %+v (%v), want waiting=%v", step.messageID, settings, err, step.wantWait)
		}
	}
}

func TestPauseAPIBlocksAndRecovers(t *testing.T) {
	ctx := context.Background()
	service := New(memory.New())
	if err := service.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	if err := service.RecordClient(ctx, 7, "9.6", "ios"); err != nil {
		t.Fatal(err)
	}
	if err := service.SetMode(ctx, 7, domain.WidgetModeOn); err != nil {
		t.Fatal(err)
	}
	service.PauseAPI("Bad Request: INPUT_MEDIA_WIDGET_NOT_ALLOWED")

	settings, err := service.Settings(ctx, 7)
	if err != nil || settings.Enabled || settings.APIBlockedUntil.IsZero() || settings.APIBlockReason == "" {
		t.Fatalf("after pause: %+v (%v)", settings, err)
	}

	if err := service.SetMode(ctx, 7, domain.WidgetModeOn); err != nil {
		t.Fatal(err)
	}
	settings, err = service.Settings(ctx, 7)
	if err != nil || !settings.Enabled || !settings.APIBlockedUntil.IsZero() {
		t.Fatalf("after switching to on: %+v (%v)", settings, err)
	}

	service.PauseAPI("Bad Request: INPUT_MEDIA_WIDGET_NOT_ALLOWED")
	service.ClearAPIPause()
	settings, err = service.Settings(ctx, 7)
	if err != nil || !settings.Enabled || !settings.APIBlockedUntil.IsZero() {
		t.Fatalf("after manual clear: %+v (%v)", settings, err)
	}

	service.PauseAPI("Bad Request: INPUT_MEDIA_WIDGET_NOT_ALLOWED")
	now = now.Add(apiBlockCooldown)
	settings, err = service.Settings(ctx, 7)
	if err != nil || !settings.Enabled || !settings.APIBlockedUntil.IsZero() {
		t.Fatalf("after cooldown: %+v (%v)", settings, err)
	}
}

func TestGlobalWidgetModeDefaultsToOffAndOverridesUsers(t *testing.T) {
	ctx := context.Background()
	service := New(memory.New())
	if err := service.RecordClient(ctx, 7, "10.4", "ios"); err != nil {
		t.Fatal(err)
	}
	if err := service.SetMode(ctx, 7, domain.WidgetModeOn); err != nil {
		t.Fatal(err)
	}
	settings, err := service.Settings(ctx, 7)
	if err != nil || settings.GlobalMode != domain.WidgetModeOff || settings.Enabled {
		t.Fatalf("default global off failed: %+v (%v)", settings, err)
	}

	if err := service.SetGlobalMode(ctx, domain.WidgetModeOn); err != nil {
		t.Fatal(err)
	}
	settings, err = service.Settings(ctx, 8)
	if err != nil || settings.GlobalMode != domain.WidgetModeOn || !settings.Enabled {
		t.Fatalf("global on failed for new user: %+v (%v)", settings, err)
	}

	service.PauseAPI("Bad Request: INPUT_MEDIA_WIDGET_NOT_ALLOWED")
	if err := service.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}
	settings, err = service.Settings(ctx, 7)
	if err != nil || settings.GlobalMode != domain.WidgetModeAuto || !settings.Enabled || !settings.APIBlockedUntil.IsZero() {
		t.Fatalf("global auto did not restore or clear pause: %+v (%v)", settings, err)
	}
	settings8, err := service.Settings(ctx, 8)
	if err != nil || settings8.Enabled {
		t.Fatalf("global auto enabled unknown client: %+v (%v)", settings8, err)
	}
}
