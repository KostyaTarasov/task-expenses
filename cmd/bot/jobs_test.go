package main

import (
	"testing"
	"time"
)

func TestNextCryptoWarmup(t *testing.T) {
	zone := time.FixedZone("Tbilisi", 4*60*60)
	at := func(hour, minute, second int) time.Time {
		return time.Date(2026, 12, 11, hour, minute, second, 0, zone)
	}
	for _, tt := range []struct {
		name      string
		now, want time.Time
		failed    bool
	}{
		{"startup aligns", at(23, 54, 13), at(23, 55, 0), false},
		{"finish does not drift", at(23, 55, 8), at(0, 0, 0).AddDate(0, 0, 1), false},
		{"failure waits at least 15 minutes", at(0, 0, 8), at(0, 20, 0), true},
		{"exact retry boundary is used", at(0, 0, 0), at(0, 15, 0), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := nextCryptoWarmup(tt.now, 5*time.Minute, tt.failed); !got.Equal(tt.want) {
				t.Fatalf("next = %v, want %v", got, tt.want)
			}
		})
	}
}
