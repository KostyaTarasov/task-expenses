package debt

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// gelAccounts: у каждого пользователя один счёт в лари.
type gelAccounts map[int64]int64

func (p gelAccounts) PickAccount(_ context.Context, userID int64, requested *int64, currency string) (*int64, error) {
	if requested != nil {
		if *requested == 0 {
			return nil, nil
		}
		return requested, nil
	}
	if id, ok := p[userID]; ok && currency == "GEL" {
		return &id, nil
	}
	return nil, nil
}

func TestDebtMoneyGoesThroughEachSideAccount(t *testing.T) {
	s, _ := linkedService(t)
	s.WithAccounts(gelAccounts{lender: 10, borrower: 20})
	ctx := context.Background()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 30000, Currency: "GEL", LentAt: start, AllowDuplicate: true})
	if err != nil || d.MoneyAccountID == nil || *d.MoneyAccountID != 10 {
		t.Fatalf("debt = %+v, err = %v; want the lender's lari account", d, err)
	}
	token, _, err := s.CreateInvite(ctx, d.ID, lender)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Claim(ctx, token, borrower); err != nil {
		t.Fatal(err)
	}
	accepted, err := s.Accept(ctx, d.ID, borrower, false)
	if err != nil || accepted.MoneyAccountID == nil || *accepted.MoneyAccountID != 20 {
		t.Fatalf("accepted = %+v, err = %v; want the borrower's lari account", accepted, err)
	}
	// 300 ₾ по 34,50 ₽ ушли с TBC кредитора и пришли на TBC должника.
	lent, err := s.Balance(ctx, lender, start)
	if err != nil || len(lent.Flows) != 1 || *lent.Flows[0].AccountID != 10 || lent.Flows[0].Amount != -30000 || lent.Flows[0].RUB != -1035000 || lent.CashShift != -1035000 {
		t.Fatalf("lender balance = %+v, err = %v", lent, err)
	}
	borrowed, err := s.Balance(ctx, borrower, start)
	if err != nil || len(borrowed.Flows) != 1 || *borrowed.Flows[0].AccountID != 20 || borrowed.Flows[0].Amount != 30000 || borrowed.Flows[0].RUB != 1035000 {
		t.Fatalf("borrower balance = %+v, err = %v", borrowed, err)
	}

	main := int64(0)
	moved, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{AccountID: &main})
	if err != nil || moved.MoneyAccountID != nil {
		t.Fatalf("moved = %+v, err = %v; want the lender's main account", moved, err)
	}
	other, err := s.Get(ctx, d.ID, borrower)
	if err != nil || other.MoneyAccountID == nil || *other.MoneyAccountID != 20 {
		t.Fatalf("borrower view = %+v, err = %v; the other side must keep its account", other, err)
	}
	comment := "x"
	if _, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{AccountID: &main, Comment: &comment}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err = %v; account must change on its own", err)
	}
}

func TestUnconfirmedDebtDoesNotAffectAccountBalanceUntilAccepted(t *testing.T) {
	s, _ := linkedService(t)
	s.WithAccounts(gelAccounts{lender: 10, borrower: 20})
	ctx := context.Background()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	d, err := s.Create(ctx, domain.CreateDebt{
		UserID: borrower, Direction: domain.IOwe, Counterparty: "Константин",
		Amount: 1000, Currency: "GEL", LentAt: start, AllowDuplicate: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	assertNoCashFlow := func(userID int64) {
		t.Helper()
		balance, err := s.Balance(ctx, userID, start)
		if err != nil {
			t.Fatal(err)
		}
		if balance.CashShift != 0 || len(balance.Flows) != 0 {
			t.Fatalf("unconfirmed debt affected user %d cash balance: %+v", userID, balance)
		}
	}
	assertNoCashFlow(borrower)

	token, _, err := s.CreateInvite(ctx, d.ID, borrower)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Claim(ctx, token, lender); err != nil {
		t.Fatal(err)
	}
	assertNoCashFlow(borrower)

	if _, err := s.Accept(ctx, d.ID, lender, false); err != nil {
		t.Fatal(err)
	}
	balance, err := s.Balance(ctx, borrower, start)
	if err != nil {
		t.Fatal(err)
	}
	if balance.CashShift != 34500 || len(balance.Flows) != 1 ||
		*balance.Flows[0].AccountID != 20 || balance.Flows[0].Amount != 1000 {
		t.Fatalf("confirmed debt flow = %+v", balance)
	}
}
