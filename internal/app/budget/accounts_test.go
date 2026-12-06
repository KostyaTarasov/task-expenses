package budget

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// fakeAccounts хранит счета и переводы, а суммы операций по счетам берёт из memory-репозитория.
type fakeAccounts struct {
	ops       *memory.Repository
	accounts  []domain.Account
	transfers []domain.NewTransfer
}

func (f *fakeAccounts) CreateAccount(_ context.Context, in domain.CreateAccount) (domain.Account, error) {
	a := domain.Account{ID: int64(len(f.accounts) + 1), UserID: in.UserID, Name: in.Name, Currency: in.Currency, OpeningBalance: in.OpeningBalance, OpeningRUB: in.OpeningRUB, OpeningUntracked: in.OpeningUntracked, OpenedAt: domain.Date{Time: in.OpenedAt}}
	f.accounts = append(f.accounts, a)
	return a, nil
}
func (f *fakeAccounts) GetAccount(_ context.Context, id int64, userID *int64) (domain.Account, error) {
	for _, a := range f.accounts {
		if a.ID == id && (userID == nil || a.UserID == *userID) {
			return a, nil
		}
	}
	return domain.Account{}, domain.ErrAccountNotFound
}
func (f *fakeAccounts) ListAccounts(ctx context.Context, userID *int64) ([]domain.AccountTotals, error) {
	expenses, _ := f.ops.ListExpenses(ctx, domain.ExpenseFilter{UserID: userID})
	incomes, _ := f.ops.ListIncomes(ctx, domain.IncomeFilter{UserID: userID})
	out := []domain.AccountTotals{}
	for _, a := range f.accounts {
		if userID != nil && a.UserID != *userID {
			continue
		}
		t := domain.AccountTotals{Account: a}
		for _, e := range expenses.Items {
			if e.AccountID != nil && *e.AccountID == a.ID {
				t.Expenses += *e.AccountAmount
				t.ExpensesRUB += e.Amount
			}
		}
		for _, i := range incomes.Items {
			if i.AccountID != nil && *i.AccountID == a.ID {
				t.Incomes += *i.AccountAmount
				t.IncomesRUB += i.Amount
			}
		}
		for _, tr := range f.transfers {
			if tr.ToAccountID == a.ID {
				t.TransfersIn += tr.Received
				t.TransfersInRUB += tr.ToRUB
			}
			if tr.FromAccountID == a.ID {
				t.TransfersOut += tr.Amount + tr.Fee
				t.TransfersOutRUB += tr.FromRUB
			}
		}
		out = append(out, t)
	}
	return out, nil
}
func (f *fakeAccounts) UpdateAccount(_ context.Context, id int64, userID *int64, in domain.UpdateAccount) (domain.Account, error) {
	for i, a := range f.accounts {
		if a.ID != id || userID != nil && a.UserID != *userID {
			continue
		}
		if in.OpeningBalance != nil {
			f.accounts[i].OpeningBalance = *in.OpeningBalance
		}
		if in.OpeningRUB != nil {
			f.accounts[i].OpeningRUB = *in.OpeningRUB
		}
		return f.accounts[i], nil
	}
	return domain.Account{}, domain.ErrAccountNotFound
}
func (f *fakeAccounts) DeleteAccount(context.Context, int64, *int64) (domain.Account, error) {
	return domain.Account{}, domain.ErrAccountNotFound
}
func (f *fakeAccounts) CreateTransfer(ctx context.Context, in domain.NewTransfer) (domain.TransferResult, error) {
	f.transfers = append(f.transfers, in)
	result := domain.TransferResult{Transfer: domain.Transfer{Amount: in.Amount, Fee: in.Fee, Received: in.Received, FromRUB: in.FromRUB, ToRUB: in.ToRUB, Loss: in.FromRUB - in.ToRUB}}
	if in.Expense != nil {
		e, err := f.ops.CreateExpense(ctx, *in.Expense)
		if err != nil {
			return result, err
		}
		result.Expense = &e
	}
	if in.Income != nil {
		i, err := f.ops.CreateIncome(ctx, *in.Income)
		if err != nil {
			return result, err
		}
		result.Income = &i
	}
	return result, nil
}
func (f *fakeAccounts) ListTransfers(context.Context, domain.TransferFilter) (domain.TransferList, error) {
	return domain.TransferList{}, nil
}
func (f *fakeAccounts) DeleteTransfer(context.Context, int64, *int64) (domain.Transfer, error) {
	return domain.Transfer{}, domain.ErrTransferNotFound
}

