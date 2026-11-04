package debt

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestReceiptShareDebtIsConfirmedSilentlyAndFollowsAnswer(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	notifier := &recordingNotifier{}
	s := New(repo, time.UTC).WithNotifier(notifier)
	for id, name := range map[int64]string{1: "Константин", 2: "Самвел"} {
		if err := repo.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	share := domain.ReceiptShareDebt{Owner: 1, Debtor: 2, Marker: "🧾 Чек №abcdef", Name: "Самвел", Currency: "RUB", Comment: "🧾 Чек №abcdef: своя сумма", Amount: 1500, LentAt: s.today()}
	id, err := s.SyncReceiptDebt(ctx, share)
	if err != nil || id == 0 {
		t.Fatalf("id = %d, err = %v", id, err)
	}
	theirs, err := s.List(ctx, domain.DebtFilter{UserID: 2})
	if err != nil || len(theirs.Items) != 1 || theirs.Items[0].Status != domain.DebtConfirmed || theirs.Items[0].Direction != domain.IOwe ||
		theirs.Items[0].Remaining != 1500 || len(theirs.Invites) != 0 {
		t.Fatalf("debtor sees %+v, err = %v", theirs, err)
	}
	if raw, err := repo.GetDebt(ctx, id, 1); err != nil || !raw.DebtorPaidFor {
		t.Fatalf("receipt debt must be paid for the debtor: %+v, err = %v", raw, err)
	}
	share.Amount = 2000
	if again, err := s.SyncReceiptDebt(ctx, share); err != nil || again != id {
		t.Fatalf("changed answer created another debt: %d, err = %v", again, err)
	}
	share.DebtID = id
	if again, err := s.SyncReceiptDebt(ctx, share); err != nil || again != id {
		t.Fatalf("resync by id = %d, err = %v", again, err)
	}
	if mine, err := s.List(ctx, domain.DebtFilter{UserID: 1}); err != nil || len(mine.Items) != 1 || mine.Items[0].Amount != 2000 {
		t.Fatalf("owner sees %+v, err = %v", mine.Items, err)
	}
	if len(notifier.sent) != 0 {
		t.Fatalf("receipt debts must be silent: %+v", notifier.sent)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{DebtID: id, UserID: 1, Amount: 500}); err != nil {
		t.Fatal(err)
	}
	share.Amount = 100
	if _, err := s.SyncReceiptDebt(ctx, share); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("repaid debt changed: %v", err)
	}
	other := share
	other.Marker, other.Comment, other.DebtID, other.Amount = "🧾 Чек №123456", "🧾 Чек №123456: своя сумма", 0, 300
	otherID, err := s.SyncReceiptDebt(ctx, other)
	if err != nil || otherID == id {
		t.Fatalf("second receipt reused the debt: %d, err = %v", otherID, err)
	}
	other.Amount = 0
	if _, err := s.SyncReceiptDebt(ctx, other); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetDebt(ctx, otherID, 1); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("zero answer kept the debt: %v", err)
	}
}

func TestReceiptDebtRegistersSelectedContactAndKeepsExistingUserName(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	if err := repo.UpsertUser(ctx, 1, "Плательщик"); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertUser(ctx, 2, "Исходное имя"); err != nil {
		t.Fatal(err)
	}
	s := New(repo, time.UTC)
	for user, label := range map[int64]string{2: "Метка в контактах", 3: "Новый участник"} {
		in := domain.ReceiptShareDebt{Owner: 1, Debtor: user, Marker: "🧾 Чек №abcdef", Name: label, Currency: "RUB", Amount: 1000, Comment: "🧾 Чек №abcdef: поровну", LentAt: s.today()}
		if _, err := s.SyncReceiptDebt(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	if name, err := repo.ReceiptUserName(ctx, 2); err != nil || name != "Исходное имя" {
		t.Fatalf("existing name overwritten: %q, err = %v", name, err)
	}
	if name, err := repo.ReceiptUserName(ctx, 3); err != nil || name != "Новый участник" {
		t.Fatalf("selected contact missing: %q, err = %v", name, err)
	}
}
