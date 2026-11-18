package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestWebAppLoginRecordsTelegramVersionForWidgets(t *testing.T) {
	widgets := widget.New(memory.New())
	if err := widgets.SetGlobalMode(context.Background(), domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}
	service := auth.New(&memoryTokens{}, nil).WithBotToken("123:secret")
	handler := NewWithReceipts(budget.New(&scopedRepo{}, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), service, "", nil, nil, nil, WithWidgets(widgets))
	login := func(userID, version, platform string) int {
		initData := signedInitData("123:secret", url.Values{"auth_date": {strconv.FormatInt(time.Now().Unix(), 10)}, "user": {`{"id":` + userID + `}`}})
		body, _ := json.Marshal(map[string]string{"init_data": initData, "version": version, "platform": platform})
		request := httptest.NewRequest(http.MethodPost, "/api/auth/webapp", strings.NewReader(string(body)))
		request.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, request)
		return w.Code
	}
	if code := login("2", "10.4", "ios"); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	settings, err := widgets.Settings(context.Background(), 2)
	if err != nil || !settings.Enabled || settings.TelegramVersion != "10.4" || settings.TelegramPlatform != "ios" || settings.SeenAt.IsZero() {
		t.Fatalf("settings %+v err %v", settings, err)
	}
	if code := login("3", "<script>", "ios"); code != http.StatusOK {
		t.Fatalf("bad version blocked login: %d", code)
	}
	if code := login("4", "", ""); code != http.StatusOK {
		t.Fatalf("old panel blocked login: %d", code)
	}
	for _, userID := range []int64{3, 4} {
		settings, err := widgets.Settings(context.Background(), userID)
		if err != nil || settings.Enabled || settings.TelegramVersion != "" || !settings.SeenAt.IsZero() {
			t.Fatalf("user %d settings %+v err %v", userID, settings, err)
		}
	}
}

func TestWebAppLoginRemembersClientTimeZoneWithoutEnablingNotifications(t *testing.T) {
	store := memory.New()
	expenses := budget.New(store, time.UTC).WithWeeklyDigest(store, nil, nil, nil)
	service := auth.New(&memoryTokens{}, nil).WithBotToken("123:secret")
	handler := NewWithReceipts(expenses, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), service, "", nil, nil, nil)
	login := func(userID, zone string) int {
		initData := signedInitData("123:secret", url.Values{"auth_date": {strconv.FormatInt(time.Now().Unix(), 10)}, "user": {`{"id":` + userID + `}`}})
		body, _ := json.Marshal(map[string]string{"init_data": initData, "time_zone": zone})
		request := httptest.NewRequest(http.MethodPost, "/api/auth/webapp", strings.NewReader(string(body)))
		request.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, request)
		return w.Code
	}
	if code := login("7", "Asia/Tbilisi"); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if enabled, err := expenses.NotificationsEnabled(context.Background(), 7); err != nil || enabled {
		t.Fatalf("enabled=%v err=%v", enabled, err)
	}
	if zone, err := expenses.NotificationZone(context.Background(), 7); err != nil || zone != "Asia/Tbilisi" {
		t.Fatalf("zone=%q err=%v", zone, err)
	}
	if code := login("7", "Europe/Moscow"); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if zone, err := expenses.NotificationZone(context.Background(), 7); err != nil || zone != "Asia/Tbilisi" {
		t.Fatalf("existing zone overwritten: %q err=%v", zone, err)
	}
	if code := login("8", "Bad/Zone"); code != http.StatusOK {
		t.Fatalf("bad zone blocked login: %d", code)
	}
	if zone, err := expenses.NotificationZone(context.Background(), 8); err != nil || zone != "" {
		t.Fatalf("bad zone saved: %q err=%v", zone, err)
	}
}
