package invest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestAccountsAddUpToFreeCash(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	repo.openings = []domain.Opening{{UserID: 1, Cash: 20000000, StartedAt: domain.Date{Time: start}}}
	value := domain.Money(4290000)
	extras := domain.AccountList{Items: []domain.AccountBalance{
		// 1 300 ₾ записаны как 39 000 ₽, сегодня стоят 42 900 ₽; 1 000 ₾ из них — новые деньги.
		{Account: domain.Account{ID: 5, UserID: 1, Name: "TBC", Currency: "GEL", OpeningBalance: 100000, OpeningRUB: 3000000, OpeningUntracked: true}, Balance: 130000, BookedRUB: 3900000, ValueRUB: &value},
	}}
	// Доходы 1 500 ₽ на основном и 15 000 ₽ на TBC, расходы 6 000 ₽ на TBC.
	summary := domain.Summary{IncomeAmount: 1650000, ExpenseAmount: 600000}
	user := int64(1)
	worth, err := s.NetWorth(context.Background(), &user, summary, extras.Items)
	if err != nil {
		t.Fatal(err)
	}
	if worth.OpeningCash != 23000000 || worth.Revaluation != 390000 || worth.FreeCash != 24440000 {
		t.Fatalf("worth = %+v; want opening 230 000 ₽, revaluation 3 900 ₽, free cash 244 400 ₽", worth)
	}
	list, err := s.Accounts(context.Background(), user, summary, extras)
	if err != nil {
		t.Fatal(err)
	}
	main := list.Items[0]
	if !main.Main() || main.Name != domain.MainAccountName || main.Balance != 20150000 || main.OpeningBalance != 20000000 {
		t.Fatalf("main = %+v; want 200 000 ₽ opening + 1 500 ₽ income", main)
	}
	if list.TotalRUB != worth.FreeCash || *main.ValueRUB+*list.Items[1].ValueRUB != worth.FreeCash {
		t.Fatalf("total = %v, free cash = %v; accounts must add up to free cash", list.TotalRUB, worth.FreeCash)
	}
}

func TestAccountOpeningMovedFromMainKeepsCapital(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	repo.openings = []domain.Opening{{UserID: 1, Cash: 20000000, StartedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}}}
	value := domain.Money(3000000)
	extras := domain.AccountList{Items: []domain.AccountBalance{
		{Account: domain.Account{ID: 5, UserID: 1, Name: "TBC", Currency: "GEL", OpeningBalance: 100000, OpeningRUB: 3000000}, Balance: 100000, BookedRUB: 3000000, ValueRUB: &value},
	}}
	user := int64(1)
	worth, err := s.NetWorth(context.Background(), &user, domain.Summary{}, extras.Items)
	if err != nil || worth.FreeCash != 20000000 {
		t.Fatalf("worth = %+v, err = %v; capital must not change when money is moved from the main account", worth, err)
	}
	list, err := s.Accounts(context.Background(), user, domain.Summary{}, extras)
	if err != nil || list.Items[0].Balance != 17000000 {
		t.Fatalf("list = %+v, err = %v; want 170 000 ₽ left on the main account", list, err)
	}
}

type usdRates struct{}

func (usdRates) Rate(context.Context, string, time.Time) (domain.Price, error) {
	return 9_000_000_000, nil
}

type fakeDebts struct{ balance domain.DebtBalance }

func (f fakeDebts) Balance(context.Context, int64, time.Time) (domain.DebtBalance, error) {
	return f.balance, nil
}