// fakeRates: на дату операций лари по 30 ₽, доллар по 90 ₽; сегодня лари по 33 ₽.
type fakeRates struct{ today time.Time }

func (f fakeRates) Rate(_ context.Context, currency string, date time.Time) (domain.Price, error) {
	switch currency {
	case "GEL":
		if date.Equal(f.today) {
			return 3_300_000_000, nil
		}
		return 3_000_000_000, nil
	case "USD":
		return 9_000_000_000, nil
	}
	return 0, errors.New("нет курса")
}

var opDate = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

func newAccountsService(t *testing.T) (*Service, *fakeAccounts) {
	t.Helper()
	ops := memory.New()
	accounts := &fakeAccounts{ops: ops}
	today := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	s := New(ops, time.UTC).WithRates(fakeRates{today: today}).WithAccounts(accounts)
	s.now = func() time.Time { return today.Add(12 * time.Hour) }
	return s, accounts
}

func addAccount(t *testing.T, s *Service, name, currency string, balance domain.Money) domain.Account {
	t.Helper()
	a, err := s.CreateAccount(context.Background(), domain.CreateAccount{UserID: 1, Name: name, Currency: currency, OpeningBalance: balance, OpenedAt: opDate})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestCreateAccountValidates(t *testing.T) {
	s, _ := newAccountsService(t)
	a := addAccount(t, s, "  TBC   лари ", "gel", 320000)
	if a.Name != "TBC лари" || a.Currency != "GEL" || a.OpeningRUB != 9600000 {
		t.Fatalf("account = %+v; want trimmed name, GEL and 3200 ₾ × 30 = 96 000 ₽", a)
	}
	for _, in := range []domain.CreateAccount{
		{UserID: 1, Name: "основной", Currency: "RUB"},
		{UserID: 1, Name: "Основная карта", Currency: "RUB"},
		{UserID: 1, Name: "Карта", Currency: "XYZ"},
		{UserID: 1, Name: "", Currency: "USD"},
		{UserID: 1, Name: "Карта", Currency: "USD", OpenedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)},
	} {
		if _, err := s.CreateAccount(context.Background(), in); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("CreateAccount(%+v) err = %v; want validation error", in, err)
		}
	}
}

func TestTransferRecordsLossAgainstCentralBankRate(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		in   domain.CreateTransfer
	}{
		{"курс в рублях за лари", domain.CreateTransfer{Amount: 10000000, Rate: 3125000000, Fee: 50000}},
		{"курс в лари за рубль", domain.CreateTransfer{Amount: 10000000, Rate: 3200000, Fee: 50000}},
		{"сколько пришло", domain.CreateTransfer{Amount: 10000000, Received: 320000, Fee: 50000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newAccountsService(t)
			gel := addAccount(t, s, "TBC", "GEL", 0)
			tc.in.UserID, tc.in.ToAccountID, tc.in.MadeAt = 1, gel.ID, opDate
			result, err := s.CreateTransfer(ctx, tc.in)
			if err != nil {
				t.Fatal(err)
			}
			// 100 000 ₽ + 500 ₽ комиссии → 3 200 ₾ по 30 ₽ = 96 000 ₽: потеря 4 500 ₽.
			if result.Transfer.Received != 320000 || result.Transfer.FromRUB != 10050000 || result.Transfer.ToRUB != 9600000 {
				t.Fatalf("transfer = %+v", result.Transfer)
			}
			if result.Expense == nil || result.Expense.Amount != 450000 || result.Expense.Category != domain.TransferFees || result.Income != nil {
				t.Fatalf("result = %+v; want 4 500 ₽ expense «комиссии переводов»", result)
			}
			if result.Expense.AccountID != nil || !strings.Contains(result.Expense.Comment, "Основной → TBC") {
				t.Fatalf("loss expense = %+v; want no account and a note", result.Expense)
			}
			balances, err := s.AccountBalances(ctx, nil)
			if err != nil || len(balances.Items) != 1 || balances.Items[0].Balance != 320000 || balances.Items[0].BookedRUB != 9600000 {
				t.Fatalf("balances = %+v, err = %v; want 3 200 ₾ booked as 96 000 ₽", balances, err)
			}
		})
	}
}

