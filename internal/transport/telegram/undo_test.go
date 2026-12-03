package telegram

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

func TestStatementEditGoesToOperationsList(t *testing.T) {
	f := newPhotoBot(t)
	ctx := assistant.WithPhotoIntent(context.Background(), "statement")
	created, err := f.h.service.Create(ctx, domain.CreateExpense{UserID: 42, Amount: 350_00, Category: domain.Food, Comment: "кофе"})
	if err != nil {
		t.Fatal(err)
	}
	f.h.sendEntryReply(ctx, f.b, 42, "Записано: 350,00 ₽ на продукты.", []int64{created.ID}, nil)
	sent := f.fake.find(t, "sendMessage", "42", "undo_ops:e")
	markup := sent.form["reply_markup"]
	if !strings.Contains(markup, buttonEditInPanel) || !strings.Contains(markup, `?tab=operations`) || strings.Contains(markup, `operation=`) {
		t.Fatalf("выписка должна открывать список операций: %s", markup)
	}
}

func TestRememberUndoEvictsOldestReply(t *testing.T) {
	h := &Handler{}
	for id := 1; id <= undoPerChat+1; id++ {
		h.rememberUndo(1, []int{id}, []int64{int64(id)}, nil)
	}
	if _, ok := h.undoEntry(1, 1); ok {
		t.Fatal("oldest reply kept over the limit")
	}
	for id := 2; id <= undoPerChat+1; id++ {
		if _, ok := h.undoEntry(1, id); !ok {
			t.Fatalf("reply %d evicted instead of the oldest", id)
		}
	}
}

func TestReactionSurvivesInboxQueue(t *testing.T) {
	update := &models.Update{ID: 5, MessageReaction: &models.MessageReactionUpdated{
		Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate}, MessageID: 3, User: &models.User{ID: 1},
		NewReaction: []models.ReactionType{{Type: models.ReactionTypeTypeEmoji, ReactionTypeEmoji: &models.ReactionTypeEmoji{Type: models.ReactionTypeTypeEmoji, Emoji: undoReaction}}},
	}}
	raw, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	var queued models.Update
	if err := json.Unmarshal(raw, &queued); err != nil {
		t.Fatal(err)
	}
	if user, _ := inboxRoute(&queued); user != 1 || !addedReaction(queued.MessageReaction, undoReaction) {
		t.Fatalf("reaction lost in queue: %s", raw)
	}
}

func TestDirectUndoButtonSurvivesRestartAndIncludesEditLink(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	created, err := f.h.service.Create(ctx, domain.CreateExpense{
		UserID:   42,
		Amount:   350_00,
		Category: domain.Food,
		Comment:  "кофе",
	})
	if err != nil {
		t.Fatal(err)
	}

	ids := f.h.sendEntryReply(ctx, f.b, 42, "Записано: 350,00 ₽ на продукты.", []int64{created.ID}, nil)
	if len(ids) != 1 {
		t.Fatalf("expected 1 message id, got %v", ids)
	}
	sent := f.fake.find(t, "sendMessage", "42", "undo_ops:e")
	if !strings.Contains(sent.form["reply_markup"], buttonUndoReply) || !strings.Contains(sent.form["reply_markup"], buttonEditInPanel) || !strings.Contains(sent.form["reply_markup"], `?tab=operations\u0026operation=e`) {
		t.Fatalf("missing undo or edit buttons: %s", sent.form["reply_markup"])
	}

	f.h.undo = nil
	data, ok := encodeUndoDirect([]int64{created.ID}, nil)
	if !ok {
		t.Fatal("encodeUndoDirect failed")
	}

	f.h.Handle(ctx, f.b, &models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-stranger",
			From: models.User{ID: 99},
			Data: data,
			Message: models.MaybeInaccessibleMessage{
				Message: &models.Message{ID: ids[0], Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: "Записано: 350,00 ₽ на продукты."},
			},
		},
	})
	userID := int64(42)
	if list, err := f.store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID}); err != nil || list.TotalCount != 1 {
		t.Fatalf("stranger deleted expense: %+v %v", list, err)
	}

	f.fake.reset()
	f.h.Handle(ctx, f.b, &models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-owner",
			From: models.User{ID: 42},
			Data: data,
			Message: models.MaybeInaccessibleMessage{
				Message: &models.Message{ID: ids[0], Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: "Записано: 350,00 ₽ на продукты."},
			},
		},
	})
	if list, err := f.store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID}); err != nil || list.TotalCount != 0 {
		t.Fatalf("owner undo after restart did not delete expense: %+v %v", list, err)
	}
	edited := f.fake.find(t, "editMessageText", "42", "↩️ Отменил:")
	if !strings.Contains(edited.form["text"], "Записано: 350,00 ₽ на продукты.") || !strings.Contains(edited.form["text"], "кофе") {
		t.Fatalf("unexpected edited text: %q", edited.form["text"])
	}

	f.fake.reset()
	f.h.Handle(ctx, f.b, &models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-again",
			From: models.User{ID: 42},
			Data: data,
			Message: models.MaybeInaccessibleMessage{
				Message: &models.Message{ID: ids[0], Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}},
			},
		},
	})
	f.fake.find(t, "answerCallbackQuery", "", textUndoFailed)
}

func TestLongStatementUndoUsesShortMessageCallback(t *testing.T) {
	f := newPhotoBot(t)
	f.h.service = nil
	expenses := make([]int64, 30)
	for i := range expenses {
		expenses[i] = int64(i + 1)
	}
	ids := f.h.sendEntryReply(context.Background(), f.b, 42, "Сохранённые операции из выписки", expenses, nil)
	if len(ids) != 1 {
		t.Fatalf("expected one message, got %v", ids)
	}
	edited := f.fake.find(t, "editMessageReplyMarkup", "42", "undo:")
	markup := edited.form["reply_markup"]
	if !strings.Contains(markup, buttonUndoReply) || strings.Contains(markup, undoDirectPrefix) {
		t.Fatalf("missing short undo fallback: %s", markup)
	}
	if _, ok := f.h.undoEntry(42, ids[0]); !ok {
		t.Fatal("undo entry was not remembered")
	}
}
