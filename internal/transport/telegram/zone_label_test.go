package telegram

import (
	"testing"
	"time"
)

func TestZoneLabel(t *testing.T) {
	winter := time.Date(2026, 11, 16, 14, 0, 0, 0, time.UTC)
	summer := time.Date(2026, 7, 16, 14, 0, 0, 0, time.UTC)
	tests := []struct{ zone, winter, summer string }{
		{"Asia/Tbilisi", "Тбилиси, UTC+4", "Тбилиси, UTC+4"},
		{"Europe/Moscow", "Москва, UTC+3", "Москва, UTC+3"},
		{"Europe/Berlin", "Берлин, UTC+1", "Берлин, UTC+2"},
		{"UTC", "UTC", "UTC"},
		{"UTC+7", "UTC+7", "UTC+7"},
		{"America/Sao_Paulo", "UTC-3", "UTC-3"},
		{"Asia/Kolkata", "Индия, UTC+5:30", "Индия, UTC+5:30"},
		{"bad zone", "UTC", "UTC"},
	}
	for _, tc := range tests {
		if got := zoneLabel(tc.zone, winter); got != tc.winter {
			t.Fatalf("zoneLabel(%q) winter = %q, want %q", tc.zone, got, tc.winter)
		}
		if got := zoneLabel(tc.zone, summer); got != tc.summer {
			t.Fatalf("zoneLabel(%q) summer = %q, want %q", tc.zone, got, tc.summer)
		}
	}
}