func TestUSDTAccountKeepsCurrencyAndUsesDollarValuation(t *testing.T) {
	ctx := context.Background()
	s, _ := newAccountsService(t)
	gel := addAccount(t, s, "TBC", "GEL", 50000)
	wallet := addAccount(t, s, "Walt", "usdt", 0)
	result, err := s.CreateTransfer(ctx, domain.CreateTransfer{UserID: 1, FromAccountID: gel.ID, ToAccountID: wallet.ID, Amount: 50000, Received: 19011, MadeAt: opDate})
	if err != nil || wallet.Currency != "USDT" || result.Transfer.Received != 19011 || result.Transfer.ToRUB != 1710990 || result.Transfer.Loss != -210990 {
		t.Fatalf("wallet = %+v, transfer = %+v, err = %v", wallet, result, err)
	}
}

func TestResolveTransferAccountDoesNotGuess(t *testing.T) {
	ctx := context.Background()
	s, store := newAccountsService(t)
	usd := addAccount(t, s, "Walt", "USD", 0)
	usdt := addAccount(t, s, "Токены", "USDT", 0)
	archived := addAccount(t, s, "Архив", "GEL", 0)
	store.accounts[archived.ID-1].Archived = true
	for _, tc := range []struct {
		user       int64
		name, code string
		id         int64
		wantErr    error
	}{
		{1, "walt", "USDT", usd.ID, nil},
		{1, "", "USDT", usdt.ID, nil},
		{1, "Walt", "GEL", 0, domain.ErrValidation},
		{1, "Архив", "GEL", 0, domain.ErrValidation},
		{2, "Walt", "USDT", 0, domain.ErrAccountNotFound},
	} {
		account, err := s.ResolveTransferAccount(ctx, tc.user, tc.name, tc.code)
		if !errors.Is(err, tc.wantErr) || account.ID != tc.id {
			t.Errorf("ResolveTransferAccount(%d, %q, %q) = %+v, %v", tc.user, tc.name, tc.code, account, err)
		}
	}
}

func TestTransferBetterThanCentralBankIsIncome(t *testing.T) {
	s, _ := newAccountsService(t)
	gel := addAccount(t, s, "TBC", "GEL", 0)
	result, err := s.CreateTransfer(context.Background(), domain.CreateTransfer{UserID: 1, ToAccountID: gel.ID, Amount: 10000000, Received: 340000, MadeAt: opDate})
	if err != nil {
		t.Fatal(err)
	}
	if result.Expense != nil || result.Income == nil || result.Income.Amount != 200000 || result.Income.Category != domain.OtherIncome {
		t.Fatalf("result = %+v; want 2 000 ₽ income for the better rate", result)
	}
}

