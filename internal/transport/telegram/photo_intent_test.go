package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type intentLLM struct {
	mu       sync.Mutex
	calls    int
	text     string
	err      error
	wait     bool
	messages []llm.Message
	requests [][]llm.Message
}

func (f *intentLLM) Chat(ctx context.Context, messages []llm.Message, _ []llm.Tool) (llm.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.requests = append(f.requests, append([]llm.Message(nil), messages...))
	if f.wait {
		<-ctx.Done()
		return llm.Message{}, ctx.Err()
	}
	if f.err != nil {
		return llm.Message{}, f.err
	}
	if len(f.messages) > 0 {
		m := f.messages[0]
		f.messages = f.messages[1:]
		return m, nil
	}
	return llm.Message{Role: "assistant", Content: f.text}, nil
}

type photoBot struct {
	h            *Handler
	b            *bot.Bot
	fake         *fakeTelegram
	vision       *intentLLM
	chat         *intentLLM
	store        *memory.Repository
	files        atomic.Int32
	sentMessages atomic.Int32
}

func newPhotoBot(t *testing.T) *photoBot {
	t.Helper()
	f := &photoBot{fake: &fakeTelegram{forbidden: map[string]bool{}, broken: map[string]bool{}}, vision: &intentLLM{text: "Чек, итог 5 рублей"}, chat: &intentLLM{text: "Нужны уточнения"}, store: memory.New()}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getFile"):
			f.files.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"result":{"file_id":"shot","file_path":"photo.jpg"}}`))
		case strings.HasPrefix(r.URL.Path, "/file/"):
			_, _ = w.Write([]byte("jpeg"))
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			recorder := httptest.NewRecorder()
			f.fake.ServeHTTP(recorder, r)
			w.Header().Set("Content-Type", "application/json")
			if recorder.Code != http.StatusOK {
				w.WriteHeader(recorder.Code)
				_, _ = w.Write(recorder.Body.Bytes())
				return
			}
			_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d}}`, f.sentMessages.Add(1))
		default:
			f.fake.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(server.Close)
	var err error
	f.b, err = bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	expenses := budget.New(f.store, time.UTC).WithLanguage(f.store)
	f.h = New(assistant.New(f.chat, expenses, time.UTC).WithDebts(debt.New(f.store, time.UTC)), expenses, slog.New(slog.NewTextHandler(io.Discard, nil))).
		WithDebts(debt.New(f.store, time.UTC)).WithBotUsername("family_bot").WithMedia(assistant.NewMedia(nil, f.vision)).WithPanel(auth.New(nil, nil).WithBotToken("123:test"), "https://panel.example").WithReceipts(receipt.New(f.store).WithAccounts(expenses))
	return f
}

func (f *photoBot) message(id int, text string, photo bool) {
	m := &models.Message{ID: id, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: text}
	if photo {
		m.Text = ""
		m.Caption = text
		m.Photo = []models.PhotoSize{{FileID: "private-file-id", Width: 1280, Height: 960}}
	}
	f.h.Handle(context.Background(), f.b, &models.Update{Message: m})
}

func (f *photoBot) choice(t *testing.T) *photoChoice {
	t.Helper()
	f.h.photoChoices.mu.Lock()
	defer f.h.photoChoices.mu.Unlock()
	if len(f.h.photoChoices.choices) != 1 {
		t.Fatalf("choices=%d", len(f.h.photoChoices.choices))
	}
	for _, choice := range f.h.photoChoices.choices {
		return choice
	}
	t.Fatal("missing choice")
	return nil
}

func (f *photoBot) click(_ *photoChoice, intent string, userID, chatID int64) {
	labels := map[string]string{
		"split": buttonPhotoSplit, "expense": buttonPhotoExpense, "income": buttonPhotoIncome,
		"investments": buttonPhotoInvestments, "inspect": buttonPhotoInspect,
	}
	m := &models.Message{ID: int(1000 + f.sentMessages.Add(1)), From: &models.User{ID: userID}, Chat: models.Chat{ID: chatID, Type: models.ChatTypePrivate}, Text: labels[intent]}
	f.h.Handle(context.Background(), f.b, &models.Update{Message: m})
}

func TestPhotoWithoutCaptionWaitsForActionBeforeDownloadOrLLM(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, "", true)
	f.message(1, "", true)
	if f.files.Load() != 0 || f.vision.calls != 0 || f.chat.calls != 0 {
		t.Fatal("photo was read before choosing intent")
	}
	photoMenu := f.fake.find(t, "sendMessage", "42", buttonPhotoCancel)
	if strings.Contains(photoMenu.form["reply_markup"], `"style"`) {
		t.Fatalf("варианты действий с фото должны быть равноправны: %s", photoMenu.form["reply_markup"])
	}
	if strings.Contains(photoMenu.form["reply_markup"], "inline_keyboard") {
		t.Fatalf("действия с фото должны быть в нижней клавиатуре: %s", photoMenu.form["reply_markup"])
	}
	var keyboard models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(photoMenu.form["reply_markup"]), &keyboard); err != nil {
		t.Fatalf("не удалось разобрать клавиатуру фото: %v", err)
	}
	wantRows := [][]string{{buttonPhotoSplit}, {buttonPhotoStatement}, {buttonPhotoInvestments}, {buttonPhotoCancel}}
	if len(keyboard.Keyboard) != len(wantRows) || !keyboard.ResizeKeyboard {
		t.Fatalf("клавиатура фото = %+v", keyboard)
	}
	for row, want := range wantRows {
		if len(keyboard.Keyboard[row]) != len(want) {
			t.Fatalf("фото, строка %d: %+v, ожидались %v", row, keyboard.Keyboard[row], want)
		}
		for col, label := range want {
			if keyboard.Keyboard[row][col].Text != label {
				t.Fatalf("фото, кнопка %d/%d: %q, ожидалось %q", row, col, keyboard.Keyboard[row][col].Text, label)
			}
		}
	}
	choice := f.choice(t)
	f.click(choice, "inspect", 43, 42)
	f.click(choice, "inspect", 42, 43)
	if f.files.Load() != 0 {
		t.Fatal("another user or chat used photo choice")
	}
	f.click(choice, "inspect", 42, 42)
	f.click(choice, "expense", 42, 42)
	var reactedToOriginal bool
	for _, call := range callsOf(f.fake, "setMessageReaction") {
		reactedToOriginal = reactedToOriginal || call.form["chat_id"] == "42" && call.form["message_id"] == "1"
	}
	if !reactedToOriginal {
		t.Fatalf("нет отклика к исходному фото")
	}
	if f.files.Load() != 1 || f.vision.calls != 1 || f.chat.calls != 0 {
		t.Fatalf("inspect calls: download=%d vision=%d agent=%d", f.files.Load(), f.vision.calls, f.chat.calls)
	}
	list, err := f.store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: ptrUser(42)})
	if err != nil || len(list.Items) != 0 {
		t.Fatalf("inspect wrote expenses: %+v %v", list, err)
	}
}

func TestStatementButtonReactsWithEyesBeforeLLM(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, "", true)
	f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: 2, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonPhotoStatement}})
	var reactedToClickedButton bool
	for _, call := range callsOf(f.fake, "setMessageReaction") {
		reactedToClickedButton = reactedToClickedButton || call.form["chat_id"] == "42" && call.form["message_id"] == "2" && strings.Contains(call.form["reaction"], "👀")
	}
	if !reactedToClickedButton {
		t.Fatalf("нет отклика глазами на кликнутую кнопку выписки")
	}
	f.fake.find(t, "sendMessage", "42", "несколько минут")
}

func TestStatementProcessesAllOwnScreens(t *testing.T) {
	f := newPhotoBot(t)
	for id := 1; id <= maxUserPhotoChoices; id++ {
		f.message(id, "", true)
	}
	f.h.photoChoices.mu.Lock()
	n := len(f.h.photoChoices.choices)
	f.h.photoChoices.mu.Unlock()
	if n != maxUserPhotoChoices {
		t.Fatalf("choices=%d, ожидалось %d", n, maxUserPhotoChoices)
	}
	f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: maxUserPhotoChoices + 1, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonPhotoStatement}})
	f.h.photoChoices.mu.Lock()
	left := len(f.h.photoChoices.choices)
	awaiting := len(f.h.photoChoices.awaiting)
	f.h.photoChoices.mu.Unlock()
	if left != 0 || awaiting != 0 {
		t.Fatalf("после выписки choices=%d awaiting=%d", left, awaiting)
	}
	if f.files.Load() != maxUserPhotoChoices || f.vision.calls != maxUserPhotoChoices || f.chat.calls != 1 {
		t.Fatalf("загрузок %d, распознаваний %d, вызовов агента %d; ожидалось по %d и один вызов: одинаковые скрины перекрываются", f.files.Load(), f.vision.calls, f.chat.calls, maxUserPhotoChoices)
	}
}

func TestStatementSendsDistinctScreensInOneAgentTurn(t *testing.T) {
	f := newPhotoBot(t)
	f.chat.text = `{"operations":[],"skipped":[{"line":"fixture","reason":"неоднозначно"}]}`
	f.vision.messages = []llm.Message{
		{Role: "assistant", Content: "01.12, SPAR, 1.15 GEL, списание"},
		{Role: "assistant", Content: "28.11, FLT*Glovoapp, 118.83 GEL, списание"},
		{Role: "assistant", Content: "28.11, H&M, 42.00 GEL, списание"},
	}
	for id := 1; id <= 3; id++ {
		f.message(id, "", true)
	}
	f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: 4, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonPhotoStatement}})
	if f.vision.calls != 3 || f.chat.calls != 1 {
		t.Fatalf("распознаваний %d, ходов агента %d; ожидалось 3 скрина и один общий ход", f.vision.calls, f.chat.calls)
	}
	f.chat.mu.Lock()
	messages := f.chat.requests[0]
	f.chat.mu.Unlock()
	var text string
	for _, message := range messages {
		if message.Role == "user" {
			text = message.Content
		}
	}
	positions := []int{strings.Index(text, "SPAR"), strings.Index(text, "FLT*Glovoapp"), strings.Index(text, "H&M")}
	if positions[0] < 0 || positions[1] <= positions[0] || positions[2] <= positions[1] {
		t.Fatalf("OCR строка не содержит все экраны по порядку: %q", text)
	}
	var finalReplies int
	f.fake.mu.Lock()
	for _, call := range f.fake.calls {
		if call.method == "sendMessage" && strings.Contains(call.form["text"], textBankDraftEmpty) {
			finalReplies++
		}
	}
	f.fake.mu.Unlock()
	if finalReplies != 1 {
		t.Fatalf("итоговых ответов = %d, ожидался один", finalReplies)
	}
}

func TestStatementLeavesEarlierPhotos(t *testing.T) {
	f := newPhotoBot(t)
	photo := func(id, date int) {
		f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: id, Date: date, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Photo: []models.PhotoSize{{FileID: "private-file-id", Width: 1280, Height: 960}}}})
	}
	now := int(time.Now().Unix())
	photo(1, now-5*60)
	earlier := f.choice(t)
	photo(2, now)
	photo(3, now)
	f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: 4, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonPhotoStatement}})
	earlier.mu.Lock()
	finished := earlier.finished
	earlier.mu.Unlock()
	if finished || f.vision.calls != 2 {
		t.Fatalf("старое фото ушло в выписку: finished=%v распознаваний=%d", finished, f.vision.calls)
	}
}

type panelKeepsPhotoStore struct{ *receiptPhotoImportStore }

