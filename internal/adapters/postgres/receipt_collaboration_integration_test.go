//go:build integration

package postgres

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestPostgresPersistsUndeliveredManualReceiptInvite(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	owner := time.Now().UnixNano()
	friend := owner + 1
	if err := p.UpsertUser(ctx, owner, "Плательщик"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, q := range []string{`DELETE FROM receipt_drafts WHERE user_id=$1`, `DELETE FROM debts WHERE created_by=$1`, `DELETE FROM users WHERE telegram_id=$1`} {
			if _, err := p.pool.Exec(ctx, q, owner); err != nil {
				t.Error(err)
			}
		}
	}()
	s := receipt.New(p)
	draft, err := s.Create(ctx, owner, domain.ReceiptInput{Total: 3000, Shares: []domain.Money{3000}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, draft.ID, owner, draft.Revision, domain.ReceiptModeManual)
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.AddCollaborationParticipant(ctx, draft.ID, owner, view.Revision, friend, "Друг")
	if err != nil {
		t.Fatal(err)
	}
	in := view.Input
	in.Shares = []domain.Money{0, 3000}
	draft, err = s.Update(ctx, draft.ID, owner, view.Revision, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(ctx, draft.ID, owner, draft.Revision); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Hour).Truncate(time.Microsecond)
	if err := s.RecordUndeliveredDebtInvite(ctx, draft.ID, friend, friend, until); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("чужой пользователь записал недоставку: %v", err)
	}
	if err := s.RecordUndeliveredDebtInvite(ctx, draft.ID, owner, friend, until); err != nil {
		t.Fatal(err)
	}
	people, err := s.Recipients(ctx, draft.ID, owner)
	if err != nil || len(people) != 1 || people[0].UserID != friend || people[0].UndeliveredUntil != until.UnixMicro() {
		t.Fatalf("недоставка не сохранилась: %+v, %v", people, err)
	}
}

