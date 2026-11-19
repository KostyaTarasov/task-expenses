package budget

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type fakeInputCurrencies map[int64]domain.InputCurrency

func (f fakeInputCurrencies) InputCurrency(_ context.Context, userID int64, _ bool) (domain.InputCurrency, error) {
	return f[userID], nil
}

func TestRepeatingForeignExpenseUsesNewDateAndReplacesRateNote(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	today := s.today()
	s.WithRates(fakeRates{today: today})
	in := domain.CreateExpense{UserID: 7, Amount: 1000, Category: domain.Food, Comment: "торт", Currency: "GEL", SpentAt: today.AddDate(0, 0, -1)}
	old, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	in.SpentAt, in.Comment = today, old.Comment
	repeat, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	comment, amount, currency := SplitRateNote(repeat.Comment)
	if comment != "торт" || amount != 1000 || currency != "GEL" || repeat.Amount != 33000 || repeat.AccountID != nil {
		t.Fatalf("repeat = %+v, rate note = %q %s %s", repeat, comment, amount, currency)
	}
}

func (f fakeInputCurrencies) SetInputCurrency(_ context.Context, userID int64, setting domain.InputCurrency) error {
	f[userID] = setting
	return nil
}

func TestInputCurrencySettings(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		invalid     bool
	}{
		{input: " gel ", want: "GEL"},
		{input: "rub", want: "RUB"},
		{input: "", want: ""},
		{input: "€", want: "USD", invalid: true},
		{input: "ZZZ", want: "USD", invalid: true},
	} {
		t.Run(tc.input, func(t *testing.T) {
			ctx := context.Background()
			s := New(nil, time.UTC).WithRates(fakeRates{}).WithInputCurrency(fakeInputCurrencies{7: {Code: "USD"}})
			if _, err := s.SetInputCurrency(ctx, 7, tc.input, false); (err != nil) != tc.invalid || tc.invalid && !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("SetInputCurrency: %v", err)
			}
			for id, want := range map[int64]string{7: tc.want, 8: ""} {
				if got, err := s.InputCurrency(ctx, id); err != nil || got.Code != want {
					t.Fatalf("InputCurrency(%d) = %+v, %v; want %q", id, got, err, want)
				}
			}
		})
	}
}

func TestSetInputCurrencyDoesNotCreateThirdWalletWhenMultipleExist(t *testing.T) {
	ctx := context.Background()
	ops := memory.New()
	accounts := &fakeAccounts{
		ops: ops,
		accounts: []domain.Account{
			{ID: 1, UserID: 7, Name: "TBC", Currency: "GEL"},
			{ID: 2, UserID: 7, Name: "BOG", Currency: "GEL"},
		},
	}
	s := New(ops, time.UTC).WithRates(fakeRates{today: time.Now()}).WithAccounts(accounts).WithInputCurrency(fakeInputCurrencies{})

	got, err := s.SetInputCurrency(ctx, 7, "GEL", false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Code != "GEL" || got.AccountID != nil {
		t.Fatalf("got = %+v; want Code=GEL AccountID=nil", got)
	}
	if len(accounts.accounts) != 2 {
		t.Fatalf("accounts count = %d; want 2", len(accounts.accounts))
	}
}

func TestSetDefaultAccount(t *testing.T) {
	ctx := context.Background()
	ops := memory.New()
	accounts := &fakeAccounts{
		ops: ops,
		accounts: []domain.Account{
			{ID: 1, UserID: 7, Name: "TBC", Currency: "GEL"},
			{ID: 2, UserID: 7, Name: "Тинькофф", Currency: "RUB"},
			{ID: 3, UserID: 7, Name: "Старый", Currency: "GEL", Archived: true},
			{ID: 4, UserID: 7, Name: "Биржа", Currency: "USDT"},
			{ID: 5, UserID: 9, Name: "Чужая", Currency: "GEL"},
		},
	}
	s := New(ops, time.UTC).WithRates(fakeRates{today: time.Now()}).WithAccounts(accounts).WithInputCurrency(fakeInputCurrencies{})

	got, err := s.SetDefaultAccount(ctx, 7, 1)
	if err != nil || got.Code != "GEL" || got.AccountID == nil || *got.AccountID != 1 {
		t.Fatalf("SetDefaultAccount(1) = %+v, %v", got, err)
	}

	got, err = s.SetDefaultAccount(ctx, 7, 2)
	if err != nil || got.Code != "RUB" || got.AccountID == nil || *got.AccountID != 2 {
		t.Fatalf("SetDefaultAccount(2) = %+v, %v", got, err)
	}

	got, err = s.SetInputCurrency(ctx, 7, "RUB", false)
	if err != nil || got.Code != "RUB" || got.AccountID == nil || *got.AccountID != 2 {
		t.Fatalf("SetInputCurrency(RUB) lost default RUB card: %+v, %v", got, err)
	}

	got, err = s.SetDefaultAccount(ctx, 7, 4)
	if err != nil || got.Code != "USD" || got.AccountID == nil || *got.AccountID != 4 {
		t.Fatalf("SetDefaultAccount(4/USDT) = %+v, %v", got, err)
	}

	got, err = s.SetInputCurrency(ctx, 7, "usdt", false)
	if err != nil || got.Code != "USD" || got.AccountID == nil || *got.AccountID != 4 {
		t.Fatalf("SetInputCurrency(usdt) = %+v, %v", got, err)
	}

	got, err = s.SetDefaultAccount(ctx, 7, 0)
	if err != nil || got.Code != "RUB" || got.AccountID != nil {
		t.Fatalf("SetDefaultAccount(0) = %+v, %v", got, err)
	}

	for _, tc := range []struct {
		name      string
		accountID int64
		wantErr   error
	}{
		{name: "negative", accountID: -1, wantErr: domain.ErrValidation},
		{name: "archived", accountID: 3, wantErr: domain.ErrValidation},
		{name: "foreign", accountID: 5, wantErr: domain.ErrAccountNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.SetDefaultAccount(ctx, 7, tc.accountID); !errors.Is(err, tc.wantErr) {
				t.Fatalf("SetDefaultAccount(%d) err = %v; want %v", tc.accountID, err, tc.wantErr)
			}
		})
	}
}