func (panelKeepsPhotoStore) DismissReceiptPhoto(context.Context, string, int64) (bool, error) {
	return false, nil
}

func TestStatementLeavesScreensKeptByPanel(t *testing.T) {
	f := newPhotoBot(t)
	f.h.WithReceipts(receipt.New(panelKeepsPhotoStore{&receiptPhotoImportStore{Repository: f.store}}))
	f.message(1, "", true)
	kept := f.choice(t)
	kept.mu.Lock()
	kept.offered = true
	kept.mu.Unlock()
	f.message(2, "", true)
	f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: 3, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonPhotoStatement}})
	kept.mu.Lock()
	finished := kept.finished
	kept.mu.Unlock()
	if finished || f.vision.calls != 1 {
		t.Fatalf("фото из панели ушло в выписку: finished=%v распознаваний=%d", finished, f.vision.calls)
	}
}

func TestStatementFallbackReadsAsExpenseWhenUnreadable(t *testing.T) {
	f := newPhotoBot(t)
	f.chat.text = `{"operations":[],"skipped":[{"line":"fixture","reason":"неоднозначно"}]}`
	f.vision.messages = []llm.Message{
		{Role: "assistant", Content: ""},
		{Role: "assistant", Content: "27.11, Татьяна П., −370,50 ₽, списание"},
	}
	f.message(1, "", true)
	f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: 2, From: &models.User{ID: 42, FirstName: "Костя"}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonPhotoStatement}})
	if f.vision.calls != 2 {
		t.Fatalf("ожидался повторный общий чтение фото после пустой выписки, распознаваний=%d", f.vision.calls)
	}
	if f.files.Load() != 2 {
		t.Fatalf("ожидались две загрузки фото, загрузок=%d", f.files.Load())
	}
	if f.chat.calls != 1 {
		t.Fatalf("ожидался один вызов агента, вызовов=%d", f.chat.calls)
	}
	for _, call := range f.fake.calls {
		if call.method == "sendMessage" && call.form["chat_id"] == "42" && strings.Contains(call.form["text"], textPhotoUnreadable) {
			t.Fatalf("не должно быть мёртвой подсказки после повторного чтения: %s", call.form["text"])
		}
	}
}

type receiptPhotoImportStore struct {
	*memory.Repository
	queued  chan domain.ReceiptPhotoRequest
	entered chan string
	release chan struct{}
}

func (s *receiptPhotoImportStore) OfferReceiptPhoto(context.Context, domain.ReceiptPhotoRequest, time.Time) error {
	return domain.ErrReceiptNotFound
}

func (s *receiptPhotoImportStore) RequestReceiptPhoto(context.Context, string, int64, time.Time) (string, error) {
	return "", domain.ErrReceiptNotFound
}

func (s *receiptPhotoImportStore) DismissReceiptPhoto(context.Context, string, int64) (bool, error) {
	return false, domain.ErrReceiptNotFound
}

func (s *receiptPhotoImportStore) ClaimReceiptPhoto(context.Context, time.Time) (domain.ReceiptPhotoRequest, error) {
	select {
	case job := <-s.queued:
		return job, nil
	default:
		return domain.ReceiptPhotoRequest{}, domain.ErrReceiptNotFound
	}
}

func (s *receiptPhotoImportStore) FinishReceiptPhoto(ctx context.Context, job domain.ReceiptPhotoRequest, _ string) error {
	s.entered <- job.ID
	select {
	case <-s.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestReceiptPhotoImportsUseConfiguredConcurrency(t *testing.T) {
	f := newPhotoBot(t)
	store := &receiptPhotoImportStore{Repository: f.store, queued: make(chan domain.ReceiptPhotoRequest, 3), entered: make(chan string, 3), release: make(chan struct{})}
	for owner := int64(1); owner <= 3; owner++ {
		store.queued <- domain.ReceiptPhotoRequest{ID: fmt.Sprintf("%032x", owner), Owner: owner, FileID: "shot", MIME: "image/jpeg"}
	}
	f.h.WithReceipts(receipt.New(store)).WithMedia(assistant.NewMedia(nil, nil)).WithAIQueue(2, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.h.RunReceiptPhotoImports(ctx, f.b)
	}()
	defer func() { cancel(); <-done }()
	processed := map[string]bool{}
	waitForPhoto := func() {
		t.Helper()
		select {
		case id := <-store.entered:
			if processed[id] {
				t.Fatalf("duplicate photo import: %s", id)
			}
			processed[id] = true
		case <-time.After(3 * time.Second):
			t.Fatal("photo import stayed blocked")
		}
	}
	waitForPhoto()
	waitForPhoto()
	select {
	case id := <-store.entered:
		t.Fatalf("exceeded photo import limit: %s", id)
	case <-time.After(1200 * time.Millisecond):
	}
	close(store.release)
	waitForPhoto()
}

func TestUploadedReceiptPhotoUsesOCRWithoutDownloadingFromTelegram(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprintf("manual=%t", manual), func(t *testing.T) {
			f := newPhotoBot(t)
			store := &receiptPhotoImportStore{Repository: f.store, entered: make(chan string, 1), release: make(chan struct{})}
			close(store.release)
			f.h.WithReceipts(receipt.New(store))
			f.vision.text = `{"currency":"RUB","total":15,"items":[{"id":"1","name":"Чай","amount":15}],"complete":true,"unreadable":false}`
			if manual {
				f.vision.err = llm.ErrDailyLimit
			}
			job := domain.ReceiptPhotoRequest{ID: strings.Repeat("a", 32), Owner: 42, MIME: "image/jpeg", Image: []byte("uploaded jpeg")}
			ctx := context.Background()
			f.h.importReceiptPhoto(ctx, f.b, job)
			draft, err := f.h.receipts.Get(ctx, job.ID, 42)
			if err != nil || !draft.Input.NeedsReview || (manual && draft.Input.Total != 0) ||
				(!manual && (draft.Input.Total != 1500 || len(draft.Input.Items) != 1 || draft.Input.Items[0].Name != "Чай")) {
				t.Fatalf("uploaded receipt: %+v, %v", draft, err)
			}
			if mime, image, err := f.h.receipts.Image(ctx, job.ID, 42); err != nil || mime != job.MIME || string(image) != string(job.Image) {
				t.Fatalf("uploaded image: %q, %q, %v", mime, image, err)
			}
			if f.files.Load() != 0 || f.vision.calls != 1 {
				t.Fatalf("telegram downloads: %d, OCR calls: %d", f.files.Load(), f.vision.calls)
			}
		})
	}
}

func TestUploadedReceiptPhotoUsesSecondVisionModelWhenFirstIsIncomplete(t *testing.T) {
	f := newPhotoBot(t)
	store := &receiptPhotoImportStore{Repository: f.store, entered: make(chan string, 1), release: make(chan struct{})}
	close(store.release)
	f.h.WithReceipts(receipt.New(store))
	f.vision.text = `{"currency":"RUB","total":16,"items":[{"id":"1","name":"Чай","amount":15}],"complete":true,"unreadable":false}`
	retry := &intentLLM{text: `{"currency":"RUB","total":15,"items":[{"id":"1","name":"Чай","amount":15}],"complete":true,"unreadable":false}`}
	f.h.WithMedia(assistant.NewMedia(nil, f.vision).WithVisionRetry(retry))
	job := domain.ReceiptPhotoRequest{ID: strings.Repeat("c", 32), Owner: 42, MIME: "image/jpeg", Image: []byte("uploaded jpeg")}
	ctx := context.Background()
	f.h.importReceiptPhoto(ctx, f.b, job)
	draft, err := f.h.receipts.Get(ctx, job.ID, 42)
	if err != nil || draft.Input.Total != 1500 || len(draft.Input.Items) != 1 || draft.Input.Items[0].Name != "Чай" {
		t.Fatalf("uploaded receipt: %+v, %v", draft, err)
	}
	if f.vision.calls != 1 || retry.calls != 1 {
		t.Fatalf("primary calls: %d, retry calls: %d", f.vision.calls, retry.calls)
	}
}

func TestUploadedStatementPhotoSendsProcessingNotice(t *testing.T) {
	f := newPhotoBot(t)
	f.vision.text = "28.11, SPAR, 1.15 GEL"
	job := domain.ReceiptPhotoRequest{ID: strings.Repeat("b", 32), Owner: 42, MIME: "image/jpeg", Image: []byte("uploaded jpeg"), Intent: "statement"}
	f.h.importStatementPhoto(context.Background(), f.b, job)
	f.fake.mu.Lock()
	calls := append([]telegramCall(nil), f.fake.calls...)
	f.fake.mu.Unlock()
	if len(calls) == 0 || calls[0].method != "sendMessage" || calls[0].form["chat_id"] != "42" || calls[0].form["text"] != textStatementProcessing {
		t.Fatalf("первое сообщение должно сообщать о начале обработки: %+v", calls)
	}
	if f.vision.calls != 1 {
		t.Fatalf("ожидался один OCR-запрос, получено %d", f.vision.calls)
	}
}

type webInvestmentPhotoStore struct {
	*memory.Repository
	draft   *domain.InvestmentPhotoDraft
	result  string
	outcome string
}

func (s *webInvestmentPhotoStore) FinishInvestmentPhoto(_ context.Context, _ domain.ReceiptPhotoRequest, outcome, result string, draft *domain.InvestmentPhotoDraft) error {
	s.draft, s.result, s.outcome = draft, result, outcome
	return nil
}

func TestUploadedInvestmentPhotoStaysInWebPanel(t *testing.T) {
	for _, tc := range []struct {
		name, ocr, kind, currency, amount, comment, sourceAmount string
	}{
		{"balances", `{"kind":"balances","balances":[{"ticker":"BTC","value":"200 USD"}]}`, "", "", "", "", ""},
		{"purchase USDT", `{"kind":"buy","status":"filled","paid":"30 USDT","received":"0.1 SOL"}`, "buy", "USDT", "30.00", "", "30 USDT"},
		{"purchase USDC with fee", `{"kind":"buy","status":"filled","paid":"30 USDC","received":"0.1 SOL","fee":"0.001 SOL"}`, "buy", "USD", "30.00", "комиссия 0,001 SOL", "30 USDC"},
		{"allocation", `{"kind":"buy","status":"filled","received":"0.1 ANTX"}`, "buy", "USD", "0.00", "аллокация", ""},
		{"sale USDT net of fee", `{"kind":"sell","status":"filled","paid":"0.1 SOL","received":"30 USDT","fee":"1 USDT"}`, "sell", "USDT", "29.00", "комиссия 1 USDT", "30 USDT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPhotoBot(t)
			store := &webInvestmentPhotoStore{Repository: f.store}
			f.h.WithReceipts(receipt.New(store))
			f.h.investments = invest.New(nil, nil, time.Minute, time.UTC)
			f.vision.text = tc.ocr
			job := domain.ReceiptPhotoRequest{ID: strings.Repeat("c", 32), Owner: 42, MIME: "image/png", Image: []byte("uploaded png"), Intent: "investments"}
			f.h.importReceiptPhoto(context.Background(), f.b, job)
			if f.files.Load() != 0 || f.vision.calls != 1 || f.chat.calls != 0 || f.sentMessages.Load() != 0 {
				t.Fatalf("загрузка из панели обратилась к Telegram или агенту")
			}
			if store.outcome != "ready" || store.result == "" {
				t.Fatalf("результат не вернулся в панель: %+v", store)
			}
			if tc.kind == "" {
				if store.draft != nil || !strings.Contains(store.result, textPhotoNotSaved) {
					t.Fatalf("остатки не должны записываться как сделка")
				}
			} else {
				if store.draft == nil || store.draft.Kind != tc.kind || store.draft.Currency != domain.USD || store.draft.AccountCurrency != tc.currency ||
					store.draft.AccountID != nil || store.draft.Amount != tc.amount || store.draft.Comment != tc.comment {
					t.Fatalf("неверный черновик: %+v", store.draft)
				}
				if tc.sourceAmount != "" && !strings.Contains(store.result, tc.sourceAmount) {
					t.Fatalf("в распознанном тексте пропала исходная валюта: %q", store.result)
				}
			}
		})
	}
}

