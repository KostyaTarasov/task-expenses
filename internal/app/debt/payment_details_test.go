package debt

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestParsePaymentDetails(t *testing.T) {
	for text, want := range map[string]domain.PaymentDetails{
		"Т-Банк +7 900 123-45-67":                  {Bank: "Т-Банк", Number: "+79001234567"},
		"8 (900) 123-45-67 Сбер":                   {Bank: "Сбер", Number: "89001234567"},
		"Альфа-Банк, 2202 2002 0000 0000":          {Bank: "Альфа-Банк", Number: "2202200200000000"},
		"TBC GE29TB0000000000000000":               {Bank: "TBC", Number: "GE29TB0000000000000000"},
		"  Bank of Georgia: ge29bg00000000000000 ": {Bank: "Bank of Georgia", Number: "GE29BG00000000000000"},
	} {
		got, err := ParsePaymentDetails(text)
		if err != nil || got != want {
			t.Fatalf("%q: got %+v err %v", text, got, err)
		}
	}
	for _, text := range []string{"Т-Банк", "+7 900 123-45-67", "Сбер 12345", ""} {
		if _, err := ParsePaymentDetails(text); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%q: err = %v", text, err)
		}
	}
}

func TestParsePaymentNumber(t *testing.T) {
	for text, want := range map[string]string{
		"+7 900 123-45-67":         "+79001234567",
		"2202 2002 0000 0000":      "2202200200000000",
		"ge29bg0000000000000000":   "GE29BG0000000000000000",
		"GE29 TB00 0000 0000 0000": "GE29TB00000000000000",
	} {
		got, err := ParsePaymentNumber(text)
		if err != nil || got != want {
			t.Fatalf("%q: got %q err %v", text, got, err)
		}
	}
	for _, text := range []string{"Т-Банк +7 900 123-45-67", "12345", ""} {
		if _, err := ParsePaymentNumber(text); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%q: err = %v", text, err)
		}
	}
}

func TestPaymentDetailsShownOnlyToDebtor(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	shareWith(t, s, 3, "Петя")
	if ask, err := s.ShouldAskPaymentDetails(ctx, lender); err != nil || !ask {
		t.Fatalf("first ask = %v %v", ask, err)
	}
	if ask, err := s.ShouldAskPaymentDetails(ctx, lender); err != nil || ask {
		t.Fatalf("second ask = %v %v", ask, err)
	}
	saved, err := s.AddPaymentDetails(ctx, lender, "Т-Банк +7 900 123-45-67\n\nBank of Georgia GE29BG00000000000000")
	if err != nil || len(saved) != 2 {
		t.Fatalf("saved = %+v err %v", saved, err)
	}
	if saved, err = s.AddPaymentDetails(ctx, lender, "Яндекс +7 900 123-45-67"); err != nil || len(saved) != 2 || saved[0].Bank != "Яндекс" {
		t.Fatalf("same number = %+v err %v", saved, err)
	}
	if _, err := s.AddPaymentDetails(ctx, lender, "Сбер +7 900 000-00-01\nбез номера"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("bad line saved: %v", err)
	}
	if _, err := s.AddPaymentDetails(ctx, lender, "А +79000000001\nБ +79000000002\nВ +79000000003\nГ +79000000004"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("limit not checked: %v", err)
	}
	debtor, err := s.List(ctx, domain.DebtFilter{UserID: 3})
	if err != nil || len(debtor.Items) != 1 || len(debtor.Items[0].PayTo) != 2 || debtor.Items[0].PayTo[1].Number != "GE29BG00000000000000" {
		t.Fatalf("debtor list = %+v err %v", debtor.Items, err)
	}
	creditor, err := s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil || len(creditor.Items) != 1 || creditor.Items[0].PayTo != nil {
		t.Fatalf("creditor list = %+v err %v", creditor.Items, err)
	}
	if left, err := s.DeletePaymentDetails(ctx, 3, saved[0].ID); err != nil || len(left) != 0 {
		t.Fatalf("stranger deleted = %+v %v", left, err)
	}
	if left, err := s.DeletePaymentDetails(ctx, lender, saved[0].ID); err != nil || len(left) != 1 {
		t.Fatalf("left = %+v err %v", left, err)
	}
	if debtor, err = s.List(ctx, domain.DebtFilter{UserID: 3}); err != nil || len(debtor.Items[0].PayTo) != 1 {
		t.Fatalf("deleted details still shown: %+v %v", debtor.Items, err)
	}
}
