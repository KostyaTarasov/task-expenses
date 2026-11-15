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

func TestDepositCapitalizationFromDateKeepsPaidInterest(t *testing.T) {
	d := Deposit{Principal: 10000000, RateBP: 1200, OpenedAt: Date{Time: date(2026, 1, 15)}, Payout: PayoutMonthly,
		Events: []DepositEvent{{ID: 1, Kind: DepositCapitalize, HappenedAt: Date{Time: date(2026, 3, 1)}}}}
	state := d.StateAt(date(2026, 3, 20))
	if state.PaidInterest != 101917 || state.capitalizedInterest != 92054 || state.Balance != 10000000+92054 || state.Deposited != 10000000 {
		t.Fatalf("state = %+v; want January interest paid out and February interest added to the deposit", state)
	}
	d.Capitalization = true
	d.Events[0].Kind = DepositPayOut
	state = d.StateAt(date(2026, 3, 20))
	if state.PaidInterest != 92992 || state.capitalizedInterest != 101917 || state.Balance != 10000000+101917 {
		t.Fatalf("state = %+v; want January interest capitalized and February interest paid out", state)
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

func TestDepositDailyCapitalizationAtMaturity(t *testing.T) {
	term := 14
	d := Deposit{Principal: 50000000, RateBP: 1400, OpenedAt: Date{Time: date(2026, 10, 22)}, TermDays: &term, Payout: PayoutDaily, Capitalization: true}
	state := d.StateAt(date(2026, 11, 5))
	if !state.Matured || state.Balance != 50269157 || state.capitalizedInterest != 269157 || state.PaidInterest != 0 || state.AccruedInterest != 0 || state.ExpectedInterest == nil || *state.ExpectedInterest != 269157 {
		t.Fatalf("maturity state = %+v", state)
	}
}

func TestDepositCorrectionDoesNotChangeInterestTotal(t *testing.T) {
	term := 2
	for _, tc := range []struct {
		capitalize  bool
		balance     Money
		paid        Money
		capitalized Money
	}{
		{true, 3651000, 0, 2000},
		{false, 3649000, 1999, 0},
	} {
		d := Deposit{Principal: 3650000, RateBP: 1000, OpenedAt: Date{Time: date(2026, 10, 22)}, TermDays: &term, Payout: PayoutDaily, Capitalization: tc.capitalize,
			Events: []DepositEvent{{Kind: DepositCorrection, Amount: -1000, HappenedAt: Date{Time: date(2026, 10, 23)}}}}
		state := d.StateAt(date(2026, 10, 24))
		if state.Balance != tc.balance || state.PaidInterest != tc.paid || state.capitalizedInterest != tc.capitalized || state.ExpectedInterest == nil || *state.ExpectedInterest != tc.paid+tc.capitalized {
			t.Fatalf("capitalize=%v state=%+v", tc.capitalize, state)
		}
	}
}

func TestDepositEventsApplyFromTheirDate(t *testing.T) {
	term := 1
	base := Deposit{ID: 1, Principal: 10000000, RateBP: 1200, OpenedAt: Date{Time: date(2026, 1, 15)}, TermMonths: &term, Payout: PayoutMonthly}
	for name, tc := range map[string]struct {
		event     DepositEvent
		paid      Money
		balance   Money
		deposited Money
	}{
		"topup":      {DepositEvent{Kind: DepositTopUp, Amount: 5000000}, 124931, 15000000, 15000000},
		"withdrawal": {DepositEvent{Kind: DepositWithdrawal, Amount: 4000000}, 83506, 6000000, 6000000},
		"rate":       {DepositEvent{Kind: DepositRateChange, RateBP: 2000}, 132602, 10000000, 10000000},
		"correction": {DepositEvent{Kind: DepositCorrection, Amount: -100000}, 101457, 9900000, 10000000},
	} {
		d := base
		tc.event.HappenedAt = Date{Time: date(2026, 2, 1)}
		d.Events = []DepositEvent{tc.event}
		state := d.StateAt(date(2026, 2, 15))
		if state.PaidInterest != tc.paid || state.Balance != tc.balance || state.Deposited != tc.deposited || state.AccruedInterest != 0 {
			t.Fatalf("%s: state = %+v; want paid %v, balance %v, deposited %v", name, state, tc.paid, tc.balance, tc.deposited)
		}
		if state.ExpectedInterest == nil || *state.ExpectedInterest != tc.paid {
			t.Fatalf("%s: expected interest = %v; want %v", name, state.ExpectedInterest, tc.paid)
		}
		if tc.event.Kind == DepositRateChange && state.RateBP != 2000 || tc.event.Kind != DepositRateChange && state.RateBP != 1200 {
			t.Fatalf("%s: current rate = %d", name, state.RateBP)
		}
		if before := d.StateAt(date(2026, 1, 31)); before.Balance != 10000000 || before.AccruedInterest != 52602 || before.RateBP != 1200 {
			t.Fatalf("%s: operation changed interest before its date: %+v", name, before)
		}
	}
}

func TestExistingDepositEventOnMaturityDateIsIncluded(t *testing.T) {
	month := 1
	maturity := date(2026, 2, 1)
	d := Deposit{Principal: 10000, RateBP: 0, OpenedAt: Date{Time: date(2026, 1, 1)}, TermMonths: &month, Payout: PayoutAtEnd,
		Events: []DepositEvent{{Kind: DepositTopUp, Amount: 5000, HappenedAt: Date{Time: maturity}}}}
	if state := d.StateAt(maturity); state.Balance != 15000 {
		t.Fatalf("balance at maturity = %s", state.Balance)
	}
}

func TestDepositEventOnPayoutDateCountsFromNextPeriod(t *testing.T) {
	d := Deposit{Principal: 10000000, RateBP: 1200, OpenedAt: Date{Time: date(2026, 1, 15)}, Payout: PayoutMonthly, Capitalization: true,
		Events: []DepositEvent{{Kind: DepositTopUp, Amount: 5000000, HappenedAt: Date{Time: date(2026, 2, 15)}}}}
	if state := d.StateAt(date(2026, 2, 15)); state.Balance != 10000000+101917+5000000 || state.Deposited != 15000000 {
		t.Fatalf("state = %+v", state)
	}
	term := 2
	d.TermMonths = &term
	// Ожидаемый доход — только проценты, без пополнения: 1 019,17 за первый месяц и 1 390,20 на 151 019,17 за 28 дней.
	if state := d.StateAt(date(2026, 2, 15)); state.ExpectedInterest == nil || *state.ExpectedInterest != 101917+139020 {
		t.Fatalf("expected interest = %v", state.ExpectedInterest)
	}
}

func TestDepositInterestUsesLeapYearBase(t *testing.T) {
	d := Deposit{Principal: 36600000, RateBP: 1000, OpenedAt: Date{Time: date(2028, 1, 1)}, Payout: PayoutMonthly}
	if state := d.StateAt(date(2028, 2, 1)); state.PaidInterest != 310000 {
		t.Fatalf("paid = %v; want 3 100.00 at 31/366", state.PaidInterest)
	}
	// Период через Новый год: 17 дней по базе 365 и 14 по базе 366.
	crossing := Deposit{Principal: 10000000, RateBP: 1200, OpenedAt: Date{Time: date(2027, 12, 15)}, Payout: PayoutMonthly}
	if state := crossing.StateAt(date(2028, 1, 15)); state.PaidInterest != 101792 {
		t.Fatalf("paid = %v; want 1 017.92", state.PaidInterest)
	}
}

func TestConversionRoundsHalfAwayFromZero(t *testing.T) {
	half, third := Price(50_000_000), Price(300_000_000)
	for _, tc := range []struct {
		name string
		got  Money
		want Money
	}{
		{"exact", ConvertAt(150, half), 75},
		{"exact negative", ConvertAt(-150, half), -75},
		{"half kopeck", ConvertAt(151, half), 76},
		{"half kopeck negative", ConvertAt(-151, half), -76},
		{"back exact negative", ConvertBack(-75, half), -150},
		{"back below half", ConvertBack(-1, third), 0},
		{"back above half negative", ConvertBack(-2, third), -1},
	} {
		if tc.got != tc.want {
			t.Fatalf("%s: got %d, want %d", tc.name, tc.got, tc.want)
		}
	}
}
