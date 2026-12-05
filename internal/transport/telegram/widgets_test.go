package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestWidgetModeSwitchIsAdminOnly(t *testing.T) {
	f := newFeedbackBot(t)
	widgets := widget.New(f.store)
	f.handler.WithPanel(auth.New(nil, map[int64]struct{}{42: {}}), "").WithWidgets(widgets)
	ctx := context.Background()

	if board := f.handler.helpKeyboard(context.Background(), "home", 7); len(board.Keyboard) != 3 || board.Keyboard[len(board.Keyboard)-2][0].Text == buttonHelpSettings {
		t.Fatalf("user sees admin buttons: %+v", board.Keyboard)
	}
	if board := f.handler.helpKeyboard(context.Background(), "home", 42); board.Keyboard[len(board.Keyboard)-2][0].Text != buttonHelpSettings {
		t.Fatalf("admin has no settings button: %+v", board.Keyboard)
	}
	if settings := f.handler.settingsKeyboard(domain.LanguageRussian); len(settings.Keyboard) < 1 || settings.Keyboard[0][0].Text != buttonHelpWidgets {
		t.Fatalf("admin has no widget button inside settings: %+v", settings.Keyboard)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, "wg:on")
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, "wg:all:on")
	if settings, err := widgets.Settings(ctx, 7); err != nil || settings.Mode != domain.WidgetModeAuto || settings.GlobalMode != domain.WidgetModeOff {
		t.Fatalf("user changed mode: %+v %v", settings, err)
	}
	if calls := callsOf(f.fake, "answerCallbackQuery"); len(calls) != 2 || calls[0].form["show_alert"] != "true" || calls[1].form["show_alert"] != "true" {
		t.Fatalf("user was not refused: %+v", calls)
	}

	feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, widgetShowCallback)
	sent := callsOf(f.fake, "sendMessage")
	if len(sent) != 1 || !strings.Contains(sent[0].form["text"], "Живые карточки") || !strings.Contains(sent[0].form["text"], "ещё не открывали") || !strings.Contains(sent[0].form["reply_markup"], "✓ Всем выкл") {
		t.Fatalf("status not shown: %+v", sent)
	}

	feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, "wg:on")
	settings, err := widgets.Settings(ctx, 42)
	if err != nil || settings.Mode != domain.WidgetModeOn || settings.GlobalMode != domain.WidgetModeOff || settings.Enabled {
		t.Fatalf("admin mode not saved or bypassed global off: %+v %v", settings, err)
	}
	edits := callsOf(f.fake, "editMessageText")
	if len(edits) != 1 || !strings.Contains(edits[0].form["text"], "всегда карточки") || !strings.Contains(edits[0].form["reply_markup"], "✓ Вкл") || !strings.Contains(edits[0].form["reply_markup"], "✓ Всем выкл") {
		t.Fatalf("status not updated: %+v", edits)
	}

	f.fake.reset()
	feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, "wg:all:auto")
	settings, err = widgets.Settings(ctx, 42)
	if err != nil || settings.GlobalMode != domain.WidgetModeAuto || !settings.Enabled {
		t.Fatalf("global auto not saved: %+v %v", settings, err)
	}
	edits = callsOf(f.fake, "editMessageText")
	if len(edits) != 1 || !strings.Contains(edits[0].form["reply_markup"], "✓ Всем авто") {
		t.Fatalf("global auto markup not updated: %+v", edits)
	}

	f.fake.reset()
	feedbackAdminClick(f, 42, 42, models.ChatTypePrivate, "wg:all:on")
	settings7, err := widgets.Settings(ctx, 7)
	if err != nil || settings7.GlobalMode != domain.WidgetModeOn || !settings7.Enabled {
		t.Fatalf("global on did not enable user 7: %+v %v", settings7, err)
	}
	edits = callsOf(f.fake, "editMessageText")
	if len(edits) != 1 || !strings.Contains(edits[0].form["reply_markup"], "✓ Всем вкл") {
		t.Fatalf("global on markup not updated: %+v", edits)
	}

	feedbackAdminClick(f, 42, 100, models.ChatTypeGroup, "wg:off")
	if settings, err := widgets.Settings(ctx, 42); err != nil || settings.Mode != domain.WidgetModeOn {
		t.Fatalf("mode changed from a group: %+v %v", settings, err)
	}
}

