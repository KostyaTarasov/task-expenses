package domain

import (
	"errors"
	"testing"
	"time"
)

func TestParseTimeZoneAndLabel(t *testing.T) {
	winter := time.Date(2026, 11, 16, 14, 0, 0, 0, time.UTC)
	summer := time.Date(2026, 7, 16, 14, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		input     string
		canonical string
		winter    string
		summer    string
		localHour int
	}{
		{"tbilisi", "Asia/Tbilisi", "Asia/Tbilisi", "Тбилиси, UTC+4", "Тбилиси, UTC+4", 18},
		{"moscow", "Europe/Moscow", "Europe/Moscow", "Москва, UTC+3", "Москва, UTC+3", 17},
		{"berlin dst", "Europe/Berlin", "Europe/Berlin", "Берлин, UTC+1", "Берлин, UTC+2", 15},
		{"utc", "UTC", "UTC", "UTC", "UTC", 14},
		{"fixed positive", "UTC+7", "UTC+7", "UTC+7", "UTC+7", 21},
		{"fixed negative", "utc-5", "UTC-5", "UTC-5", "UTC-5", 9},
		{"fixed zero", "UTC+0", "UTC", "UTC", "UTC", 14},
		{"unlisted iana", "America/Sao_Paulo", "America/Sao_Paulo", "UTC-3", "UTC-3", 11},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			canonical, loc, err := ParseTimeZone(tc.input)
			if err != nil {
				t.Fatalf("ParseTimeZone(%q) err = %v", tc.input, err)
			}
			if canonical != tc.canonical {
				t.Fatalf("canonical = %q, want %q", canonical, tc.canonical)
			}
			if got := winter.In(loc).Hour(); got != tc.localHour {
				t.Fatalf("hour = %d, want %d", got, tc.localHour)
			}
			if got := TimeZoneLabel(canonical, winter); got != tc.winter {
				t.Fatalf("winter label = %q, want %q", got, tc.winter)
			}
			if got := TimeZoneLabel(canonical, summer); got != tc.summer {
				t.Fatalf("summer label = %q, want %q", got, tc.summer)
			}
		})
	}

	for _, bad := range []string{"", " ", "Local", "local", "UTC+15", "UTC-13", "+4", "../UTC", "/etc/localtime", "Asia\nTbilisi", "Asia/Tbilisi\x00"} {
		if _, _, err := ParseTimeZone(bad); !errors.Is(err, ErrValidation) {
			t.Fatalf("ParseTimeZone(%q) err = %v, want ErrValidation", bad, err)
		}
	}
}
