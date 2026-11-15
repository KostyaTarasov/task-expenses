package invest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type dailyPayoutRates struct{}

func (dailyPayoutRates) Rate(_ context.Context, _ string, day time.Time) (domain.Price, error) {
	return domain.Price(day.Day() * 10000000000), nil
}

func TestPaidDepositInterestUsesEachPayoutDateRate(t *testing.T) {
	s, _, _, _ := newTestInvestments()
	s.WithRates(dailyPayoutRates{})
	opened := time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)
	upper := opened.AddDate(0, 0, 3)
	deposit := domain.Deposit{Principal: 10000000, Currency: "USD", RateBP: 3650, OpenedAt: domain.Date{Time: opened}, Payout: domain.PayoutDaily}
	cash := s.depositCash(context.Background(), deposit, domain.Opening{}, opened, upper, s.newAccountFlows(nil))
	var want domain.Money
	for _, payout := range deposit.PaidPayouts(upper) {
		rate, err := (dailyPayoutRates{}).Rate(context.Background(), "USD", payout.Day)
		if err != nil {
			t.Fatal(err)
		}
		want += domain.ConvertAt(payout.Amount, rate)
	}
	if cash.paidOut != want || want == 0 {
		t.Fatalf("paid out = %s; want %s", cash.paidOut, want)
	}
}

