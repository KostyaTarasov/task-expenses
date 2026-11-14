package budget

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type fakeInputCurrencies map[int64]string

func (f fakeInputCurrencies) InputCurrency(_ context.Context, userID int64) (string, error) {
	return f[userID], nil
}

func (f fakeInputCurrencies) SetInputCurrency(_ context.Context, userID int64, currency string) error {
	f[userID] = currency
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
			s := New(nil, time.UTC).WithRates(fakeRates{}).WithInputCurrency(fakeInputCurrencies{7: "USD"})
			if err := s.SetInputCurrency(ctx, 7, tc.input); (err != nil) != tc.invalid || tc.invalid && !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("SetInputCurrency: %v", err)
			}
			for id, want := range map[int64]string{7: tc.want, 8: ""} {
				if got, err := s.InputCurrency(ctx, id); err != nil || got != want {
					t.Fatalf("InputCurrency(%d) = %q, %v; want %q", id, got, err, want)
				}
			}
		})
	}
}