func callsOf(f *fakeTelegram, method string) []telegramCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var calls []telegramCall
	for _, call := range f.calls {
		if call.method == method {
			calls = append(calls, call)
		}
	}
	return calls
}

func TestDashboardWidgetHTMLCompressionAndChatDataLimits(t *testing.T) {
	if len(dashboardWidgetHTML) == 0 || len(dashboardWidgetHTML) > 32768 {
		t.Fatalf("widget html raw size = %d", len(dashboardWidgetHTML))
	}
	compressed, err := compressedWidgetLen(dashboardWidgetHTML)
	if err != nil {
		t.Fatal(err)
	}
	if compressed > 4096 {
		t.Fatalf("widget html zlib-9 size = %d, want <= 4096", compressed)
	}
	dash := domain.DailyDashboard{
		MonthSpent: 42000_00,
		TodaySpent: 1300_00,
		StreakDays: 15,
		Limits: []domain.DashboardLimit{
			{Category: domain.Food, Spent: 18000_00, Limit: 25000_00, Percent: 72},
			{Category: domain.Cafes, Spent: 9000_00, Limit: 10000_00, Percent: 90},
			{Category: domain.Transport, Spent: 5000_00, Limit: 8000_00, Percent: 62},
		},
		QuickExpenses: []domain.QuickExpense{
			{Label: "кофе 250 ₽"},
			{Label: "метро 64 ₽"},
			{Label: "обед 550 ₽"},
			{Label: "такси 890 ₽"},
			{Label: "вода 90 ₽"},
			{Label: "перекус 320 ₽"},
		},
	}
	chatData, err := dashboardChatData(dash, "✓ кофе 250 ₽")
	if err != nil {
		t.Fatal(err)
	}
	if len(chatData) > maxWidgetChatData {
		t.Fatalf("chat_data size = %d, want <= %d", len(chatData), maxWidgetChatData)
	}
}

type delayedDashboardSummary struct {
	budget.Repository
	started chan struct{}
	resume  chan struct{}
}

func (repo delayedDashboardSummary) Summary(ctx context.Context, _ domain.SummaryFilter) (domain.Summary, error) {
	close(repo.started)
	select {
	case <-repo.resume:
		return domain.Summary{}, errors.New("панель временно недоступна")
	case <-ctx.Done():
		return domain.Summary{}, ctx.Err()
	}
}

func TestQuickSpendWidgetAnswersBeforeDelayedDashboard(t *testing.T) {
	f := newFeedbackBot(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	userID := int64(7)
	if err := f.store.UpsertUser(ctx, userID, "Костя"); err != nil {
		t.Fatal(err)
	}
	past := f.handler.service.Today().AddDate(0, 0, -1)
	for range 2 {
		if _, err := f.store.CreateExpense(ctx, domain.CreateExpense{
			UserID: userID, Amount: 250_00, Category: domain.Food, Comment: "кофе", SpentAt: past,
		}); err != nil {
			t.Fatal(err)
		}
	}
	quick, err := f.handler.service.QuickExpenses(ctx, userID)
	if err != nil || len(quick) != 1 {
		t.Fatalf("шаблоны быстрых трат = %+v, %v", quick, err)
	}
	repo := delayedDashboardSummary{f.store, make(chan struct{}), make(chan struct{})}
	f.handler.service = budget.New(repo, time.UTC)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
			ID: "wq-quick-spend", From: models.User{ID: userID}, MessageID: 50,
			Data: quickSpendWidgetPrefix + budget.QuickExpenseKey(quick[0]),
		}), f.client, &models.Update{})
	}()
	defer func() {
		close(repo.resume)
		<-done
	}()

	select {
	case <-repo.started:
	case <-ctx.Done():
		t.Fatal("запрос не дошёл до обновления панели")
	}
	if answers := callsOf(f.fake, "answerWidgetQuery"); len(answers) != 1 || answers[0].form["data"] != `{"ok":"✓ кофе 250 ₽"}` {
		t.Fatalf("ответ до обновления панели = %+v", answers)
	}
	if messages := callsOf(f.fake, "sendMessage"); len(messages) != 1 || !strings.Contains(messages[0].form["reply_markup"], "undo_ops:e") {
		t.Fatalf("сообщение с отменой до обновления панели = %+v", messages)
	}
	if list, err := f.store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID}); err != nil || list.TotalCount != 3 {
		t.Fatalf("записи на момент ответа = %+v, %v", list, err)
	}
}