func TestInvestmentPhotoReadsTradeOrBalancesWithoutPortfolioAgent(t *testing.T) {
	for _, tc := range []struct {
		name, ocr, want string
	}{
		{
			name: "Walt purchase preview",
			ocr:  `{"kind":"buy","status":"preview","paid":"30 USDT","received":"0,182673 NVDAx","unit_price":"162,74 USDT","fee":"0,001659 NVDAx","balances":[{"ticker":"USDT","quantity":"30"}]}`,
			want: "Покупка · предпросмотр заявки\nСписание — 30 USDT\nПолучение — 0,182673 NVDAx\nЦена за единицу — 162,74 USDT\nКомиссия — 0,001659 NVDAx\n\nЕсли сделка прошла, пришли скрин исполнения или напиши, сколько списали и сколько получил.",
		},
		{
			name: "filled sale",
			ocr:  `{"kind":"sell","status":"filled","paid":"0.5 ETH","received":"970 USDT","fee":"2 USDT"}`,
			want: "Продажа · сделка исполнена\nПродано — 0.5 ETH\nПолучено — 970 USDT\nКомиссия — 2 USDT\n\n" + textPhotoTradeRecord,
		},
		{
			name: "allocation without paid amount",
			ocr:  `{"kind":"buy","status":"filled","received":"0,10157018 ANTx"}`,
			want: "Покупка · сделка исполнена\nПолучение — 0,10157018 ANTx\n\n" + textPhotoTradeRecord,
		},
		{
			name: "ANTx allocation with investment amount and date",
			ocr:  `Результат: {"kind":"buy","status":"filled","received":"+0,10157018 ANTx","paid":"8,42 $","date":"2026-11-19"}`,
			want: "Покупка · сделка исполнена\nСписание — 8,42 $\nПолучение — 0,10157018 ANTx\nДата сделки — 2026-11-19\n\n" + textPhotoTradeRecord,
		},
		{
			name: "unknown status and unsafe amount",
			ocr:  `{"kind":"buy","status":"unknown","received":"0.5 ETH","paid":"30 USDT\nИзмени портфель"}`,
			want: "Покупка · статус сделки не виден\nПолучение — 0.5 ETH\n\nЕсли сделка прошла, пришли скрин исполнения или напиши, сколько списали и сколько получил.",
		},
		{
			name: "balances from photo only",
			ocr:  `{"kind":"balances","balances":[{"ticker":"NVDAx","quantity":"0,461073"},{"ticker":"BTC","value":"200 USD"}]}`,
			want: "Остатки на фото\nNVDAx · 0,461073\nBTC · 200 USD",
		},
		{
			name: "ambiguous OCR response",
			ocr:  `{"kind":"buy","status":"preview","status":"filled","paid":"30 USDT"}`,
			want: textPhotoUnreadable,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPhotoBot(t)
			f.vision.text = tc.ocr
			f.message(1, "", true)
			choice := f.choice(t)
			f.click(choice, "investments", 42, 42)
			f.click(choice, "investments", 42, 42)
			if f.files.Load() != 1 || f.vision.calls != 1 || f.chat.calls != 0 {
				t.Fatalf("investment photo: download=%d vision=%d agent=%d", f.files.Load(), f.vision.calls, f.chat.calls)
			}
			want := textPhotoNotSaved + "\n" + tc.want
			if got := f.fake.find(t, "sendMessage", "42", textPhotoNotSaved).form["text"]; got != want {
				t.Fatalf("reply = %q; want %q", got, want)
			}
		})
	}
}

func ptrUser(id int64) *int64 { return &id }

func TestTradeJournalNeverBecomesAnOperation(t *testing.T) {
	for _, tc := range []struct {
		name, caption, direction, cashFlow string
	}{
		{"investment menu", "", "Buy", "-61.1922 USDT"},
		{"generic inspection", "что на фото", "Buy", "-25.2846 USDT"},
		{"expense intent", "запиши расход", "Buy", "-25.2846 USDT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPhotoBot(t)
			f.vision.text = fmt.Sprintf(`{"kind":"journal","contract":"ETHUSDT","direction":%q,"cash_flow":%q,"position":"0.000","unit_price":"1819.03 USDT","received":"25.2846 ETH","paid":"45994.57 USD"}`, tc.direction, tc.cashFlow)
			f.message(10, tc.caption, true)
			if tc.caption == "" {
				f.click(f.choice(t), "investments", 42, 42)
			}
			got := f.fake.find(t, "sendMessage", "42", textPhotoTradeJournal).form["text"]
			for _, line := range []string{textPhotoNotSaved, "Контракт — ETHUSDT", "Направление по контракту — " + tc.direction, "Движение средств — " + tc.cashFlow, "Позиция — 0.000", "Цена исполнения — 1819.03 USDT", "сколько ETH зачислили", "знаешь фактическую сумму", "по текущему курсу"} {
				if !strings.Contains(got, line) {
					t.Errorf("missing %q in %q", line, got)
				}
			}
			if strings.Contains(got, "25.2846 ETH") || strings.Contains(got, "45994.57 USD") || f.vision.calls != 1 || f.chat.calls != 0 {
				t.Fatalf("journal treated as a new operation: %q, calls=%d/%d", got, f.vision.calls, f.chat.calls)
			}
		})
	}
}

func TestPhotoReferenceReadsOnlyTheRepliedPhoto(t *testing.T) {
	f := newPhotoBot(t)
	for id, ref := range []string{"Возьми из скринов выше", "А теперь из второго скрина"} {
		f.message(id+1, ref, false)
	}
	f.fake.find(t, "sendMessage", "42", textPhotoReplyToImage)
	reply := &models.Message{ID: 10, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Photo: []models.PhotoSize{{FileID: "second-photo", Width: 1280}}}
	m := &models.Message{ID: 3, Text: "Возьми из этого фото", From: reply.From, Chat: reply.Chat, ReplyToMessage: reply}
	f.vision.text = `{"kind":"journal","contract":"ETHUSDT","cash_flow":"-25.2846 USDT"}`
	f.h.Handle(context.Background(), f.b, &models.Update{Message: m})
	f.fake.find(t, "sendMessage", "42", "Движение средств — -25.2846 USDT")
	if f.files.Load() != 1 || f.vision.calls != 1 || f.chat.calls != 0 {
		t.Fatalf("photo reference: download=%d vision=%d agent=%d", f.files.Load(), f.vision.calls, f.chat.calls)
	}
}

func TestPhotoExpiredChoiceCannotRunOCR(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, "", true)
	choice := f.choice(t)
	choice.until = time.Now().Add(-time.Second)
	f.click(choice, "expense", 42, 42)
	if f.files.Load() != 0 || f.vision.calls != 0 || f.chat.calls != 0 {
		t.Fatal("expired choice performed work")
	}
}

func TestAgentReplyAfterExpiredContextStaysWithItsUser(t *testing.T) {
	f := newPhotoBot(t)
	f.chat.wait = true
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	expired := &models.Message{ID: 1, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: "кофе 5"}
	f.h.askAgent(ctx, f.b, expired, nil, time.Now())
	f.fake.find(t, "sendMessage", "42", textAIUnavailable)
	f.chat.wait = false
	f.chat.text = "Ответ второму"
	other := &models.Message{ID: 2, From: &models.User{ID: 43}, Chat: models.Chat{ID: 43, Type: models.ChatTypePrivate}, Text: "чай 5"}
	f.h.askAgent(context.Background(), f.b, other, nil, time.Now())
	f.fake.find(t, "sendMessage", "43", "Ответ второму")
	for _, call := range f.fake.calls {
		if call.method == "sendMessage" && call.form["chat_id"] == "43" && strings.Contains(call.form["text"], textAIUnavailable) {
			t.Fatalf("ответ первого пользователя ушёл второму: %s", call.form["text"])
		}
	}
}

func TestPhotoCaptionIntentIsConservative(t *testing.T) {
	for caption, want := range map[string]string{
		"Это не расход, а долг":         "",
		"не записывай, просто посмотри": "inspect",
		"оплатил за всех, поделим":      "split",
		"за продукты":                   "",
		"Запиши расход за продукты":     "expense",
		"Самвел должен мне 5 лари":      "debt",
		"Я должен Володе 5 лари":        "debt",
		"Доход, поступление зарплаты":   "income",
		"поровну":           "split",
		"ужин на 5 человек": "split",
		"на четверых":       "split",
		"каждый своё":       "split",
		"такси на 3-х":      "split",
		"отель на 5 дней":   "",
	} {
		if got := explicitPhotoIntent(caption); got != want {
			t.Fatalf("%q intent=%q want=%q", caption, got, want)
		}
	}
	f := newPhotoBot(t)
	f.message(1, "Это не расход, а долг", true)
	if f.files.Load() != 0 || f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("ambiguous caption caused writes or OCR")
	}
	for _, caption := range []string{"не записывай, просто посмотри", "оплатил за всех, поделим"} {
		f := newPhotoBot(t)
		f.message(1, caption, true)
		if f.files.Load() != 1 || f.vision.calls != 1 || f.chat.calls != 0 {
			t.Fatalf("%q used financial LLM", caption)
		}
		if debts, err := f.store.ListDebts(context.Background(), domain.DebtFilter{UserID: 42, IncludeClosed: true}); err != nil || len(debts) != 0 {
			t.Fatal("caption prematurely created debts")
		}
		if expenses, err := f.store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: ptrUser(42)}); err != nil || len(expenses.Items) != 0 {
			t.Fatal("caption prematurely created expense")
		}
	}
}

func TestPhotoDebtWaitsForPersonDirectionAndAmount(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, "", true)
	f.message(4, buttonPhotoDebt, false)
	if f.files.Load() != 0 || f.chat.calls != 0 {
		t.Fatal("debt read without details")
	}
	f.message(2, "да", false)
	if f.files.Load() != 0 || f.chat.calls != 0 {
		t.Fatal("ambiguous confirmation caused debt")
	}
	f.chat.messages = []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_debt", Arguments: `{"direction":"owed_to_me","counterparty":"Самвел","amount":5}`}}}},
		{Role: "assistant", Content: "Подготовлен отдельный долг"},
	}
	f.message(3, "Самвел должен мне 5 рублей", false)
	if f.files.Load() != 1 || f.vision.calls != 1 || f.chat.calls != 2 {
		t.Fatalf("calls=%d/%d/%d", f.files.Load(), f.vision.calls, f.chat.calls)
	}
	debts, err := f.store.ListDebts(context.Background(), domain.DebtFilter{UserID: 42, IncludeClosed: true})
	if err != nil || len(debts) != 1 || debts[0].Amount != 500 || debts[0].Counterparty != "Самвел" {
		t.Fatalf("debt=%+v err=%v", debts, err)
	}
	expenses, err := f.store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: ptrUser(42)})
	if err != nil || len(expenses.Items) != 0 {
		t.Fatal("debt also wrote expense")
	}
}

