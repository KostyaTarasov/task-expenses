package telegram

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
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
	if _, err := f.h.receipts.UploadStatementPhotos(ctx, 42, [][]byte{img, img}, nil); err != nil {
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

func TestImportStatementBatchThreeImagesCombinedInOrder(t *testing.T) {
	f := newPhotoBot(t)
	f.vision.messages = []llm.Message{
		{Role: "assistant", Content: "01.12, A, 1 GEL, списание"},
		{Role: "assistant", Content: "28.11, B, 2 GEL, списание"},
		{Role: "assistant", Content: "27.11, C, 3 GEL, списание"},
	}
	img := onePixelPNGStatement(t)
	ctx := context.Background()
	if _, err := f.h.receipts.UploadStatementPhotos(ctx, 42, [][]byte{img, img, img}, nil); err != nil {
		t.Fatal(err)
	}
	batch, err := f.h.receipts.ClaimStatementPhotoBatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Photos) != 3 {
		t.Fatalf("в батче %d скринов, ожидалось 3", len(batch.Photos))
	}
	f.h.importStatementBatch(ctx, f.b, batch)
	if f.vision.calls != 3 {
		t.Fatalf("OCR-запросов %d, ожидалось 3", f.vision.calls)
	}
	var seenText string
	for _, req := range f.chat.requests {
		for _, m := range req {
			if m.Role == "user" {
				seenText = m.Content
			}
		}
	}
	iA := strings.Index(seenText, "A")
	iB := strings.Index(seenText, "B")
	iC := strings.Index(seenText, "C")
	if iA < 0 || iB <= iA || iC <= iB {
		t.Fatalf("3 скрина не объединены по порядку: %q", seenText)
	}
	if _, err := f.h.receipts.ClaimStatementPhotoBatch(ctx); err != domain.ErrReceiptNotFound {
		t.Fatalf("батч не завершён: %v", err)
	}
}

func TestImportStatementBatchUsesEnglishProcessingNotice(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	if err := f.store.UpsertUser(ctx, 42, "User"); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetLanguage(ctx, 42, domain.LanguageEnglish); err != nil {
		t.Fatal(err)
	}
	f.vision.text = "28.11, SPAR, 1.15 GEL, debit"
	if _, err := f.h.receipts.UploadStatementPhotos(ctx, 42, [][]byte{onePixelPNGStatement(t)}, nil); err != nil {
		t.Fatal(err)
	}
	batch, err := f.h.receipts.ClaimStatementPhotoBatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.h.importStatementBatch(ctx, f.b, batch)
	f.fake.find(t, "sendMessage", "42", textStatementProcessingEN)
}

type statementWorkerStore struct {
	*memory.Repository
	finished chan domain.PhotoUploadResult
	result   domain.PhotoUploadResult
}

func (s *statementWorkerStore) SaveStatementPhotoResult(_ context.Context, id string, _ int64, result, editToken, currency string) error {
	s.result = domain.PhotoUploadResult{ID: id, Result: result, EditToken: editToken, Currency: currency}
	return nil
}

func (s *statementWorkerStore) FinishStatementPhotoBatch(ctx context.Context, batch domain.StatementPhotoBatch, outcome string) error {
	if err := s.Repository.FinishStatementPhotoBatch(ctx, batch, outcome); err != nil {
		return err
	}
	s.result.Status = outcome
	s.finished <- s.result
	return nil
}

func TestReceiptPhotoWorkerProcessesStatementWithoutReceipts(t *testing.T) {
	f := newPhotoBot(t)
	f.h.queue = nil
	store := &statementWorkerStore{Repository: f.store, finished: make(chan domain.PhotoUploadResult, 1)}
	f.h.WithReceipts(receipt.New(store))
	drafts := &bankReviewFixture{Repository: f.store}
	f.h.service = budget.New(drafts, time.UTC)
	f.vision.text = "01.12, магазин, списание 12.34 RUB"
	f.chat.messages = []llm.Message{{Role: "assistant", Content: "Нужны уточнения"}}
	f.chat.text = `{"operations":[{"tool":"add_expense","args":{"amount":12.34,"currency":"RUB","category":"продукты","spent_at":"2026-12-01","comment":"магазин"}}]}`
	img := onePixelPNGStatement(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	id, err := f.h.receipts.UploadStatementPhotos(ctx, 42, [][]byte{img, img, img}, nil)
	if err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		f.h.RunReceiptPhotoImports(ctx, f.b)
	}()
	defer func() {
		cancel()
		<-exited
	}()
	select {
	case <-ctx.Done():
		t.Fatal("worker did not complete the bank statement")
	case result := <-store.finished:
		if result.ID != id || result.Status != "ready" || !strings.HasPrefix(result.EditToken, "review:") {
			t.Fatalf("unexpected completed bank statement: %+v", result)
		}
		if f.vision.calls != 3 || f.chat.calls != 2 || drafts.owner != 42 || len(drafts.draft.Rows) != 1 {
			t.Fatalf("expected 3 photos, one retry and a draft; processed %d photos, calls %d, owner %d, rows %d", f.vision.calls, f.chat.calls, drafts.owner, len(drafts.draft.Rows))
		}
	}
}
