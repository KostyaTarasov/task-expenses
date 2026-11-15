//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestGiftCollectionScopesAndDeduplicatesContributions(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	owner := time.Now().UnixNano()
	guest, stranger := owner+1, owner+2
	ids := []int64{owner, guest, stranger}
	defer func() {
		if _, err := store.pool.Exec(ctx, "DELETE FROM users WHERE telegram_id=ANY($1)", ids); err != nil {
			t.Error(err)
		}
	}()
	for _, id := range ids {
		if err := store.UpsertUser(ctx, id, "Тестовый участник"); err != nil {
			t.Fatal(err)
		}
	}

	collection := domain.GiftCollection{Token: "test-" + time.Now().Format(time.RFC3339Nano), Title: "Подарок", Currency: "GEL"}
	token := collection.Token
	if err := store.CreateGift(ctx, owner, 1, collection); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateGift(ctx, owner, 2, domain.GiftCollection{Token: token + "-second", Title: "Другой сбор", Currency: "GEL"}); !errors.Is(err, domain.ErrGiftActive) {
		t.Fatalf("second open collection: %v", err)
	}
	if _, err := store.GiftForOwner(ctx, stranger, token); !errors.Is(err, domain.ErrGiftNotFound) {
		t.Fatalf("stranger opened owner card: %v", err)
	}

	claims := make(chan domain.GiftNotice, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			notice, err := store.ClaimGiftContribution(ctx, guest, token, 2, 25_50)
			if err != nil {
				t.Error(err)
			}
			claims <- notice
		})
	}
	workers.Wait()
	close(claims)
	created := 0
	for notice := range claims {
		if notice.UserID == owner && notice.Amount == 25_50 {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("created %d contributions, want one", created)
	}
	view, err := store.GiftForOwner(ctx, owner, token)
	if err != nil || len(view.Pending) != 1 || view.Total != 0 {
		t.Fatalf("owner pending state: %+v, %v", view, err)
	}
	first := view.Pending[0].ID
	if other, err := store.GiftForGuest(ctx, stranger, token); err != nil || other.Contribution.ID != 0 {
		t.Fatalf("guests can see another contribution: %+v, %v", other, err)
	}
	if err := store.CancelGiftContribution(ctx, stranger, token, first); err != nil {
		t.Fatal(err)
	}
	if notice, err := store.ConfirmGiftContribution(ctx, stranger, token, first); err != nil || notice.UserID != 0 {
		t.Fatalf("unauthorized confirmation: %+v, %v", notice, err)
	}
	if err := store.CancelGiftContribution(ctx, guest, token, first); err != nil {
		t.Fatal(err)
	}
	if notice, err := store.ClaimGiftContribution(ctx, guest, token, 2, 25_50); err != nil || notice.UserID != 0 {
		t.Fatalf("retried message restored a cancelled contribution: %+v, %v", notice, err)
	}
	if notice, err := store.ClaimGiftContribution(ctx, guest, token, 3, 30_00); err != nil || notice.UserID != owner {
		t.Fatalf("corrected contribution: %+v, %v", notice, err)
	}
	if notice, err := store.ConfirmGiftContribution(ctx, owner, token, first); err != nil || notice.UserID != 0 {
		t.Fatalf("cancelled contribution confirmed: %+v, %v", notice, err)
	}

	if err := store.CloseGift(ctx, stranger, token); !errors.Is(err, domain.ErrGiftNotFound) {
		t.Fatalf("unauthorized close: %v", err)
	}
	if err := store.CloseGift(ctx, owner, token); err != nil {
		t.Fatal(err)
	}
	if notice, err := store.ClaimGiftContribution(ctx, stranger, token, 2, 19_00); err != nil || notice.UserID != 0 {
		t.Fatalf("contribution accepted after closure: %+v, %v", notice, err)
	}

	view, err = store.GiftForOwner(ctx, owner, token)
	if err != nil || !view.Closed || len(view.Pending) != 1 || view.Pending[0].ID == first {
		t.Fatalf("closed card: %+v, %v", view, err)
	}
	current := view.Pending[0].ID
	if notice, err := store.ConfirmGiftContribution(ctx, owner, token, current); err != nil || notice.UserID != guest {
		t.Fatalf("confirmation: %+v, %v", notice, err)
	}
	if notice, err := store.ConfirmGiftContribution(ctx, owner, token, current); err != nil || notice.UserID != 0 {
		t.Fatalf("duplicate confirmation: %+v, %v", notice, err)
	}
	if err := store.CancelGiftContribution(ctx, guest, token, current); err != nil {
		t.Fatal(err)
	}
	view, err = store.GiftForOwner(ctx, owner, token)
	if err != nil || view.Total != 30_00 || len(view.Pending) != 0 || len(view.Confirmed) != 1 || view.Confirmed[0].ID != current {
		t.Fatalf("confirmed total: %+v, %v", view, err)
	}
	own, err := store.GiftForGuest(ctx, guest, token)
	if err != nil || !own.Contribution.Received || own.Contribution.Amount != 30_00 {
		t.Fatalf("confirmed guest view: %+v, %v", own, err)
	}
	if err := store.DeleteProfile(ctx, guest); err != nil {
		t.Fatal(err)
	}
	view, err = store.GiftForOwner(ctx, owner, token)
	if err != nil || view.Total != 30_00 || len(view.Confirmed) != 1 || view.Confirmed[0].Name != "" || len(view.Pending) != 0 {
		t.Fatalf("confirmed contribution did not survive anonymously: %+v, %v", view, err)
	}
	own, err = store.GiftForGuest(ctx, guest, token)
	if err != nil || own.Contribution.ID != 0 {
		t.Fatalf("deleted account can still see its contribution: %+v, %v", own, err)
	}
	if err := store.DeleteProfile(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GiftForGuest(ctx, guest, token); !errors.Is(err, domain.ErrGiftNotFound) {
		t.Fatalf("deleted organizer's collection remains: %v", err)
	}
}