func TestDashboardSyncsInWidgetAndTextModeAndHandlesQuickSpend(t *testing.T) {
	f := newFeedbackBot(t)
	widgets := widget.New(f.store)
	f.handler.WithWidgets(widgets)
	ctx := context.Background()
	if err := widgets.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}

	if err := f.store.UpsertUser(ctx, 7, "Костя"); err != nil {
		t.Fatal(err)
	}
	if err := widgets.RecordClient(ctx, 7, "10.4", "ios"); err != nil {
		t.Fatal(err)
	}
	if err := f.handler.service.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 7, Category: domain.Food, Amount: 30000_00}); err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().AddDate(0, 0, -1).Truncate(24 * time.Hour)
	for _, comment := range []string{"кофе", "кофе"} {
		if _, err := f.store.CreateExpense(ctx, domain.CreateExpense{
			UserID:   7,
			Amount:   250_00,
			Category: domain.Food,
			Comment:  comment,
			SpentAt:  past,
		}); err != nil {
			t.Fatal(err)
		}
	}

	f.handler.syncDashboard(ctx, f.client, 7, 7, true)

	sentWidgets := callsOf(f.fake, "sendWidget")
	if len(sentWidgets) != 1 || !strings.Contains(sentWidgets[0].form["caption"], "По записанным тратам: сегодня") {
		t.Fatalf("unexpected sendWidget calls: %+v", sentWidgets)
	}
	var payload widgetDashboardPayload
	if err := json.Unmarshal([]byte(sentWidgets[0].form["chat_data"]), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Quick) != 1 || payload.Quick[0][0] != "кофе 250 ₽" || payload.Quick[0][1] == "" {
		t.Fatalf("unexpected quick spend widget data: %+v", payload.Quick)
	}
	data := quickSpendPrefix + payload.Quick[0][1]
	if len(data) > 64 || !strings.Contains(sentWidgets[0].form["reply_markup"], data) {
		t.Fatalf("widget and inline button disagree: %q", data)
	}
	if pins := callsOf(f.fake, "pinChatMessage"); len(pins) != 1 {
		t.Fatalf("expected 1 pinChatMessage, got %+v", pins)
	}
	if count := f.store.WidgetEventCount(domain.WidgetEventDashboardSent); count != 1 {
		t.Fatalf("отправленных панелей: %d", count)
	}
	settings, err := widgets.Settings(ctx, 7)
	if err != nil || !settings.AwaitingWidgetSeen || !settings.DashboardIsWidget || settings.DashboardMessageID <= 0 {
		t.Fatalf("settings after sendWidget: %+v %v", settings, err)
	}

	f.fake.reset()
	f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
		ID:        "wq-seen",
		From:      models.User{ID: 7},
		MessageID: settings.DashboardMessageID,
		Data:      "seen",
	}), f.client, &models.Update{})

	if answers := callsOf(f.fake, "answerWidgetQuery"); len(answers) != 1 || answers[0].form["widget_query_id"] != "wq-seen" {
		t.Fatalf("seen not answered: %+v", answers)
	}
	if settings, err = widgets.Settings(ctx, 7); err != nil || settings.AwaitingWidgetSeen {
		t.Fatalf("awaiting seen not cleared: %+v %v", settings, err)
	}
	if count := f.store.WidgetEventCount(domain.WidgetEventDashboardSeen); count != 1 {
		t.Fatalf("подтверждений показа панели: %d", count)
	}

	for range 3 {
		if _, err := f.store.CreateExpense(ctx, domain.CreateExpense{
			UserID:   7,
			Amount:   500_00,
			Category: domain.Transport,
			Comment:  "такси",
			SpentAt:  past,
		}); err != nil {
			t.Fatal(err)
		}
	}

	f.fake.reset()
	f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
		ID:        "wq-spend",
		From:      models.User{ID: 7},
		MessageID: settings.DashboardMessageID,
		Data:      data,
	}), f.client, &models.Update{})

	if answers := callsOf(f.fake, "answerWidgetQuery"); len(answers) != 1 || !strings.Contains(answers[0].form["data"], "✓ кофе 250 ₽") {
		t.Fatalf("quick spend widget query not answered with toast: %+v", answers)
	}
	if edits := callsOf(f.fake, "editMessageWidgetData"); len(edits) != 1 {
		t.Fatalf("expected editMessageWidgetData, got %+v", edits)
	}
	if captions := callsOf(f.fake, "editMessageCaption"); len(captions) != 1 {
		t.Fatalf("expected editMessageCaption, got %+v", captions)
	}
	userID := int64(7)
	list, err := f.store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || list.TotalCount != 6 {
		t.Fatalf("expected 6 expenses after widget quick spend, got %d (%v)", list.TotalCount, err)
	}

	f.fake.reset()
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, data)
	if answers := callsOf(f.fake, "answerCallbackQuery"); len(answers) != 1 || answers[0].form["text"] != textQuickSpendDuplicate {
		t.Fatalf("duplicate button tap not explained: %+v", answers)
	}

	for _, tc := range []struct {
		data, message string
	}{
		{data, textQuickSpendDuplicate},
		{"qe:0", textQuickSpendLegacyWidget},
	} {
		f.fake.reset()
		f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
			ID:        "wq-duplicate-or-stale",
			From:      models.User{ID: 7},
			MessageID: settings.DashboardMessageID,
			Data:      tc.data,
		}), f.client, &models.Update{})
		if answers := callsOf(f.fake, "answerWidgetQuery"); len(answers) != 1 || !strings.Contains(answers[0].form["data"], tc.message) {
			t.Fatalf("quick spend widget result not explained: %+v", answers)
		}
	}

	f.fake.reset()
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, "qe:0")
	if answers := callsOf(f.fake, "answerCallbackQuery"); len(answers) != 1 || answers[0].form["text"] != textQuickSpendChanged {
		t.Fatalf("legacy button tap not explained: %+v", answers)
	}
	list, err = f.store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || list.TotalCount != 6 {
		t.Fatalf("duplicate and legacy taps must not add expenses, got %d (%v)", list.TotalCount, err)
	}
	if fromWidget, fromButton := f.store.WidgetEventCount(domain.WidgetEventWidgetQuick), f.store.WidgetEventCount(domain.WidgetEventButtonQuick); fromWidget != 1 || fromButton != 0 {
		t.Fatalf("успешных быстрых трат из виджета=%d и кнопки=%d", fromWidget, fromButton)
	}
	f.fake.reset()
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, data)
	prompt := f.fake.find(t, "sendMessage", "7", buttonQuickRepeat)
	var markup models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(prompt.form["reply_markup"]), &markup); err != nil {
		t.Fatal(err)
	}
	confirm := markup.InlineKeyboard[0][0].CallbackData
	feedbackAdminClick(f, 8, 8, models.ChatTypePrivate, confirm)
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, confirm)
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, confirm)
	list, err = f.store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || list.TotalCount != 7 {
		t.Fatalf("confirmation must create exactly one repeat: got %d (%v)", list.TotalCount, err)
	}
}

