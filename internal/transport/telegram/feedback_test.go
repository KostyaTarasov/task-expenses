package telegram

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type feedbackBot struct {
	handler *Handler
	client  *bot.Bot
	chat    *replyLLM
	fake    *fakeTelegram
	service *feedback.Service
	store   *memory.Repository
}

func newFeedbackBot(t *testing.T) *feedbackBot {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	fake := &fakeTelegram{forbidden: map[string]bool{}, broken: map[string]bool{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getFile"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"ok":true,"result":{"file_id":"shot","file_path":"shot.png"}}`)
		case strings.HasPrefix(r.URL.Path, "/file/"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(encoded.Bytes())
		default:
			fake.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	store := memory.New()
	service := feedback.New(store)
	expenses := budget.New(store, time.UTC)
	chat := &replyLLM{}
	handler := New(assistant.New(chat, expenses, time.UTC), expenses, slog.New(slog.NewTextHandler(io.Discard, nil))).WithFeedback(service).WithMedia(assistant.NewMedia(nil, chat))
	return &feedbackBot{handler: handler, client: client, chat: chat, fake: fake, service: service, store: store}
}

func (f *feedbackBot) message(id int, userID int64, text string, photo bool) {
	m := &models.Message{ID: id, From: &models.User{ID: userID, FirstName: fmt.Sprintf("User %d", userID)}, Chat: models.Chat{ID: userID, Type: models.ChatTypePrivate}, Text: text}
	if photo {
		m.Photo = []models.PhotoSize{{FileID: "shot", Width: 2, Height: 2}}
		m.Caption = text
		m.Text = ""
	}
	f.handler.Handle(context.Background(), f.client, &models.Update{Message: m})
}

func TestFeedbackSavesTextAndScreenshotWithoutLLMOrBroadcast(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 7, buttonFeedback, false)
	f.message(2, 7, "Предлагаю добавить поиск", false)
	f.message(3, 7, "Кнопка пропала", true)
	f.message(4, 7, buttonFeedbackSend, false)
	f.message(4, 7, buttonFeedbackSend, false)
	list, err := f.service.List(context.Background(), 25, 0, "")
	if err != nil || len(list.Items) != 1 || list.Items[0].Text != "Предлагаю добавить поиск\nКнопка пропала" || list.Items[0].UserID != 7 || len(list.Items[0].Attachments) != 1 {
		t.Fatalf("feedback=%+v, err=%v", list, err)
	}
	if len(f.chat.asks) != 0 {
		t.Fatalf("feedback reached LLM: %v", f.chat.asks)
	}
	if f.fake.sentTo("1") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("feedback notified other users")
	}
	f.fake.find(t, "sendMessage", "7", "Предложение сохранено для администратора")
	f.handler.feedbackDrafts.mu.Lock()
	defer f.handler.feedbackDrafts.mu.Unlock()
	if f.handler.feedbackDrafts.bytes != 0 || len(f.handler.feedbackDrafts.drafts) != 0 {
		t.Fatal("submitted draft retained bytes")
	}
}

func TestFeedbackDraftsAreIsolatedAndCancellationDoesNotRecordExpenses(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 7, buttonFeedback, false)
	f.message(1, 8, buttonFeedback, false)
	f.message(2, 7, "кофе 350", false)
	f.message(2, 8, "Предлагаю тёмную тему", false)
	f.message(3, 7, buttonFeedbackCancel, false)
	f.message(3, 8, buttonFeedbackSend, false)
	list, err := f.service.List(context.Background(), 25, 0, "")
	if err != nil || len(list.Items) != 1 || list.Items[0].UserID != 8 || list.Items[0].Text != "Предлагаю тёмную тему" {
		t.Fatalf("isolation: %+v err=%v", list, err)
	}
	if len(f.chat.asks) != 0 {
		t.Fatalf("feedback reached LLM: %v", f.chat.asks)
	}
}

func TestExpiredFeedbackPhotoDoesNotReachVisionOrLLM(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 7, buttonFeedback, false)
	f.message(2, 7, "Не работает кнопка", true)
	s := f.handler.feedbackDrafts
	s.mu.Lock()
	entry := s.drafts[7]
	entry.until = time.Now().Add(-time.Second)
	s.drafts[7] = entry
	s.mu.Unlock()
	f.message(3, 7, "новый скриншот", true)
	if len(f.chat.asks) != 0 {
		t.Fatalf("expired photo reached LLM: %v", f.chat.asks)
	}
	f.fake.find(t, "sendMessage", "7", "Режим предложения завершился")
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bytes != 0 || len(s.drafts) != 0 {
		t.Fatal("expired draft retained bytes")
	}
}

func TestFeedbackAlbumAddsAllPhotosAndRejectsFourth(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 7, buttonFeedback, false)
	var wg sync.WaitGroup
	for i := 2; i < 5; i++ {
		wg.Add(1)
		go func(id int) { defer wg.Done(); f.message(id, 7, "", true) }(i)
	}
	wg.Wait()
	f.message(5, 7, "", true)
	f.message(6, 7, buttonFeedbackSend, false)
	list, err := f.service.List(context.Background(), 25, 0, "")
	if err != nil || len(list.Items) != 1 || len(list.Items[0].Attachments) != 3 {
		t.Fatalf("album=%+v err=%v", list, err)
	}
	f.fake.find(t, "sendMessage", "7", "Последний не добавлен")
	if len(f.chat.asks) != 0 {
		t.Fatal("album reached LLM")
	}
}

