package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

func TestExpenseWidgetHTMLCompressionAndChatDataLimits(t *testing.T) {
	if len(expenseWidgetHTML) == 0 || len(expenseWidgetHTML) > 32768 {
		t.Fatalf("expense widget html raw size = %d", len(expenseWidgetHTML))
	}
	compressed, err := compressedWidgetLen(expenseWidgetHTML)
	if err != nil {
		t.Fatal(err)
	}
	if compressed > 4096 {
		t.Fatalf("expense widget html zlib-9 size = %d, want <= 4096", compressed)
	}
	pct := 45
	raw, err := marshalExpenseWidgetPayload(expenseWidgetPayload{
		ID:         12345,
		What:       "Большая закупка продуктов на всю неделю в супермаркете",
		Amount:     "13 500 ₽",
		Category:   string(domain.Food),
		CatKey:     expenseWidgetCategoryKey(domain.Food),
		Categories: quickExpenseCategories(domain.Food),
		LimitSpent: "13 500 ₽",
		LimitTotal: "30 000 ₽",
		LimitPct:   &pct,
		Toast:      "✓ продукты",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > maxWidgetChatData {
		t.Fatalf("expense widget chat_data size = %d, want <= %d", len(raw), maxWidgetChatData)
	}
}

func TestTextExpenseCategoryButtonAndLimit(t *testing.T) {
	f := newFeedbackBot(t)
	ctx := t.Context()
	expense, err := f.handler.service.Create(ctx, domain.CreateExpense{
		UserID: 7, Amount: 350_00, Category: domain.Food, Comment: "кофе", SpentAt: f.handler.service.Today(),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, limit := range []domain.CategoryLimit{
		{UserID: 7, Category: domain.Food, Amount: 3000_00},
		{UserID: 7, Category: domain.Cafes, Amount: 5000_00},
	} {
		if err := f.handler.service.SetCategoryLimit(ctx, limit); err != nil {
			t.Fatal(err)
		}
	}
	data := fmt.Sprintf("%s%d:%s", expenseWidgetCatPrefix, expense.ID, expenseWidgetCategoryKey(domain.Cafes))
	ids := f.handler.sendEntryReply(ctx, f.client, 7, "Записал кофе", []int64{expense.ID}, nil)
	messages := callsOf(f.fake, "sendMessage")
	if len(ids) != 1 || len(messages) != 1 || !strings.Contains(messages[0].form["reply_markup"], data) ||
		!strings.Contains(messages[0].form["text"], "Лимит «продукты»: 350 ₽ из 3 000 ₽") {
		t.Fatalf("нет сохранённой суммы лимита или кнопки: %+v", messages)
	}
	for _, userID := range []int64{8, 7} {
		f.handler.Handle(ctx, f.client, &models.Update{CallbackQuery: &models.CallbackQuery{
			ID: "expense-category", Data: data, From: models.User{ID: userID},
			Message: models.MaybeInaccessibleMessage{Message: &models.Message{
				ID: ids[0], Text: messages[0].form["text"], Chat: models.Chat{ID: userID, Type: models.ChatTypePrivate},
			}},
		}})
	}
	edits := callsOf(f.fake, "editMessageText")
	if len(edits) != 1 || edits[0].form["chat_id"] != "7" || !strings.Contains(edits[0].form["text"], "Лимит «кафе и рестораны»: 350 ₽ из 5 000 ₽") ||
		!strings.Contains(edits[0].form["reply_markup"], "undo_ops:e") {
		t.Fatalf("после смены категории ожидается текст с новым лимитом и отменой: %+v", edits)
	}
	ownerID := int64(7)
	saved, err := f.handler.service.Get(ctx, expense.ID, &ownerID)
	if err != nil || saved.Category != domain.Cafes {
		t.Fatalf("категория не сохранена: %+v (%v)", saved, err)
	}
}

func TestExpenseWidgetCategorySwitchAndUndoSyncCaptionAndWidgetData(t *testing.T) {
	f := newFeedbackBot(t)
	widgets := widget.New(f.store)
	f.handler.WithWidgets(widgets)
	ctx := context.Background()

	if err := f.store.UpsertUser(ctx, 7, "Костя"); err != nil {
		t.Fatal(err)
	}
	if err := widgets.RecordClient(ctx, 7, "10.4", "ios"); err != nil {
		t.Fatal(err)
	}
	if err := f.handler.service.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 7, Category: domain.Food, Amount: 35000_00}); err != nil {
		t.Fatal(err)
	}
	if err := f.handler.service.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 7, Category: domain.Cafes, Amount: 10000_00}); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	exp, err := f.handler.service.Create(ctx, domain.CreateExpense{
		UserID:   7,
		Amount:   350_00,
		Category: domain.Food,
		Comment:  "кофе с круассаном",
		SpentAt:  today,
	})
	if err != nil {
		t.Fatal(err)
	}

	ids := f.handler.sendEntryReply(ctx, f.client, 7, "Записал расход: кофе с круассаном — 350 ₽ (продукты)", []int64{exp.ID}, nil)
	if len(ids) != 1 || ids[0] <= 0 {
		t.Fatalf("expected 1 widget message id, got %+v", ids)
	}
	sentWidgets := callsOf(f.fake, "sendWidget")
	if len(sentWidgets) != 1 ||
		!strings.Contains(sentWidgets[0].form["chat_data"], `"ls":"350 ₽"`) ||
		!strings.Contains(sentWidgets[0].form["chat_data"], `"ll":"35 000 ₽"`) ||
		!strings.Contains(sentWidgets[0].form["reply_markup"], "undo_ops:e"+strconv.FormatInt(exp.ID, 10)) {
		t.Fatalf("unexpected sendWidget call: %+v", sentWidgets)
	}
	var payload expenseWidgetPayload
	if err := json.Unmarshal([]byte(sentWidgets[0].form["chat_data"]), &payload); err != nil {
		t.Fatal(err)
	}
	var cafesKey string
	for _, category := range payload.Categories {
		if category.Name == "кафе" {
			cafesKey = category.Key
		}
	}
	if cafesKey == "" {
		t.Fatal("в виджете нет кнопки смены категории на кафе")
	}

	f.fake.reset()
	f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
		ID:        "wq-cat-legacy",
		From:      models.User{ID: 7},
		MessageID: ids[0],
		Data:      expenseWidgetLegacyCat + strconv.FormatInt(exp.ID, 10) + ":3",
	}), f.client, &models.Update{})
	userID := int64(7)
	if unchanged, err := f.handler.service.Get(ctx, exp.ID, &userID); err != nil || unchanged.Category != domain.Food {
		t.Fatalf("старая кнопка изменила категорию: %+v, %v", unchanged, err)
	}
	if answers := callsOf(f.fake, "answerWidgetQuery"); len(answers) != 1 || answers[0].form["data"] != widgetErrorPayload(textExpenseWidgetLegacyCat) {
		t.Fatalf("ответ на старую кнопку = %+v", answers)
	}

	f.fake.reset()
	f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
		ID:        "wq-seen-exp",
		From:      models.User{ID: 7},
		MessageID: ids[0],
		Data:      expenseWidgetSeenQuery,
	}), f.client, &models.Update{})
	if settings, err := widgets.Settings(ctx, 7); err != nil || settings.AwaitingWidgetSeen {
		t.Fatalf("expected AwaitingWidgetSeen to be cleared on seen:e, got %+v (%v)", settings, err)
	}

	f.fake.reset()
	f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
		ID:        "wq-cat",
		From:      models.User{ID: 7},
		MessageID: ids[0],
		Data:      expenseWidgetCatPrefix + strconv.FormatInt(exp.ID, 10) + ":" + cafesKey,
	}), f.client, &models.Update{})

	updated, err := f.handler.service.Get(ctx, exp.ID, &userID)
	if err != nil || updated.Category != domain.Cafes {
		t.Fatalf("expected category to change to %q, got %+v (%v)", domain.Cafes, updated, err)
	}
	if answers := callsOf(f.fake, "answerWidgetQuery"); len(answers) != 1 || !strings.Contains(answers[0].form["data"], `"c":"кафе и рестораны"`) || !strings.Contains(answers[0].form["data"], `"ll":"10 000 ₽"`) {
		t.Fatalf("unexpected answerWidgetQuery on category switch: %+v", answers)
	}
	if edits := callsOf(f.fake, "editMessageWidgetData"); len(edits) != 1 {
		t.Fatalf("expected editMessageWidgetData on category switch, got %+v", edits)
	}
	if captions := callsOf(f.fake, "editMessageCaption"); len(captions) != 1 || !strings.Contains(captions[0].form["caption"], "(кафе и рестораны)") || !strings.Contains(captions[0].form["caption"], "Лимит «кафе и рестораны»") {
		t.Fatalf("expected updated caption on category switch, got %+v", captions)
	}

	f.fake.reset()
	f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
		ID: "wq-undo-legacy", From: models.User{ID: 7}, MessageID: ids[0],
		Data: "eu:" + strconv.FormatInt(exp.ID, 10),
	}), f.client, &models.Update{})
	if _, err := f.handler.service.Get(ctx, exp.ID, &userID); err != nil {
		t.Fatalf("legacy widget deleted without confirmation: %v", err)
	}
	if answers := callsOf(f.fake, "answerWidgetQuery"); len(answers) != 1 || !strings.Contains(answers[0].form["data"], textExpenseWidgetLegacyUndo) {
		t.Fatalf("legacy widget did not point to text button: %+v", answers)
	}

	f.fake.reset()
	f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
		ID:        "wq-undo",
		From:      models.User{ID: 7},
		MessageID: ids[0],
		Data:      expenseWidgetUndoPrefix + strconv.FormatInt(exp.ID, 10),
	}), f.client, &models.Update{})

	if _, err := f.handler.service.Get(ctx, exp.ID, &userID); err == nil {
		t.Fatalf("expected expense %d to be deleted after widget undo", exp.ID)
	}
	if answers := callsOf(f.fake, "answerWidgetQuery"); len(answers) != 1 || !strings.Contains(answers[0].form["data"], `"u":true`) {
		t.Fatalf("expected undone answerWidgetQuery, got %+v", answers)
	}
	if captions := callsOf(f.fake, "editMessageCaption"); len(captions) != 1 || !strings.Contains(captions[0].form["caption"], textUndoDone) {
		t.Fatalf("expected undone caption, got %+v", captions)
	}
	for _, kind := range []domain.WidgetEvent{domain.WidgetEventExpenseSent, domain.WidgetEventExpenseSeen, domain.WidgetEventCategoryChanged, domain.WidgetEventWidgetUndo} {
		if count := f.store.WidgetEventCount(kind); count != 1 {
			t.Fatalf("%s: %d событий", kind, count)
		}
	}
}