func TestTransferNeedsReceivedOrRateForDifferentCurrencies(t *testing.T) {
	s, _ := newAccountsService(t)
	gel := addAccount(t, s, "TBC", "GEL", 0)
	cash := addAccount(t, s, "Наличные", "RUB", 0)
	ctx := context.Background()
	if _, err := s.CreateTransfer(ctx, domain.CreateTransfer{UserID: 1, ToAccountID: gel.ID, Amount: 10000000}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err = %v; want validation error without received and rate", err)
	}
	if _, err := s.CreateTransfer(ctx, domain.CreateTransfer{UserID: 1, Amount: 100}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err = %v; want validation error for the same account", err)
	}
	result, err := s.CreateTransfer(ctx, domain.CreateTransfer{UserID: 1, ToAccountID: cash.ID, Amount: 500000, Fee: 1000})
	if err != nil || result.Transfer.Received != 500000 || result.Expense == nil || result.Expense.Amount != 1000 {
		t.Fatalf("result = %+v, err = %v; want 5 000 ₽ moved and 10 ₽ fee as expense", result, err)
	}
	other := int64(2)
	foreign, err := s.CreateAccount(ctx, domain.CreateAccount{UserID: other, Name: "Чужой", Currency: "RUB"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTransfer(ctx, domain.CreateTransfer{UserID: 1, ToAccountID: foreign.ID, Amount: 100}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err = %v; want another user's account to be rejected", err)
	}
}

func TestExpenseGoesToTheOnlyAccountInItsCurrency(t *testing.T) {
	s, _ := newAccountsService(t)
	ctx := context.Background()
	gel := addAccount(t, s, "TBC", "GEL", 0)
	e, err := s.Create(ctx, domain.CreateExpense{UserID: 1, Amount: 2000, Currency: "GEL", Category: domain.Food, SpentAt: opDate})
	if err != nil {
		t.Fatal(err)
	}
	if e.AccountID == nil || *e.AccountID != gel.ID || *e.AccountAmount != 2000 || e.Amount != 60000 {
		t.Fatalf("expense = %+v; want 20 ₾ on TBC worth 600 ₽", e)
	}
	rub, err := s.Create(ctx, domain.CreateExpense{UserID: 1, Amount: 30000, Category: domain.Food, SpentAt: opDate})
	if err != nil || rub.AccountID != nil {
		t.Fatalf("expense = %+v, err = %v; want rubles on the main account", rub, err)
	}
	main := int64(0)
	explicit, err := s.Create(ctx, domain.CreateExpense{UserID: 1, Amount: 1000, Currency: "GEL", Category: domain.Food, SpentAt: opDate, AccountID: &main, AllowDuplicate: true})
	if err != nil || explicit.AccountID != nil {
		t.Fatalf("expense = %+v, err = %v; want the explicit main account", explicit, err)
	}
	addAccount(t, s, "Liberty", "GEL", 0)
	ambiguous, err := s.Create(ctx, domain.CreateExpense{UserID: 1, Amount: 1500, Currency: "GEL", Category: domain.Food, SpentAt: opDate})
	if err != nil || ambiguous.AccountID != nil {
		t.Fatalf("expense = %+v, err = %v; want main account when two GEL accounts exist", ambiguous, err)
	}
}

func TestRubleExpenseOnForeignAccountIsConverted(t *testing.T) {
	s, _ := newAccountsService(t)
	ctx := context.Background()
	gel := addAccount(t, s, "TBC", "GEL", 0)
	e, err := s.Create(ctx, domain.CreateExpense{UserID: 1, Amount: 60000, Category: domain.Food, SpentAt: opDate, AccountID: &gel.ID})
	if err != nil || *e.AccountAmount != 2000 {
		t.Fatalf("expense = %+v, err = %v; want 600 ₽ = 20 ₾", e, err)
	}
	amount := domain.Money(3000)
	updated, err := s.Update(ctx, e.ID, nil, domain.UpdateExpense{Amount: &amount, Currency: "GEL"})
	if err != nil || updated.Amount != 90000 || *updated.AccountAmount != 3000 || *updated.AccountID != gel.ID {
		t.Fatalf("updated = %+v, err = %v; want 30 ₾ = 900 ₽ on TBC", updated, err)
	}
	amount = 2500
	if updated, err = s.Update(ctx, e.ID, nil, domain.UpdateExpense{Amount: &amount}); err != nil || updated.Amount != 75000 || *updated.AccountAmount != 2500 {
		t.Fatalf("updated = %+v, err = %v; amount without currency must be in the account currency", updated, err)
	}
	main := int64(0)
	moved, err := s.Update(ctx, e.ID, nil, domain.UpdateExpense{AccountID: &main})
	if err != nil || moved.AccountID != nil || moved.AccountAmount != nil {
		t.Fatalf("moved = %+v, err = %v; want the expense back on the main account", moved, err)
	}
	back, err := s.Update(ctx, e.ID, nil, domain.UpdateExpense{AccountID: &gel.ID})
	if err != nil || *back.AccountAmount != 2500 {
		t.Fatalf("back = %+v, err = %v; want 25 ₾ taken from the rate note", back, err)
	}
}

func TestTransferLossCannotBeEditedDirectly(t *testing.T) {
	transfer := int64(7)
	r := &fakeRepo{existing: domain.Expense{ID: 1, UserID: 1, Amount: 100, TransferID: &transfer}}
	s := New(r, time.UTC)
	comment := "x"
	if _, err := s.Update(context.Background(), 1, nil, domain.UpdateExpense{Comment: &comment}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("update err = %v", err)
	}
	if _, err := s.Delete(context.Background(), 1, nil); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("delete err = %v", err)
	}
}

func TestAccountBalancesRevalueAtTodayRate(t *testing.T) {
	s, _ := newAccountsService(t)
	ctx := context.Background()
	gel := addAccount(t, s, "TBC", "GEL", 100000)
	if _, err := s.CreateIncome(ctx, domain.CreateIncome{UserID: 1, Amount: 50000, Currency: "GEL", Category: domain.Salary, ReceivedAt: opDate}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, domain.CreateExpense{UserID: 1, Amount: 20000, Currency: "GEL", Category: domain.Food, SpentAt: opDate}); err != nil {
		t.Fatal(err)
	}
	list, err := s.AccountBalances(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 1 000 + 500 − 200 = 1 300 ₾: по 30 ₽ это 39 000 ₽, по сегодняшним 33 ₽ — 42 900 ₽.
	got := list.Items[0]
	if got.ID != gel.ID || got.Balance != 130000 || got.BookedRUB != 3900000 || got.ValueRUB == nil || *got.ValueRUB != 4290000 || list.TotalRUB != 4290000 {
		t.Fatalf("balance = %+v, total = %v", got, list.TotalRUB)
	}
}

func TestFindAccountByNameOrCurrency(t *testing.T) {
	s, _ := newAccountsService(t)
	ctx := context.Background()
	tbc := addAccount(t, s, "TBC лари", "GEL", 0)
	usd := addAccount(t, s, "Доллары", "USD", 0)
	for query, want := range map[string]int64{"": 0, "основная карта": 0, "tbc": tbc.ID, "доллар": usd.ID, "usd": usd.ID} {
		got, err := s.FindAccount(ctx, 1, query)
		if err != nil || got.ID != want {
			t.Fatalf("FindAccount(%q) = %+v, err = %v; want id %d", query, got, err, want)
		}
	}
	if _, err := s.FindAccount(ctx, 1, "сбер"); !errors.Is(err, domain.ErrValidation) || !strings.Contains(err.Error(), "TBC лари (GEL)") {
		t.Fatalf("err = %v; want a list of accounts", err)
	}
}

func TestReconcileRecordsDifferenceOnTheAccount(t *testing.T) {
	s, accounts := newAccountsService(t)
	ctx := context.Background()
	bog := addAccount(t, s, "BOG", "GEL", 100000)
	current := domain.AccountBalance{Account: bog, Balance: 66810}

	spent, err := s.Reconcile(ctx, domain.ReconcileAccount{UserID: 1, Account: current, Actual: 64805})
	if err != nil {
		t.Fatal(err)
	}
	// 668,10 → 648,05 ₾: 20,05 ₾ ушли незаписанными, по сегодняшним 33 ₽ это 661,65 ₽.
	e := spent.Expense
	if spent.Difference != -2005 || e == nil || e.Category != domain.BalanceCorrection || *e.AccountID != bog.ID || *e.AccountAmount != 2005 || e.Amount != 66165 || spent.Income != nil {
		t.Fatalf("result = %+v, expense = %+v", spent, e)
	}
	if !strings.Contains(e.Comment, "было 668.10, стало 648.05 GEL") {
		t.Fatalf("comment = %q", e.Comment)
	}

	found, err := s.Reconcile(ctx, domain.ReconcileAccount{UserID: 1, Account: current, Actual: 70000})
	if err != nil || found.Income == nil || found.Income.Category != domain.IncomeCorrection || *found.Income.AccountAmount != 3190 {
		t.Fatalf("result = %+v, err = %v; want 31,90 ₾ income", found, err)
	}
	same, err := s.Reconcile(ctx, domain.ReconcileAccount{UserID: 1, Account: current, Actual: 66810})
	if err != nil || same.Expense != nil || same.Income != nil || same.Difference != 0 {
		t.Fatalf("result = %+v, err = %v; equal balance must record nothing", same, err)
	}

	fixed, err := s.Reconcile(ctx, domain.ReconcileAccount{UserID: 1, Account: current, Actual: 64805, FixOpening: true})
	if err != nil || !fixed.OpeningFixed || fixed.Expense != nil || accounts.accounts[0].OpeningBalance != 97995 || accounts.accounts[0].OpeningRUB != 2939850 {
		t.Fatalf("result = %+v, account = %+v, err = %v; want the opening 979,95 ₾", fixed, accounts.accounts[0], err)
	}
	if _, err := s.Reconcile(ctx, domain.ReconcileAccount{UserID: 1, Account: current, Actual: -200000, FixOpening: true}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err = %v; opening must not become negative", err)
	}
	main := domain.AccountBalance{Account: domain.MainAccount(1), Balance: 796796}
	if _, err := s.Reconcile(ctx, domain.ReconcileAccount{UserID: 1, Account: main, Actual: 800000, FixOpening: true}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err = %v; the main account opening is the starting savings", err)
	}
	onMain, err := s.Reconcile(ctx, domain.ReconcileAccount{UserID: 1, Account: main, Actual: 790000})
	if err != nil || onMain.Expense == nil || onMain.Expense.AccountID != nil || onMain.Expense.Amount != 6796 {
		t.Fatalf("result = %+v, err = %v; want 67,96 ₽ expense on the main account", onMain, err)
	}
	if _, err := s.Reconcile(ctx, domain.ReconcileAccount{UserID: 2, Account: current, Actual: 1}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err = %v; another user's account must be rejected", err)
	}
}

func TestPickAccountMatchesEquivalentUSDAndUSDT(t *testing.T) {
	ctx := context.Background()
	s, _ := newAccountsService(t)
	usdt := addAccount(t, s, "Walt", "USDT", 10000)
	picked, err := s.PickAccount(ctx, 1, nil, "USD")
	if err != nil || picked == nil || *picked != usdt.ID {
		t.Fatalf("picked = %v, err = %v; want USDT account %d", picked, err, usdt.ID)
	}
	e, err := s.Create(ctx, domain.CreateExpense{UserID: 1, Amount: 3000, Currency: "USD", Category: domain.Food, SpentAt: opDate})
	if err != nil || e.AccountID == nil || *e.AccountID != usdt.ID || e.AccountAmount == nil || *e.AccountAmount != 3000 {
		t.Fatalf("expense = %+v, err = %v; want 30 USDT 1:1 on Walt", e, err)
	}
	usd := addAccount(t, s, "IBKR", "USD", 10000)
	picked, err = s.PickAccount(ctx, 1, nil, "USD")
	if err != nil || picked == nil || *picked != usd.ID {
		t.Fatalf("picked = %v, err = %v; exact USD account %d must win", picked, err, usd.ID)
	}
}

func TestRubleStatementPhotoChoosesAfterRecognition(t *testing.T) {
	ctx := context.Background()
	s, accounts := newAccountsService(t)
	row := domain.StatementDraftRow{Kind: "expense", Amount: 1000, Currency: "RUB", Category: string(domain.Food)}
	if err := s.writeStatementDraftRow(ctx, 1, row, opDate); err != nil {
		t.Fatalf("main on its own must not need a selector: %v", err)
	}
	wallet := addAccount(t, s, "Карта", "RUB", 10000)
	owner := int64(1)
	if got, err := s.CurrencyAccounts(ctx, owner, "RUB"); err != nil || len(got) != 0 {
		t.Fatalf("ordinary account selection changed: %v, %v", got, err)
	}
	if err := s.writeStatementDraftRow(ctx, owner, row, opDate); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("multiple accounts must require selection: %v", err)
	}
	foreign := int64(999)
	row.AccountID = &foreign
	if err := s.writeStatementDraftRow(ctx, owner, row, opDate); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unavailable account must be rejected: %v", err)
	}
	row.AccountID = &wallet.ID
	if err := s.writeStatementDraftRow(ctx, owner, row, opDate); err != nil {
		t.Fatal(err)
	}
	main := int64(0)
	row.AccountID = &main
	if err := s.writeStatementDraftRow(ctx, owner, row, opDate); err != nil {
		t.Fatal(err)
	}
	expenses, err := accounts.ops.ListExpenses(ctx, domain.ExpenseFilter{UserID: &owner})
	if err != nil || len(expenses.Items) != 3 {
		t.Fatalf("expenses = %v, err = %v", expenses, err)
	}
	var named int
	for _, expense := range expenses.Items {
		if expense.AccountID != nil {
			if *expense.AccountID != wallet.ID {
				t.Fatalf("wrong account: %v", expense.AccountID)
			}
			named++
		}
	}
	if named != 1 {
		t.Fatalf("named expenses = %d; want 1", named)
	}
}
