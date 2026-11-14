package budget

import (
	"context"
	"errors"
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