func TestExpenseWidgetUndoAlreadyDeletedExpense(t *testing.T) {
	f := newFeedbackBot(t)
	ctx := context.Background()
	userID := int64(7)
	if err := f.store.UpsertUser(ctx, userID, "Костя"); err != nil {
		t.Fatal(err)
	}
	exp, err := f.handler.service.Create(ctx, domain.CreateExpense{
		UserID:   userID,
		Amount:   500_00,
		Category: domain.Transport,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.handler.service.Delete(ctx, exp.ID, &userID); err != nil {
		t.Fatal(err)
	}
	f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
		ID:        "wq-undo-deleted",
		From:      models.User{ID: userID},
		MessageID: 100,
		Data:      expenseWidgetUndoPrefix + strconv.FormatInt(exp.ID, 10),
	}), f.client, &models.Update{})

	if answers := callsOf(f.fake, "answerWidgetQuery"); len(answers) != 1 || answers[0].form["data"] != widgetErrorPayload(textExpenseWidgetUndoMissing) {
		t.Fatalf("expected unavailable expense response, got %+v", answers)
	}
	for _, method := range []string{"editMessageCaption", "editMessageWidgetData"} {
		if edits := callsOf(f.fake, method); len(edits) != 0 {
			t.Fatalf("unexpected success edit via %s: %+v", method, edits)
		}
	}
}

