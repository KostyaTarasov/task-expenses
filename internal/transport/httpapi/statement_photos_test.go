package httpapi

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUploadStatementPhotosMultiQueuesOneBatch(t *testing.T) {
	repo := memory.New()
	login := auth.New(&memoryTokens{}, nil)
	service := receipt.New(repo)
	handler := NewWithReceipts(budget.New(repo, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), login, "", nil, nil, service)
	img := pngBytes(t)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for i := 0; i < 2; i++ {
		part, err := writer.CreateFormFile("images", "shot.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(img); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/statements/photos", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	session := loginAs(t, handler, login, 7)
	if session != nil {
		req.Header.Set("Authorization", "Bearer "+*session)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("статус %d, body %s", rec.Code, rec.Body.String())
	}
	batch, err := service.ClaimStatementPhotoBatch(context.Background())
	if err != nil || batch.Owner != 7 || len(batch.Photos) != 2 {
		t.Fatalf("батч owner=%d photos=%d err=%v", batch.Owner, len(batch.Photos), err)
	}
}

func TestUploadStatementPhotosThreeImagesOneBatch(t *testing.T) {
	repo := memory.New()
	login := auth.New(&memoryTokens{}, nil)
	service := receipt.New(repo)
	handler := NewWithReceipts(budget.New(repo, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), login, "", nil, nil, service)
	img := image.NewNRGBA(image.Rect(0, 0, 850, 512))
	var encoded bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	if encoded.Len() > receipt.MaxImageBytes || encoded.Len()*3 <= receipt.MaxImageBytes {
		t.Fatalf("неподходящий размер тестового изображения: %d", encoded.Len())
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for i := 0; i < 3; i++ {
		part, err := writer.CreateFormFile("images", "shot.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(encoded.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/statements/photos", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if session := loginAs(t, handler, login, 7); session != nil {
		req.Header.Set("Authorization", "Bearer "+*session)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("статус %d, body %s", rec.Code, rec.Body.String())
	}
	batch, err := service.ClaimStatementPhotoBatch(context.Background())
	if err != nil || len(batch.Photos) != 3 {
		t.Fatalf("один батч photos=%d err=%v", len(batch.Photos), err)
	}
	if _, err := service.ClaimStatementPhotoBatch(context.Background()); err != domain.ErrReceiptNotFound {
		t.Fatalf("создано больше одного батча: %v", err)
	}
}