func TestFeedbackGlobalMemoryLimitDoesNotAcceptLastMessage(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 7, buttonFeedback, false)
	s := f.handler.feedbackDrafts
	s.mu.Lock()
	s.bytes = maxFeedbackMemory
	s.mu.Unlock()
	f.message(2, 7, "подпись к скриншоту", true)
	f.fake.find(t, "sendMessage", "7", "недостаточно места")
	s.mu.Lock()
	draft := s.drafts[7].draft
	s.mu.Unlock()
	draft.mu.Lock()
	defer draft.mu.Unlock()
	if draft.text != "" || len(draft.uploads) != 0 {
		t.Fatal("rejected screenshot partially changed draft")
	}
}

func TestDelayedFeedbackAlbumDoesNotReachLLMAfterSendCancelOrExpiry(t *testing.T) {
	for _, end := range []string{buttonFeedbackSend, buttonFeedbackCancel, "/menu", "expired"} {
		t.Run(end, func(t *testing.T) {
			f := newFeedbackBot(t)
			f.message(1, 7, buttonFeedback, false)
			f.message(2, 7, "Проблема с кнопкой", false)
			if end == "expired" {
				s := f.handler.feedbackDrafts
				s.mu.Lock()
				entry := s.drafts[7]
				entry.until = time.Now().Add(-time.Second)
				s.drafts[7] = entry
				s.mu.Unlock()
			} else {
				f.message(10, 7, end, false)
			}
			f.message(3, 7, "", true)
			f.message(4, 7, "", true)
			f.message(5, 7, "отложенная подпись", true)
			if len(f.chat.asks) != 0 {
				t.Fatalf("delayed media reached LLM: %v", f.chat.asks)
			}
		})
	}
}

type failedFeedbackResponse struct {
	feedback.Repository
	messageIDs []int64
}

func (r *failedFeedbackResponse) CreateFeedback(ctx context.Context, in domain.CreateFeedback, limit int) (domain.Feedback, error) {
	r.messageIDs = append(r.messageIDs, in.MessageID)
	created, err := r.Repository.CreateFeedback(ctx, in, limit)
	if len(r.messageIDs) == 1 && err == nil {
		return domain.Feedback{}, fmt.Errorf("connection lost after commit")
	}
	return created, err
}

func TestFeedbackRetryKeepsSubmissionIDAfterUncertainSave(t *testing.T) {
	f := newFeedbackBot(t)
	repo := &failedFeedbackResponse{Repository: f.store}
	f.handler.WithFeedback(feedback.New(repo))
	f.message(1, 7, buttonFeedback, false)
	f.message(2, 7, "Пропала кнопка", false)
	f.message(3, 7, buttonFeedbackSend, false)
	f.message(4, 7, "Новый текст не должен менять отправленное", false)
	f.message(5, 7, buttonFeedbackSend, false)
	if len(repo.messageIDs) != 2 || repo.messageIDs[0] != 3 || repo.messageIDs[1] != 3 {
		t.Fatalf("submission IDs=%v", repo.messageIDs)
	}
	list, err := f.service.List(context.Background(), 25, 0, "")
	if err != nil || len(list.Items) != 1 || list.Items[0].Text != "Пропала кнопка" {
		t.Fatalf("retried feedback=%+v err=%v", list, err)
	}
	if len(f.chat.asks) != 0 {
		t.Fatal("failed feedback reached LLM")
	}
}

func TestFeedbackDoesNotInterceptFinancialCancellationOutsideDraft(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 7, "Отмена", false)
	if len(f.chat.asks) != 1 || f.chat.asks[0] != "Отмена" {
		t.Fatalf("financial cancellation intercepted: %v", f.chat.asks)
	}
	s := f.handler.feedbackDrafts
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.drafts) != 0 || len(s.receipts) != 0 || len(s.expired) != 0 {
		t.Fatal("inactive cancellation allocated feedback state")
	}
}

func (f *feedbackBot) restart(service *feedback.Service) {
	expenses := budget.New(f.store, time.UTC)
	f.handler = New(assistant.New(f.chat, expenses, time.UTC), expenses, slog.New(slog.NewTextHandler(io.Discard, nil))).WithFeedback(service).WithMedia(assistant.NewMedia(nil, f.chat))
}