func TestExpenseWidgetInlineUndoButtonUpdatesWidgetAndCaption(t *testing.T) {
	f := newFeedbackBot(t)
	widgets := widget.New(f.store)
	f.handler.WithWidgets(widgets)
	ctx := context.Background()

	if err := f.store.UpsertUser(ctx, 7, "Костя"); err != nil {
		t.Fatal(err)
	}
	if err := widgets.RecordClient(ctx, 7, "10.4", "ios"); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	exp, err := f.handler.service.Create(ctx, domain.CreateExpense{
		UserID:   7,
		Amount:   500_00,
		Category: domain.Transport,
		Comment:  "такси",
		SpentAt:  today,
	})
	if err != nil {
		t.Fatal(err)
	}
	caption := "Записал расход: такси — 500 ₽ (транспорт)"
	ids := f.handler.sendEntryReply(ctx, f.client, 7, caption, []int64{exp.ID}, nil)
	if len(ids) != 1 {
		t.Fatalf("expected 1 message id, got %+v", ids)
	}

	f.fake.reset()
	f.handler.Handle(ctx, f.client, &models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-undo-widget",
			From: models.User{ID: 7},
			Data: undoDirectPrefix + "e" + strconv.FormatInt(exp.ID, 10),
			Message: models.MaybeInaccessibleMessage{
				Message: &models.Message{
					ID:      ids[0],
					Chat:    models.Chat{ID: 7, Type: models.ChatTypePrivate},
					Caption: caption,
				},
			},
		},
	})

	userID := int64(7)
	if _, err := f.handler.service.Get(ctx, exp.ID, &userID); err == nil {
		t.Fatalf("expected expense %d to be deleted via inline button", exp.ID)
	}
	if edits := callsOf(f.fake, "editMessageWidgetData"); len(edits) != 1 || !strings.Contains(edits[0].form["chat_data"], `"u":true`) {
		t.Fatalf("expected editMessageWidgetData with u:true, got %+v", edits)
	}
	if captions := callsOf(f.fake, "editMessageCaption"); len(captions) != 1 || !strings.Contains(captions[0].form["caption"], textUndoDone) {
		t.Fatalf("expected editMessageCaption with undo text, got %+v", captions)
	}
}
