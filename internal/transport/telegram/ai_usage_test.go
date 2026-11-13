package telegram

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

type fakeVisionOCR struct {
	content string
}

func (f fakeVisionOCR) Chat(ctx context.Context, _ []llm.Message, _ []llm.Tool) (llm.Message, error) {
	_, usage := llm.WithUsage(ctx)
	usage.Calls.Add(1)
	return llm.Message{Role: "assistant", Content: f.content}, nil
}

func TestAIUsageRecordsTextVoicePhotoAndReceiptOCR(t *testing.T) {
	client, _, stop := telegramServer(t, "media/f1", "jpegdata")
	defer stop()

	store := memory.New()
	expenses := budget.New(store, time.UTC)
	chat := fakeVisionOCR{content: "Это расход на кофе?"}
	speech := &fakeSpeech{}
	vision := fakeVisionOCR{
		content: `{"currency":"RUB","date":"2026-11-12","total":"1200","items":[{"id":"1","name":"Пицца","quantity":1,"amount":"1200"}],"complete":true,"unreadable":false}`,
	}
	handler := New(assistant.New(chat, expenses, time.UTC), expenses, slog.New(slog.NewTextHandler(io.Discard, nil))).
		WithMedia(assistant.NewMedia(speech, vision)).
		WithPanel(auth.New(photoLoginRepo{}, nil), "https://example.com").
		WithReceipts(receipt.New(store).WithLocation(time.UTC)).
		WithAIUsage(store)

	ctx := context.Background()
	handler.Handle(ctx, client, &models.Update{Message: &models.Message{
		ID: 1, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		Text: "кофе 350",
	}})
	handler.Handle(ctx, client, &models.Update{Message: &models.Message{
		ID: 2, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		Voice: &models.Voice{FileID: "f1", Duration: 3},
	}})
	handler.Handle(ctx, client, &models.Update{Message: &models.Message{
		ID: 3, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		Photo:   []models.PhotoSize{{FileID: "f1", Width: 800, Height: 600, FileSize: 1000}},
		Caption: "расход кафе",
	}})
	handler.Handle(ctx, client, &models.Update{Message: &models.Message{
		ID: 4, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		Photo:   []models.PhotoSize{{FileID: "f1", Width: 800, Height: 600, FileSize: 1000}},
		Caption: "раздели чек",
	}})

	events := store.AIUsageEvents()
	if len(events) != 4 {
		t.Fatalf("expected 4 usage events, got %d: %+v", len(events), events)
	}
	wantKinds := []domain.AIUsageKind{
		domain.AIUsageText,
		domain.AIUsageVoice,
		domain.AIUsagePhoto,
		domain.AIUsageReceiptOCR,
	}
	for i, want := range wantKinds {
		if events[i].UserID != 42 || events[i].Kind != want || !events[i].Succeeded || events[i].Calls < 1 {
			t.Fatalf("event[%d] = %+v, want kind=%s succeeded=true", i, events[i], want)
		}
	}
}