func TestDashboardPinsTextWithoutWidgetSupport(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.WithPanel(nil, "https://panel.example")
	ctx := t.Context()
	widgets := widget.New(f.store)
	f.handler.WithWidgets(widgets)
	if err := widgets.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}
	if err := f.store.UpsertUser(ctx, 7, "Костя"); err != nil {
		t.Fatal(err)
	}
	if err := widgets.RecordClient(ctx, 7, "9.5", "android"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := f.store.CreateExpense(ctx, domain.CreateExpense{
			UserID: 7, Amount: 250_00, Category: domain.Food, Comment: "кофе",
			SpentAt: f.handler.service.Today().AddDate(0, 0, -1),
		}); err != nil {
			t.Fatal(err)
		}
	}
	f.handler.syncDashboard(ctx, f.client, 7, 7, true)
	settings, err := widgets.Settings(ctx, 7)
	if err != nil || settings.DashboardMessageID <= 0 || settings.DashboardIsWidget {
		t.Fatalf("не сохранена текстовая панель: %+v (%v)", settings, err)
	}
	messages := callsOf(f.fake, "sendMessage")
	if len(messages) != 1 || !strings.Contains(messages[0].form["reply_markup"], "⚡ кофе") ||
		!strings.Contains(messages[0].form["reply_markup"], `https://panel.example/app?tab=operations\u0026limits=1`) ||
		len(callsOf(f.fake, "pinChatMessage")) != 1 || len(callsOf(f.fake, "sendWidget")) != 0 {
		t.Fatalf("ожидалась закреплённая текстовая панель с быстрой тратой: %+v", messages)
	}
}

