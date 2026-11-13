package widget

import (
	"context"
	"errors"
	"testing"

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
		"old app":            {"10.1", domain.WidgetModeAuto, false, false},
		"patch below":        {"10.3.9", domain.WidgetModeAuto, false, false},
		"exact":              {"10.4", domain.WidgetModeAuto, false, true},
		"two digit minor":    {"10.10", domain.WidgetModeAuto, false, true},
		"next major":         {"11", domain.WidgetModeAuto, false, true},
		"admin on":           {"9.1", domain.WidgetModeOn, false, true},
		"admin off":          {"10.4", domain.WidgetModeOff, false, false},
		"server switch":      {"10.4", domain.WidgetModeAuto, true, false},
		"server switch wins": {"10.4", domain.WidgetModeOn, true, false},
	} {
		service := New(memory.New()).WithSwitchedOff(test.switchedOff)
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
}

func TestUnseenWidgetFallsBackToTextAndRecoversOnClientRefresh(t *testing.T) {
	ctx := context.Background()
	service := New(memory.New())
	if err := service.RecordClient(ctx, 7, "10.4", "ios"); err != nil {
		t.Fatal(err)
	}
	if err := service.RecordSent(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveDashboard(ctx, 7, 42, true); err != nil {
		t.Fatal(err)
	}
	disabled, err := service.OnUserMessage(ctx, 7)
	if err != nil || !disabled {
		t.Fatalf("expected unseen widget fallback, got disabled=%v err=%v", disabled, err)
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

	if err := service.RecordSent(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfirmSeen(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if disabled, err := service.OnUserMessage(ctx, 7); err != nil || disabled {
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
			if err := service.SetMode(ctx, 7, tc.mode); err != nil {
				t.Fatal(err)
			}
			if err := service.RecordSent(ctx, 7); err != nil {
				t.Fatal(err)
			}
			if disabled, err := service.OnUserMessage(ctx, 7); err != nil || disabled {
				t.Fatalf("disabled=%v err=%v", disabled, err)
			}
			settings, err := service.Settings(ctx, 7)
			if err != nil || settings.Mode != tc.mode || settings.Enabled != tc.enabled || settings.UnseenFallback {
				t.Fatalf("mode changed: %+v %v", settings, err)
			}
		})
	}
}