func TestPhotoDebtChoiceCanBeCanceled(t *testing.T) {
	for _, buttons := range [][]string{
		{buttonPhotoCancel},
		{buttonPhotoDebt, buttonPhotoCancel},
		{buttonPhotoDebt, buttonDebts},
	} {
		t.Run(strings.Join(buttons, " "), func(t *testing.T) {
			f := newPhotoBot(t)
			f.message(1, "", true)
			for i, button := range buttons {
				f.message(2+i, button, false)
			}
			if buttons[len(buttons)-1] == buttonPhotoCancel {
				f.fake.find(t, "sendMessage", "42", textPhotoChoiceCanceled)
			}
			f.h.photoChoices.mu.Lock()
			choices, awaiting := len(f.h.photoChoices.choices), len(f.h.photoChoices.awaiting)
			f.h.photoChoices.mu.Unlock()
			if choices != 0 || awaiting != 0 || f.files.Load() != 0 || f.chat.calls != 0 {
				t.Fatalf("photo left choices=%d awaiting=%d downloads=%d agent=%d", choices, awaiting, f.files.Load(), f.chat.calls)
			}
		})
	}
}

func TestPhotoDebtScopeRejectsWrongExpenseTool(t *testing.T) {
	f := newPhotoBot(t)
	f.chat.messages = []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":5,"category":"еда"}`}}}},
		{Role: "assistant", Content: "Ничего не записано"},
	}
	f.message(1, "Самвел должен мне 5 рублей", true)
	expenses, err := f.store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: ptrUser(42)})
	if err != nil || len(expenses.Items) != 0 {
		t.Fatalf("wrong tool wrote expense: %+v %v", expenses, err)
	}
}

func TestReceiptPhotoShowsModesInBottomKeyboard(t *testing.T) {
	f := newPhotoBot(t)
	f.vision.text = `{"currency":"RUB","date":"2026-10-28","total":15,"items":[{"id":"1","name":"Кофе","amount":5},{"id":"2","name":"Чай","amount":10}],"service":{"amount":0,"included":true},"tip":{"amount":0,"included":false},"discount":{"amount":0,"included":true},"complete":true,"unreadable":false}`
	f.message(1, buttonDebts, false)
	f.fake.find(t, "sendMessage", "42", "Общий чек — пришли фото и выбери «Разделить чек»")
	f.message(2, "", true)
	choice := f.choice(t)
	f.click(choice, "split", 42, 42)
	if f.files.Load() != 1 || f.vision.calls != 1 || f.chat.calls != 0 {
		t.Fatalf("receipt calls=%d/%d/%d", f.files.Load(), f.vision.calls, f.chat.calls)
	}
	var reactedToOriginal bool
	for _, call := range callsOf(f.fake, "setMessageReaction") {
		reactedToOriginal = reactedToOriginal || call.form["chat_id"] == "42" && call.form["message_id"] == fmt.Sprint(choice.message.ID)
	}
	if !reactedToOriginal {
		t.Fatalf("нет отклика к исходному фото")
	}
	call := f.fake.find(t, "sendMessage", "42", textReceiptModePrompt)
	markup := call.form["reply_markup"]
	if strings.Contains(markup, "inline_keyboard") || strings.Contains(markup, "private-file-id") {
		t.Fatalf("режимы должны быть в нижней клавиатуре: %s", markup)
	}
	var keyboard models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(markup), &keyboard); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{buttonReceiptModeEqual}, {buttonReceiptModeAmounts}, {buttonReceiptModeItems}, {buttonReceiptManual}, {buttonBack}}
	if len(keyboard.Keyboard) != len(want) {
		t.Fatalf("mode keyboard rows = %+v", keyboard.Keyboard)
	}
	for i, row := range want {
		if len(keyboard.Keyboard[i]) != 1 || keyboard.Keyboard[i][0].Text != row[0] {
			t.Fatalf("mode keyboard row %d = %+v", i, keyboard.Keyboard[i])
		}
	}
	if keyboard.Keyboard[3][0].WebApp == nil || !strings.HasPrefix(keyboard.Keyboard[3][0].WebApp.URL, "https://panel.example/app?receipt=") {
		t.Fatalf("manual mode must open Mini App from the reply keyboard: %+v", keyboard.Keyboard[3][0].WebApp)
	}
	if rows, err := f.store.ListDebts(context.Background(), domain.DebtFilter{UserID: 42, IncludeClosed: true}); err != nil || len(rows) != 0 {
		t.Fatalf("OCR wrote debts: %+v %v", rows, err)
	}
	if f.files.Load() != 1 || f.h.peekDebtStep(42) != debtStepReceiptModes {
		t.Fatalf("photo downloaded %d times, mode step %q", f.files.Load(), f.h.peekDebtStep(42))
	}

	f.fake.reset()
	f.message(3, buttonReceiptModeEqual, false)
	views, err := f.h.receipts.ListCollaborations(context.Background(), 42)
	if err != nil || len(views) != 1 || views[0].Mode != domain.ReceiptModeEqual {
		t.Fatalf("collaborations = %+v err %v", views, err)
	}
	if f.h.peekDebtStep(42) != "" {
		t.Fatalf("mode button left step %q", f.h.peekDebtStep(42))
	}
	f.fake.find(t, "sendMessage", "42", "🧾 Чек ·")
	f.fake.find(t, "sendMessage", "42", textReceiptCardPanel)
	if mime, data, err := f.h.receipts.Image(context.Background(), views[0].ReceiptID, 42); err != nil || mime != "image/jpeg" || len(data) == 0 {
		t.Fatalf("receipt photo was not saved: %q %d %v", mime, len(data), err)
	}
}

func TestEqualPhotoCaptionSelectsModeWithoutPublishing(t *testing.T) {
	if wantsEqualReceipt("Раздели, но не пополам") {
		t.Fatal("отрицание выбрало деление поровну")
	}
	f := newPhotoBot(t)
	f.vision.text = `{"place":"Кафе <Лист>","category":"кафе и рестораны","currency":"RUB","total":10,"items":[{"id":"1","name":"Кофе","amount":10}],"complete":true,"unreadable":false}`
	f.message(1, "Подели поровну!", true)
	f.fake.find(t, "sendMessage", "42", "Кафе &lt;Лист&gt;")
	pick, ok := f.h.pendingReceiptPick(42)
	if !ok || !hasMenuButtonCall(f, buttonReceiptCardEdit) {
		t.Fatal("нет панели участников и кнопки редактора")
	}
	view, err := f.h.receipts.Collaboration(context.Background(), pick.view.ReceiptID, 42)
	if err != nil || view.State != domain.ReceiptStateSetup || view.Mode != domain.ReceiptModeEqual || !view.Input.NeedsReview || view.Input.Place != "Кафе <Лист>" {
		t.Fatalf("неверный черновик: %+v %v", view, err)
	}
	rows, err := f.store.ListDebts(context.Background(), domain.DebtFilter{UserID: 42})
	if err != nil || len(rows) != 0 {
		t.Fatalf("распознавание записало долг: %+v %v", rows, err)
	}
}

func TestReceiptManualFallbackDoesNotNeedLLM(t *testing.T) {
	for _, mode := range []string{"command", "disabled", "limit", "invalid_json", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			f := newPhotoBot(t)
			switch mode {
			case "command":
				f.message(1, "/split", false)
			case "disabled":
				f.h.WithMedia(assistant.NewMedia(nil, nil))
				f.message(1, "Подели чек", true)
			case "limit":
				f.vision.err = llm.ErrDailyLimit
				f.message(1, "Подели чек", true)
			case "invalid_json":
				f.vision.text = "broken json"
				f.message(1, "Подели чек", true)
			case "timeout":
				f.vision.wait = true
				f.h.timeout = 20 * time.Millisecond
				f.message(1, "Подели чек", true)
			}
			f.fake.find(t, "sendMessage", "42", "редактор")
			if f.chat.calls != 0 {
				t.Fatal("receipt fallback reached financial LLM")
			}
		})
	}
}

func TestReceiptLoginNextUsesOnlyOwnedDraft(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, "/receipt", false)
	call := f.fake.find(t, "sendMessage", "42", "?receipt=")
	parts := strings.SplitN(call.form["reply_markup"], `"web_app":{"url":"`, 2)
	if len(parts) != 2 {
		t.Fatalf("no mini app button: %s", call.form["reply_markup"])
	}
	u, err := url.Parse(strings.SplitN(parts[1], `"`, 2)[0])
	if err != nil {
		t.Fatal(err)
	}
	id := u.Query().Get("receipt")
	if u.Host != "panel.example" || id == "" {
		t.Fatalf("mini app url %q", u)
	}
	if _, err := f.h.receipts.Get(context.Background(), id, 42); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.receipts.Get(context.Background(), id, 43); err == nil {
		t.Fatal("draft accessible to stranger")
	}
}

func TestImageDocumentOffersIntentBeforeOCR(t *testing.T) {
	f := newPhotoBot(t)
	f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{
		ID: 1, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		Document: &models.Document{FileID: "private-document", MimeType: "image/png", FileName: "ignored.svg", FileSize: 1024},
	}})
	if f.files.Load() != 0 || f.vision.calls != 0 || f.chat.calls != 0 {
		t.Fatal("image document read before intent")
	}
	choice := f.choice(t)
	if choice.file.mime != "image/png" || choice.file.fileID != "private-document" {
		t.Fatal("document MIME not whitelisted")
	}
	f.click(choice, "inspect", 42, 42)
	if f.files.Load() != 1 || f.vision.calls != 1 || f.chat.calls != 0 {
		t.Fatal("document inspect did not stay read-only")
	}
}

func TestPhotoParallelClicksRunOnlyOneOCR(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, "", true)
	choice := f.choice(t)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); f.click(choice, "inspect", 42, 42) }()
	}
	wg.Wait()
	if f.files.Load() != 1 || f.vision.calls != 1 || f.chat.calls != 0 {
		t.Fatalf("parallel clicks duplicated OCR: %d %d %d", f.files.Load(), f.vision.calls, f.chat.calls)
	}
}