type testWidgetRates map[string]domain.Price

func (r testWidgetRates) Rate(_ context.Context, currency string, _ time.Time) (domain.Price, error) {
	if rate, ok := r[currency]; ok {
		return rate, nil
	}
	return 0, domain.ErrValidation
}

type testWidgetInputCurrencies map[int64]domain.InputCurrency

func (s testWidgetInputCurrencies) InputCurrency(_ context.Context, userID int64, _ bool) (domain.InputCurrency, error) {
	return s[userID], nil
}

func (s testWidgetInputCurrencies) SetInputCurrency(_ context.Context, userID int64, setting domain.InputCurrency) error {
	s[userID] = setting
	return nil
}

func TestDashboardWidgetEditsOnlyPersonalLimits(t *testing.T) {
	f := newFeedbackBot(t)
	ctx := t.Context()
	f.handler.service.WithInputCurrency(testWidgetInputCurrencies{}).WithRates(testWidgetRates{"GEL": 33_0000, "USD": 82_0000})
	if _, err := f.handler.service.SetInputCurrency(ctx, 7, "GEL", false); err != nil {
		t.Fatal(err)
	}
	if err := f.handler.service.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 8, Category: domain.Food, Amount: 9_00}); err != nil {
		t.Fatal(err)
	}
	key := expenseWidgetCategoryKey(domain.Food)
	maxQuery := dashboardLimitsPrefix + "set:" + key + ":999999999999.99:GEL"
	if len(maxQuery) > 64 {
		t.Fatalf("запрос виджета %d байт превышает лимит 64 байта: %s", len(maxQuery), maxQuery)
	}
	query := func(chatID int64, command string) string {
		t.Helper()
		f.fake.reset()
		f.handler.Handle(WithWidgetQuery(ctx, &WidgetQuery{
			ID: "limits", From: models.User{ID: 7}, MessageID: 60, Data: dashboardLimitsPrefix + command,
			Chat: &models.Chat{ID: chatID, Type: models.ChatTypePrivate},
		}), f.client, &models.Update{})
		answers := callsOf(f.fake, "answerWidgetQuery")
		if len(answers) != 1 {
			t.Fatalf("ожидался один ответ виджету: %+v", answers)
		}
		return answers[0].form["data"]
	}
	checkLimit := func(amount, currency string) {
		t.Helper()
		raw := query(7, "page:0")
		var page dashboardLimitsPage
		if err := json.Unmarshal([]byte(raw), &page); err != nil || len(raw) > maxWidgetChatData || len(page.Categories) != dashboardLimitsPageSize ||
			page.DefaultCurrency != "GEL" || page.Categories[0] != [4]string{key, "Продукты", amount, currency} {
			t.Fatalf("неверная страница личных лимитов: %s (%v)", raw, err)
		}
	}
	checkLimit("", "")
	for _, step := range []struct{ command, result, amount, currency string }{
		{"set:" + key + ":1000", textDashboardLimitSaved, "1000.00", "GEL"},
		{"set:" + key + ":1250.50:USD", textDashboardLimitSaved, "1250.50", "USD"},
		{"set:" + key + ":1500:ZZZ", textDashboardLimitRateFailed, "1250.50", "USD"},
		{"set:" + key + ":0:USD", textDashboardLimitInvalid, "1250.50", "USD"},
		{"remove:" + key, textDashboardLimitRemoved, "", ""},
	} {
		if result := query(7, step.command); !strings.Contains(result, step.result) {
			t.Fatalf("%s: %s", step.command, result)
		}
		checkLimit(step.amount, step.currency)
	}
	if result := query(8, "set:"+key+":10"); !strings.Contains(result, textInvalidButton) {
		t.Fatalf("чужой чат не должен менять лимит: %s", result)
	}
	checkLimit("", "")
	statuses, err := f.handler.service.CategoryLimitStatuses(ctx, 8)
	if err != nil || len(statuses.Items) != 1 || statuses.Items[0].Limit != 9_00 {
		t.Fatalf("чужой лимит изменился: %+v (%v)", statuses, err)
	}
}

