package telegram

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type fakeSpeech struct{ got llm.Audio }

func (f *fakeSpeech) Transcribe(_ context.Context, audio llm.Audio) (string, error) {
	f.got = audio
	return "кофе 350", nil
}

type replyLLM struct {
	mu   sync.Mutex
	asks []string
}

func (f *replyLLM) Chat(_ context.Context, messages []llm.Message, _ []llm.Tool) (llm.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asks = append(f.asks, messages[len(messages)-1].Content)
	return llm.Message{Role: "assistant", Content: "Это расход на кофе?"}, nil
}

func telegramServer(t *testing.T, filePath, content string) (*bot.Bot, *[]string, func()) {
	var mu sync.Mutex
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/getFile"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"file_id":"f1","file_path":"` + filePath + `"}}`))
		case r.URL.Path == "/file/bot123:test/"+filePath:
			_, _ = w.Write([]byte(content))
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("parse Telegram request: %v", err)
			}
			mu.Lock()
			sent = append(sent, r.FormValue("text"))
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	return client, &sent, server.Close
}

func TestHandleTranscribesVoiceAndQuotesIt(t *testing.T) {
	client, sent, stop := telegramServer(t, "voice/file_1.oga", "OggS")
	defer stop()
	expenses := budget.New(memory.New(), time.UTC)
	chat, speech := &replyLLM{}, &fakeSpeech{}
	handler := New(assistant.New(chat, expenses, time.UTC), expenses, slog.New(slog.NewTextHandler(io.Discard, nil))).
		WithMedia(assistant.NewMedia(speech, nil))

	handler.Handle(context.Background(), client, &models.Update{Message: &models.Message{
		From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		Voice: &models.Voice{FileID: "f1", Duration: 3},
	}})

	if string(speech.got.Data) != "OggS" || speech.got.Name != "voice.ogg" {
		t.Fatalf("audio = %+v", speech.got)
	}
	if len(chat.asks) != 1 || chat.asks[0] != "кофе 350" {
		t.Fatalf("agent got %q; want the transcribed text", chat.asks)
	}
	if len(*sent) != 1 || (*sent)[0] != "🎙 «кофе 350»\n\nЭто расход на кофе?\n\n"+textVoiceNotice {
		t.Fatalf("sent = %q", *sent)
	}
}

type visionLLM struct{ images []string }

func (f *visionLLM) Chat(_ context.Context, messages []llm.Message, _ []llm.Tool) (llm.Message, error) {
	f.images = append(f.images, messages[0].Images...)
	return llm.Message{Role: "assistant", Content: "Пятёрочка, итого 500 ₽"}, nil
}

func TestHandleReadsPhotoWithCaption(t *testing.T) {
	client, sent, stop := telegramServer(t, "photos/file_2.jpg", "jpeg")
	defer stop()
	expenses := budget.New(memory.New(), time.UTC)
	chat, vision := &replyLLM{}, &visionLLM{}
	handler := New(assistant.New(chat, expenses, time.UTC), expenses, slog.New(slog.NewTextHandler(io.Discard, nil))).
		WithMedia(assistant.NewMedia(nil, vision))

	handler.Handle(context.Background(), client, &models.Update{Message: &models.Message{
		From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		Photo: []models.PhotoSize{{FileID: "f1", Width: 1280, Height: 960}}, Caption: "Запиши расход за продукты",
	}})

	if len(vision.images) != 1 || vision.images[0] != "data:image/jpeg;base64,anBlZw==" {
		t.Fatalf("vision got %q", vision.images)
	}
	if len(chat.asks) != 1 || !strings.HasPrefix(chat.asks[0], "Запиши расход по фото.\nПодпись пользователя: Запиши расход за продукты\n\n📷") || !strings.HasSuffix(chat.asks[0], "Пятёрочка, итого 500 ₽") {
		t.Fatalf("agent got %q; want the caption and the text from the photo", chat.asks)
	}
	if len(*sent) != 1 || (*sent)[0] != "Это расход на кофе?\n\n"+textPhotoNotice {
		t.Fatalf("sent = %q", *sent)
	}
}

