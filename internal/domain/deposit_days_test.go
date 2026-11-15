package domain

import (
	"testing"
	"time"
)

func TestDayDepositPaysOnceAtEndAndStopsAccruing(t *testing.T) {
	opened := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	for _, days := range []int{14, 45} {
		for _, capitalize := range []bool{false, true} {
			deposit := Deposit{Principal: 3650000, RateBP: 1000, OpenedAt: Date{Time: opened}, TermDays: &days, Payout: PayoutAtEnd, Capitalization: capitalize}
			end := opened.AddDate(0, 0, days)
			before := deposit.StateAt(end.AddDate(0, 0, -1))
			expected := Money(days * 1000)
			if before.Matured || before.PaidInterest != 0 || before.Balance != deposit.Principal || before.NextPayoutAt == nil || !before.NextPayoutAt.Equal(end) || before.ExpectedInterest == nil || *before.ExpectedInterest != expected {
				t.Fatalf("days=%d capitalize=%v before=%+v", days, capitalize, before)
			}
			state := deposit.StateAt(end)
			if !state.Matured || state.NextPayoutAt != nil {
				t.Fatalf("maturity state=%+v", state)
			}
			if capitalize && (state.Balance != deposit.Principal+expected || state.PaidInterest != 0) || !capitalize && (state.PaidInterest != expected || state.Balance != deposit.Principal) {
				t.Fatalf("days=%d capitalize=%v state=%+v", days, capitalize, state)
			}
			later := deposit.StateAt(end.AddDate(0, 0, 60))
			if later.Balance != state.Balance || later.PaidInterest != state.PaidInterest {
				t.Fatalf("interest continued after maturity: state=%+v later=%+v", state, later)
			}
			if !capitalize {
				payouts := deposit.PaidPayouts(end.AddDate(0, 0, 60))
				if len(payouts) != 1 || !payouts[0].Day.Equal(end) || payouts[0].Amount != expected {
					t.Fatalf("days=%d payouts=%+v", days, payouts)
				}
			}
		}
	}
}

func TestDepositClosingPayoutIncludesOnlyInterestPaidOnClosingDay(t *testing.T) {
	opened := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	days := 14
	for _, tc := range []struct {
		payout       Payout
		capitalize   bool
		close, renew Money
	}{
		{PayoutDaily, false, 100_100, 100_000},
		{PayoutMonthly, false, 101_400, 100_000},
		{PayoutAtEnd, false, 101_400, 101_400},
		{PayoutMonthly, true, 101_400, 101_400},
	} {
		deposit := Deposit{Principal: 100_000, RateBP: 3650, OpenedAt: Date{Time: opened}, TermDays: &days, Payout: tc.payout, Capitalization: tc.capitalize}
		day := *deposit.MaturityAt()
		if closeAmount, renewAmount := deposit.ClosingPayout(day), deposit.Payoff(day); closeAmount != tc.close || renewAmount != tc.renew {
			t.Errorf("%s capitalization=%v: closing %v, renewal %v; want %v, %v", tc.payout, tc.capitalize, closeAmount, renewAmount, tc.close, tc.renew)
		}
	}
}
