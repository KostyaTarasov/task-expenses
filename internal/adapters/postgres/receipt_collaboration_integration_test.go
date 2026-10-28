//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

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
}
