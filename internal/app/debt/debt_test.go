package debt

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestCreateNormalizesAndSplitsTotalsByDirection(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	lent, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "  Вася   Петров ", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if lent.Counterparty != "Вася Петров" || lent.Direction != domain.OwedToMe || lent.Remaining != 500000 || !lent.LentAt.Equal(s.today()) {
		t.Fatalf("lent = %+v", lent)
	}
	if _, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "Мама", Amount: 300000, Currency: "RUB"}); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 2 || list.OwedToMe != 500000 || list.IOwe != 300000 || list.Items[1].Direction != domain.IOwe {
		t.Fatalf("list = %+v", list)
	}
}

func TestCreateValidates(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	lent := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	due := lent.AddDate(0, 0, -1)
	for name, in := range map[string]domain.CreateDebt{
		"без имени":         {UserID: 1, Direction: domain.OwedToMe, Counterparty: "  ", Amount: 100},
		"нулевая сумма":     {UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася"},
		"без направления":   {UserID: 1, Counterparty: "Вася", Amount: 100},
		"в долларах":        {UserID: 1, Direction: domain.IOwe, Counterparty: "Вася", Amount: 100, Currency: "usd"},
		"срок раньше долга": {UserID: 1, Direction: domain.IOwe, Counterparty: "Вася", Amount: 100, LentAt: lent, DueAt: &due},
		"без пользователя":  {Direction: domain.IOwe, Counterparty: "Вася", Amount: 100},
	} {
		if _, err := s.Create(ctx, in); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

func TestCreateRejectsDuplicateUntilConfirmed(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	in := domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000}
	if _, err := s.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
	in.Counterparty = "вася"
	if _, err := s.Create(ctx, in); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate err = %v", err)
	}
	in.AllowDuplicate = true
	if _, err := s.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
}

func TestRepayPartlyThenRestAndHideClosed(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	payment, updated, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 200000})
	if err != nil {
		t.Fatal(err)
	}
	if payment.Amount != 200000 || updated.Repaid != 200000 || updated.Remaining != 300000 || len(updated.Payments) != 1 {
		t.Fatalf("payment = %+v, debt = %+v", payment, updated)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 300001}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("overpayment err = %v", err)
	}
	payment, updated, err = s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	if payment.Amount != 300000 || updated.Remaining != 0 {
		t.Fatalf("full repayment: payment = %+v, debt = %+v", payment, updated)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 100}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("repaying closed debt err = %v", err)
	}
	open, err := s.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil || len(open.Items) != 0 || open.OwedToMe != 0 {
		t.Fatalf("open = %+v, err = %v", open, err)
	}
	all, err := s.List(ctx, domain.DebtFilter{UserID: 1, IncludeClosed: true})
	if err != nil || len(all.Items) != 1 {
		t.Fatalf("all = %+v, err = %v", all, err)
	}
	_, restored, err := s.DeletePayment(ctx, payment.ID, 1)
	if err != nil || restored.Remaining != 300000 {
		t.Fatalf("restored = %+v, err = %v", restored, err)
	}
}

func TestUpdateKeepsAmountAboveRepaidAndDueAfterLent(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	lent := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "Петя", Amount: 500000, LentAt: lent})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 200000}); err != nil {
		t.Fatal(err)
	}
	less := domain.Money(100000)
	if _, err := s.Update(ctx, d.ID, 1, domain.UpdateDebt{Amount: &less}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("amount below repaid err = %v", err)
	}
	early := lent.AddDate(0, 0, -1)
	if _, err := s.Update(ctx, d.ID, 1, domain.UpdateDebt{DueAt: &early}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("due before lent err = %v", err)
	}
	more, name, due := domain.Money(700000), " Пётр ", lent.AddDate(0, 1, 0)
	updated, err := s.Update(ctx, d.ID, 1, domain.UpdateDebt{Amount: &more, Counterparty: &name, DueAt: &due})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Counterparty != "Пётр" || updated.Remaining != 500000 || updated.DueAt == nil || !updated.DueAt.Equal(due) {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestOtherUserCannotReachDebt(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	payment, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 100000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, d.ID, 2); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("get err = %v", err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 2, DebtID: d.ID, Amount: 100}); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("repay err = %v", err)
	}
	comment := "чужой"
	if _, err := s.Update(ctx, d.ID, 2, domain.UpdateDebt{Comment: &comment}); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("update err = %v", err)
	}
	if _, _, err := s.DeletePayment(ctx, payment.ID, 2); !errors.Is(err, domain.ErrPaymentNotFound) {
		t.Fatalf("delete payment err = %v", err)
	}
	if _, err := s.Delete(ctx, d.ID, 2); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("delete err = %v", err)
	}
	list, err := s.List(ctx, domain.DebtFilter{UserID: 2, IncludeClosed: true})
	if err != nil || len(list.Items) != 0 {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
	if _, err := s.Delete(ctx, d.ID, 1); err != nil {
		t.Fatal(err)
	}
}
