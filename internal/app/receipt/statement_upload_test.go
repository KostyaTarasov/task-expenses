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
	account := int64(5)
	if _, err := s.UploadStatementPhotos(context.Background(), 7, [][]byte{img, img}, &account); err != nil {
		t.Fatal(err)
	}
	batch, err := s.ClaimStatementPhotoBatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if batch.Owner != 7 || len(batch.Photos) != 2 || batch.Photos[0].MIME != "image/png" || batch.AccountID == nil || *batch.AccountID != account {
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
	if _, err := s.UploadStatementPhotos(context.Background(), 7, nil, nil); err == nil {
		t.Fatal("пустая загрузка принята")
	}
	if _, err := s.UploadStatementPhotos(context.Background(), 7, [][]byte{[]byte("not an image")}, nil); err == nil {
		t.Fatal("не-картинка принята")
	}
	if _, err := s.UploadStatementPhotos(context.Background(), 0, [][]byte{img}, nil); err != domain.ErrUnauthorized {
		t.Fatalf("чужой/невалидный owner: %v", err)
	}
	if err := s.FinishStatementPhotoBatch(context.Background(), domain.StatementPhotoBatch{ID: "x"}, "nope"); err == nil {
		t.Fatal("неверный исход принят")
	}
}

type intentPhotoQueue struct {
	*memory.Repository
	queued  []domain.ReceiptPhotoRequest
	results map[string]domain.PhotoUploadResult
}

func (q *intentPhotoQueue) QueueReceiptUpload(_ context.Context, job domain.ReceiptPhotoRequest, _ time.Time, _ int) error {
	q.queued = append(q.queued, job)
	return nil
}

func (q *intentPhotoQueue) SaveReceiptPhotoResult(_ context.Context, id string, _ int64, result, editToken, currency string) error {
	if q.results == nil {
		q.results = map[string]domain.PhotoUploadResult{}
	}
	saved := q.results[id]
	saved.ID, saved.Status, saved.Result, saved.EditToken, saved.Currency = id, "ready", result, editToken, currency
	q.results[id] = saved
	return nil
}

func (q *intentPhotoQueue) ReceiptPhotoResult(_ context.Context, id string, _ int64) (domain.PhotoUploadResult, error) {
	result, ok := q.results[id]
	if !ok {
		return domain.PhotoUploadResult{}, domain.ErrReceiptNotFound
	}
	return result, nil
}

func TestUploadIntentPhotoKeepsAccountAndResult(t *testing.T) {
	repo := &intentPhotoQueue{Repository: memory.New()}
	service := New(repo)
	account := int64(5)
	id, err := service.UploadIntentPhoto(context.Background(), 7, onePixelPNG(t), "investments", &account)
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.queued) != 1 || repo.queued[0].AccountID == nil || *repo.queued[0].AccountID != account {
		t.Fatalf("queued = %+v", repo.queued)
	}
	if err := service.SavePhotoResult(context.Background(), id, 7, "Готово", "token", "USD"); err != nil {
		t.Fatal(err)
	}
	result, err := service.PhotoResult(context.Background(), id, 7)
	if err != nil || result.Result != "Готово" || result.EditToken != "token" || result.Currency != "USD" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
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
			_, err := New(repo).UploadIntentPhoto(context.Background(), 7, onePixelPNG(t), tc.intent, nil)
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
