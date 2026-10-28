package telegram

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

func feedbackAdminClick(f *feedbackBot, userID, chatID int64, chatType models.ChatType, data string) {
	f.handler.Handle(context.Background(), f.client, &models.Update{CallbackQuery: &models.CallbackQuery{
		ID: "admin-click", Data: data, From: models.User{ID: userID},
		Message: models.MaybeInaccessibleMessage{Message: &models.Message{Chat: models.Chat{ID: chatID, Type: chatType}}},
	}})
}

func TestAdminFeedbackListsNewSubmissionsWithoutOpeningIntakeOrNotifyingUsers(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.WithPanel(auth.New(nil, map[int64]struct{}{42: {}}), "")
	for i := 0; i < 7; i++ {
		if err := f.store.UpsertUser(context.Background(), int64(i+100), fmt.Sprintf("Автор %d", i)); err != nil {
			t.Fatal(err)
		}
		item, err := f.service.Submit(context.Background(), int64(i+100), fmt.Sprintf("Обращение %d", i), nil)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := f.service.SetStatus(context.Background(), item.ID, "reviewed"); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.message(1, 42, buttonFeedback+" (6)", false)
	page := f.fake.find(t, "sendMessage", "42", "новые: 6")
	if strings.Contains(page.form["text"], "Опишите идею") || strings.Contains(page.form["text"], "Обращение 0") || strings.Contains(page.form["text"], "Обращение 1") || !strings.Contains(page.form["text"], "Обращение 6") || !strings.Contains(page.form["reply_markup"], "fb:list:5") {
		t.Fatalf("wrong first page: %+v", page.form)
	}
	state, err := f.service.Intake(context.Background(), 42)
	if err != nil || state.Active {
		t.Fatalf("admin opened submission intake: %+v %v", state, err)
	}
	feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, "fb:list:5")
	f.fake.find(t, "sendMessage", "42", "Обращение 1")
	if len(f.chat.asks) != 0 {
		t.Fatal("admin inbox reached the model")
	}
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	for _, call := range f.fake.calls {
		if call.method == "sendMessage" && call.form["chat_id"] != "42" {
			t.Fatalf("notification sent to another user: %+v", call)
		}
	}
}

func TestAdminFeedbackReadsFullTextAndScreenshotAndReviewsExplicitly(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.WithPanel(auth.New(nil, map[int64]struct{}{42: {}}), "")
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("🙂", 3985) + "<b>конец</b>"
	item, err := f.service.Submit(context.Background(), 7, text, []domain.FeedbackUpload{{Data: encoded.Bytes()}})
	if err != nil {
		t.Fatal(err)
	}
	feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, fmt.Sprintf("fb:open:%d:0", item.ID))
	var full strings.Builder
	f.fake.mu.Lock()
	calls := append([]telegramCall(nil), f.fake.calls...)
	f.fake.mu.Unlock()
	for _, call := range calls {
		if call.method == "sendMessage" {
			full.WriteString(call.form["text"])
			if call.form["parse_mode"] != "" || utf8.RuneCountInString(call.form["text"]) > 1800 {
				t.Fatalf("untrusted or oversized text: %+v", call.form)
			}
		}
	}
	if !strings.Contains(full.String(), item.Text) {
		t.Fatal("full submission text was truncated")
	}
	got, err := f.service.Get(context.Background(), item.ID)
	if err != nil || got.Status != "new" {
		t.Fatalf("opening silently reviewed submission: %+v %v", got, err)
	}
	f.fake.reset()
	feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, fmt.Sprintf("fb:image:%d:%d", item.ID, item.Attachments[0].ID))
	f.fake.find(t, "sendDocument", "42", "")
	feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, fmt.Sprintf("fb:review:%d:0", item.ID))
	f.fake.find(t, "sendMessage", "42", "Новых обращений пока нет")
	got, err = f.service.Get(context.Background(), item.ID)
	if err != nil || got.Status != "reviewed" {
		t.Fatalf("review failed: %+v %v", got, err)
	}
}

func TestAdminFeedbackCallbacksRequireAdminAndMatchingPrivateChatBeforeDatabaseAccess(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.WithPanel(auth.New(nil, map[int64]struct{}{42: {}}), "")
	f.handler.feedback = feedback.New(nil)
	for _, data := range []string{"fb:list:0", "fb:open:1:0", "fb:image:1:1", "fb:review:1:0"} {
		feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, data)
		feedbackAdminClick(f, 42, -100, models.ChatTypeGroup, data)
		feedbackAdminClick(f, 42, 7, models.ChatTypePrivate, data)
	}
	for _, data := range []string{"fb:", "fb:list:-1", "fb:open:0:0", "fb:image:1", "fb:review:1:-1", "fb:list:99999999999999999999"} {
		feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, data)
	}
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	for _, call := range f.fake.calls {
		if call.method != "answerCallbackQuery" {
			t.Fatalf("unauthorized/malformed callback accessed private data: %+v", call)
		}
	}
}

func TestAdminFeedbackClosesPreviousDraftAndUsersKeepSubmissionForm(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 42, buttonFeedback, false)
	f.message(2, 42, "Старый черновик", false)
	f.handler.WithPanel(auth.New(nil, map[int64]struct{}{42: {}}), "")
	f.message(3, 42, buttonFeedback, false)
	state, err := f.service.Intake(context.Background(), 42)
	if err != nil || state.Active {
		t.Fatalf("old intake remains active: %+v %v", state, err)
	}
	f.message(1, 7, buttonFeedback, false)
	f.fake.find(t, "sendMessage", "7", "Опишите идею или проблему")
	f.message(2, 7, "Новая идея", false)
	f.message(3, 7, buttonFeedbackSend, false)
	list, err := f.service.List(context.Background(), 25, 0, "new")
	if err != nil || len(list.Items) != 1 || list.Items[0].Text != "Новая идея" {
		t.Fatalf("user flow changed or admin draft was submitted: %+v %v", list, err)
	}
}