func TestForeignCurrenciesAndDefaultAccountCandidates(t *testing.T) {
	ctx := context.Background()
	ops := memory.New()
	accounts := &fakeAccounts{
		ops: ops,
		accounts: []domain.Account{
			{ID: 1, UserID: 7, Name: "Тинькофф", Currency: "RUB"},
			{ID: 2, UserID: 7, Name: "TBC", Currency: "GEL"},
			{ID: 3, UserID: 7, Name: "Биржа", Currency: "USDT"},
			{ID: 4, UserID: 7, Name: "Архив", Currency: "EUR", Archived: true},
			{ID: 5, UserID: 7, Name: "IBKR", Currency: "USD"},
		},
	}
	s := New(ops, time.UTC).WithAccounts(accounts)

	foreign, err := s.ForeignCurrencies(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(foreign) != 2 || foreign[0] != "GEL" || foreign[1] != "USD" {
		t.Fatalf("ForeignCurrencies = %v; want [GEL USD]", foreign)
	}

	if choices := s.CurrencyChoices(ctx, 7, false); !slices.Equal(choices, []string{"RUB", "GEL", "USD"}) {
		t.Fatalf("CurrencyChoices = %v; want [RUB GEL USD]", choices)
	}
	if choices := s.CurrencyChoices(ctx, 7, true); !slices.Equal(choices, []string{"RUB", "GEL", "USD", "EUR"}) {
		t.Fatalf("CurrencyChoices with defaults = %v; want [RUB GEL USD EUR]", choices)
	}

	rubCandidates, err := s.DefaultAccountCandidates(ctx, 7, "RUB")
	if err != nil {
		t.Fatal(err)
	}
	if len(rubCandidates) != 2 || rubCandidates[0].ID != 0 || rubCandidates[1].ID != 1 {
		t.Fatalf("DefaultAccountCandidates(RUB) = %+v", rubCandidates)
	}

	usdCandidates, err := s.DefaultAccountCandidates(ctx, 7, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if len(usdCandidates) != 2 || usdCandidates[0].ID != 3 || usdCandidates[1].ID != 5 {
		t.Fatalf("DefaultAccountCandidates(USD) = %+v", usdCandidates)
	}

	gelCandidates, err := s.DefaultAccountCandidates(ctx, 7, "GEL")
	if err != nil {
		t.Fatal(err)
	}
	if len(gelCandidates) != 1 || gelCandidates[0].ID != 2 {
		t.Fatalf("DefaultAccountCandidates(GEL) = %+v", gelCandidates)
	}
}