func TestPurchaseDepositAndDebtMoveMoneyOnTheirAccount(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	s.WithRates(usdRates{})
	ctx := context.Background()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	repo.openings = []domain.Opening{{UserID: 1, Cash: 20000000, StartedAt: domain.Date{Time: start}}}
	usd := int64(7)
	// 500 $ на эфир и 300 $ на вклад ушли с долларового счёта, 100 $ в долг пришли на него.
	repo.holdings = []domain.Holding{{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 25000000, Cost: 50000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)}, AccountID: &usd}}
	term := 12
	repo.deposits = []domain.Deposit{{ID: 1, UserID: 1, Principal: 30000, Currency: "USD", RateBP: 1000, OpenedAt: domain.Date{Time: time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)}, TermMonths: &term, Payout: domain.PayoutAtEnd, AccountID: &usd}}
	s.WithDebts(fakeDebts{balance: domain.DebtBalance{IOwe: 900000, CashShift: 900000, Flows: []domain.DebtFlow{{AccountID: &usd, Amount: 10000, Currency: "USD", RUB: 900000}}}})
	value := domain.Money(9000000)
	extras := domain.AccountList{Items: []domain.AccountBalance{
		{Account: domain.Account{ID: usd, UserID: 1, Name: "Доллары", Currency: "USD", OpeningBalance: 100000, OpeningRUB: 9000000}, Balance: 100000, BookedRUB: 9000000, ValueRUB: &value},
	}}
	user := int64(1)
	worth, err := s.NetWorth(ctx, &user, domain.Summary{}, extras.Items)
	if err != nil {
		t.Fatal(err)
	}
	// 200 000 − 45 000 эфир − 27 000 вклад + 9 000 долг.
	if worth.InvestedInAssets != 4500000 || worth.InvestedInDeposits != 2700000 || worth.FreeCash != 13700000 || worth.Revaluation != 0 {
		t.Fatalf("worth = %+v", worth)
	}
	list, err := s.Accounts(ctx, user, domain.Summary{}, extras)
	if err != nil {
		t.Fatal(err)
	}
	main, dollars := list.Items[0], list.Items[1]
	// 1 000 − 500 − 300 + 100 = 300 $; основной не тронут: 200 000 − 90 000, перенесённые на долларовый счёт.
	if dollars.Balance != 30000 || dollars.BookedRUB != 2700000 || *dollars.ValueRUB != 2700000 || main.Balance != 11000000 {
		t.Fatalf("main = %+v, dollars = %+v", main, dollars)
	}
	if list.TotalRUB != worth.FreeCash || main.Balance+*dollars.ValueRUB != worth.FreeCash {
		t.Fatalf("accounts add up to %v, free cash %v", main.Balance+*dollars.ValueRUB, worth.FreeCash)
	}
	// Экран «Капитал» считает то же самое за один проход.
	capitalWorth, capitalList, err := s.Capital(ctx, user, domain.Summary{}, extras)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(capitalWorth, worth) || !reflect.DeepEqual(capitalList, list) {
		t.Fatalf("Capital = %+v, %+v; want %+v, %+v", capitalWorth, capitalList, worth, list)
	}
}

type pickFirst struct{ account int64 }

func (p pickFirst) PickAccount(_ context.Context, _ int64, requested *int64, currency string) (*int64, error) {
	if requested != nil {
		if *requested == 0 {
			return nil, nil
		}
		return requested, nil
	}
	if currency == "USD" {
		return &p.account, nil
	}
	return nil, nil
}

func TestNewPurchaseAndDepositPickAccountByCurrency(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	s.WithAccounts(pickFirst{account: 7}).WithRates(usdRates{})
	ctx := context.Background()
	repo.openings = []domain.Opening{{UserID: 1, StartedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}}}
	h, err := s.CreateHolding(ctx, domain.CreateHolding{UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Cost: 58000, CostCurrency: domain.USD})
	if err != nil || h.AccountID == nil || *h.AccountID != 7 {
		t.Fatalf("holding = %+v, err = %v; want the dollar account", h, err)
	}
	old, err := s.CreateHolding(ctx, domain.CreateHolding{UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 1000000, Cost: 100, CostCurrency: domain.USD, BoughtAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), AllowDuplicate: true})
	if err != nil || old.AccountID != nil {
		t.Fatalf("holding = %+v, err = %v; purchases before the start must not touch accounts", old, err)
	}
	rub, err := s.CreateHolding(ctx, domain.CreateHolding{UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Cost: 30000, CostCurrency: domain.RUB})
	if err != nil || rub.AccountID != nil {
		t.Fatalf("holding = %+v, err = %v; want the main account", rub, err)
	}
	deposit, err := s.CreateDeposit(ctx, domain.CreateDeposit{UserID: 1, Principal: 100000, Currency: "USD", RateBP: 500})
	if err != nil || deposit.AccountID == nil || *deposit.AccountID != 7 {
		t.Fatalf("deposit = %+v, err = %v; want the dollar account", deposit, err)
	}
}