func TestUnseenWidgetFallsBackToTextOnUserMessage(t *testing.T) {
	f := newFeedbackBot(t)
	widgets := widget.New(f.store)
	f.handler.WithWidgets(widgets)
	ctx := context.Background()
	if err := widgets.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}

	if err := f.store.UpsertUser(ctx, 7, "Костя"); err != nil {
		t.Fatal(err)
	}
	if err := widgets.RecordClient(ctx, 7, "10.4", "ios"); err != nil {
		t.Fatal(err)
	}
	f.handler.syncDashboard(ctx, f.client, 7, 7, true)
	if len(callsOf(f.fake, "sendWidget")) != 1 {
		t.Fatalf("expected initial sendWidget")
	}

	f.fake.reset()
	for _, id := range []int{10, 11} {
		f.handler.Handle(ctx, f.client, &models.Update{
			Message: &models.Message{
				ID:   id,
				Date: int(time.Now().Unix()),
				From: &models.User{ID: 7, FirstName: "Костя"},
				Chat: models.Chat{ID: 7, Type: models.ChatTypePrivate},
				Text: buttonHelp,
			},
		})
	}

	settings, err := widgets.Settings(ctx, 7)
	if err != nil || !settings.Enabled || settings.UnseenFallback || !settings.DashboardIsWidget {
		t.Fatalf("панель отключилась сразу после отправки: %+v (%v)", settings, err)
	}
	if unpins := callsOf(f.fake, "unpinChatMessage"); len(unpins) != 0 {
		t.Fatalf("старая карточка снята до окончания ожидания: %+v", unpins)
	}

	if disabled, err := f.store.RecordWidgetIncoming(ctx, 7, 12, time.Now().Add(time.Second)); err != nil || !disabled {
		t.Fatalf("после окончания ожидания fallback=%v (%v)", disabled, err)
	}
	f.handler.syncDashboard(ctx, f.client, 7, 7, false)

	settings, err = widgets.Settings(ctx, 7)
	if err != nil || settings.Enabled || !settings.UnseenFallback || settings.DashboardIsWidget {
		t.Fatalf("expected fallback to text dashboard, got %+v (%v)", settings, err)
	}
	if unpins := callsOf(f.fake, "unpinChatMessage"); len(unpins) != 1 {
		t.Fatalf("expected old widget to be unpinned, got %+v", unpins)
	}
	if pins := callsOf(f.fake, "pinChatMessage"); len(pins) != 1 {
		t.Fatalf("expected replacement text dashboard to be pinned, got %+v", pins)
	}
	if count := f.store.WidgetEventCount(domain.WidgetEventTextFallback); count != 1 {
		t.Fatalf("текстовых замен панели: %d", count)
	}
}

