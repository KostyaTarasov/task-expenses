package telegram

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

type receiptLoginRepo struct {
	auth.Repository
	store  *memory.Repository
	issued map[int64]bool
}

func (r *receiptLoginRepo) SaveToken(ctx context.Context, _ string, userID int64, _ string, _ time.Time) error {
	name, err := r.store.ReceiptUserName(ctx, userID)
	if err != nil {
		return err
	}
	if name != "" {
		r.issued[userID] = true
		return nil
	}
	return domain.ErrUnauthorized
}

func sharedReceipt(t *testing.T, f *photoBot) domain.ReceiptCollaborationView {
	t.Helper()
	ctx := context.Background()
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Currency: "RUB", Total: 3000, Items: []domain.ReceiptItem{{ID: "a", Name: "Суп", Amount: 1000}, {ID: "b", Name: "Рыба", Amount: 2000}}, Participants: []string{"Я"}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, "items")
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func sharedCallback(f *photoBot, user int64, data string) {
	f.h.Handle(context.Background(), f.b, &models.Update{CallbackQuery: &models.CallbackQuery{ID: "receipt-button", From: models.User{ID: user}, Data: data, Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: 10, Chat: models.Chat{ID: user, Type: models.ChatTypePrivate}}}}})
}

func TestSharedReceiptContactsRemainBoundToReceiptAcrossHandlerRestart(t *testing.T) {
	f := newPhotoBot(t)
	first, second := sharedReceipt(t, f), sharedReceipt(t, f)
	firstRequest, err := f.h.receipts.ContactRequest(context.Background(), first.ReceiptID, 42)
	if err != nil || firstRequest >= 0 {
		t.Fatalf("contact request=%d err=%v", firstRequest, err)
	}
	secondRequest, err := f.h.receipts.ContactRequest(context.Background(), second.ReceiptID, 42)
	if err != nil || firstRequest == secondRequest {
		t.Fatalf("contact requests collided: %v", err)
	}
	f.h.photoChoices = newPhotoChoiceStore()
	f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: 100, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, UsersShared: &models.UsersShared{RequestID: int(firstRequest), Users: []models.SharedUser{{UserID: 7, FirstName: "Самвел"}}}}})
	first, err = f.h.receipts.Collaboration(context.Background(), first.ReceiptID, 42)
	if err != nil || len(first.Participants) != 2 || first.Participants[1].Name != "Самвел" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	second, err = f.h.receipts.Collaboration(context.Background(), second.ReceiptID, 42)
	if err != nil || len(second.Participants) != 1 {
		t.Fatalf("wrong receipt mutated: %+v %v", second, err)
	}
	if f.fake.sentTo("7") != 0 || f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("selection sent invitations or invoked models")
	}
	f.message(101, "/receipts", false)
	f.fake.find(t, "sendMessage", "42", first.ReceiptID)
	f.fake.find(t, "sendMessage", "42", second.ReceiptID)
	before := f.fake.sentTo("42")
	f.message(102, buttonReceipts, false)
	if f.fake.sentTo("42") != before+1 || f.chat.calls != 0 {
		t.Fatal("receipts button did not list receipts without the model")
	}
}

func TestSharedReceiptInvitationsRequirePublishAndAreNotSentTwice(t *testing.T) {
	f := newPhotoBot(t)
	loginRepo := &receiptLoginRepo{store: f.store, issued: map[int64]bool{}}
	f.h.WithPanel(auth.New(loginRepo, nil), "https://panel.example")
	view := sharedReceipt(t, f)
	view, err := f.h.receipts.AddCollaborationParticipant(context.Background(), view.ReceiptID, 42, view.Revision, 7, "Самвел")
	if err != nil {
		t.Fatal(err)
	}
	sharedCallback(f, 8, collectionCallback(view, "send"))
	if f.fake.sentTo("7") != 0 {
		t.Fatal("outsider sent invitations")
	}
	sharedCallback(f, 42, collectionCallback(view, "send"))
	sharedCallback(f, 42, collectionCallback(view, "send"))
	if f.fake.sentTo("7") != 1 || f.fake.sentTo("9") != 0 {
		t.Fatalf("invitation count=%d", f.fake.sentTo("7"))
	}
	if f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("invitation invoked LLM")
	}
	debts, err := f.store.ListDebts(context.Background(), domain.DebtFilter{UserID: 42, IncludeClosed: true})
	if err != nil || len(debts) != 0 {
		t.Fatalf("invitation created financial writes: %+v %v", debts, err)
	}
	for _, user := range []int64{7, 8} {
		f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: 200, From: &models.User{ID: user, FirstName: "Получатель"}, Chat: models.Chat{ID: user, Type: models.ChatTypePrivate}, Text: "/start receipt_" + view.ReceiptID}})
	}
	f.fake.find(t, "sendMessage", "7", "?receipt="+view.ReceiptID)
	if loginRepo.issued[8] {
		t.Fatal("outsider received login")
	}
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	for _, call := range f.fake.calls {
		if call.method == "sendMessage" && call.form["chat_id"] == "8" && strings.Contains(call.form["reply_markup"], "receipt=") {
			t.Fatal("outsider received login to shared receipt")
		}
	}
}