func TestSetQuantityKeepsWhatWasPaid(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	day := func(d int) domain.Date { return domain.Date{Time: time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC)} }
	repo.holdings = []domain.Holding{
		{ID: 2, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 10000000, Cost: 30000, CostCurrency: domain.USD, BoughtAt: day(12)},
		{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 20000000, Cost: 40000, CostCurrency: domain.USD, BoughtAt: day(5)},
		{ID: 3, UserID: 2, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 50000000, Cost: 90000, CostCurrency: domain.USD, BoughtAt: day(5)},
	}
	// Было 0,3 ETH в двух покупках, на бирже 0,27: делится как 0,18 и 0,09, заплаченное не меняется.
	result, err := s.SetQuantity(ctx, 1, "", " eth ", 27000000, 0, "")
	if err != nil || result.Before != 30000000 || result.After != 27000000 || result.Lots != 2 {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if repo.holdings[1].Quantity != 18000000 || repo.holdings[0].Quantity != 9000000 || repo.holdings[0].Cost != 30000 || repo.holdings[1].Cost != 40000 {
		t.Fatalf("lots = %+v", repo.holdings[:2])
	}
	if repo.holdings[2].Quantity != 50000000 {
		t.Fatalf("another user's lot changed: %+v", repo.holdings[2])
	}
	// Эфир по 2 000 $: «эфира у меня на 500 $» — это 0,25 ETH.
	byValue, err := s.SetQuantity(ctx, 1, domain.CryptoAsset, "ETH", 0, 50000, domain.USD)
	if err != nil || byValue.After != 25000000 || repo.holdings[1].Quantity+repo.holdings[0].Quantity != 25000000 {
		t.Fatalf("result = %+v, err = %v, lots = %+v", byValue, err, repo.holdings[:2])
	}
	if _, err := s.SetQuantity(ctx, 1, "", "BTC", 100, 0, ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err = %v; an asset without purchases must be added as a purchase", err)
	}
}

func reconcileMain(t *testing.T, s *Service, balance, actual domain.Money, fix bool) (domain.Reconciliation, int, error) {
	t.Helper()
	main := domain.AccountBalance{Account: domain.Account{UserID: 1, Name: domain.MainAccountName, Currency: "RUB"}, Balance: balance}
	fallbacks := 0
	result, err := s.Reconcile(context.Background(), domain.ReconcileAccount{UserID: 1, Account: main, Actual: actual, FixOpening: fix},
		func(context.Context, domain.ReconcileAccount) (domain.Reconciliation, error) {
			fallbacks++
			return domain.Reconciliation{Difference: actual - balance}, nil
		})
	return result, fallbacks, err
}

func TestReconcileMainAccountBeforeOpeningIsSetBecomesOpening(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	started := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	repo.openings = []domain.Opening{{UserID: 1, StartedAt: domain.Date{Time: started}}}
	result, fallbacks, err := reconcileMain(t, s, 0, 8000000, false)
	if err != nil || fallbacks != 0 || !result.OpeningFixed || result.Difference != 8000000 || result.After != 8000000 {
		t.Fatalf("result = %+v, fallbacks = %d, err = %v; want 80 000 recorded as the opening cash", result, fallbacks, err)
	}
	if o := repo.openings[0]; o.Cash != 8000000 || !o.Set || !o.StartedAt.Equal(started) {
		t.Fatalf("opening = %+v; want 80 000 from the original start date", o)
	}
	// Следующая сверка идёт уже корректировкой: указанные стартовые накопления молча не перезаписываются.
	if _, fallbacks, err := reconcileMain(t, s, 7000000, 9000000, false); err != nil || fallbacks != 1 || repo.openings[0].Cash != 8000000 {
		t.Fatalf("fallbacks = %d, err = %v, opening = %+v", fallbacks, err, repo.openings[0])
	}
}