func TestClosingPreStartCapitalizedDepositKeepsCapital(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	repo.openings = []domain.Opening{{UserID: 1, StartedAt: domain.Date{Time: start}}}
	repo.deposits = []domain.Deposit{{ID: 1, UserID: 1, Principal: 10000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly, Capitalization: true}}
	user := int64(1)
	before, err := s.NetWorth(ctx, &user, domain.Summary{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseDeposit(ctx, 1, &user); err != nil {
		t.Fatal(err)
	}
	after, err := s.NetWorth(ctx, &user, domain.Summary{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Проценты, капитализированные до начала учёта, уже были в капитале и не должны пропасть при закрытии.
	if after.Total != before.Total || after.DepositsValue != 0 || after.FreeCash != before.DepositsValue {
		t.Fatalf("capital before close %v, after %v: %+v", before.Total, after.Total, after)
	}
	atStart := repo.deposits[0].StateAt(start.AddDate(0, 0, -1))
	if after.DepositReturned != atStart.Balance || after.DepositPaidOut != before.DepositsValue-atStart.Balance || after.InvestedInDeposits != 0 {
		t.Fatalf("returned %v, paid out %v; want body at start %v and interest since start", after.DepositReturned, after.DepositPaidOut, atStart.Balance)
	}
	monthly, err := s.Budget(ctx, &user, ptr(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)), ptr(time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)), domain.Summary{})
	if err != nil {
		t.Fatal(err)
	}
	if monthly.DepositReturned+monthly.DepositPaidOut != before.DepositsValue {
		t.Fatalf("budget = %+v; want the whole deposit %v back in October", monthly, before.DepositsValue)
	}
}

func TestDepositClosureKeepsNativeBalanceWithoutExchangeRate(t *testing.T) {
	const principal domain.Money = 100_000
	const payoff domain.Money = 101_400
	for _, tc := range []struct {
		name, currency string
		accountID      *int64
		wantBalance    domain.Money
	}{
		{"счёт в лари", "GEL", ptr(int64(5)), payoff},
		{"счёт в рублях", "RUB", ptr(int64(5)), 0},
		{"основной счёт", "GEL", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s, repo, _, _ := newTestInvestments()
			d := maturedDeposit()
			d.Principal, d.RateBP, d.Currency, d.AccountID = principal, 3650, "GEL", tc.accountID
			d.PreStart = true
			repo.deposits = []domain.Deposit{d}
			accounts := domain.AccountList{Items: []domain.AccountBalance{{Account: domain.Account{ID: 5, UserID: d.UserID, Currency: tc.currency}, ValueRUB: ptr(domain.Money(0))}}}
			if _, err := s.CloseDeposit(ctx, d.ID, &d.UserID); err != nil {
				t.Fatal(err)
			}
			worth, list, err := s.Capital(ctx, d.UserID, domain.Summary{}, accounts)
			if err != nil {
				t.Fatal(err)
			}
			if list.Items[0].Balance != 0 || list.Items[1].Balance != tc.wantBalance || worth.FreeCash != 0 || worth.Warning == "" {
				t.Fatalf("without rate: accounts=%+v, capital=%+v", list.Items, worth)
			}
			s.WithRates(gelRates{})
			worth, list, err = s.Capital(ctx, d.UserID, domain.Summary{}, accounts)
			if err != nil {
				t.Fatal(err)
			}
			wantRUB := domain.ConvertAt(principal, 3_188_760_000) + domain.ConvertAt(payoff-principal, 3_188_760_000)
			wantMain, wantExtra := domain.Money(0), tc.wantBalance
			if tc.accountID == nil {
				wantMain = wantRUB
			} else if tc.currency == "RUB" {
				wantExtra = wantRUB
			} else {
				wantRUB = domain.ConvertAt(payoff, 3_188_760_000)
			}
			if list.Items[0].Balance != wantMain || list.Items[1].Balance != wantExtra || worth.FreeCash != wantRUB || worth.Warning != "" {
				t.Fatalf("with rate: accounts=%+v, capital=%+v", list.Items, worth)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

type depositClosingRates struct {
	day      time.Time
	currency string
}

func (r depositClosingRates) Rate(_ context.Context, currency string, day time.Time) (domain.Price, error) {
	if !day.Equal(r.day) || currency != r.currency {
		return 0, errors.New("missing rate")
	}
	return 9_000_000_000, nil
}

func TestCanBookDepositPayoutUsesBothRatesOnClosingDay(t *testing.T) {
	day := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, deposit, account string
		rates                  budget.Rates
		want                   bool
	}{
		{"same currency", "GEL", "GEL", nil, true},
		{"no rate for deposit on main account", "GEL", "RUB", nil, false},
		{"no rate for destination", "RUB", "USD", nil, false},
		{"deposit rate available but destination missing", "GEL", "USD", depositClosingRates{day, "GEL"}, false},
		{"rate available for main account", "GEL", "RUB", depositClosingRates{day, "GEL"}, true},
		{"destination rate available", "RUB", "USD", depositClosingRates{day, "USD"}, true},
		{"both rates available", "GEL", "USD", dailyPayoutRates{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _, _ := newTestInvestments()
			if tc.rates != nil {
				s.WithRates(tc.rates)
			}
			d := domain.Deposit{Currency: tc.deposit, ClosedAt: &domain.Date{Time: day}}
			if got := s.CanBookDepositPayout(t.Context(), d, tc.account, 100_00); got != tc.want {
				t.Fatalf("can book payout = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDepositTopUpAndWithdrawalMoveMoneyOnTheirAccount(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	s.WithRates(usdRates{})
	ctx := context.Background()
	repo.openings = []domain.Opening{{UserID: 1, Cash: 20000000, StartedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}}}
	usd := int64(7)
	repo.deposits = []domain.Deposit{{ID: 1, UserID: 1, Principal: 30000, Currency: "USD", RateBP: 1000, OpenedAt: domain.Date{Time: time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly, AccountID: &usd}}
	topUp := domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: domain.DepositTopUp, Amount: 10000, HappenedAt: time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)}
	if _, err := s.AddDepositEvent(ctx, topUp); err != nil {
		t.Fatal(err)
	}
	view, err := s.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: domain.DepositWithdrawal, Amount: 5000})
	if err != nil || view.State.Balance != 35000 || view.State.Deposited != 35000 || !view.Events[1].HappenedAt.Equal(time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("deposit = %+v, err = %v; want 350 $ after +100 $ and −50 $ today", view, err)
	}
	value := domain.Money(9000000)
	extras := domain.AccountList{Items: []domain.AccountBalance{
		{Account: domain.Account{ID: usd, UserID: 1, Name: "Доллары", Currency: "USD", OpeningBalance: 100000, OpeningRUB: 9000000}, Balance: 100000, BookedRUB: 9000000, ValueRUB: &value},
	}}
	user := int64(1)
	worth, err := s.NetWorth(ctx, &user, domain.Summary{}, extras.Items)
	if err != nil {
		t.Fatal(err)
	}
	if worth.InvestedInDeposits != 3600000 || worth.DepositReturned != 450000 || worth.FreeCash != 20000000-3600000+450000 {
		t.Fatalf("worth = %+v; want 400 $ in and 50 $ back at 90", worth)
	}
	list, err := s.Accounts(ctx, user, domain.Summary{}, extras)
	if err != nil {
		t.Fatal(err)
	}
	if dollars := list.Items[1]; dollars.Balance != 100000-30000-10000+5000 || list.TotalRUB != worth.FreeCash {
		t.Fatalf("dollars = %+v, total %v; want 650 $ and accounts adding up to free cash %v", dollars, list.TotalRUB, worth.FreeCash)
	}
	from, to := time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	monthly, err := s.Budget(ctx, &user, &from, &to, domain.Summary{})
	if err != nil || monthly.InvestedInDeposits != 900000 || monthly.DepositReturned != 450000 {
		t.Fatalf("budget = %+v, err = %v; want only the top-up and the withdrawal from Oct 16", monthly, err)
	}
}

func TestAddDepositEventValidates(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	closedAt := domain.Date{Time: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)}
	term := 1
	repo.deposits = []domain.Deposit{
		{ID: 1, UserID: 1, Principal: 10000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly},
		{ID: 2, UserID: 1, Principal: 10000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly, ClosedAt: &closedAt},
		{ID: 3, UserID: 1, Principal: 10000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutAtEnd, TermMonths: &term},
		{ID: 4, UserID: 1, Principal: 10000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 9, 19, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutAtEnd, TermMonths: &term},
	}
	for name, tc := range map[string]struct {
		in   domain.CreateDepositEvent
		want error
	}{
		"foreign deposit":     {domain.CreateDepositEvent{UserID: 2, DepositID: 1, Kind: domain.DepositTopUp, Amount: 100}, domain.ErrDepositNotFound},
		"closed":              {domain.CreateDepositEvent{UserID: 1, DepositID: 2, Kind: domain.DepositTopUp, Amount: 100}, domain.ErrValidation},
		"matured":             {domain.CreateDepositEvent{UserID: 1, DepositID: 3, Kind: domain.DepositTopUp, Amount: 100}, domain.ErrValidation},
		"maturity day":        {domain.CreateDepositEvent{UserID: 1, DepositID: 4, Kind: domain.DepositTopUp, Amount: 100, HappenedAt: time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)}, domain.ErrValidation},
		"future":              {domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: domain.DepositTopUp, Amount: 100, HappenedAt: time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)}, domain.ErrValidation},
		"before opening":      {domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: domain.DepositTopUp, Amount: 100, HappenedAt: time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)}, domain.ErrValidation},
		"too large":           {domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: domain.DepositWithdrawal, Amount: 10000001}, domain.ErrValidation},
		"zero":                {domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: domain.DepositTopUp}, domain.ErrValidation},
		"rate out of range":   {domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: domain.DepositRateChange, RateBP: 0}, domain.ErrValidation},
		"unknown kind":        {domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: "bonus", Amount: 100}, domain.ErrValidation},
		"invalid request key": {domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: domain.DepositTopUp, Amount: 100, RequestKey: "bad key"}, domain.ErrValidation},
	} {
		if _, err := s.AddDepositEvent(ctx, tc.in); !errors.Is(err, tc.want) {
			t.Fatalf("%s: err = %v; want %v", name, err, tc.want)
		}
	}
	if len(repo.deposits[0].Events) != 0 {
		t.Fatalf("rejected operations were saved: %+v", repo.deposits[0].Events)
	}
}