func TestReceiptsButtonExplainsNewReceiptAndStartsManualEditor(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, buttonReceipts, false)
	f.fake.find(t, "sendMessage", "42", "пришлите фото чека")
	f.fake.find(t, "sendMessage", "42", receiptNewCallback)
	sharedCallback(f, 42, receiptNewCallback)
	f.fake.find(t, "sendMessage", "42", "Распределю сам")
	if f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("manual receipt invoked models")
	}
}

func TestSharedReceiptCallbackLengthsFitTelegram(t *testing.T) {
	id := strings.Repeat("a", 32)
	for _, action := range []string{"mode:amounts:" + strconv.FormatInt(math.MaxInt64, 36), "add:" + strconv.FormatInt(math.MaxInt64, 10), "resend:9", "contacts", "send"} {
		data := receiptCallback(id, action)
		if len(data) > 64 {
			t.Fatalf("callback exceeds Telegram limit: %s", data)
		}
	}
}

func committedSharedReceipt(t *testing.T) (*photoBot, domain.ReceiptCollaborationView) {
	t.Helper()
	f := newPhotoBot(t)
	ctx := context.Background()
	for _, user := range []int64{42, 7, 8} {
		if err := f.store.UpsertUser(ctx, user, "Самвел"); err != nil {
			t.Fatal(err)
		}
	}
	f.h.debts.WithNotifier(NewNotifier(f.b, f.h.logger))
	view := sharedReceipt(t, f)
	for _, user := range []int64{7, 8} {
		var err error
		view, err = f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, user, "Самвел")
		if err != nil {
			t.Fatal(err)
		}
	}
	view, err := f.h.receipts.PublishCollaboration(ctx, view.ReceiptID, 42, view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	for _, selection := range []struct {
		user  int64
		items []string
	}{{42, []string{"a"}}, {7, []string{"b"}}, {8, []string{"b"}}} {
		member, err := f.h.receipts.Collaboration(ctx, view.ReceiptID, selection.user)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.h.receipts.SubmitCollaboration(ctx, view.ReceiptID, selection.user, member.SelfVersion, selection.items, nil); err != nil {
			t.Fatal(err)
		}
	}
	view, err = f.h.receipts.Collaboration(ctx, view.ReceiptID, 42)
	if err != nil {
		t.Fatal(err)
	}
	view, err = f.h.receipts.FinishCollaboration(ctx, view.ReceiptID, 42, view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	result, err := f.h.receipts.Commit(ctx, view.ReceiptID, 42, view.Revision)
	if err != nil || len(result.Debts) != 2 {
		t.Fatalf("commit result=%+v err=%v", result, err)
	}
	return f, view
}

func TestSharedReceiptFinalDebtsUseBoundRecipientsWithoutChoosingAgain(t *testing.T) {
	f, view := committedSharedReceipt(t)
	f.message(500, "/start receipt_"+view.ReceiptID, false)
	card := f.fake.find(t, "sendMessage", "42", "Получатели уже выбраны")
	var keyboard models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(card.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	rows := keyboard.InlineKeyboard
	if len(rows) != 3 || rows[0][0].CallbackData != collectionCallback(view, "debtall") || len(rows[1]) != 2 || rows[1][1].URL != "tg://user?id=7" || rows[2][1].URL != "tg://user?id=8" {
		t.Fatalf("same-name profiles do not match recipients: %+v", keyboard)
	}
	if f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("opening final receipt sent debts automatically")
	}
	sharedCallback(f, 9, collectionCallback(view, "debt:1"))
	sharedCallback(f, 42, collectionCallback(view, "debt:1"))
	sharedCallback(f, 42, collectionCallback(view, "debt:1"))
	if f.fake.sentTo("7") != 1 || f.fake.sentTo("8") != 0 {
		t.Fatalf("wrong recipient or duplicate delivery: seven=%d eight=%d", f.fake.sentTo("7"), f.fake.sentTo("8"))
	}
	sharedCallback(f, 42, collectionCallback(view, "debt:2"))
	if f.fake.sentTo("8") != 1 {
		t.Fatal("same-name participant lost their bound debt")
	}
	if _, pending := f.h.pendingInvite(42); pending || f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("shared final debt entered recipient picker or LLM")
	}
}

func TestSharedReceiptSendsAllDebtsWithOneButtonOnlyOnce(t *testing.T) {
	f, view := committedSharedReceipt(t)
	sharedCallback(f, 9, collectionCallback(view, "debtall"))
	if f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("stranger sent receipt debts")
	}
	sharedCallback(f, 42, collectionCallback(view, "debt:1"))
	sharedCallback(f, 42, collectionCallback(view, "debtall"))
	sharedCallback(f, 42, collectionCallback(view, "debtall"))
	if f.fake.sentTo("7") != 1 || f.fake.sentTo("8") != 1 {
		t.Fatalf("each recipient must get exactly one invitation: seven=%d eight=%d", f.fake.sentTo("7"), f.fake.sentTo("8"))
	}
	f.fake.find(t, "sendMessage", "42", "Уже были отправлены раньше: Самвел")
	if f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("sending receipt debts called the model")
	}
}