func TestReconcileMainAccountAfterOpeningIsSetRecordsCorrection(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	repo.openings = []domain.Opening{{UserID: 1, Cash: 25000000, Set: true, StartedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}}}
	result, fallbacks, err := reconcileMain(t, s, 20000000, 19000000, false)
	if err != nil || fallbacks != 1 || result.OpeningFixed || repo.openings[0].Cash != 25000000 {
		t.Fatalf("result = %+v, fallbacks = %d, err = %v, opening = %+v", result, fallbacks, err, repo.openings[0])
	}
}

func TestReconcileMainAccountFixOpeningMovesOpeningCash(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	repo.openings = []domain.Opening{{UserID: 1, Cash: 25000000, Set: true, StartedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}}}
	result, fallbacks, err := reconcileMain(t, s, 20000000, 23000000, true)
	if err != nil || fallbacks != 0 || !result.OpeningFixed || repo.openings[0].Cash != 28000000 {
		t.Fatalf("result = %+v, fallbacks = %d, err = %v, opening = %+v; want 250 000 → 280 000", result, fallbacks, err, repo.openings[0])
	}
	if _, fallbacks, err := reconcileMain(t, s, 20000000, -30000000, true); !errors.Is(err, domain.ErrValidation) || fallbacks != 0 || repo.openings[0].Cash != 28000000 {
		t.Fatalf("fallbacks = %d, err = %v, opening = %+v; a negative opening must be refused untouched", fallbacks, err, repo.openings[0])
	}
}

func TestReconcileMainAccountFallsBackWhenOpeningWouldBeNegative(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	repo.openings = []domain.Opening{{UserID: 1, StartedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}}}
	// Доходов записано на 100 000, а на карте 80 000: стартовых денег не было, разница — неучтённая трата.
	result, fallbacks, err := reconcileMain(t, s, 10000000, 8000000, false)
	if err != nil || fallbacks != 1 || result.OpeningFixed || repo.openings[0].Set {
		t.Fatalf("result = %+v, fallbacks = %d, err = %v, opening = %+v", result, fallbacks, err, repo.openings[0])
	}
}

func TestReconcileOtherAccountsAndEqualBalancesStayWithReconcile(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	repo.openings = []domain.Opening{{UserID: 1, StartedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}}}
	fallbacks := 0
	gel := domain.AccountBalance{Account: domain.Account{ID: 7, UserID: 1, Name: "TBC", Currency: "GEL"}, Balance: 10000}
	if _, err := s.Reconcile(context.Background(), domain.ReconcileAccount{UserID: 1, Account: gel, Actual: 20000},
		func(context.Context, domain.ReconcileAccount) (domain.Reconciliation, error) {
			fallbacks++
			return domain.Reconciliation{}, nil
		}); err != nil || fallbacks != 1 || repo.openings[0].Set {
		t.Fatalf("fallbacks = %d, err = %v, opening = %+v", fallbacks, err, repo.openings[0])
	}
	if _, fallbacks, err := reconcileMain(t, s, 100, 100, false); err != nil || fallbacks != 1 || repo.openings[0].Set {
		t.Fatalf("fallbacks = %d, err = %v", fallbacks, err)
	}
}

type driftedUSDRates struct{}

func (driftedUSDRates) Rate(context.Context, string, time.Time) (domain.Price, error) {
	return 9_200_000_000, nil
}

func TestUSDPurchaseMovesOneToOneOnUSDTAccount(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	s.WithRates(driftedUSDRates{})
	ctx := context.Background()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	repo.openings = []domain.Opening{{UserID: 1, Cash: 20000000, StartedAt: domain.Date{Time: start}}}
	usdt := int64(9)
	repo.holdings = []domain.Holding{{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 1500000, Cost: 3000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)}, AccountID: &usdt}}
	value := domain.Money(920000)
	extras := domain.AccountList{Items: []domain.AccountBalance{
		{Account: domain.Account{ID: usdt, UserID: 1, Name: "Walt", Currency: "USDT", OpeningBalance: 10000, OpeningRUB: 920000}, Balance: 10000, BookedRUB: 920000, ValueRUB: &value},
	}}
	list, err := s.Accounts(ctx, 1, domain.Summary{}, extras)
	if err != nil {
		t.Fatal(err)
	}
	if list.Items[1].Balance != 7000 {
		t.Fatalf("USDT balance = %v; want 70,00 USDT (100 - 30 1:1)", list.Items[1].Balance)
	}
}
