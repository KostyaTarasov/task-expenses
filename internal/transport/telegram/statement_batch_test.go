package telegram

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func onePixelPNGStatement(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImportStatementBatchCombinesImagesAndFinishes(t *testing.T) {
	f := newPhotoBot(t)
	f.vision.text = "28.11, SPAR, 1.15 GEL, списание"
	img := onePixelPNGStatement(t)
	ctx := context.Background()
	if err := f.h.receipts.UploadStatementPhotos(ctx, 42, [][]byte{img, img}); err != nil {
		t.Fatal(err)
	}
	batch, err := f.h.receipts.ClaimStatementPhotoBatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Photos) != 2 {
		t.Fatalf("в батче %d скринов, ожидалось 2", len(batch.Photos))
	}
	f.h.importStatementBatch(ctx, f.b, batch)
	if f.vision.calls != 2 {
		t.Fatalf("OCR-запросов %d, ожидалось 2 (по каждому скрину)", f.vision.calls)
	}
	var processing int
	f.fake.mu.Lock()
	for _, call := range f.fake.calls {
		if call.method != "sendMessage" {
			continue
		}
		if call.form["text"] == textStatementProcessing {
			processing++
		}
	}
	f.fake.mu.Unlock()
	if processing != 1 {
		t.Fatalf("сообщение о начале обработки %d, ожидалось 1", processing)
	}
	if _, err := f.h.receipts.ClaimStatementPhotoBatch(ctx); err != domain.ErrReceiptNotFound {
		t.Fatalf("батч не завершён: %v", err)
	}
}