func TestHandleAnswersWhatMediaItUnderstands(t *testing.T) {
	client, sent, stop := telegramServer(t, "", "")
	defer stop()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	private := models.Chat{ID: 42, Type: models.ChatTypePrivate}
	voice := &models.Voice{FileID: "f1", Duration: 3}
	cases := []struct {
		media   *assistant.Media
		message models.Message
		want    string
	}{
		{nil, models.Message{Voice: voice}, textOnlyText},
		{assistant.NewMedia(&fakeSpeech{}, nil), models.Message{Photo: []models.PhotoSize{{FileID: "p1"}}}, textPhotoChoose},
		{assistant.NewMedia(nil, &replyLLM{}), models.Message{Voice: voice}, textTextAndPhoto},
		{assistant.NewMedia(&fakeSpeech{}, &replyLLM{}), models.Message{Sticker: &models.Sticker{}}, textTextVoiceAndPhoto},
		{assistant.NewMedia(nil, &replyLLM{}), models.Message{Document: &models.Document{MimeType: "image/png"}}, textPhotoChoose},
		{assistant.NewMedia(&fakeSpeech{}, nil), models.Message{Voice: &models.Voice{FileID: "f1", Duration: 150}}, textRecordingTooLong},
	}
	for _, c := range cases {
		*sent = nil
		message := c.message
		message.From, message.Chat = &models.User{ID: 42}, private
		New(nil, nil, logger).WithMedia(c.media).Handle(context.Background(), client, &models.Update{Message: &message})
		if len(*sent) != 1 || (*sent)[0] != c.want {
			t.Fatalf("sent = %q; want %q", *sent, c.want)
		}
	}
}

func TestPhotoSizePicksLargestWithinLimits(t *testing.T) {
	sizes := []models.PhotoSize{
		{FileID: "s", Width: 90, Height: 68, FileSize: 1 << 10},
		{FileID: "m", Width: 800, Height: 600, FileSize: 80 << 10},
		{FileID: "l", Width: 1280, Height: 960, FileSize: 200 << 10},
		{FileID: "xl", Width: 2560, Height: 1920, FileSize: 900 << 10},
	}
	if got := photoSize(sizes).FileID; got != "l" {
		t.Fatalf("photoSize = %q; want l", got)
	}
	sizes[2].FileSize = maxPhotoBytes + 1
	if got := photoSize(sizes).FileID; got != "m" {
		t.Fatalf("photoSize = %q; want m when l is too heavy", got)
	}
	if got := photoSize(sizes[3:]).FileID; got != "xl" {
		t.Fatalf("photoSize = %q; want the only size", got)
	}
}

func TestDownloadErrorHidesBotToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getFile") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"result":{"file_id":"f1","file_path":"voice/file_1.oga"}}`))
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			if err := conn.Close(); err != nil {
				t.Errorf("close test connection: %v", err)
			}
		}
	}))
	defer server.Close()
	client, err := bot.New("123:secret", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	_, err = download(context.Background(), client, "f1", maxRecordingBytes)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error = %v; want a failure without the bot token", err)
	}
}

func TestGreetingMentionsOnlyEnabledMedia(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if got := New(nil, nil, logger).greetingText(domain.LanguageRussian); got != greeting {
		t.Fatal("greeting changed without voice and photos")
	}
	voiceOnly := New(nil, nil, logger).WithMedia(assistant.NewMedia(&fakeSpeech{}, nil)).greetingText(domain.LanguageRussian)
	if !strings.Contains(voiceOnly, textGreetingVoice+"\n\n<b>С чего начать</b>") || strings.Contains(voiceOnly, "фото") {
		t.Fatalf("greeting = %q", voiceOnly)
	}
	photoOnly := New(nil, nil, logger).WithMedia(assistant.NewMedia(nil, &intentLLM{})).greetingText(domain.LanguageRussian)
	if !strings.Contains(photoOnly, textGreetingSplit) {
		t.Fatalf("нет подсказки о разделении чека: %q", photoOnly)
	}
}
