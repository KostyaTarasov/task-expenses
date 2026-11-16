//go:build integration

package postgres

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestPostgresFeedbackStorageAndAtomicLimit(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	user := time.Now().UnixNano()
	if err = p.UpsertUser(ctx, user, "Автор предложения"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := p.pool.Exec(ctx, `DELETE FROM feedback WHERE user_id=$1`, user); err != nil {
			t.Error(err)
		}
		if _, err := p.pool.Exec(ctx, `DELETE FROM feedback_intake WHERE user_id=$1`, user); err != nil {
			t.Error(err)
		}
		if _, err := p.pool.Exec(ctx, `DELETE FROM users WHERE telegram_id=$1`, user); err != nil {
			t.Error(err)
		}
	}()
	s := feedback.New(p)
	if state, err := s.Intake(ctx, user); err != nil || state.Active || state.BoundaryID != 0 {
		t.Fatalf("initial intake=%+v err=%v", state, err)
	}
	if err = s.SetIntake(ctx, user, true, 10); err != nil {
		t.Fatal(err)
	}
	restarted := feedback.New(p)
	if state, err := restarted.Intake(ctx, user); err != nil || !state.Active || state.BoundaryID != 10 {
		t.Fatalf("restarted intake=%+v err=%v", state, err)
	}
	if err = s.SetIntake(ctx, user, false, 20); err != nil {
		t.Fatal(err)
	}
	if err = s.SetIntake(ctx, user, true, 15); err != nil {
		t.Fatal(err)
	}
	if state, err := restarted.Intake(ctx, user); err != nil || state.Active || state.BoundaryID != 20 {
		t.Fatalf("stale update changed intake=%+v err=%v", state, err)
	}
	if _, err = p.pool.Exec(ctx, `UPDATE feedback_intake SET updated_at=now()-interval '25 hours' WHERE user_id=$1`, user); err != nil {
		t.Fatal(err)
	}
	if state, err := restarted.Intake(ctx, user); err != nil || state.BoundaryID != 0 {
		t.Fatalf("expired boundary intake=%+v err=%v", state, err)
	}
	if _, err = p.pool.Exec(ctx, `UPDATE feedback_intake SET updated_at=now()-interval '25 hours' WHERE user_id=$1`, user); err != nil {
		t.Fatal(err)
	}
	if err = s.SetIntake(ctx, user, true, 3); err != nil {
		t.Fatal(err)
	}
	if state, err := restarted.Intake(ctx, user); err != nil || !state.Active || state.BoundaryID != 3 {
		t.Fatalf("intake after expired boundary=%+v err=%v", state, err)
	}
	var out bytes.Buffer
	if err = png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	first, err := s.SubmitMessage(ctx, user, 99, "Ошибка", []domain.FeedbackUpload{{Data: out.Bytes()}})
	if err != nil || first.UserName != "Автор предложения" || len(first.Attachments) != 1 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	img, err := s.Image(ctx, first.ID, first.Attachments[0].ID)
	if err != nil || !bytes.Equal(img.Data, out.Bytes()) || img.ContentType != "image/png" {
		t.Fatalf("stored image=%+v err=%v", img, err)
	}
	if _, err = s.Image(ctx, first.ID+1, first.Attachments[0].ID); !errors.Is(err, domain.ErrFeedbackNotFound) {
		t.Fatalf("image escaped parent: %v", err)
	}
	var successes, limited atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.SubmitMessage(ctx, user, int64(i+1), "Ещё идея", nil)
			if err == nil {
				successes.Add(1)
			} else if errors.Is(err, domain.ErrFeedbackRateLimit) {
				limited.Add(1)
			} else {
				t.Errorf("submit=%v", err)
			}
		}(i)
	}
	wg.Wait()
	if successes.Load() != 4 || limited.Load() != 16 {
		t.Fatalf("created=%d limited=%d", successes.Load(), limited.Load())
	}
	again, err := s.SubmitMessage(ctx, user, 99, "Повторная доставка", nil)
	if err != nil || again.ID != first.ID || again.Text != "Ошибка" || len(again.Attachments) != 1 {
		t.Fatalf("idempotency=%+v err=%v", again, err)
	}
	if err = s.SetStatus(ctx, first.ID, "reviewed"); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, 100, 0, "reviewed")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range list.Items {
		if item.ID == first.ID {
			found = true
			if len(item.Attachments) != 1 || item.Attachments[0].Size != out.Len() {
				t.Fatalf("metadata=%+v", item)
			}
		}
	}
	if !found {
		t.Fatalf("feedback not listed: %+v", list)
	}
}
