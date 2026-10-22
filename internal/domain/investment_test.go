package domain

import (
	"testing"
	"time"
)

func TestParseDecimal(t *testing.T) {
	for input, want := range map[string]int64{"1": 100000000, "0,5": 50000000, "2420.02": 242002000000, "1.2e-05": 1200, "0.000000019": 1} {
		got, err := ParseDecimal(input)
		if err != nil || got != want {
			t.Fatalf("ParseDecimal(%q) = %d, %v; want %d", input, got, err, want)
		}
	}
	for _, input := range []string{"", "-1", "abc", "1e30"} {
		if _, err := ParseDecimal(input); err == nil {
			t.Fatalf("ParseDecimal(%q) succeeded", input)
		}
	}
}

func TestValueAndQuantityFor(t *testing.T) {
	price := Price(242002000000) // 2420.02
	if got := Value(Quantity(25000000), price); got != 60501 {
		t.Fatalf("0.25 ETH value = %s", got)
	}
	quantity := QuantityFor(58000, price) // $580
	if quantity != 23966744 {
		t.Fatalf("quantity for $580 = %s", quantity)
	}
	if got := Value(quantity, price); got != 58000 {
		t.Fatalf("round trip value = %s", got)
	}
	if got := Value(Quantity(10*decimalFactor), Price(1200)); got != 0 {
		t.Fatalf("tiny value = %s", got)
	}
}

func TestParseRate(t *testing.T) {
	got, err := ParseRateJSON([]byte(`16.5`))
	if err != nil || got != 1650 {
		t.Fatalf("rate = %d, %v", got, err)
	}
}

func TestAddMonthsClampsDay(t *testing.T) {
	got := AddMonths(time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), 1)
	if !got.Equal(time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %v", got)
	}
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestDepositMonthlyPayout(t *testing.T) {
	d := Deposit{Principal: 10000000, RateBP: 1200, OpenedAt: Date{Time: date(2026, 1, 15)}, Payout: PayoutMonthly}
	state := d.StateAt(date(2026, 3, 20))
	if state.Balance != 10000000 || state.PaidInterest != 101917+92054 || state.AccruedInterest != 16438 {
		t.Fatalf("state = %+v", state)
	}
	if state.NextPayoutAt == nil || !state.NextPayoutAt.Equal(date(2026, 4, 15)) || state.MaturityAt != nil {
		t.Fatalf("dates = %+v", state)
	}
}

func TestClosedDepositStateDoesNotAccrueAfterClosure(t *testing.T) {
	closedAt := Date{Time: date(2026, 3, 20)}
	d := Deposit{
		Principal: 10000000, RateBP: 1200, OpenedAt: Date{Time: date(2026, 1, 15)},
		Payout: PayoutMonthly, ClosedAt: &closedAt,
	}
	onClose := d.StateAt(date(2026, 3, 20))
	later := d.StateAt(date(2026, 6, 20))
	if onClose.Balance != later.Balance || onClose.PaidInterest != later.PaidInterest || onClose.AccruedInterest != later.AccruedInterest ||
		onClose.NextPayoutAt == nil || later.NextPayoutAt == nil || !onClose.NextPayoutAt.Equal(later.NextPayoutAt.Time) {
		t.Fatalf("closed deposit accrued after closure: on close %+v, later %+v", onClose, later)
	}
}

func TestDepositCapitalization(t *testing.T) {
	d := Deposit{Principal: 10000000, RateBP: 1200, OpenedAt: Date{Time: date(2026, 1, 15)}, Payout: PayoutMonthly, Capitalization: true}
	state := d.StateAt(date(2026, 3, 15))
	if state.Balance != 10000000+101917+92992 || state.PaidInterest != 0 || state.AccruedInterest != 0 {
		t.Fatalf("state = %+v", state)
	}
}

func TestDepositPayoutAtEnd(t *testing.T) {
	term := 12
	d := Deposit{Principal: 10000000, RateBP: 1000, OpenedAt: Date{Time: date(2026, 1, 15)}, Payout: PayoutAtEnd, TermMonths: &term}
	state := d.StateAt(time.Date(2026, 6, 1, 0, 0, 0, 0, time.FixedZone("MSK", 3*3600)))
	if state.ExpectedInterest == nil || *state.ExpectedInterest != 1000000 || state.PaidInterest != 0 || state.Matured {
		t.Fatalf("state = %+v", state)
	}
	if !state.NextPayoutAt.Equal(date(2027, 1, 15)) {
		t.Fatalf("next payout = %v", state.NextPayoutAt)
	}
	final := d.StateAt(date(2028, 1, 1))
	if !final.Matured || final.PaidInterest != 1000000 || final.AccruedInterest != 0 {
		t.Fatalf("final = %+v", final)
	}
}

func TestParseMoneyOrZeroJSON(t *testing.T) {
	for raw, want := range map[string]Money{`0`: 0, `"0.00"`: 0, `""`: 0, `0.0`: 0, `"1 000 000"`: 100000000, `1500.5`: 150050} {
		got, err := ParseMoneyOrZeroJSON([]byte(raw))
		if err != nil || got != want {
			t.Fatalf("ParseMoneyOrZeroJSON(%s) = %v, %v; want %v", raw, got, err, want)
		}
	}
	if _, err := ParseMoneyOrZeroJSON([]byte(`"-5"`)); err == nil {
		t.Fatal("negative accepted")
	}
}

func TestParseSignedMoneyJSON(t *testing.T) {
	for raw, want := range map[string]Money{`-138.94`: -13894, `13.68`: 1368, `"+12,20"`: 1220, `"−108.34"`: -10834, `0`: 0} {
		got, err := ParseSignedMoneyJSON([]byte(raw))
		if err != nil || got != want {
			t.Fatalf("ParseSignedMoneyJSON(%s) = %v, %v; want %v", raw, got, err, want)
		}
	}
}

func TestDepositDailyCapitalization(t *testing.T) {
	d := Deposit{Principal: 4347014, RateBP: 1300, OpenedAt: Date{Time: date(2026, 10, 20)}, Payout: PayoutDaily, Capitalization: true}
	if s := d.StateAt(date(2026, 10, 20)); s.Balance != 4347014 || !s.NextPayoutAt.Equal(date(2026, 10, 21)) {
		t.Fatalf("day 0 = %+v", s)
	}
	if s := d.StateAt(date(2026, 10, 21)); s.Balance != 4348562 || s.AccruedInterest != 0 {
		t.Fatalf("day 1 = %+v; want 43485.62", s)
	}
	if s := d.StateAt(date(2026, 10, 22)); s.Balance != 4350110 {
		t.Fatalf("day 2 = %+v; want 43501.10", s)
	}
	paid := Deposit{Principal: 4347014, RateBP: 1300, OpenedAt: Date{Time: date(2026, 10, 20)}, Payout: PayoutDaily}
	if s := paid.StateAt(date(2026, 10, 22)); s.Balance != 4347014 || s.PaidInterest != 3096 {
		t.Fatalf("daily payout to card = %+v", s)
	}
}
