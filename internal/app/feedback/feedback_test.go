package feedback_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func screenshot(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestFeedbackValidatesTextAndActualImages(t *testing.T) {
	s := feedback.New(memory.New())
	bigPixels := append([]byte{}, screenshot(t)...)
	binary.BigEndian.PutUint32(bigPixels[16:20], 10000)
	binary.BigEndian.PutUint32(bigPixels[20:24], 10000)
	binary.BigEndian.PutUint32(bigPixels[29:33], crc32.ChecksumIEEE(bigPixels[12:29]))
	for name, in := range map[string]struct {
		text   string
		images []domain.FeedbackUpload
	}{
		"empty":                   {},
		"long_text":               {text: strings.Repeat("я", feedback.MaxTextRunes+1)},
		"too_many_images":         {images: make([]domain.FeedbackUpload, feedback.MaxImages+1)},
		"html_disguised_as_image": {images: []domain.FeedbackUpload{{Data: []byte("<svg onload='alert(1)'></svg>")}}},
		"too_large":               {images: []domain.FeedbackUpload{{Data: make([]byte, feedback.MaxImageBytes+1)}}},
		"too_many_pixels":         {images: []domain.FeedbackUpload{{Data: bigPixels}}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := s.Submit(context.Background(), 1, in.text, in.images); !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("validation error = %v", err)
			}
		})
	}
	if _, err := s.Submit(context.Background(), 0, "hello", nil); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("invalid user error = %v", err)
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	if mime, err := feedback.ValidateImage(jpg.Bytes()); err != nil || mime != "image/jpeg" {
		t.Fatalf("JPEG = %q,%v", mime, err)
	}
	item, err := s.Submit(context.Background(), 1, "  Исправьте ошибку  ", []domain.FeedbackUpload{{Data: screenshot(t)}})
	if err != nil || item.Text != "Исправьте ошибку" || item.Status != "new" || len(item.Attachments) != 1 || item.Attachments[0].ContentType != "image/png" {
		t.Fatalf("item = %+v, err = %v", item, err)
	}
	data, err := json.Marshal(item)
	if err != nil || bytes.Contains(data, []byte("iVBOR")) {
		t.Fatalf("image bytes leaked into metadata: %s, err=%v", data, err)
	}
}

func TestFeedbackRateLimitAndIdempotencyAreAtomic(t *testing.T) {
	s := feedback.New(memory.New())
	ctx := context.Background()
	var created, limited atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.SubmitMessage(ctx, 1, int64(i+1), "Идея", nil)
			if err == nil {
				created.Add(1)
			} else if errors.Is(err, domain.ErrFeedbackRateLimit) {
				limited.Add(1)
			} else {
				t.Errorf("submit: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if created.Load() != 5 || limited.Load() != 15 {
		t.Fatalf("created=%d limited=%d", created.Load(), limited.Load())
	}
	created.Store(0)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item, err := s.SubmitMessage(ctx, 2, 99, "Одна идея", nil)
			if err != nil {
				t.Errorf("idempotent submit: %v", err)
				return
			}
			if item.Text != "Одна идея" {
				t.Errorf("item=%+v", item)
			}
			created.Add(1)
		}()
	}
	wg.Wait()
	list, err := s.List(ctx, 25, 0, "")
	if created.Load() != 20 || err != nil || list.TotalCount != 6 {
		t.Fatalf("retries=%d total=%d err=%v", created.Load(), list.TotalCount, err)
	}
}

func TestFeedbackListStatusAndPrivateAttachmentBinding(t *testing.T) {
	ctx := context.Background()
	s := feedback.New(memory.New())
	img := screenshot(t)
	first, err := s.Submit(ctx, 1, "Первое", []domain.FeedbackUpload{{Data: img}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Submit(ctx, 1, "Второе", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetStatus(ctx, first.ID, "reviewed"); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, 1, 0, "new")
	if err != nil || list.TotalCount != 1 || len(list.Items) != 1 || list.Items[0].ID != second.ID {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if _, err = s.Image(ctx, second.ID, first.Attachments[0].ID); !errors.Is(err, domain.ErrFeedbackNotFound) {
		t.Fatalf("wrong parent image: %v", err)
	}
	got, err := s.Image(ctx, first.ID, first.Attachments[0].ID)
	if err != nil || !bytes.Equal(got.Data, img) {
		t.Fatalf("image differs: %v", err)
	}
	got.Data[0] = 0
	again, err := s.Image(ctx, first.ID, first.Attachments[0].ID)
	if err != nil || !bytes.Equal(again.Data, img) {
		t.Fatalf("caller can mutate stored image: %v", err)
	}
	if err = s.SetStatus(ctx, first.ID, "unknown"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("invalid status=%v", err)
	}
	if _, err = s.List(ctx, 101, 0, ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unbounded list=%v", err)
	}
}

func TestFeedbackNewCountTracksReviewedAndReopenedItems(t *testing.T) {
	ctx := context.Background()
	s := feedback.New(memory.New())
	check := func(want int64) {
		t.Helper()
		if got, err := s.CountNew(ctx); err != nil || got != want {
			t.Fatalf("new count=%d want=%d err=%v", got, want, err)
		}
	}
	check(0)
	first, err := s.SubmitMessage(ctx, 1, 10, "Первое", []domain.FeedbackUpload{{Data: screenshot(t)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitMessage(ctx, 2, 20, "Второе", nil); err != nil {
		t.Fatal(err)
	}
	check(2)
	if _, err := s.SubmitMessage(ctx, 1, 10, "Повтор отправки", nil); err != nil {
		t.Fatal(err)
	}
	check(2)
	if err := s.SetStatus(ctx, first.ID, "reviewed"); err != nil {
		t.Fatal(err)
	}
	check(1)
	if err := s.SetStatus(ctx, first.ID, "new"); err != nil {
		t.Fatal(err)
	}
	check(2)
}

func TestFeedbackIntakePersistsAcrossServiceRestartAndIgnoresStaleUpdates(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	service := feedback.New(store)
	if state, err := service.Intake(ctx, 1); err != nil || state.Active || state.BoundaryID != 0 {
		t.Fatalf("initial=%+v err=%v", state, err)
	}
	if err := service.SetIntake(ctx, 1, true, 10); err != nil {
		t.Fatal(err)
	}
	restarted := feedback.New(store)
	if state, err := restarted.Intake(ctx, 1); err != nil || !state.Active || state.BoundaryID != 10 {
		t.Fatalf("restart=%+v err=%v", state, err)
	}
	if err := restarted.SetIntake(ctx, 1, false, 20); err != nil {
		t.Fatal(err)
	}
	if err := restarted.SetIntake(ctx, 1, true, 15); err != nil {
		t.Fatal(err)
	}
	if state, err := service.Intake(ctx, 1); err != nil || state.Active || state.BoundaryID != 20 {
		t.Fatalf("stale=%+v err=%v", state, err)
	}
	if state, err := service.Intake(ctx, 2); err != nil || state.Active || state.BoundaryID != 0 {
		t.Fatalf("another user=%+v err=%v", state, err)
	}
	if _, err := service.Intake(ctx, 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("bad user=%v", err)
	}
	for _, input := range []struct{ user, id int64 }{{0, 1}, {1, -1}} {
		if err := service.SetIntake(ctx, input.user, true, input.id); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("bad input=%+v err=%v", input, err)
		}
	}
}
