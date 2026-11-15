package domain

import (
	"testing"
	"time"
)

func TestCreditNextDueAt(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	for _, tc := range []struct {
		due   int
		today time.Time
		want  time.Time
		paid  time.Time
	}{
		{15, day(2026, 10, 10), day(2026, 10, 15), time.Time{}},
		{15, day(2026, 10, 15), day(2026, 10, 15), day(2026, 9, 1)},
		{15, day(2026, 10, 16), day(2026, 11, 15), day(2026, 10, 1)},
		{31, day(2026, 11, 5), day(2026, 11, 30), time.Time{}},
		{31, day(2027, 1, 31), day(2027, 1, 31), time.Time{}},
		{30, day(2027, 2, 1), day(2027, 2, 28), time.Time{}},
		{20, day(2026, 12, 25), day(2027, 1, 20), time.Time{}},
		{31, day(2027, 1, 31), day(2027, 2, 28), day(2027, 1, 1)},
		{31, day(2026, 12, 31), day(2027, 1, 31), day(2026, 12, 1)},
		{25, day(2026, 12, 15), day(2027, 1, 25), day(2026, 12, 1)},
	} {
		if got := (Credit{DueDay: tc.due, LastPaidPeriod: tc.paid}).NextDueAt(tc.today); !got.Equal(tc.want) {
			t.Fatalf("due day %d on %s (last paid %s) = %s; want %s", tc.due, tc.today.Format(DateLayout), tc.paid.Format(DateLayout), got.Format(DateLayout), tc.want.Format(DateLayout))
		}
	}
}