func TestPostgresCollaborationPersistsBindingsAndMergesIndependentReplies(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	owner := time.Now().UnixNano()
	friend := owner + 1
	for _, id := range []int64{owner, friend} {
		if err = p.UpsertUser(ctx, id, "Совместный чек"); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, q := range []string{`DELETE FROM receipt_drafts WHERE user_id=$1`, `DELETE FROM expenses WHERE user_id=$1`, `DELETE FROM debts WHERE created_by=$1`, `DELETE FROM users WHERE telegram_id=$1 OR telegram_id=$2`} {
			args := []any{owner}
			if q == `DELETE FROM users WHERE telegram_id=$1 OR telegram_id=$2` {
				args = append(args, friend)
			}
			if _, err := p.pool.Exec(ctx, q, args...); err != nil {
				t.Error(err)
			}
		}
	}()
	s := receipt.New(p)
	in := domain.ReceiptInput{Currency: "RUB", Total: 1001, Items: []domain.ReceiptItem{{ID: "1", Name: "Общий суп", OriginalName: "Soup", Amount: 1001}}, Participants: []string{"Я"}}
	draft, err := s.Create(ctx, owner, in)
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, draft.ID, owner, draft.Revision, "items")
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.AddCollaborationParticipant(ctx, draft.ID, owner, view.Revision, friend, "Друг")
	if err != nil {
		t.Fatal(err)
	}
	requestID, err := s.ContactRequest(ctx, draft.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.PublishCollaboration(ctx, draft.ID, owner, view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	photo := []byte{0xff, 0xd8, 0xff, 0xe0}
	if err := s.SaveImage(ctx, draft.ID, owner, "image/jpeg", photo); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Image(ctx, draft.ID, friend); err != nil {
		t.Fatalf("active photo for participant: %v", err)
	}
	expiresAt := view.ExpiresAt
	imageCutoff := expiresAt.Add(-30 * 24 * time.Hour)
	for _, viewer := range []int64{owner, friend} {
		if _, _, err := p.ReceiptImage(ctx, draft.ID, viewer, expiresAt, imageCutoff); !errors.Is(err, domain.ErrReceiptNotFound) {
			t.Fatalf("viewer %d reached the photo at expiry: %v", viewer, err)
		}
	}
	for _, userID := range []int64{owner, friend, friend + 1} {
		active, err := s.ListCollaborations(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, listed := range active {
			found = found || listed.ReceiptID == draft.ID
		}
		if found != (userID == owner || userID == friend) {
			t.Fatalf("active receipt visibility for %d: %+v", userID, active)
		}
	}
	fresh := receipt.New(p)
	resolved, err := fresh.ResolveContactRequest(ctx, owner, requestID)
	if err != nil || resolved.ReceiptID != draft.ID {
		t.Fatalf("restore contact mapping: %+v %v", resolved, err)
	}
	if _, err = fresh.Collaboration(ctx, draft.ID, friend+1); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("foreign link: %v", err)
	}
	var wg sync.WaitGroup
	for _, id := range []int64{owner, friend} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := fresh.SubmitCollaboration(ctx, draft.ID, id, 1, []string{"1"}, nil); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	ownerView, err := fresh.Collaboration(ctx, draft.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	if ownerView.Participants[0].Status != "submitted" || ownerView.Participants[1].Status != "submitted" {
		t.Fatalf("lost parallel answer: %+v", ownerView)
	}
	ownerDraft, err := fresh.Get(ctx, draft.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fresh.Update(ctx, draft.ID, owner, ownerDraft.Revision, ownerDraft.Input); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("frozen bypass: %v", err)
	}
	view, err = fresh.FinishCollaboration(ctx, draft.ID, owner, ownerView.Revision)
	if err != nil {
		t.Fatal(err)
	}
	result, err := fresh.Commit(ctx, draft.ID, owner, view.Revision)
	if err != nil || result.Expense.Amount != 501 || len(result.Debts) != 1 || result.Debts[0].Amount != 500 {
		t.Fatalf("result=%+v %v", result, err)
	}
	again, err := receipt.New(p).Commit(ctx, draft.ID, owner, view.Revision)
	if err != nil || again.Debts[0].ID != result.Debts[0].ID || again.Debts[0].Amount != 500 {
		t.Fatalf("repeat=%+v %v", again, err)
	}
	for _, viewer := range []int64{owner, friend} {
		mime, data, err := p.ReceiptImage(ctx, draft.ID, viewer, expiresAt.Add(time.Second), imageCutoff)
		if err != nil || mime != "image/jpeg" || string(data) != string(photo) {
			t.Fatalf("confirmed photo for viewer %d: %q %v %v", viewer, mime, data, err)
		}
	}
	if _, _, err := p.ReceiptImage(ctx, draft.ID, friend+1, expiresAt.Add(time.Second), imageCutoff); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("stranger saw confirmed photo: %v", err)
	}
	if err := s.PurgeExpiredImages(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Image(ctx, draft.ID, owner); err != nil {
		t.Fatalf("purge removed a recent image: %v", err)
	}
	if _, err := p.pool.Exec(ctx, `UPDATE receipt_images SET created_at=now()-interval '31 days' WHERE receipt_id=$1`, draft.ID); err != nil {
		t.Fatal(err)
	}
	for _, viewer := range []int64{owner, friend} {
		if _, _, err := s.Image(ctx, draft.ID, viewer); !errors.Is(err, domain.ErrReceiptNotFound) {
			t.Fatalf("viewer %d reached an old image: %v", viewer, err)
		}
	}
	if err := s.PurgeExpiredImages(ctx); err != nil {
		t.Fatal(err)
	}
	var imageExists bool
	if err := p.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM receipt_images WHERE receipt_id=$1)`, draft.ID).Scan(&imageExists); err != nil || imageExists {
		t.Fatalf("old image still in the database: %v, %v", imageExists, err)
	}
}

func TestPostgresFinishWithoutPendingRacesWithAnswer(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	owner := time.Now().UnixNano()
	guest := owner + 1
	for _, id := range []int64{owner, guest} {
		if err := p.UpsertUser(ctx, id, "Участник"); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		for _, query := range []string{`DELETE FROM receipt_drafts WHERE user_id=$1`, `DELETE FROM expenses WHERE user_id=$1`, `DELETE FROM debts WHERE created_by=$1`} {
			if _, err := p.pool.Exec(cleanupCtx, query, owner); err != nil {
				t.Error(err)
			}
		}
		if _, err := p.pool.Exec(cleanupCtx, `DELETE FROM users WHERE telegram_id IN ($1,$2)`, owner, guest); err != nil {
			t.Error(err)
		}
	}()
	s := receipt.New(p).WithShareDebts(debt.New(p, time.UTC))
	expectedDebts := 0
	for range 5 {
		draft, err := s.Create(ctx, owner, domain.ReceiptInput{Total: 3000})
		if err != nil {
			t.Fatal(err)
		}
		view, err := s.StartCollaboration(ctx, draft.ID, owner, draft.Revision, domain.ReceiptModeAmounts)
		if err != nil {
			t.Fatal(err)
		}
		view, err = s.AddCollaborationParticipant(ctx, draft.ID, owner, view.Revision, guest, "Друг")
		if err != nil {
			t.Fatal(err)
		}
		view, err = s.PublishCollaboration(ctx, draft.ID, owner, view.Revision)
		if err != nil {
			t.Fatal(err)
		}
		answer := make(chan error, 1)
		go func() {
			amount := domain.Money(1000)
			_, err := s.SubmitCollaboration(ctx, draft.ID, guest, 1, nil, &amount)
			answer <- err
		}()
		_, finishErr := s.FinishWithoutPending(ctx, draft.ID, owner, view.Revision)
		answerErr := <-answer
		if finishErr != nil && !errors.Is(finishErr, domain.ErrReceiptStale) || answerErr != nil && !errors.Is(answerErr, domain.ErrReceiptStale) {
			t.Fatalf("finish=%v answer=%v", finishErr, answerErr)
		}
		saved, err := s.Get(ctx, draft.ID, owner)
		if err != nil || saved.Result == nil || saved.Result.Expense == nil {
			t.Fatalf("чек не завершён: %+v %v", saved, err)
		}
		debts, err := p.ListDebts(ctx, domain.DebtFilter{UserID: guest})
		if err != nil {
			t.Fatal(err)
		}
		if answerErr == nil {
			if saved.Result.Expense.Amount != 2000 || len(saved.Result.Debts) != 1 || saved.Result.Debts[0].Amount != 1000 {
				t.Fatalf("потерян принятый ответ: %+v", saved.Result)
			}
			expectedDebts++
		} else if saved.Result.Expense.Amount != 3000 || len(saved.Result.Debts) != 0 {
			t.Fatalf("появился долг после закрытия: %+v %+v", saved.Result, debts)
		}
		if len(debts) != expectedDebts {
			t.Fatalf("долги участника: %+v, ожидалось %d", debts, expectedDebts)
		}
	}
}

func TestPostgresStoresParticipantExpenseLink(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	owner := time.Now().UnixNano()
	friend := owner + 1
	for _, id := range []int64{owner, friend} {
		if err = p.UpsertUser(ctx, id, "Связь расхода"); err != nil {
			t.Fatal(err)
		}
	}
	s := receipt.New(p)
	draft, err := s.Create(ctx, owner, domain.ReceiptInput{Currency: "RUB", Total: 1000, Items: []domain.ReceiptItem{{ID: "1", Name: "Суп", Amount: 1000}}, Participants: []string{"Я"}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, draft.ID, owner, draft.Revision, "items")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddCollaborationParticipant(ctx, draft.ID, owner, view.Revision, friend, "Друг"); err != nil {
		t.Fatal(err)
	}
	before, err := p.GetCollaborationReceipt(ctx, draft.ID, friend)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetReceiptMemberExpense(ctx, draft.ID, 1, owner, 42); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("link saved for the wrong member: %v", err)
	}
	if err := p.SetReceiptMemberExpense(ctx, draft.ID, 1, friend, 42); err != nil {
		t.Fatal(err)
	}
	after, err := p.GetCollaborationReceipt(ctx, draft.ID, friend)
	if err != nil || after.Collaboration.Members[1].ExpenseID != 42 || after.Revision != before.Revision {
		t.Fatalf("stored link %+v revision %d -> %d, err %v", after.Collaboration.Members[1], before.Revision, after.Revision, err)
	}
}

func TestPostgresCancelCollaboration(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	p, err := Open(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	for _, tc := range []struct {
		name    string
		repaid  bool
		expired bool
	}{
		{name: "removes linked debts and expenses"},
		{name: "repayment rolls back the whole cancellation", repaid: true},
		{name: "expired receipt can still be cancelled", expired: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			users := analyticsUsers(t, p, 4)
			owner, guests := users[0], users[1:]
			s := receipt.New(p).WithShareDebts(debt.New(p, time.UTC))
			draft, err := s.Create(ctx, owner, domain.ReceiptInput{
				Currency: "RUB", Total: 2000,
				Items: []domain.ReceiptItem{{ID: "1", Name: "Суп", Amount: 1000}, {ID: "2", Name: "Чай", Amount: 1000}},
			})
			if err != nil {
				t.Fatal(err)
			}
			view, err := s.StartCollaboration(ctx, draft.ID, owner, draft.Revision, "items")
			if err != nil {
				t.Fatal(err)
			}
			for i, name := range []string{"Первый", "Второй", "Третий"} {
				view, err = s.AddCollaborationParticipant(ctx, draft.ID, owner, view.Revision, guests[i], name)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.PublishCollaboration(ctx, draft.ID, owner, view.Revision); err != nil {
				t.Fatal(err)
			}
			answered := guests[:2]
			var debtIDs, expenseIDs []int64
			for i, guest := range answered {
				if _, err := s.SubmitCollaboration(ctx, draft.ID, guest, 1, []string{draft.Input.Items[i].ID}, nil); err != nil {
					t.Fatal(err)
				}
				if _, err := s.SaveCollaborationExpense(ctx, draft.ID, guest, domain.Cafes); err != nil {
					t.Fatal(err)
				}
				debts, err := p.ListDebts(ctx, domain.DebtFilter{UserID: guest})
				if err != nil || len(debts) != 1 || debts[0].Status != domain.DebtConfirmed {
					t.Fatalf("confirmed debt before cancel for guest %d: %+v, %v", i, debts, err)
				}
				expenses, err := p.ListExpenses(ctx, domain.ExpenseFilter{UserID: &guest})
				if err != nil || len(expenses.Items) != 1 {
					t.Fatalf("saved expense before cancel for guest %d: %+v, %v", i, expenses, err)
				}
				debtIDs = append(debtIDs, debts[0].ID)
				expenseIDs = append(expenseIDs, expenses.Items[0].ID)
			}
			if tc.repaid {
				if _, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{
					DebtID: debtIDs[1], UserID: owner, Amount: 500, PaidAt: time.Now(), Confirmed: true,
				}); err != nil {
					t.Fatal(err)
				}
			}
			before, err := s.Get(ctx, draft.ID, owner)
			if err != nil {
				t.Fatal(err)
			}
			if tc.expired {
				if _, err := p.pool.Exec(ctx, `UPDATE receipt_drafts SET expires_at=now() WHERE id=$1 AND user_id=$2`, draft.ID, owner); err != nil {
					t.Fatal(err)
				}
			}
			_, err = s.CancelCollaboration(ctx, draft.ID, owner, before.Revision)
			if tc.repaid && !errors.Is(err, domain.ErrValidation) || !tc.repaid && err != nil {
				t.Fatalf("cancel: %v", err)
			}
			after, err := s.Get(ctx, draft.ID, owner)
			if err != nil {
				t.Fatal(err)
			}
			if tc.repaid {
				if after.Collaboration == nil || after.Revision != before.Revision {
					t.Fatalf("collection changed despite the repayment: %+v", after)
				}
			} else if after.Collaboration != nil || after.Status != domain.ReceiptStatusDraft || !after.Input.NeedsReview {
				t.Fatalf("cancel did not restore a regular draft: %+v", after)
			}
			for i, guest := range answered {
				debt, debtErr := p.GetDebt(ctx, debtIDs[i], guest)
				_, expenseErr := p.GetExpense(ctx, expenseIDs[i], &guest)
				if tc.repaid {
					if debtErr != nil || expenseErr != nil {
						t.Fatalf("guest %d lost a debt or expense after rollback: %v, %v", i, debtErr, expenseErr)
					}
					if i == 1 && (len(debt.Payments) != 1 || !debt.Payments[0].Confirmed || debt.Payments[0].Amount != 500) {
						t.Fatalf("repayment changed after rollback: %+v", debt.Payments)
					}
				} else if !errors.Is(debtErr, domain.ErrDebtNotFound) || !errors.Is(expenseErr, domain.ErrNotFound) {
					t.Fatalf("cancel left a debt or expense for guest %d: %v, %v", i, debtErr, expenseErr)
				}
			}
		})
	}
}

func TestPostgresDeletingShareExpenseRestoresDebtCashFlow(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := t.Context()
	p, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	users := analyticsUsers(t, p, 3)
	owner, guest := users[0], users[1]
	debts := debt.New(p, time.UTC)
	receipts := receipt.New(p).WithShareDebts(debts)
	expenses := budget.New(p, time.UTC)
	draft, err := receipts.Create(ctx, owner, domain.ReceiptInput{Currency: "RUB", Total: 3000})
	if err != nil {
		t.Fatal(err)
	}
	view, err := receipts.StartCollaboration(ctx, draft.ID, owner, draft.Revision, domain.ReceiptModeAmounts)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range users[1:] {
		view, err = receipts.AddCollaborationParticipant(ctx, draft.ID, owner, view.Revision, id, []string{"Друг", "Другой"}[i])
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = receipts.PublishCollaboration(ctx, draft.ID, owner, view.Revision); err != nil {
		t.Fatal(err)
	}
	amount := domain.Money(1000)
	if _, err = receipts.SubmitCollaboration(ctx, draft.ID, guest, 1, nil, &amount); err != nil {
		t.Fatal(err)
	}
	checkBalance := func(want domain.Money) {
		t.Helper()
		got, err := debts.Balance(ctx, guest, time.Now().Add(-48*time.Hour))
		if err != nil || got.IOwe != amount || got.CashShift != want {
			t.Fatalf("balance = %+v, cash shift want %d, err = %v", got, want, err)
		}
	}
	checkBalance(0)
	for _, undo := range []bool{false, true} {
		view, err = receipts.SaveCollaborationExpense(ctx, draft.ID, guest, domain.Cafes)
		if err != nil {
			t.Fatal(err)
		}
		checkBalance(amount)
		id := view.Participants[view.SelfSlot].ExpenseID
		if undo {
			_, err = expenses.UndoExpense(ctx, id, guest)
		} else {
			_, err = expenses.Delete(ctx, id, &guest)
		}
		if err != nil {
			t.Fatal(err)
		}
		checkBalance(0)
	}
	if _, err := p.pool.Exec(ctx, `UPDATE receipt_drafts SET expires_at=now() WHERE id=$1 AND user_id=$2`, draft.ID, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := receipts.Collaboration(ctx, draft.ID, guest); !errors.Is(err, domain.ErrReceiptExpired) {
		t.Fatalf("guest sees expired receipt: %v", err)
	}
	if _, err := receipts.SubmitCollaboration(ctx, draft.ID, users[2], 1, nil, &amount); !errors.Is(err, domain.ErrReceiptExpired) {
		t.Fatalf("guest can submit after expiry: %v", err)
	}
	listed, err := receipts.ListCollaborations(ctx, owner)
	if err != nil || len(listed) != 1 || listed[0].State != domain.ReceiptStateExpired {
		t.Fatalf("owner lost expired receipt: %+v, %v", listed, err)
	}
	preview, err := receipts.PreviewFinishWithoutPending(ctx, draft.ID, owner, listed[0].Revision)
	if err != nil || preview.Amount != 2000 {
		t.Fatalf("preview for expired receipt: %+v, %v", preview, err)
	}
	if finished, err := receipts.FinishWithoutPending(ctx, draft.ID, owner, listed[0].Revision); err != nil || finished.State != domain.ReceiptStateCommitted {
		t.Fatalf("finish expired receipt: %+v, %v", finished, err)
	}
	checkBalance(0)
}

func publishIntegrationReceipt(t *testing.T, s *receipt.Service, users []int64, mode string, input domain.ReceiptInput) domain.ReceiptCollaborationView {
	t.Helper()
	ctx := t.Context()
	draft, err := s.Create(ctx, users[0], input)
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, draft.ID, users[0], draft.Revision, mode)
	if err != nil {
		t.Fatal(err)
	}
	for i, userID := range users[1:] {
		view, err = s.AddCollaborationParticipant(ctx, draft.ID, users[0], view.Revision, userID, fmt.Sprint("Гость ", i+1))
		if err != nil {
			t.Fatal(err)
		}
	}
	view, err = s.PublishCollaboration(ctx, draft.ID, users[0], view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func TestPostgresRecalculatesShareExpenseOnItsExistingAccount(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	p, err := Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, tc := range []struct {
		name string
		move bool
	}{
		{"main account", false},
		{"manually selected archived account", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			users := analyticsUsers(t, p, 3)
			guest := users[1]
			expenses := budget.New(p, time.UTC).WithAccounts(p)
			s := receipt.New(p).WithShareDebts(debt.New(p, time.UTC)).WithAccounts(expenses)
			view := publishIntegrationReceipt(t, s, users, domain.ReceiptModeItems, domain.ReceiptInput{
				Total: 10000, Items: []domain.ReceiptItem{{ID: "1", Name: "Суп", Amount: 10000}},
			})
			if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, guest, 1, []string{"1"}, nil); err != nil {
				t.Fatal(err)
			}
			saved, err := s.SaveCollaborationExpense(ctx, view.ReceiptID, guest, domain.Cafes)
			if err != nil {
				t.Fatal(err)
			}
			expenseID := saved.Participants[saved.SelfSlot].ExpenseID
			var accountID int64
			if tc.move {
				defer func() {
					if err := p.DeleteProfile(ctx, guest); err != nil {
						t.Error(err)
					}
				}()
				account, err := expenses.CreateAccount(ctx, domain.CreateAccount{UserID: guest, Name: "Карта", Currency: "RUB"})
				if err != nil {
					t.Fatal(err)
				}
				accountID = account.ID
				if _, err := expenses.Update(ctx, expenseID, &guest, domain.UpdateExpense{AccountID: &accountID}); err != nil {
					t.Fatal(err)
				}
				archived := true
				if _, err := p.UpdateAccount(ctx, accountID, &guest, domain.UpdateAccount{Archived: &archived}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, users[2], 1, []string{"1"}, nil); err != nil {
				t.Fatal(err)
			}
			entry, err := p.GetExpense(ctx, expenseID, &guest)
			if err != nil || entry.Amount != 5000 {
				t.Fatalf("recalculated expense = %+v, %v", entry, err)
			}
			switch {
			case tc.move && (entry.AccountID == nil || *entry.AccountID != accountID || entry.AccountAmount == nil || *entry.AccountAmount != 5000):
				t.Fatalf("archived account was not preserved: %+v", entry)
			case !tc.move && (entry.AccountID != nil || entry.AccountAmount != nil):
				t.Fatalf("main account was not preserved: %+v", entry)
			}
		})
	}
}

func TestPostgresRecoversReceiptWithIncorrectDeletedShare(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := t.Context()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	users := analyticsUsers(t, p, 3)
	owner, guest := users[0], users[1]
	debts := debt.New(p, time.UTC)
	s := receipt.New(p).WithShareDebts(debts)
	view := publishIntegrationReceipt(t, s, users, domain.ReceiptModeAmounts, domain.ReceiptInput{Total: 10000})
	excess, valid := domain.Money(20000), domain.Money(9000)
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, guest, 1, nil, &excess); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("submitted excessive share: %v", err)
	}
	if records, err := p.ListDebts(ctx, domain.DebtFilter{UserID: guest}); err != nil || len(records) != 0 {
		t.Fatalf("invalid submission created a debt: %+v, %v", records, err)
	}
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, guest, 1, nil, &valid); err != nil {
		t.Fatal(err)
	}
	records, err := p.ListDebts(ctx, domain.DebtFilter{UserID: guest})
	if err != nil || len(records) != 1 {
		t.Fatalf("valid share did not create a debt: %+v, %v", records, err)
	}
	debtID := records[0].ID
	if _, err := p.UpdateDebt(ctx, debtID, owner, domain.UpdateDebt{Amount: &excess}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{DebtID: debtID, UserID: owner, Amount: 3000, PaidAt: time.Now(), Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteProfile(ctx, guest); err != nil {
		t.Fatal(err)
	}
	current, err := s.Collaboration(ctx, view.ReceiptID, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PreviewFinishWithoutPending(ctx, view.ReceiptID, owner, current.Revision); !errors.Is(err, domain.ErrValidation) || !strings.Contains(err.Error(), fmt.Sprint("№", debtID)) {
		t.Fatalf("cannot locate the incorrect debt: %v", err)
	}
	if _, err := debts.Update(ctx, debtID, owner, domain.UpdateDebt{Amount: &valid}); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewFinishWithoutPending(ctx, view.ReceiptID, owner, current.Revision)
	if err != nil || preview.Amount != 1000 {
		t.Fatalf("incorrect preview after recovery: %+v, %v", preview, err)
	}
	if _, err := s.FinishWithoutPending(ctx, view.ReceiptID, owner, current.Revision); err != nil {
		t.Fatal(err)
	}
	saved, err := s.Get(ctx, view.ReceiptID, owner)
	if err != nil || saved.Result == nil || len(saved.Result.Debts) != 1 || saved.Result.Debts[0].Amount != valid {
		t.Fatalf("incorrect completed receipt: %+v, %v", saved.Result, err)
	}
	recovered, err := debts.Get(ctx, debtID, owner)
	if err != nil || recovered.Repaid != 3000 {
		t.Fatalf("recorded repayment changed: %+v, %v", recovered, err)
	}
}

func TestPostgresReceiptPhotoRequest(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	owner := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, owner, "Владелец"); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("%032x", owner)
	s := receipt.New(p)
	if err := s.OfferPhoto(ctx, id, owner, "telegram-file", "image/jpeg"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimPhoto(ctx); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("claimed unrequested photo: %v", err)
	}
	if _, err := s.RequestPhoto(ctx, id, owner+1); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("another user requested photo: %v", err)
	}
	if outcome, err := s.RequestPhoto(ctx, id, owner); err != nil || outcome != "" {
		t.Fatalf("request: %q, %v", outcome, err)
	}
	if dismiss, err := s.DismissPhoto(ctx, id, owner); err != nil || dismiss {
		t.Fatalf("dismiss while importing: %v, %v", dismiss, err)
	}
	job, err := s.ClaimPhoto(ctx)
	if err != nil || job.ID != id || job.FileID != "telegram-file" {
		t.Fatalf("claim: %+v, %v", job, err)
	}
	if _, err := s.ClaimPhoto(ctx); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("duplicate claim: %v", err)
	}
	if err := s.FinishPhoto(ctx, job, domain.ReceiptInput{Total: 6800, NeedsReview: true}, "", nil, false); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if outcome, err := s.RequestPhoto(ctx, id, owner); err != nil || outcome != "ready" {
			t.Fatalf("completed request: %q, %v", outcome, err)
		}
	}
	if draft, err := s.Get(ctx, id, owner); err != nil || draft.Input.Total != 6800 || !draft.Input.NeedsReview {
		t.Fatalf("saved draft: %+v, %v", draft, err)
	}
	if _, err := p.pool.Exec(ctx, "DELETE FROM receipt_photo_requests WHERE id=$1 AND user_id=$2", id, owner); err != nil {
		t.Fatal(err)
	}
	if outcome, err := s.RequestPhoto(ctx, id, owner); err != nil || outcome != "ready" {
		t.Fatalf("photo link after cleanup: %q, %v", outcome, err)
	}
	if _, err := s.RequestPhoto(ctx, id, owner+1); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("photo draft visible to another user: %v", err)
	}
}

func TestPostgresReceiptPhotoUploadSharesQueueAndKeepsOneJob(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	owner := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, owner, "Владелец"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	id := fmt.Sprintf("%032x", owner)
	image := []byte("receipt image")
	job := domain.ReceiptPhotoRequest{ID: id, Owner: owner, MIME: "image/png", Image: image}
	if err := p.QueueReceiptUpload(ctx, job, now, 1); err != nil {
		t.Fatal(err)
	}
	if err := p.QueueReceiptUpload(ctx, job, now, 1); err != nil {
		t.Fatalf("repeat upload: %v", err)
	}
	another := job
	another.ID = fmt.Sprintf("%032x", owner+1)
	if err := p.QueueReceiptUpload(ctx, another, now, 1); !errors.Is(err, domain.ErrReceiptLimit) {
		t.Fatalf("upload limit: %v", err)
	}
	service := receipt.New(p)
	if outcome, err := service.RequestPhoto(ctx, id, owner); err != nil || outcome != "" {
		t.Fatalf("pending upload: %q, %v", outcome, err)
	}
	if _, err := service.RequestPhoto(ctx, id, owner+1); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("another user requested upload: %v", err)
	}
	var requested bool
	if err := p.pool.QueryRow(ctx, "SELECT requested_at IS NOT NULL FROM receipt_photo_requests WHERE id=$1 AND user_id=$2", id, owner).Scan(&requested); err != nil || requested {
		t.Fatalf("upload visible to the old worker: %v, %v", requested, err)
	}
	claimed, err := service.ClaimPhoto(ctx)
	if err != nil || claimed.ID != id || claimed.Owner != owner || claimed.FileID != "" || !bytes.Equal(claimed.Image, image) {
		t.Fatalf("claim uploaded photo: %+v, %v", claimed, err)
	}
	if _, err := service.ClaimPhoto(ctx); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("duplicate uploaded photo job: %v", err)
	}
	if err := service.FinishPhoto(ctx, claimed, domain.ReceiptInput{Total: 6800, NeedsReview: true}, claimed.MIME, claimed.Image, false); err != nil {
		t.Fatal(err)
	}
	if mime, data, err := service.Image(ctx, id, owner); err != nil || mime != claimed.MIME || !bytes.Equal(data, image) {
		t.Fatalf("saved uploaded photo: %q, %q, %v", mime, data, err)
	}
	var cleared bool
	if err := p.pool.QueryRow(ctx, "SELECT image IS NULL FROM receipt_photo_requests WHERE id=$1 AND user_id=$2", id, owner).Scan(&cleared); err != nil || !cleared {
		t.Fatalf("queued bytes remain after storing receipt: %v, %v", cleared, err)
	}
	if outcome, err := service.RequestPhoto(ctx, id, owner); err != nil || outcome != "ready" {
		t.Fatalf("finished upload: %q, %v", outcome, err)
	}
}