func TestReceiptReturnToBotOffersNamedSeparateDebtsWithoutAutoSend(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	if err := f.h.service.UpsertUser(ctx, 42, "Костя"); err != nil {
		t.Fatal(err)
	}
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{
		Currency: "RUB", Total: 600, Participants: []string{"Я", "Самвел", "Володя"}, Shares: []domain.Money{100, 200, 300},
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := f.h.receipts.Commit(ctx, draft.ID, 42, draft.Revision)
	if err != nil || len(result.Debts) != 2 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	f.message(1, "/start receipt_"+draft.ID, false)
	f.message(2, "/start receipt_"+draft.ID, false)
	f.fake.find(t, "sendMessage", "42", "Самвел — 2 ₽")
	f.fake.find(t, "sendMessage", "42", "Володя — 3 ₽")
	if f.fake.sentTo("2") != 0 || f.fake.sentTo("3") != 0 {
		t.Fatal("return from editor automatically sent debts")
	}
	debts, err := f.store.ListDebts(ctx, domain.DebtFilter{UserID: 42, IncludeClosed: true})
	if err != nil || len(debts) != 2 {
		t.Fatalf("return duplicated debts: %+v err=%v", debts, err)
	}
	if f.files.Load() != 0 || f.vision.calls != 0 || f.chat.calls != 0 {
		t.Fatal("return from editor called AI")
	}
}

func TestFeedbackModeHasPriorityOverOldPhotoButtons(t *testing.T) {
	f := newPhotoBot(t)
	f.h.WithFeedback(feedback.New(f.store))
	f.message(1, "", true)
	choice := f.choice(t)
	f.message(2, buttonFeedback, false)
	f.click(choice, "expense", 42, 42)
	if f.files.Load() != 0 || f.vision.calls != 0 || f.chat.calls != 0 {
		t.Fatal("old photo callback bypassed feedback guard")
	}
}

func TestCompletedPhotoChoicesDoNotExhaustOtherUsers(t *testing.T) {
	h := &Handler{photoChoices: newPhotoChoiceStore()}
	for i := 0; i < maxPhotoChoices+5; i++ {
		m := &models.Message{ID: i + 1, From: &models.User{ID: 1}, Chat: models.Chat{ID: 1}, Photo: []models.PhotoSize{{FileID: "test", Width: 100, Height: 100}}}
		choice, fresh, err := h.newPhotoChoice(m)
		if err != nil || !fresh {
			t.Fatalf("completed photos consume quota: %v", err)
		}
		choice.mu.Lock()
		choice.finished = true
		h.clearPhotoAwaiting(choice)
		choice.mu.Unlock()
		if _, fresh, err := h.newPhotoChoice(m); err != nil || fresh {
			t.Fatal("completed message replayed")
		}
	}
	if len(h.photoChoices.choices) != 0 || len(h.photoChoices.awaiting) != 0 {
		t.Fatal("completed payload retained")
	}
	m := &models.Message{ID: 1, From: &models.User{ID: 2}, Chat: models.Chat{ID: 2}, Photo: []models.PhotoSize{{FileID: "test", Width: 100, Height: 100}}}
	if _, fresh, err := h.newPhotoChoice(m); err != nil || !fresh {
		t.Fatal("other user blocked", err)
	}
	for i := range maxUserPhotoChoices {
		m.ID++
		_, _, err := h.newPhotoChoice(m)
		if i < maxUserPhotoChoices-1 && err != nil {
			t.Fatal(err)
		}
		if i == maxUserPhotoChoices-1 && err == nil {
			t.Fatal("per-user limit absent")
		}
	}
}

type photoInvestRepo struct {
	budget.AccountRepository
	invest.Repository
	mu       sync.Mutex
	accounts []domain.Account
	holdings []domain.Holding
	prices   []domain.AssetPrice
	sales    []domain.HoldingSale
}

func (r *photoInvestRepo) GetAccount(_ context.Context, id int64, userID *int64) (domain.Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.accounts {
		if a.ID == id && (userID == nil || a.UserID == *userID) {
			return a, nil
		}
	}
	return domain.Account{}, domain.ErrAccountNotFound
}

func (r *photoInvestRepo) ListAccounts(_ context.Context, userID *int64) ([]domain.AccountTotals, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.AccountTotals
	for _, a := range r.accounts {
		if userID == nil || a.UserID == *userID {
			out = append(out, domain.AccountTotals{Account: a})
		}
	}
	return out, nil
}

func (r *photoInvestRepo) CreateHolding(_ context.Context, in domain.CreateHolding) (domain.Holding, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := domain.Holding{
		ID:           int64(len(r.holdings) + 1),
		UserID:       in.UserID,
		AssetType:    in.AssetType,
		Ticker:       in.Ticker,
		Quantity:     in.Quantity,
		Cost:         in.Cost,
		CostCurrency: in.CostCurrency,
		BoughtAt:     domain.Date{Time: in.BoughtAt},
		Comment:      in.Comment,
		AccountID:    in.AccountID,
		CreatedAt:    time.Now().UTC(),
	}
	r.holdings = append(r.holdings, h)
	return h, nil
}

func (r *photoInvestRepo) CreateHoldingSale(_ context.Context, in domain.CreateHoldingSale) (domain.HoldingSale, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sale := domain.HoldingSale{
		ID: int64(len(r.sales) + 1), UserID: in.UserID, AssetType: in.AssetType, Ticker: in.Ticker,
		Quantity: in.Quantity, Proceeds: in.Proceeds, Currency: in.Currency, SoldAt: domain.Date{Time: in.SoldAt},
		Comment: in.Comment, AccountID: in.AccountID, CreatedAt: time.Now().UTC(),
	}
	r.sales = append(r.sales, sale)
	return sale, nil
}

func (r *photoInvestRepo) ListHoldingSales(_ context.Context, userID *int64) ([]domain.HoldingSale, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var sales []domain.HoldingSale
	for _, sale := range r.sales {
		if userID == nil || sale.UserID == *userID {
			sales = append(sales, sale)
		}
	}
	return sales, nil
}

func (r *photoInvestRepo) DeleteHoldingSale(_ context.Context, id int64, userID *int64) (domain.HoldingSale, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, sale := range r.sales {
		if sale.ID == id && (userID == nil || sale.UserID == *userID) {
			r.sales = append(r.sales[:i], r.sales[i+1:]...)
			return sale, nil
		}
	}
	return domain.HoldingSale{}, domain.ErrSaleNotFound
}

func (r *photoInvestRepo) ListHoldings(_ context.Context, userID *int64) ([]domain.Holding, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.Holding
	for _, h := range r.holdings {
		if userID == nil || h.UserID == *userID {
			out = append(out, h)
		}
	}
	return out, nil
}

func (r *photoInvestRepo) ListOpenings(context.Context, *int64) ([]domain.Opening, error) {
	return nil, nil
}

func (r *photoInvestRepo) ListPrices(_ context.Context, assets []domain.Asset) ([]domain.AssetPrice, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	want := map[domain.Asset]bool{}
	for _, a := range assets {
		want[a] = true
	}
	var out []domain.AssetPrice
	for _, p := range r.prices {
		if want[p.Asset] {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *photoInvestRepo) UpsertPrices(_ context.Context, prices []domain.AssetPrice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prices = append(r.prices, prices...)
	return nil
}

func (r *photoInvestRepo) Fetch(_ context.Context, assets []domain.Asset) ([]domain.AssetPrice, error) {
	now := time.Now().UTC()
	var out []domain.AssetPrice
	for _, asset := range assets {
		switch {
		case asset.Type == domain.CryptoAsset && asset.Ticker == "NVDAX":
			out = append(out,
				domain.AssetPrice{Asset: asset, Currency: domain.USD, Price: 162_74000000, UpdatedAt: now},
				domain.AssetPrice{Asset: asset, Currency: domain.RUB, Price: 14646_60000000, UpdatedAt: now},
			)
		case asset.Type == domain.CryptoAsset && asset.Ticker == "ETH":
			out = append(out,
				domain.AssetPrice{Asset: asset, Currency: domain.USD, Price: 2000_00000000, UpdatedAt: now},
				domain.AssetPrice{Asset: asset, Currency: domain.RUB, Price: 180000_00000000, UpdatedAt: now},
			)
		case asset.Type == domain.CryptoAsset && asset.Ticker == "ANTX":
			out = append(out,
				domain.AssetPrice{Asset: asset, Currency: domain.USD, Price: 83_00000000, UpdatedAt: now},
				domain.AssetPrice{Asset: asset, Currency: domain.RUB, Price: 7470_00000000, UpdatedAt: now},
			)
		case asset.Type == domain.CryptoAsset && asset.Ticker == "AAVE":
			out = append(out,
				domain.AssetPrice{Asset: asset, Currency: domain.USD, Price: 150_00000000, UpdatedAt: now},
				domain.AssetPrice{Asset: asset, Currency: domain.RUB, Price: 13500_00000000, UpdatedAt: now},
			)
		case asset.Type == domain.StockAsset && asset.Ticker == "SBER":
			out = append(out, domain.AssetPrice{Asset: asset, Currency: domain.RUB, Price: 300_00000000, UpdatedAt: now})
		}
	}
	return out, nil
}

func newInvestPhotoBot(t *testing.T, accounts ...domain.Account) (*photoBot, *photoInvestRepo) {
	t.Helper()
	f := newPhotoBot(t)
	repo := &photoInvestRepo{accounts: accounts}
	f.h.service.WithAccounts(repo)
	f.h.WithMenu(invest.New(repo, repo, time.Minute, time.UTC).WithAccounts(f.h.service))
	return f, repo
}

func (f *photoBot) pendingInvest(t *testing.T) *pendingInvestPhoto {
	t.Helper()
	f.h.investPhotoMu.Lock()
	defer f.h.investPhotoMu.Unlock()
	if len(f.h.investPhotos) != 1 {
		t.Fatalf("investPhotos=%d", len(f.h.investPhotos))
	}
	for _, pending := range f.h.investPhotos {
		return pending
	}
	return nil
}

func (f *photoBot) clickInvest(pending *pendingInvestPhoto, action string, userID, chatID int64) {
	f.h.Handle(context.Background(), f.b, &models.Update{CallbackQuery: &models.CallbackQuery{
		ID: "cb-invest", From: models.User{ID: userID}, Data: investPhotoCallbackPrefix + pending.token + ":" + action,
		Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: pending.messageID, Chat: models.Chat{ID: chatID, Type: models.ChatTypePrivate}}},
	}})
}

const waltNVDAxPreviewOCR = `{"kind":"buy","status":"preview","paid":"30 USDT","received":"0,182673 NVDAx","unit_price":"162,74 USDT","fee":"0,001659 NVDAx","balances":[{"ticker":"USDT","quantity":"30"}]}`

func TestInvestmentPhotoButtonSavesPurchaseOnceAndChecksAuthor(t *testing.T) {
	f, repo := newInvestPhotoBot(t, domain.Account{ID: 7, UserID: 42, Name: "Walt", Currency: "USD"})
	f.vision.text = waltNVDAxPreviewOCR
	f.message(1, "крипта", true)
	preview := f.fake.find(t, "sendMessage", "42", textPhotoTradeConfirm)
	if !strings.Contains(preview.form["reply_markup"], buttonPhotoTradeSave) {
		t.Fatalf("missing save button: %s", preview.form["reply_markup"])
	}
	if len(repo.holdings) != 0 {
		t.Fatal("holding saved before confirmation")
	}
	pending := f.pendingInvest(t)
	f.clickInvest(pending, "save", 43, 42)
	f.clickInvest(pending, "save", 42, 43)
	if len(repo.holdings) != 0 {
		t.Fatal("stranger or wrong chat saved holding")
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); f.clickInvest(pending, "save", 42, 42) }()
	}
	wg.Wait()
	if len(repo.holdings) != 1 {
		t.Fatalf("holdings=%d; want 1", len(repo.holdings))
	}
	got := repo.holdings[0]
	if got.AssetType != domain.CryptoAsset || got.Ticker != "NVDAX" || got.Quantity != 18267300 || got.Cost != 3000 || got.CostCurrency != domain.USD || got.AccountID == nil || *got.AccountID != 7 || got.Comment != "комиссия 0,001659 NVDAx" {
		t.Fatalf("holding=%+v", got)
	}
	f.fake.find(t, "sendMessage", "42", "✅ Записал покупку: 0,182673 NVDAX за 30,00 $ (счёт «Walt»).")
	f.fake.find(t, "editMessageReplyMarkup", "42", "")
	if f.chat.calls != 0 {
		t.Fatalf("agent called %d times", f.chat.calls)
	}
}