func TestFeedbackRestartRetainsGuardUntilExplicitExit(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 7, buttonFeedback, false)
	f.message(2, 7, "Ошибка кнопки", false)
	f.restart(f.service)
	f.message(3, 7, "Скриншот после перезапуска", true)
	f.message(4, 7, "Ещё текст ошибки", false)
	if len(f.chat.asks) != 0 {
		t.Fatalf("lost draft reached vision/LLM: %v", f.chat.asks)
	}
	f.message(5, 7, "/menu", false)
	f.restart(f.service)
	f.message(3, 7, "Поздний скриншот", true)
	if len(f.chat.asks) != 0 {
		t.Fatalf("old media reached vision after menu and restart: %v", f.chat.asks)
	}
	f.message(6, 7, "кофе 350", false)
	if len(f.chat.asks) != 1 {
		t.Fatalf("ordinary accounting not restored: %v", f.chat.asks)
	}
}

func TestFeedbackRestartRetainsBoundaryAfterSendAndCancel(t *testing.T) {
	for _, end := range []string{buttonFeedbackSend, buttonFeedbackCancel} {
		t.Run(end, func(t *testing.T) {
			f := newFeedbackBot(t)
			f.message(1, 7, buttonFeedback, false)
			f.message(2, 7, "Отзыв с багом", false)
			f.message(10, 7, end, false)
			f.restart(f.service)
			f.message(3, 7, "Поздний скриншот", true)
			f.message(4, 7, "Поздняя подпись", false)
			if len(f.chat.asks) != 0 {
				t.Fatalf("late media reached vision after restart: %v", f.chat.asks)
			}
			f.message(11, 7, "кофе 350", false)
			if len(f.chat.asks) != 1 {
				t.Fatalf("ordinary accounting not restored: %v", f.chat.asks)
			}
		})
	}
}

type failingFeedbackIntake struct {
	feedback.Repository
	readError  bool
	writeError bool
}

func (r *failingFeedbackIntake) FeedbackIntake(ctx context.Context, userID int64) (domain.FeedbackIntake, error) {
	if r.readError {
		return domain.FeedbackIntake{}, fmt.Errorf("database unavailable")
	}
	return r.Repository.FeedbackIntake(ctx, userID)
}

func (r *failingFeedbackIntake) SetFeedbackIntake(ctx context.Context, userID int64, active bool, messageID int64) error {
	if r.writeError {
		return fmt.Errorf("database unavailable")
	}
	return r.Repository.SetFeedbackIntake(ctx, userID, active, messageID)
}

func TestFeedbackStorageFailureDoesNotRouteDataIntoAccounting(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 7, buttonFeedback, false)
	repo := &failingFeedbackIntake{Repository: f.store, readError: true}
	f.restart(feedback.New(repo))
	f.message(2, 7, "Снимок ошибки", true)
	if len(f.chat.asks) != 0 {
		t.Fatal("database error routed feedback photo to vision")
	}
	repo.readError = false
	repo.writeError = true
	f.message(3, 7, "/menu", false)
	f.message(4, 7, "Ещё описание ошибки", false)
	if len(f.chat.asks) != 0 {
		t.Fatal("failed mode exit routed feedback text to LLM")
	}
	repo.writeError = false
	f.message(5, 7, "/menu", false)
	f.message(6, 7, "кофе 350", false)
	if len(f.chat.asks) != 1 {
		t.Fatalf("mode did not close: %v", f.chat.asks)
	}
}

func TestFeedbackCancelAfterUncertainSaveDoesNotClaimDeletedSubmission(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.WithFeedback(feedback.New(&failedFeedbackResponse{Repository: f.store}))
	f.message(1, 7, buttonFeedback, false)
	f.message(2, 7, "Ошибка кнопки", false)
	f.message(3, 7, buttonFeedbackSend, false)
	f.message(4, 7, buttonFeedbackCancel, false)
	f.fake.find(t, "sendMessage", "7", "могло сохраниться у администратора")
	list, err := f.service.List(context.Background(), 25, 0, "")
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("uncertain save lost: %+v err=%v", list, err)
	}
}

func TestEnglishFeedbackButtonsWork(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.service = budget.New(f.store, time.UTC).WithLanguage(f.store)
	if err := f.store.SetLanguage(context.Background(), 7, domain.LanguageEnglish); err != nil {
		t.Fatal(err)
	}
	f.message(1, 7, buttonFeedback, false)
	f.fake.find(t, "sendMessage", "7", "Send suggestion")
	f.message(2, 7, "Dark theme please", false)
	f.message(3, 7, buttonFeedbackCancelEN, false)
	f.fake.find(t, "sendMessage", "7", "Suggestion canceled")
	f.message(4, 7, buttonFeedback, false)
	f.message(5, 7, "Dark theme please", false)
	f.message(6, 7, buttonFeedbackSendEN, false)
	f.fake.find(t, "sendMessage", "7", "The suggestion is saved for the admin")
	if list, err := f.service.List(context.Background(), 25, 0, ""); err != nil || len(list.Items) != 1 {
		t.Fatalf("list = %+v err=%v", list, err)
	}
}

func TestNotificationsScreenUsesInlineToggle(t *testing.T) {
	f := newFeedbackBot(t)
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, notifShowCallback)
	screen := f.fake.find(t, "sendMessage", "7", "")
	markup := screen.form["reply_markup"]
	if !strings.Contains(markup, notifPrefix) || strings.Contains(markup, `"keyboard"`) {
		t.Fatalf("notifications screen markup = %s", markup)
	}
}
