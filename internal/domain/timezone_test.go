package domain

import (
	"errors"
	"testing"
	"time"
)

func TestParseTimeZoneAndLabel(t *testing.T) {
	winter := time.Date(2026, 11, 16, 14, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		input     string
		canonical string
		localHour int
	}{
		{"tbilisi", "Asia/Tbilisi", "Asia/Tbilisi", 18},
		{"moscow", "Europe/Moscow", "Europe/Moscow", 17},
		{"berlin dst", "Europe/Berlin", "Europe/Berlin", 15},
		{"utc", "UTC", "UTC", 14},
		{"fixed positive", "UTC+7", "UTC+7", 21},
		{"fixed negative", "utc-5", "UTC-5", 9},
		{"fixed zero", "UTC+0", "UTC", 14},
		{"unlisted iana", "America/Sao_Paulo", "America/Sao_Paulo", 11},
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
		})
	}

	for _, bad := range []string{"", " ", "Local", "local", "UTC+15", "UTC-13", "+4", "../UTC", "/etc/localtime", "Asia\nTbilisi", "Asia/Tbilisi\x00"} {
		if _, _, err := ParseTimeZone(bad); !errors.Is(err, ErrValidation) {
			t.Fatalf("ParseTimeZone(%q) err = %v, want ErrValidation", bad, err)
		}
	}
}