func TestDashboardCaptionShowsStreak(t *testing.T) {
	for _, tc := range []struct {
		days int
		want string
	}{
		{0, ""},
		{1, ""},
		{2, "🔥 Записи 2 дня подряд"},
		{15, "🔥 Записи 15 дней подряд"},
	} {
		caption := dashboardCaption(domain.DailyDashboard{StreakDays: tc.days})
		if tc.want == "" && strings.Contains(caption, "🔥") || tc.want != "" && !strings.Contains(caption, tc.want) {
			t.Fatalf("streak %d: caption %q", tc.days, caption)
		}
	}
}

func TestWidgetNotAllowedPausesAndAdminRetryClears(t *testing.T) {
	f := newFeedbackBot(t)
	widgets := widget.New(f.store)
	f.handler.WithPanel(auth.New(nil, map[int64]struct{}{7: {}}), "").WithWidgets(widgets)
	ctx := t.Context()
	if err := widgets.SetGlobalMode(ctx, domain.WidgetModeAuto); err != nil {
		t.Fatal(err)
	}
	if err := f.store.UpsertUser(ctx, 7, "Костя"); err != nil {
		t.Fatal(err)
	}
	if err := widgets.RecordClient(ctx, 7, "9.6", "ios"); err != nil {
		t.Fatal(err)
	}

	rejectWidgets := true
	widgetAttempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendWidget") {
			widgetAttempts++
			if rejectWidgets {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: INPUT_MEDIA_WIDGET_NOT_ALLOWED"}`))
				return
			}
		}
		f.fake.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	f.client = client

	f.handler.syncDashboard(ctx, f.client, 7, 7, true)
	if widgetAttempts != 1 {
		t.Fatalf("widgetAttempts = %d, want 1", widgetAttempts)
	}
	if len(callsOf(f.fake, "sendMessage")) != 1 {
		t.Fatalf("expected text fallback after INPUT_MEDIA_WIDGET_NOT_ALLOWED")
	}

	f.fake.reset()
	f.handler.syncDashboard(ctx, f.client, 7, 7, true)
	if widgetAttempts != 1 {
		t.Fatalf("expected paused sendWidget not to retry, got %d attempts", widgetAttempts)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, widgetShowCallback)
	sent := callsOf(f.fake, "sendMessage")
	if len(sent) != 1 || !strings.Contains(sent[0].form["text"], "INPUT_MEDIA_WIDGET_NOT_ALLOWED") || !strings.Contains(sent[0].form["reply_markup"], widgetRetryCallback) {
		t.Fatalf("unexpected admin status: %+v", sent)
	}

	rejectWidgets = false
	f.fake.reset()
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, widgetRetryCallback)
	edits := callsOf(f.fake, "editMessageText")
	if len(edits) != 1 || strings.Contains(edits[0].form["text"], "INPUT_MEDIA_WIDGET_NOT_ALLOWED") || strings.Contains(edits[0].form["reply_markup"], widgetRetryCallback) {
		t.Fatalf("pause not cleared in status message: %+v", edits)
	}

	f.handler.syncDashboard(ctx, f.client, 7, 7, true)
	if widgetAttempts != 2 || len(callsOf(f.fake, "sendWidget")) != 1 {
		t.Fatalf("expected sendWidget after admin retry: attempts=%d widgets=%d", widgetAttempts, len(callsOf(f.fake, "sendWidget")))
	}
}
