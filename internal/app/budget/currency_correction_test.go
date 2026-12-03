package budget

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type correctionRates struct {
	dates []time.Time
	fail  bool
}

func (r *correctionRates) Rate(_ context.Context, currency string, date time.Time) (domain.Price, error) {
	r.dates = append(r.dates, date)
	if r.fail {
		return 0, errors.New("unavailable")
	}
	if currency == "USD" {
		return 9_000_000_000, nil
	}
	return 3_000_000_000, nil
}

func TestCurrencyOnlyCorrectionKeepsOriginalNumberDateAndRecord(t *testing.T) {
	for _, income := range []bool{false, true} {
		t.Run(map[bool]string{false: "expense", true: "income"}[income], func(t *testing.T) {
			ctx := context.Background()
			store := memory.New()
			rates := &correctionRates{}
			s := New(store, time.UTC).WithRates(rates)
			user, other := int64(7), int64(8)
			date := time.Date(2025, 2, 3, 0, 0, 0, 0, time.UTC)
			var id int64
			if income {
				entry, err := s.CreateIncome(ctx, domain.CreateIncome{UserID: user, Amount: 50000, Category: domain.Salary, ReceivedAt: date, Comment: "премия"})
				if err != nil {
					t.Fatal(err)
				}
				id = entry.ID
			} else {
				entry, err := s.Create(ctx, domain.CreateExpense{UserID: user, Amount: 50000, Category: domain.Food, SpentAt: date, Comment: "покупка"})
				if err != nil {
					t.Fatal(err)
				}
				id = entry.ID
			}
			for _, tc := range []struct {
				currency string
				want     domain.Money
			}{{"GEL", 1500000}, {"USD", 4500000}, {"RUB", 50000}} {
				if income {
					entry, err := s.UpdateIncome(ctx, id, &user, domain.UpdateIncome{Currency: tc.currency})
					if err != nil || entry.ID != id || entry.Amount != tc.want || !entry.ReceivedAt.Equal(date) || entry.Category != domain.Salary {
						t.Fatalf("income=%+v err=%v want=%d", entry, err, tc.want)
					}
				} else {
					entry, err := s.Update(ctx, id, &user, domain.UpdateExpense{Currency: tc.currency})
					if err != nil || entry.ID != id || entry.Amount != tc.want || !entry.SpentAt.Equal(date) || entry.Category != domain.Food {
						t.Fatalf("expense=%+v err=%v want=%d", entry, err, tc.want)
					}
				}
			}
			if len(rates.dates) != 2 || !rates.dates[0].Equal(date) || !rates.dates[1].Equal(date) {
				t.Fatalf("wrong exchange dates: %v", rates.dates)
			}
			if income {
				if _, err := s.UpdateIncome(ctx, id, &other, domain.UpdateIncome{Currency: "GEL"}); err == nil {
					t.Fatal("other user changed income")
				}
				list, err := s.ListIncomes(ctx, domain.IncomeFilter{UserID: &user})
				if err != nil || list.TotalCount != 1 || list.Items[0].Comment != "премия" {
					t.Fatalf("incomes=%+v err=%v", list, err)
				}
			} else {
				if _, err := s.Update(ctx, id, &other, domain.UpdateExpense{Currency: "GEL"}); err == nil {
					t.Fatal("other user changed expense")
				}
				list, err := s.List(ctx, domain.ExpenseFilter{UserID: &user})
				if err != nil || list.TotalCount != 1 || list.Items[0].Comment != "покупка" {
					t.Fatalf("expenses=%+v err=%v", list, err)
				}
			}
		})
	}
}

func TestCurrencyCorrectionFailureDoesNotChangeExpenseOrItsAccount(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	rates := &correctionRates{}
	accounts := &fakeAccounts{ops: store, accounts: []domain.Account{{ID: 1, UserID: 7, Currency: "GEL", Name: "TBC"}}}
	s := New(store, time.UTC).WithRates(rates).WithAccounts(accounts)
	user, account := int64(7), int64(1)
	entry, err := s.Create(ctx, domain.CreateExpense{UserID: user, Amount: 50000, Category: domain.Food, Comment: "магазин", AccountID: &account})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := s.Update(ctx, entry.ID, &user, domain.UpdateExpense{Currency: "GEL"})
	if err != nil || updated.AccountAmount == nil || *updated.AccountAmount != 50000 || updated.AccountID == nil || *updated.AccountID != account {
		t.Fatalf("wrong account after correction: %+v %v", updated, err)
	}
	rates.fail = true
	if _, err = s.Update(ctx, entry.ID, &user, domain.UpdateExpense{Currency: "USD"}); err == nil {
		t.Fatal("missing rate accepted")
	}
	current, err := s.Get(ctx, entry.ID, &user)
	if err != nil || !reflect.DeepEqual(current, updated) || current.Comment != "магазин" || current.Source == nil || current.Source.Amount != 50000 || current.Source.Currency != "GEL" {
		t.Fatalf("partial change: %+v %v", current, err)
	}
}

func TestMovingExpenseToOtherCurrencyAccountWithAmountWithoutCurrency(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	rates := &correctionRates{}
	accounts := &fakeAccounts{ops: store, accounts: []domain.Account{
		{ID: 1, UserID: 7, Currency: "GEL", Name: "BOG"},
		{ID: 2, UserID: 7, Currency: "RUB", Name: "Рублёвый"},
	}}
	s := New(store, time.UTC).WithRates(rates).WithAccounts(accounts)
	user, bog, ruble := int64(7), int64(1), int64(2)
	entry, err := s.Create(ctx, domain.CreateExpense{UserID: user, Amount: 100000, Category: domain.Food, Comment: "магазин", Currency: "GEL", AccountID: &bog})
	if err != nil {
		t.Fatal(err)
	}
	amount := domain.Money(200000)
	updated, err := s.Update(ctx, entry.ID, &user, domain.UpdateExpense{Amount: &amount, AccountID: &ruble})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Amount != amount {
		t.Fatalf("amount=%d want=%d", updated.Amount, amount)
	}
	if updated.AccountID == nil || *updated.AccountID != ruble {
		t.Fatalf("account=%v", updated.AccountID)
	}
	if updated.AccountAmount == nil || *updated.AccountAmount != amount {
		t.Fatalf("account amount=%v want=%d", updated.AccountAmount, amount)
	}
	if updated.Source == nil || updated.Source.Currency != "RUB" || updated.Source.Amount != amount {
		t.Fatalf("source=%+v", updated.Source)
	}
}