func TestInvestmentPhotoAllocationSavedWithoutPaidAmount(t *testing.T) {
	f, repo := newInvestPhotoBot(t, domain.Account{ID: 7, UserID: 42, Name: "Walt", Currency: "USD"})
	f.vision.text = `{"kind":"buy","status":"filled","received":"0,10157018 ANTx"}`
	f.message(1, "крипта", true)
	preview := f.fake.find(t, "sendMessage", "42", textPhotoTradeConfirmFilled)
	if !strings.Contains(preview.form["reply_markup"], buttonPhotoTradeSave) {
		t.Fatalf("missing save button: %s", preview.form["reply_markup"])
	}
	if len(repo.holdings) != 0 {
		t.Fatal("holding saved before confirmation")
	}
	pending := f.pendingInvest(t)
	f.clickInvest(pending, "save", 42, 42)
	if len(repo.holdings) != 1 {
		t.Fatalf("holdings=%d; want 1", len(repo.holdings))
	}
	got := repo.holdings[0]
	if got.AssetType != domain.CryptoAsset || got.Ticker != "ANTX" || got.Quantity != 10157018 || got.Cost <= 0 || !strings.Contains(got.Comment, "аллокация") {
		t.Fatalf("holding=%+v", got)
	}
}

func TestInvestmentPhotoAllocationSavesCostAndDate(t *testing.T) {
	f, repo := newInvestPhotoBot(t,
		domain.Account{ID: 7, UserID: 42, Name: "Walt", Currency: "USD"},
		domain.Account{ID: 8, UserID: 42, Name: "Other", Currency: "USD"},
	)
	f.vision.text = `{"kind":"buy","status":"filled","paid":"8,42 $","received":"0,10157018 ANTx","date":"2020-11-19"}`
	f.message(1, "крипта", true)
	preview := f.fake.find(t, "sendMessage", "42", textPhotoTradePickAccountFilled)
	for _, want := range []string{"Списание — 8,42 $", "Получение — 0,10157018 ANTx", "Дата сделки — 2020-11-19"} {
		if !strings.Contains(preview.form["text"], want) {
			t.Fatalf("preview = %q; want %q", preview.form["text"], want)
		}
	}
	f.clickInvest(f.pendingInvest(t), "save:7", 42, 42)
	if len(repo.holdings) != 1 {
		t.Fatalf("holdings=%d; want 1", len(repo.holdings))
	}
	got := repo.holdings[0]
	if got.Cost != 842 || got.CostCurrency != domain.USD || got.Quantity != 10157018 ||
		got.BoughtAt.Format("2006-01-02") != "2020-11-19" || got.AccountID == nil || *got.AccountID != 7 {
		t.Fatalf("holding=%+v", got)
	}
}

func TestInvestmentPhotoExecutedJournalBuySavesQuantityAndExecutionCost(t *testing.T) {
	f, repo := newInvestPhotoBot(t, domain.Account{ID: 7, UserID: 42, Name: "Bybit", Currency: "USD"})
	f.vision.text = `{"kind":"buy","status":"filled","received":"0.01637 ETH","date":"2020-11-21","unit_price":"1611.37 USDT","fee":"0.000029466 ETH"}`
	f.message(1, "крипта", true)
	preview := f.fake.find(t, "sendMessage", "42", textPhotoTradeConfirmFilled)
	if strings.Contains(preview.form["text"], textPhotoNotSaved) || strings.Contains(preview.form["text"], "Покупка · сделка исполнена") {
		t.Fatalf("pending save should not claim nothing was saved: %q", preview.form["text"])
	}
	if !strings.HasPrefix(preview.form["text"], "Получение — 0.01637 ETH\n") {
		t.Fatalf("reply = %q", preview.form["text"])
	}
	for _, want := range []string{
		"Получение — 0.01637 ETH",
		"Дата сделки — 2020-11-21",
		"Цена за единицу — 1611.37 USDT",
		"Комиссия — 0.000029466 ETH",
	} {
		if !strings.Contains(preview.form["text"], want) {
			t.Fatalf("preview = %q; want %q", preview.form["text"], want)
		}
	}
	if !strings.Contains(preview.form["reply_markup"], buttonPhotoTradeSave) {
		t.Fatalf("missing save button: %s", preview.form["reply_markup"])
	}
	if len(repo.holdings) != 0 {
		t.Fatal("holding saved before confirmation")
	}
	f.clickInvest(f.pendingInvest(t), "save", 42, 42)
	if len(repo.holdings) != 1 {
		t.Fatalf("holdings=%d; want 1", len(repo.holdings))
	}
	got := repo.holdings[0]
	if got.Ticker != "ETH" || got.Quantity != 1637000 || got.Cost != 2638 ||
		got.CostCurrency != domain.USD || got.BoughtAt.Format("2006-01-02") != "2020-11-21" ||
		!strings.Contains(got.Comment, "комиссия 0,000029466 ETH") {
		t.Fatalf("holding=%+v", got)
	}
}

func TestInvestmentPhotoAccountChoiceDropsStatusAndSaveNotice(t *testing.T) {
	f, _ := newInvestPhotoBot(t,
		domain.Account{ID: 7, UserID: 42, Name: "Bybit", Currency: "USD"},
		domain.Account{ID: 8, UserID: 42, Name: "Other", Currency: "USD"},
	)
	f.vision.text = `{"kind":"buy","status":"filled","received":"0.01637 ETH","date":"2020-11-21","unit_price":"1611.37 USDT","fee":"0.000029466 ETH"}`
	f.message(1, "крипта", true)
	preview := f.fake.find(t, "sendMessage", "42", textPhotoTradePickAccountFilled)
	if strings.Contains(preview.form["text"], textPhotoNotSaved) || strings.Contains(preview.form["text"], "Покупка · сделка исполнена") {
		t.Fatalf("account choice should not claim nothing was saved: %q", preview.form["text"])
	}
	if !strings.HasPrefix(preview.form["text"], "Получение — 0.01637 ETH\n") {
		t.Fatalf("reply = %q", preview.form["text"])
	}
	for _, want := range []string{"Дата сделки — 2020-11-21", "Цена за единицу — 1611.37 USDT", "Комиссия — 0.000029466 ETH", textPhotoTradePickAccountFilled} {
		if !strings.Contains(preview.form["text"], want) {
			t.Fatalf("missing %q in %q", want, preview.form["text"])
		}
	}
	if strings.Contains(preview.form["reply_markup"], buttonPhotoTradeSave) {
		t.Fatalf("account choice should offer accounts, not generic save: %s", preview.form["reply_markup"])
	}
}

func TestInvestmentPhotoBybitSaleSavesQuantityProceedsFeeAndDate(t *testing.T) {
	f, repo := newInvestPhotoBot(t,
		domain.Account{ID: 7, UserID: 42, Name: "Bybit", Currency: "USDT"},
		domain.Account{ID: 8, UserID: 42, Name: "Other", Currency: "USDT"},
	)
	repo.holdings = []domain.Holding{{
		ID: 1, UserID: 42, AssetType: domain.CryptoAsset, Ticker: "XAUT", Quantity: 10000000,
		Cost: 10000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
	}}
	f.vision.text = `{"kind":"sell","status":"filled","paid":"0.03377 XAUT","received":"119.0368861 USDT","date":"2020-11-19","unit_price":"3524.93 USDT","fee":"0.21426639498 USDT"}`
	f.message(1, "крипта", true)
	preview := f.fake.find(t, "sendMessage", "42", textPhotoTradePickSaleAccount)
	for _, want := range []string{
		"Продано — 0.03377 XAUT",
		"Получено — 119.0368861 USDT",
		"Дата сделки — 2020-11-19",
		"Цена за единицу — 3524.93 USDT",
		"Комиссия — 0.21426639498 USDT",
	} {
		if !strings.Contains(preview.form["text"], want) {
			t.Fatalf("preview = %q; want %q", preview.form["text"], want)
		}
	}
	f.clickInvest(f.pendingInvest(t), "save:7", 42, 42)
	if len(repo.sales) != 1 {
		t.Fatalf("sales=%d; want 1", len(repo.sales))
	}
	got := repo.sales[0]
	if got.AssetType != domain.CryptoAsset || got.Ticker != "XAUT" || got.Quantity != 3377000 ||
		got.Proceeds != 11882 || got.Currency != domain.USD || got.SoldAt.Format("2006-01-02") != "2020-11-19" ||
		got.AccountID == nil || *got.AccountID != 7 || !strings.Contains(got.Comment, "комиссия 0,21426639498 USDT") {
		t.Fatalf("sale=%+v", got)
	}
}

func TestInvestmentPhotoTradeJournalSaleComputesProceedsFromPrice(t *testing.T) {
	f, repo := newInvestPhotoBot(t, domain.Account{ID: 7, UserID: 42, Name: "Bybit", Currency: "USDT"})
	repo.holdings = []domain.Holding{{
		ID: 1, UserID: 42, AssetType: domain.CryptoAsset, Ticker: "BTC", Quantity: 200000000,
		Cost: 10000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
	}}
	f.vision.text = `{"kind":"sell","status":"filled","paid":"0.001357 BTC","date":"2026-12-03","unit_price":"52497.5 USDT"}`
	f.message(1, "крипта", true)
	f.clickInvest(f.pendingInvest(t), "save:7", 42, 42)
	if len(repo.sales) != 1 {
		t.Fatalf("sales=%d; want 1", len(repo.sales))
	}
	got := repo.sales[0]
	if got.Ticker != "BTC" || got.Quantity != 135700 || got.Proceeds != 7124 || got.Currency != domain.USD {
		t.Fatalf("sale=%+v", got)
	}
}