func TestDepositOperationOnOpeningCalendarDayAllowsLocalTimezone(t *testing.T) {
	s, repo, _, now := newTestInvestments()
	zone := time.FixedZone("UTC+4", 4*60*60)
	*now = time.Date(2026, 11, 5, 12, 0, 0, 0, zone)
	s.location = zone
	repo.deposits = []domain.Deposit{{
		ID: 1, UserID: 1, Principal: 1000000, RateBP: 1350,
		OpenedAt: domain.Date{Time: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)},
		Payout:   domain.PayoutMonthly,
	}}

	eventDate := time.Date(2026, 11, 5, 0, 0, 0, 0, zone)
	view, err := s.AddDepositEvent(context.Background(), domain.CreateDepositEvent{
		UserID: 1, DepositID: 1, Kind: domain.DepositTopUp, Amount: 1000000, HappenedAt: eventDate,
	})
	if err != nil || len(view.Events) != 1 || view.Events[0].HappenedAt.Format(domain.DateLayout) != "2026-11-05" {
		t.Fatalf("view=%+v err=%v; same opening date should be allowed", view, err)
	}

	beforeOpening := time.Date(2026, 11, 4, 23, 0, 0, 0, zone)
	if _, err := s.AddDepositEvent(context.Background(), domain.CreateDepositEvent{
		UserID: 1, DepositID: 1, Kind: domain.DepositTopUp, Amount: 1000000, HappenedAt: beforeOpening,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("operation before opening date err=%v; want validation error", err)
	}
}

