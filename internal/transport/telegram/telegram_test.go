package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestHandleIgnoresGroupMessages(t *testing.T) {
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requestCount++
	}))
	defer server.Close()

	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	handler := New(nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	handler.Handle(context.Background(), client, &models.Update{Message: &models.Message{
		From: &models.User{ID: 42},
		Chat: models.Chat{ID: -100, Type: models.ChatTypeGroup},
		Text: "hello",
	}})

	if requestCount != 0 {
		t.Fatalf("Telegram API called %d times for a group message", requestCount)
	}
}

func TestNextMessageChunkDoesNotSplitUTF8Runes(t *testing.T) {
	message := strings.Repeat("я", 4095) + "ё" + strings.Repeat("а", 20)
	part, rest := nextMessageChunk(message)

	if !utf8.ValidString(part) || !utf8.ValidString(rest) {
		t.Fatal("split produced invalid UTF-8")
	}
	if got := utf8.RuneCountInString(part); got != 4096 {
		t.Fatalf("first chunk has %d runes, want 4096", got)
	}
	if part+rest != message {
		t.Fatal("split changed the original message")
	}
}

func TestNextMessageChunkPrefersNewline(t *testing.T) {
	message := strings.Repeat("а", 4094) + "\nследующая строка"
	part, rest := nextMessageChunk(message)

	if !strings.HasSuffix(part, "\n") || !strings.HasPrefix(rest, "следующая") {
		t.Fatalf("chunks do not preserve newline boundary: part suffix=%q, rest=%q", part[len(part)-1:], rest)
	}
}

func TestRetryText(t *testing.T) {
	cases := map[time.Duration]string{
		0:                       "через минуту",
		1500 * time.Millisecond: "через 2 секунды",
		21 * time.Second:        "через 21 секунду",
		45 * time.Second:        "через 45 секунд",
		61 * time.Second:        "через 2 минуты",
		5 * time.Minute:         "через 5 минут",
		11 * time.Minute:        "через 11 минут",
		90 * time.Minute:        "через 2 часа",
	}
	for wait, want := range cases {
		err := fmt.Errorf("обёртка: %w", &llm.RateLimitError{RetryAfter: wait})
		if got := retryText(err); got != want {
			t.Fatalf("retryText(%v) = %q; want %q", wait, got, want)
		}
	}
	if got := retryText(llm.ErrRateLimited); got != "через минуту" {
		t.Fatalf("plain error = %q", got)
	}
}

func TestAIFailureRepliesToOriginalMessage(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{name: "суточный лимит", err: llm.ErrDailyLimit, want: "Суточный лимит"},
		{name: "перегрузка", err: llm.ErrRateLimited, want: "Все модели ИИ сейчас перегружены"},
		{name: "сбой сервиса", err: errors.New("unavailable"), want: "Сервис сейчас недоступен"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPhotoBot(t)
			f.chat.err = tc.err
			f.message(123, "кофе 350", false)
			call := f.fake.find(t, "sendMessage", "42", "Ничего не записано.")
			var reply models.ReplyParameters
			if err := json.Unmarshal([]byte(call.form["reply_parameters"]), &reply); err != nil {
				t.Fatal(err)
			}
			if reply.MessageID != 123 || !reply.AllowSendingWithoutReply || !strings.Contains(call.form["text"], tc.want) {
				t.Fatalf("неожиданный ответ: %+v, %q", reply, call.form["text"])
			}
		})
	}
}

func TestSendPanelUsesButtonAndFallsBackToText(t *testing.T) {
	var markups, texts, previews []string
	reject := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse Telegram request: %v", err)
		}
		markups = append(markups, r.FormValue("reply_markup"))
		texts = append(texts, r.FormValue("text"))
		previews = append(previews, r.FormValue("link_preview_options"))
		w.Header().Set("Content-Type", "application/json")
		if reject && r.FormValue("reply_markup") != "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: wrong HTTP URL"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	handler := New(nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	link := "http://34.59.137.125:8080/api/auth/login?token=abc"

	handler.sendPanel(context.Background(), client, 1, "Ссылка для входа", link, "")
	if len(texts) != 2 || !strings.Contains(markups[0], `"url":"`+link+`"`) || !strings.Contains(markups[0], "Открыть панель") || !strings.HasSuffix(texts[1], link) {
		t.Fatalf("markups = %q, texts = %q; want button first, then text fallback", markups, texts)
	}
	if !strings.Contains(previews[1], `"is_disabled":true`) {
		t.Fatalf("text fallback keeps link preview: %q", previews[1])
	}

	markups, texts, reject = nil, nil, false
	handler.sendPanel(context.Background(), client, 1, "Ссылка для входа", link, "")
	if len(texts) != 1 || texts[0] != "Ссылка для входа" || !strings.Contains(markups[0], link) {
		t.Fatalf("markups = %q, texts = %q; want a single message with the button", markups, texts)
	}

	markups, texts = nil, nil
	handler.sendPanel(context.Background(), client, 1, "Ссылка для входа", link, "https://budget.example/")
	if len(texts) != 1 || !strings.Contains(markups[0], `"web_app":{"url":"https://budget.example/"}`) || strings.Contains(markups[0], link) {
		t.Fatalf("markups = %q; want only the mini app button", markups)
	}
}

func TestInviteLocksReleasedWithoutBreakingWaiters(t *testing.T) {
	h := &Handler{}
	release := h.inviteLock(7)
	started := make(chan struct{})
	done := make(chan struct{})
	go func() { close(started); unlock := h.inviteLock(7); unlock(); close(done) }()
	<-started
	select {
	case <-done:
		t.Fatal("waiter bypassed active lock")
	default:
	}
	release()
	<-done
	for i := int64(0); i < 1000; i++ {
		unlock := h.inviteLock(i)
		unlock()
	}
	h.invitesMu.Lock()
	defer h.invitesMu.Unlock()
	if len(h.inviteLocks) != 0 {
		t.Fatalf("retained locks: %d", len(h.inviteLocks))
	}
}
