package receipt

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"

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
