package invest

import (
	"context"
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
