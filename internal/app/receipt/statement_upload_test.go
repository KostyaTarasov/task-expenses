package receipt

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func onePixelPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUploadStatementPhotosBatchAndClaim(t *testing.T) {
	repo := memory.New()
	s := New(repo)
	img := onePixelPNG(t)
	if err := s.UploadStatementPhotos(context.Background(), 7, [][]byte{img, img}); err != nil {
		t.Fatal(err)
	}
	batch, err := s.ClaimStatementPhotoBatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if batch.Owner != 7 || len(batch.Photos) != 2 || batch.Photos[0].MIME != "image/png" {
		t.Fatalf("батч = %+v", batch)
	}
	if err := s.FinishStatementPhotoBatch(context.Background(), batch, "partial"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimStatementPhotoBatch(context.Background()); err != domain.ErrReceiptNotFound {
		t.Fatalf("после завершения батч всё ещё в очереди: %v", err)
	}
}

func TestUploadStatementPhotosRejectsBadInput(t *testing.T) {
	repo := memory.New()
	s := New(repo)
	img := onePixelPNG(t)
	if err := s.UploadStatementPhotos(context.Background(), 7, nil); err == nil {
		t.Fatal("пустая загрузка принята")
	}
	if err := s.UploadStatementPhotos(context.Background(), 7, [][]byte{[]byte("not an image")}); err == nil {
		t.Fatal("не-картинка принята")
	}
	if err := s.UploadStatementPhotos(context.Background(), 0, [][]byte{img}); err != domain.ErrUnauthorized {
		t.Fatalf("чужой/невалидный owner: %v", err)
	}
	if err := s.FinishStatementPhotoBatch(context.Background(), domain.StatementPhotoBatch{ID: "x"}, "nope"); err == nil {
		t.Fatal("неверный исход принят")
	}
}

type intentPhotoQueue struct {
	*memory.Repository
	queued []domain.ReceiptPhotoRequest
}

func (q *intentPhotoQueue) QueueReceiptUpload(_ context.Context, job domain.ReceiptPhotoRequest, _ time.Time, _ int) error {
	q.queued = append(q.queued, job)
	return nil
}

func TestUploadIntentPhotoQueuesOnlyKnownIntents(t *testing.T) {
	for _, tc := range []struct {
		intent string
		queued bool
	}{
		{"statement", true},
		{"investments", true},
		{"", false},
		{"split", false},
	} {
		t.Run(tc.intent, func(t *testing.T) {
			repo := &intentPhotoQueue{Repository: memory.New()}
			err := New(repo).UploadIntentPhoto(context.Background(), 7, onePixelPNG(t), tc.intent)
			if tc.queued {
				if err != nil || len(repo.queued) != 1 || repo.queued[0].Intent != tc.intent || repo.queued[0].Owner != 7 || !ValidID(repo.queued[0].ID) {
					t.Fatalf("err=%v queued=%+v", err, repo.queued)
				}
				return
			}
			if !errors.Is(err, domain.ErrValidation) || len(repo.queued) != 0 {
				t.Fatalf("err=%v queued=%+v", err, repo.queued)
			}
		})
	}
}