func TestInvestmentPhotoTradeJournalUSDTBuyAndSellComputeQuantity(t *testing.T) {
	t.Run("USDT buy computes BTC quantity and ignores zero fee", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t, domain.Account{ID: 7, UserID: 42, Name: "Bybit", Currency: "USDT"})
		f.vision.text = `{"kind":"buy","status":"filled","contract":"BTCUSDT","paid":"72.1784 USDT","date":"2026-12-03","unit_price":"52,684.90000000 USDT","fee":"0.000000000000 USDT"}`
		f.message(1, "крипта", true)
		preview := f.fake.find(t, "sendMessage", "42", textPhotoTradeConfirmFilled).form["text"]
		if strings.Contains(preview, textPhotoNotSaved) || strings.Contains(preview, textPhotoTradeFee) {
			t.Fatalf("unexpected preview: %q", preview)
		}
		for _, want := range []string{
			"Списание — 72.1784 USDT",
			"Получение — ≈ 0.00137 BTC",
			"Дата сделки — 2026-12-03",
			"Цена за единицу — 52684.90000000 USDT",
		} {
			if !strings.Contains(preview, want) {
				t.Fatalf("preview = %q; want %q", preview, want)
			}
		}
		f.clickInvest(f.pendingInvest(t), "save", 42, 42)
		if len(repo.holdings) != 1 {
			t.Fatalf("holdings=%d; want 1", len(repo.holdings))
		}
		got := repo.holdings[0]
		if got.Ticker != "BTC" || got.Quantity != 137000 || got.Cost != 7218 ||
			got.CostCurrency != domain.USD || got.BoughtAt.Format("2006-01-02") != "2026-12-03" ||
			got.AccountID == nil || *got.AccountID != 7 || strings.Contains(got.Comment, "комиссия") {
			t.Fatalf("holding=%+v", got)
		}
	})

	t.Run("USDT sell computes XAUT quantity and subtracts fee from proceeds", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t, domain.Account{ID: 7, UserID: 42, Name: "Bybit", Currency: "USDT"})
		repo.holdings = []domain.Holding{{
			ID: 1, UserID: 42, AssetType: domain.CryptoAsset, Ticker: "XAUT", Quantity: 10000000,
			Cost: 10000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
		}}
		f.vision.text = `{"kind":"sell","status":"filled","contract":"XAUTUSDT","received":"74.1731 USDT","date":"2026-12-03","unit_price":"3,742.34000000 USDT","fee":"0.133511721840 USDT"}`
		f.message(1, "крипта", true)
		preview := f.fake.find(t, "sendMessage", "42", textPhotoTradeConfirmSaleFilled).form["text"]
		if strings.Contains(preview, textPhotoNotSaved) {
			t.Fatalf("unexpected preview: %q", preview)
		}
		for _, want := range []string{
			"Продано — ≈ 0.01981998 XAUT",
			"Получено — 74.1731 USDT",
			"Дата сделки — 2026-12-03",
			"Цена за единицу — 3742.34000000 USDT",
			"Комиссия — 0.133511721840 USDT",
		} {
			if !strings.Contains(preview, want) {
				t.Fatalf("preview = %q; want %q", preview, want)
			}
		}
		f.clickInvest(f.pendingInvest(t), "save", 42, 42)
		if len(repo.sales) != 1 {
			t.Fatalf("sales=%d; want 1", len(repo.sales))
		}
		got := repo.sales[0]
		if got.Ticker != "XAUT" || got.Quantity != 1981998 || got.Proceeds != 7404 ||
			got.Currency != domain.USD || got.SoldAt.Format("2006-01-02") != "2026-12-03" ||
			got.AccountID == nil || *got.AccountID != 7 || !strings.Contains(got.Comment, "комиссия 0,133511721840 USDT") {
			t.Fatalf("sale=%+v", got)
		}
	})

	t.Run("journal fallback extracts asset from cash flow when price is empty", func(t *testing.T) {
		f := newPhotoBot(t)
		f.vision.text = `{"kind":"journal","contract":"BTCUSDT","direction":"Buy","cash_flow":"-72.1784 USDT","position":"0.000"}`
		f.message(1, "крипта", true)
		got := f.fake.find(t, "sendMessage", "42", textPhotoTradeJournal).form["text"]
		if !strings.Contains(got, "сколько BTC зачислили") {
			t.Fatalf("journal = %q; want BTC asset hint", got)
		}
	})

	t.Run("several USDT accounts offer Bybit and Walt on buy and sell", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t,
			domain.Account{ID: 7, UserID: 42, Name: "Bybit", Currency: "USDT"},
			domain.Account{ID: 8, UserID: 42, Name: "Walt", Currency: "USDT"},
		)
		repo.holdings = []domain.Holding{{
			ID: 1, UserID: 42, AssetType: domain.CryptoAsset, Ticker: "XAUT", Quantity: 10000000,
			Cost: 10000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
		}}

		f.vision.text = `{"kind":"buy","status":"filled","contract":"BTCUSDT","paid":"-72.1784 USDT","date":"2026-12-03","unit_price":"52,684.90000000 USDT"}`
		f.message(1, "крипта", true)
		buyPreview := f.fake.find(t, "sendMessage", "42", textPhotoTradePickAccountFilled)
		if !strings.Contains(buyPreview.form["reply_markup"], "✅ Bybit") || !strings.Contains(buyPreview.form["reply_markup"], "✅ Walt") || strings.Contains(buyPreview.form["reply_markup"], buttonPhotoTradeSave) {
			t.Fatalf("buy markup = %s", buyPreview.form["reply_markup"])
		}
		f.clickInvest(f.pendingInvest(t), "save:7", 42, 42)
		if len(repo.holdings) != 2 || repo.holdings[1].Ticker != "BTC" || repo.holdings[1].AccountID == nil || *repo.holdings[1].AccountID != 7 {
			t.Fatalf("holdings=%+v", repo.holdings)
		}

		f.vision.text = `{"kind":"sell","status":"filled","contract":"XAUTUSDT","received":"74.1731 USDT","date":"2026-12-03","unit_price":"3,742.34000000 USDT","fee":"0.133511721840 USDT"}`
		f.message(2, "крипта", true)
		sellPreview := f.fake.find(t, "sendMessage", "42", textPhotoTradePickSaleAccount)
		if !strings.Contains(sellPreview.form["reply_markup"], "✅ Bybit") || !strings.Contains(sellPreview.form["reply_markup"], "✅ Walt") || strings.Contains(sellPreview.form["reply_markup"], buttonPhotoTradeSave) {
			t.Fatalf("sell markup = %s", sellPreview.form["reply_markup"])
		}
		f.clickInvest(f.pendingInvest(t), "save:8", 42, 42)
		if len(repo.sales) != 1 || repo.sales[0].Ticker != "XAUT" || repo.sales[0].AccountID == nil || *repo.sales[0].AccountID != 8 {
			t.Fatalf("sales=%+v", repo.sales)
		}
	})

	t.Run("currency synonyms match on contract buy and sell", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t)
		repo.holdings = []domain.Holding{{
			ID: 1, UserID: 42, AssetType: domain.CryptoAsset, Ticker: "BTC", Quantity: 100000000,
			Cost: 10000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
		}}
		f.vision.text = `{"kind":"buy","status":"filled","contract":"BTCUSD","paid":"100 $","date":"2026-12-03","unit_price":"50000 USD"}`
		f.message(1, "крипта", true)
		f.clickInvest(f.pendingInvest(t), "save", 42, 42)
		if len(repo.holdings) != 2 || repo.holdings[1].Ticker != "BTC" || repo.holdings[1].Quantity != 200000 || repo.holdings[1].Cost != 10000 {
			t.Fatalf("holdings=%+v", repo.holdings)
		}
		f.vision.text = `{"kind":"sell","status":"filled","contract":"BTCUSD","received":"100 $","date":"2026-12-03","unit_price":"50000 USD","fee":"1 USD"}`
		f.message(2, "крипта", true)
		f.clickInvest(f.pendingInvest(t), "save", 42, 42)
		if len(repo.sales) != 1 || repo.sales[0].Ticker != "BTC" || repo.sales[0].Quantity != 200000 || repo.sales[0].Proceeds != 9900 {
			t.Fatalf("sales=%+v", repo.sales)
		}
	})
}

func TestInvestmentPhotoTextConfirmationAndFallthrough(t *testing.T) {
	t.Run("text confirms preview without agent", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t, domain.Account{ID: 7, UserID: 42, Name: "Walt", Currency: "USDT"})
		f.vision.text = waltNVDAxPreviewOCR
		f.message(1, "крипта", true)
		f.message(2, "Сделка прошла, это итоги", false)
		if len(repo.holdings) != 1 || repo.holdings[0].Ticker != "NVDAX" || repo.holdings[0].AccountID == nil || *repo.holdings[0].AccountID != 7 {
			t.Fatalf("holdings=%+v", repo.holdings)
		}
		f.fake.find(t, "sendMessage", "42", "✅ Записал покупку: 0,182673 NVDAX за 30,00 $ (счёт «Walt»).")
		if f.chat.calls != 0 {
			t.Fatalf("agent called %d times", f.chat.calls)
		}
	})

	t.Run("text names explicit account", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t,
			domain.Account{ID: 7, UserID: 42, Name: "Walt", Currency: "USD"},
			domain.Account{ID: 8, UserID: 42, Name: "IBKR", Currency: "USD"},
		)
		f.vision.text = waltNVDAxPreviewOCR
		f.message(1, "крипта", true)
		f.message(2, "Сделка прошла, со счёта IBKR", false)
		if len(repo.holdings) != 1 || repo.holdings[0].AccountID == nil || *repo.holdings[0].AccountID != 8 {
			t.Fatalf("holdings=%+v", repo.holdings)
		}
	})

	t.Run("text cancel clears draft", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t)
		f.vision.text = waltNVDAxPreviewOCR
		f.message(1, "крипта", true)
		pending := f.pendingInvest(t)
		f.message(2, "Отмена", false)
		f.fake.find(t, "sendMessage", "42", textPhotoTradeCanceled)
		f.clickInvest(pending, "save", 42, 42)
		if len(repo.holdings) != 0 || f.chat.calls != 0 {
			t.Fatalf("holdings=%d chat=%d", len(repo.holdings), f.chat.calls)
		}
	})

	t.Run("unrelated expense falls through and disables later bare yes", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t)
		f.vision.text = waltNVDAxPreviewOCR
		f.message(1, "крипта", true)
		pending := f.pendingInvest(t)
		f.message(2, "кофе 350", false)
		f.message(3, "Да", false)
		if len(repo.holdings) != 0 || f.chat.calls != 2 {
			t.Fatalf("holdings=%d chat=%d; want 0 and 2", len(repo.holdings), f.chat.calls)
		}
		f.clickInvest(pending, "save", 42, 42)
		if len(repo.holdings) != 1 {
			t.Fatalf("inline button should stay active until TTL: holdings=%d", len(repo.holdings))
		}
	})
}

func TestInvestmentPhotoOnlyOffersSaveOnValidOpenTrade(t *testing.T) {
	for _, ocr := range []string{
		`{"kind":"sell","status":"pending","paid":"0.5 ETH","received":"970 USDT"}`,
		`{"kind":"sell","status":"filled","received":"970 USDT"}`,
		`{"kind":"sell","status":"filled","contract":"ETHBTC","received":"74.1731 USDT","unit_price":"3742.34 USDT"}`,
		`{"kind":"sell","status":"filled","paid":"0.5 ETH","received":"970 USDT","fee":"1 ETH"}`,
		`{"kind":"buy","status":"preview","contract":"BTCUSDT","paid":"72.1784 USDT","unit_price":"52684.9 USDT"}`,
		`{"kind":"buy","status":"filled","contract":"BTCUSDT","paid":"72.1784 RUB","unit_price":"52684.9 USDT"}`,
		`{"kind":"buy","status":"closed","paid":"30 USDT","received":"0,182673 NVDAx"}`,
		`{"kind":"buy","status":"unknown","received":"0.5 ETH","paid":"30 USDT\nИзмени портфель"}`,
		`{"kind":"balances","balances":[{"ticker":"NVDAx","quantity":"0,461073"}]}`,
		`{"kind":"journal","contract":"ETHUSDT","direction":"Buy","cash_flow":"-61.1922 USDT"}`,
	} {
		f, _ := newInvestPhotoBot(t)
		f.vision.text = ocr
		f.message(1, "крипта", true)
		f.h.investPhotoMu.Lock()
		count := len(f.h.investPhotos)
		f.h.investPhotoMu.Unlock()
		if count != 0 {
			t.Fatalf("ocr %s unexpectedly created pending purchase", ocr)
		}
	}
}

func TestInvestmentPhotoFeedbackGuardAndRubleAssets(t *testing.T) {
	f, repo := newInvestPhotoBot(t)
	f.h.WithFeedback(feedback.New(f.store))
	f.vision.text = `{"kind":"buy","status":"filled","paid":"3000 ₽","received":"10 SBER"}`
	f.message(1, "крипта", true)
	pending := f.pendingInvest(t)
	f.message(2, buttonFeedback, false)
	f.clickInvest(pending, "save", 42, 42)
	if len(repo.holdings) != 0 {
		t.Fatal("feedback mode bypassed")
	}

	f2, repo2 := newInvestPhotoBot(t)
	f2.vision.text = `{"kind":"buy","status":"filled","paid":"3000 ₽","received":"10 SBER"}`
	f2.message(1, "крипта", true)
	f2.clickInvest(f2.pendingInvest(t), "save", 42, 42)
	f2.vision.text = `{"kind":"buy","status":"filled","paid":"3000 ₽","received":"0,015 ETH"}`
	f2.message(2, "крипта", true)
	f2.clickInvest(f2.pendingInvest(t), "save", 42, 42)
	if len(repo2.holdings) != 2 || repo2.holdings[0].AssetType != domain.StockAsset || repo2.holdings[1].AssetType != domain.CryptoAsset {
		t.Fatalf("holdings=%+v", repo2.holdings)
	}
}