func TestBackdatedWithdrawalCannotOverdrawLaterBalance(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	repo.deposits = []domain.Deposit{{ID: 1, UserID: 1, Principal: 10000, RateBP: 100, OpenedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly}}
	later := time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)
	if _, err := s.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: domain.DepositWithdrawal, Amount: 7000, HappenedAt: later}); err != nil {
		t.Fatal(err)
	}
	earlier := later.AddDate(0, 0, -2)
	if _, err := s.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: 1, DepositID: 1, Kind: domain.DepositWithdrawal, Amount: 5000, HappenedAt: earlier}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("backdated withdrawal err = %v", err)
	}
	if len(repo.deposits[0].Events) != 1 {
		t.Fatalf("rejected withdrawal was saved: %+v", repo.deposits[0].Events)
	}
}

func TestDeletingDepositTopUpCannotOverdrawLaterWithdrawal(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	userID := int64(1)
	repo.deposits = []domain.Deposit{{ID: 1, UserID: userID, Principal: 10000, RateBP: 100, OpenedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly}}
	topUp, err := s.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: userID, DepositID: 1, Kind: domain.DepositTopUp, Amount: 5000, HappenedAt: time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddDepositEvent(ctx, domain.CreateDepositEvent{UserID: userID, DepositID: 1, Kind: domain.DepositWithdrawal, Amount: 12000, HappenedAt: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteDepositEvent(ctx, topUp.Events[0].ID, &userID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("delete top-up err = %v", err)
	}
	if len(repo.deposits[0].Events) != 2 || repo.deposits[0].StateAt(s.today()).Balance < 0 {
		t.Fatalf("events changed after rejected deletion: %+v", repo.deposits[0].Events)
	}
}

func TestReconcileDepositChangesOnlyItsValue(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	repo.openings = []domain.Opening{{UserID: 1, Cash: 50000000, StartedAt: domain.Date{Time: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)}}}
	repo.deposits = []domain.Deposit{{ID: 1, UserID: 1, Bank: "Т-Банк", Principal: 10000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly, Capitalization: true}}
	user := int64(1)
	before, err := s.NetWorth(ctx, &user, domain.Summary{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 100 000 + 986,30 за сентябрь; банк показывает 101 000.
	result, err := s.ReconcileDeposit(ctx, 1, 1, 10100000)
	if err != nil || result.Before != 10098630 || result.Difference != 1370 {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	after, err := s.NetWorth(ctx, &user, domain.Summary{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after.FreeCash != before.FreeCash || after.DepositsValue != before.DepositsValue+1370 {
		t.Fatalf("before %+v, after %+v; want only the deposit value to change", before, after)
	}
	if state := repo.deposits[0].StateAt(time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)); state.Balance != 10100000 || state.Deposited != 10000000 {
		t.Fatalf("state = %+v", state)
	}
	if same, err := s.ReconcileDeposit(ctx, 1, 1, 10100000); err != nil || same.Difference != 0 || len(repo.deposits[0].Events) != 1 {
		t.Fatalf("repeat = %+v, err = %v; want nothing recorded", same, err)
	}
	if _, err := s.ReconcileDeposit(ctx, 2, 1, 10100000); !errors.Is(err, domain.ErrDepositNotFound) {
		t.Fatalf("foreign deposit err = %v", err)
	}
	if _, err := s.DeleteDepositEvent(ctx, repo.deposits[0].Events[0].ID, &user); err != nil || len(repo.deposits[0].Events) != 0 {
		t.Fatalf("delete err = %v", err)
	}
}

func TestPreStartDepositOperationsOnStartDayAreTracked(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	repo.openings = []domain.Opening{{UserID: 1, Cash: 50000000, StartedAt: domain.Date{Time: start}}}
	repo.deposits = []domain.Deposit{{ID: 1, UserID: 1, Principal: 10000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly,
		Events: []domain.DepositEvent{
			{ID: 1, Kind: domain.DepositTopUp, Amount: 2000000, HappenedAt: domain.Date{Time: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)}},
			{ID: 2, Kind: domain.DepositTopUp, Amount: 3000000, HappenedAt: domain.Date{Time: start}},
		}}}
	user := int64(1)
	worth, err := s.NetWorth(ctx, &user, domain.Summary{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Пополнение до начала учёта уже было в стоимости вклада, а пополнение и выплата 1 октября — после старта.
	deposit := repo.deposits[0]
	payout := deposit.StateAt(start).PaidInterest - deposit.StateAt(start.AddDate(0, 0, -1)).PaidInterest
	if payout == 0 || worth.InvestedInDeposits != 3000000 || worth.DepositPaidOut != payout {
		t.Fatalf("worth = %+v; want the start-day top-up and the %v payout", worth, payout)
	}
}