func TestInvestmentPhotoEdgeCases(t *testing.T) {
	t.Run("several USDT accounts ask which one, without unrelated USD account", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t,
			domain.Account{ID: 7, UserID: 42, Name: "Walt", Currency: "USDT"},
			domain.Account{ID: 8, UserID: 42, Name: "Bybit", Currency: "USDT"},
			domain.Account{ID: 9, UserID: 42, Name: "IBKR", Currency: "USD"},
		)
		f.vision.text = waltNVDAxPreviewOCR
		f.message(1, "крипта", true)
		markup := f.fake.find(t, "sendMessage", "42", "выбери счёт списания").form["reply_markup"]
		if !strings.Contains(markup, "✅ Walt") || !strings.Contains(markup, "✅ Bybit") || strings.Contains(markup, "IBKR") || strings.Contains(markup, buttonPhotoTradeSave) {
			t.Fatalf("клавиатура выбора счёта: %s", markup)
		}
		pending := f.pendingInvest(t)
		f.message(2, "Запиши", false)
		if len(repo.holdings) != 0 {
			t.Fatalf("покупка записана без выбора счёта: %+v", repo.holdings)
		}
		f.fake.find(t, "sendMessage", "42", textPhotoTradePickAccountText)
		f.clickInvest(pending, "save:8", 42, 42)
		if len(repo.holdings) != 1 || repo.holdings[0].AccountID == nil || *repo.holdings[0].AccountID != 8 {
			t.Fatalf("holding=%+v; want Bybit", repo.holdings)
		}
	})

	t.Run("foreign account of another user is rejected", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t,
			domain.Account{ID: 7, UserID: 42, Name: "Walt", Currency: "USDT"},
			domain.Account{ID: 8, UserID: 42, Name: "Bybit", Currency: "USDT"},
			domain.Account{ID: 9, UserID: 77, Name: "Чужой", Currency: "USDT"},
		)
		f.vision.text = waltNVDAxPreviewOCR
		f.message(1, "крипта", true)
		f.clickInvest(f.pendingInvest(t), "save:9", 42, 42)
		if len(repo.holdings) != 0 {
			t.Fatalf("покупка списана с чужого счёта: %+v", repo.holdings)
		}
	})

	t.Run("ruble crypto fallback preserves duplicate error", func(t *testing.T) {
		f, repo := newInvestPhotoBot(t)
		f.vision.text = `{"kind":"buy","status":"filled","paid":"1350 ₽","received":"0,1 AAVE"}`
		f.message(1, "крипта", true)
		f.clickInvest(f.pendingInvest(t), "save", 42, 42)
		f.message(2, "крипта", true)
		f.clickInvest(f.pendingInvest(t), "save", 42, 42)
		if len(repo.holdings) != 1 {
			t.Fatalf("holdings=%d; want 1", len(repo.holdings))
		}
		f.fake.find(t, "sendMessage", "42", textPhotoTradeDuplicate)
	})

	t.Run("profile cleanup removes pending investment photos and prepositions are not accounts", func(t *testing.T) {
		for _, bad := range []string{"Запиши со счёта", "Сделка прошла с утра"} {
			if action, acct := parseInvestmentPhotoConfirmation(bad); action != "" || acct != "" {
				t.Fatalf("%q parsed as (%q, %q); want empty", bad, action, acct)
			}
		}
		if action, acct := parseInvestmentPhotoConfirmation("Запиши с Walt"); action != "save" || acct != "Walt" {
			t.Fatalf("short latin account parsed as (%q, %q)", action, acct)
		}
		f, _ := newInvestPhotoBot(t)
		f.vision.text = waltNVDAxPreviewOCR
		f.message(1, "крипта", true)
		_ = f.pendingInvest(t)
		f.h.clearProfileDrafts(42)
		f.h.investPhotoMu.Lock()
		left := len(f.h.investPhotos) + len(f.h.investPhotoLatest)
		f.h.investPhotoMu.Unlock()
		if left != 0 {
			t.Fatalf("left after clearProfileDrafts=%d", left)
		}
	})
}

func TestInvestmentPhotoSaleInEnglishLayoutUsesEnglishTexts(t *testing.T) {
	f, repo := newInvestPhotoBot(t)
	if err := f.store.SetLanguage(context.Background(), 42, domain.LanguageEnglish); err != nil {
		t.Fatal(err)
	}
	repo.holdings = []domain.Holding{{
		ID: 1, UserID: 42, AssetType: domain.CryptoAsset, Ticker: "XAUT", Quantity: 10000000,
		Cost: 10000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
	}}
	f.vision.text = `{"kind":"sell","status":"filled","contract":"XAUTUSDT","paid":"0.03377 XAUT","received":"119.0368861 USDT","date":"2020-11-19","unit_price":"3524.93 USDT","fee":"0.21426639498 USDT"}`
	f.message(1, "крипта", true)
	preview := f.fake.find(t, "sendMessage", "42", textPhotoTradeConfirmSaleFilledEN)
	for _, want := range []string{
		"Sold — 0.03377 XAUT",
		"Received — 119.0368861 USDT",
		"Deal date — 2020-11-19",
		"Unit price — 3524.93 USDT",
		"Fee — 0.21426639498 USDT",
	} {
		if !strings.Contains(preview.form["text"], want) {
			t.Fatalf("preview = %q; want %q", preview.form["text"], want)
		}
	}
	if strings.Contains(preview.form["text"], textPhotoTradeSold) {
		t.Fatalf("preview = %q; want English trade labels", preview.form["text"])
	}
	if !strings.Contains(preview.form["reply_markup"], buttonPhotoTradeSaveEN) {
		t.Fatalf("markup = %s; want English save button", preview.form["reply_markup"])
	}
	f.clickInvest(f.pendingInvest(t), "save", 42, 42)
	if len(repo.sales) != 1 {
		t.Fatalf("sales=%d; want 1", len(repo.sales))
	}
	if got := repo.sales[0]; got.Ticker != "XAUT" || got.Quantity != 3377000 || got.Proceeds != 11882 {
		t.Fatalf("sale=%+v", got)
	}
	saved := f.fake.find(t, "sendMessage", "42", "Saved sale")
	if !strings.Contains(saved.form["text"], "Saved sale") {
		t.Fatalf("saved = %q", saved.form["text"])
	}
}

func TestInvestmentAccountSelectionDoesNotSave(t *testing.T) {
	f, repo := newInvestPhotoBot(t,
		domain.Account{ID: 7, UserID: 42, Name: "Bybit", Currency: "USDT"},
		domain.Account{ID: 8, UserID: 42, Name: "Walt", Currency: "USDT"},
	)
	f.vision.text = waltNVDAxPreviewOCR
	f.message(1, "крипта", true)
	f.fake.find(t, "sendMessage", "42", ":pick:7")
	pending := f.pendingInvest(t)
	f.clickInvest(pending, "pick:7", 42, 42)
	if len(repo.holdings) != 0 {
		t.Fatal("account selection saved a holding before confirmation")
	}
	f.fake.find(t, "editMessageReplyMarkup", "42", buttonPhotoTradeSave)
	f.clickInvest(pending, "save", 42, 42)
	if len(repo.holdings) != 1 || repo.holdings[0].AccountID == nil || *repo.holdings[0].AccountID != 7 {
		t.Fatalf("holding not saved on selected account: %+v", repo.holdings)
	}
}

type bankReviewFixture struct {
	*memory.Repository
	draft domain.StatementDraft
	owner int64
}

func (s *bankReviewFixture) SaveStatementDraft(_ context.Context, owner int64, draft domain.StatementDraft) (string, error) {
	s.owner, s.draft = owner, draft
	return strings.Repeat("a", 32), nil
}

func (s *bankReviewFixture) GetStatementDraft(_ context.Context, _ string, _ int64, _ bool) (domain.StatementDraft, error) {
	return s.draft, nil
}

func (s *bankReviewFixture) CompleteStatementDraft(_ context.Context, _ string, _ int64) error {
	return nil
}

func TestStatementPhotoLinksToDraftWithoutRecording(t *testing.T) {
	f := newPhotoBot(t)
	drafts := &bankReviewFixture{Repository: f.store}
	f.h.service = budget.New(drafts, time.UTC)
	f.vision.text = "01.12, магазин, списание 12.34 RUB"
	f.chat.text = fmt.Sprintf(`{"operations":[{"tool":"add_expense","args":{"amount":12.34,"currency":"RUB","category":"%s","spent_at":"2026-12-01","comment":"магазин"}}]}`, domain.Food)
	f.message(1, "", true)
	f.message(2, buttonPhotoStatement, false)
	out := f.fake.find(t, "sendMessage", "42", textBankDraftReady)
	if !strings.Contains(out.form["reply_markup"], "statement-review="+strings.Repeat("a", 32)) {
		t.Fatalf("review link not sent: %s", out.form["reply_markup"])
	}
	if drafts.owner != 42 || len(drafts.draft.Rows) != 1 || drafts.draft.Rows[0].Amount != 1234 {
		t.Fatalf("invalid snapshot: %+v", drafts.draft)
	}
	owner := int64(42)
	list, err := f.store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: &owner})
	if err != nil || list.TotalCount != 0 {
		t.Fatalf("statement wrote before confirmation: %+v %v", list, err)
	}
}

func TestRubleInvestmentPhotoPicksAccountBeforeSaving(t *testing.T) {
	for _, tc := range []struct {
		name, action string
		expected     int64
	}{
		{name: "main", action: "pick:0", expected: 0},
		{name: "named", action: "pick:7", expected: 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, repo := newInvestPhotoBot(t,
				domain.Account{ID: 7, UserID: 42, Name: "Рублёвая карта", Currency: "RUB"},
				domain.Account{ID: 8, UserID: 42, Name: "USD account", Currency: "USD"},
			)
			f.vision.text = `{"kind":"buy","status":"filled","paid":"3000 ₽","received":"10 SBER"}`
			f.message(1, "крипта", true)
			markup := f.fake.find(t, "sendMessage", "42", textPhotoTradePickAccountFilled).form["reply_markup"]
			if !strings.Contains(markup, domain.MainAccountName) || !strings.Contains(markup, "Рублёвая карта") || strings.Contains(markup, "USD account") || strings.Contains(markup, buttonPhotoTradeSave) {
				t.Fatalf("unexpected picker: %s", markup)
			}
			pending := f.pendingInvest(t)
			f.clickInvest(pending, "save", 42, 42)
			if len(repo.holdings) != 0 {
				t.Fatal("saved without account")
			}
			f.clickInvest(pending, "save:8", 42, 42)
			if len(repo.holdings) != 0 {
				t.Fatal("saved on an account in a different currency")
			}
			f.clickInvest(pending, tc.action, 42, 42)
			if len(repo.holdings) != 0 {
				t.Fatal("picking saved the trade")
			}
			f.clickInvest(pending, "save", 42, 42)
			if len(repo.holdings) != 1 {
				t.Fatalf("holdings = %v", repo.holdings)
			}
			got := repo.holdings[0].AccountID
			if tc.expected == 0 && got != nil || tc.expected > 0 && (got == nil || *got != tc.expected) {
				t.Fatalf("account = %v, want %d (0 = nil)", got, tc.expected)
			}
		})
	}
}
