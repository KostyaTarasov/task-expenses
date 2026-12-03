package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type InboxStore interface {
	AcquireBot(context.Context, int64) (func(), <-chan error, error)
	RecoverUpdates(context.Context, int64) error
	PollOffset(context.Context, int64) (int64, error)
	QueueUpdates(context.Context, int64, []domain.TelegramUpdate, int64) error
	ClaimUpdate(context.Context, int64, int) (domain.TelegramUpdate, bool, error)
	FinishUpdate(context.Context, int64, int64) error
	PruneUpdates(context.Context, int64) error
}
type inboxSignal struct {
	mu   sync.Mutex
	wake chan struct{}
}

func (s *inboxSignal) listen() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wake == nil {
		s.wake = make(chan struct{})
	}
	return s.wake
}
func (s *inboxSignal) notify() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wake != nil {
		close(s.wake)
	}
	s.wake = make(chan struct{})
}

func (h *Handler) Run(ctx context.Context, b *bot.Bot, store InboxStore, workers int, jobs ...func(context.Context)) error {
	return h.runInbox(ctx, b, store, workers, "https://api.telegram.org", &http.Client{Timeout: 35 * time.Second}, jobs...)
}
func (h *Handler) runInbox(ctx context.Context, b *bot.Bot, store InboxStore, workers int, endpoint string, client *http.Client, jobs ...func(context.Context)) error {
	botID := b.ID()
	release, lost, err := store.AcquireBot(ctx, botID)
	if err != nil {
		return err
	}
	defer release()
	if err := store.RecoverUpdates(ctx, botID); err != nil {
		return err
	}
	offset, err := store.PollOffset(ctx, botID)
	if err != nil {
		return err
	}
	workers = max(1, min(workers, 20))
	workCtx, cancelWork := context.WithCancel(context.Background())
	defer cancelWork()
	intake, cancelIntake := context.WithCancel(ctx)
	defer cancelIntake()
	leaseFailure := make(chan error, 1)
	go func() {
		select {
		case <-intake.Done():
		case err := <-lost:
			leaseFailure <- err
			cancelWork()
			cancelIntake()
		}
	}()
	signal := &inboxSignal{}
	var pending sync.WaitGroup
	for _, job := range jobs {
		pending.Add(1)
		go func(job func(context.Context)) { defer pending.Done(); job(intake) }(job)
	}
	for i := 0; i < workers+6; i++ {
		pending.Add(1)
		priority := 0
		if i >= workers {
			priority = 1
		}
		if i >= workers+4 {
			priority = 2
		}
		go func(priority int) { defer pending.Done(); h.inboxWorker(intake, workCtx, b, store, priority, signal) }(priority)
	}
	pollErr := h.pollInbox(intake, botID, b.Token(), store, offset, endpoint, client, signal)
	drained := make(chan struct{})
	go func() { pending.Wait(); close(drained) }()
	timer := time.NewTimer(100 * time.Second)
	defer timer.Stop()
	select {
	case <-drained:
	case <-timer.C:
		cancelWork()
		<-drained
	}
	select {
	case err := <-leaseFailure:
		return err
	default:
	}
	return pollErr
}
func (h *Handler) inboxWorker(intake, work context.Context, b *bot.Bot, store InboxStore, priority int, signal *inboxSignal) {
	for {
		if intake.Err() != nil {
			return
		}
		wake := signal.listen()
		update, ok, err := store.ClaimUpdate(intake, b.ID(), priority)
		if err != nil && intake.Err() == nil {
			h.logger.Error("не удалось получить сообщение из журнала", "error", err)
		}
		if ok {
			var envelope rawTelegramUpdate
			if err := json.Unmarshal(update.Payload, &envelope); err != nil {
				h.logger.Error("повреждённое сообщение в журнале", "update_id", update.ID)
			} else if update.Rejected {
				h.rejectInboxUpdate(work, b, &envelope)
			} else {
				key := "tg:" + strconv.FormatInt(b.ID(), 10) + ":" + strconv.FormatInt(update.ID, 10)
				callCtx := domain.WithUpdateKey(work, key)
				if envelope.WidgetQuery != nil {
					callCtx = WithWidgetQuery(callCtx, envelope.WidgetQuery)
				}
				h.Handle(callCtx, b, &envelope.Update)
			}
			for {
				finishCtx, cancel := context.WithTimeout(work, 5*time.Second)
				err := store.FinishUpdate(finishCtx, b.ID(), update.ID)
				cancel()
				if err == nil {
					break
				}
				h.logger.Error("не удалось завершить сообщение в журнале", "update_id", update.ID, "error", err)
				if intake.Err() != nil || work.Err() != nil {
					return
				}
				timer := time.NewTimer(time.Second)
				select {
				case <-intake.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
			continue
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-intake.Done():
			timer.Stop()
			return
		case <-wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}
func (h *Handler) pollInbox(ctx context.Context, botID int64, token string, store InboxStore, offset int64, endpoint string, client *http.Client, signal *inboxSignal) error {
	nextPrune := time.Time{}
	retry := time.Second
	for ctx.Err() == nil {
		updates, err := fetchUpdates(ctx, client, endpoint, token, offset)
		if err == nil && len(updates) > 0 {
			records := make([]domain.TelegramUpdate, 0, len(updates))
			next := offset
			for _, update := range updates {
				raw := update.Raw
				if len(raw) == 0 {
					var marshalErr error
					raw, marshalErr = json.Marshal(update)
					if marshalErr != nil {
						err = marshalErr
						break
					}
				}
				user, priority := inboxRouteEnvelope(update)
				records = append(records, domain.TelegramUpdate{BotID: botID, ID: update.ID, UserID: user, Priority: priority, Payload: raw})
				next = update.ID + 1
			}
			if err == nil {
				err = store.QueueUpdates(ctx, botID, records, next)
			}
			if err == nil {
				offset = next
				signal.notify()
			}
		}
		if err != nil && ctx.Err() == nil {
			h.logger.Warn("получение сообщений приостановлено, подтверждение Telegram не отправлено", "error", err)
			wait := retry
			var limited *pollRetry
			if errors.As(err, &limited) {
				wait = max(wait, limited.after)
			}
			retry = min(retry*2, 30*time.Second)
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
			case <-timer.C:
			}
		}
		if err == nil {
			retry = time.Second
		}
		if ctx.Err() == nil && time.Now().After(nextPrune) {
			if err := store.PruneUpdates(ctx, botID); err != nil {
				h.logger.Warn("не удалось очистить журнал сообщений", "error", err)
			}
			nextPrune = time.Now().Add(time.Hour)
		}
	}
	return nil
}

type rawTelegramUpdate struct {
	models.Update
	WidgetQuery *WidgetQuery    `json:"widget_query,omitempty"`
	Raw         json.RawMessage `json:"-"`
}

func inboxRouteEnvelope(update *rawTelegramUpdate) (int64, int) {
	if update.WidgetQuery != nil && update.WidgetQuery.From.ID != 0 {
		return update.WidgetQuery.From.ID, 1
	}
	return inboxRoute(&update.Update)
}

func inboxRoute(update *models.Update) (int64, int) {
	if q := update.InlineQuery; q != nil && q.From != nil {
		return q.From.ID, 2
	}
	if r := update.MessageReaction; r != nil && r.User != nil {
		return r.User.ID, 1
	}
	if update.CallbackQuery != nil {
		priority := 1
		if strings.HasPrefix(update.CallbackQuery.Data, "help:") {
			priority = 2
		}
		return update.CallbackQuery.From.ID, priority
	}
	if m := update.Message; m != nil && m.From != nil {
		text := strings.TrimSpace(m.Text)
		priority := actionFor(text) != actionNone || profileDeletionCommand(text) || strings.HasPrefix(text, "/help") || text == "/menu" || text == "/start" || strings.HasPrefix(text, "/start help_")
		if text == buttonHelp || text == buttonHelpEN || strings.HasPrefix(text, "/help") || strings.HasPrefix(text, "/start help_") {
			return m.From.ID, 2
		}
		if priority {
			return m.From.ID, 1
		}
		return m.From.ID, 0
	}
	return -update.ID, 1
}
func fetchUpdates(ctx context.Context, client *http.Client, endpoint, token string, offset int64) ([]*rawTelegramUpdate, error) {
	raw, err := json.Marshal(struct {
		Offset  int64    `json:"offset"`
		Timeout int      `json:"timeout"`
		Limit   int      `json:"limit"`
		Allowed []string `json:"allowed_updates"`
	}{offset, 25, 100, []string{"message", "callback_query", "message_reaction", "inline_query", "widget_query"}})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/bot"+token+"/getUpdates", bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("не удалось создать запрос Telegram")
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return nil, errors.New("связь с Telegram временно недоступна")
	}
	defer closeTelegramResponse(ctx, response.Body, "getUpdates")
	data, err := io.ReadAll(io.LimitReader(response.Body, 4*1024*1024+1))
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать ответ Telegram")
	}
	if len(data) > 4*1024*1024 {
		return nil, fmt.Errorf("слишком большой ответ Telegram")
	}
	var result struct {
		OK         bool              `json:"ok"`
		Result     []json.RawMessage `json:"result"`
		ErrorCode  int               `json:"error_code"`
		Parameters struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("некорректный ответ Telegram")
	}
	if response.StatusCode == http.StatusTooManyRequests || result.ErrorCode == http.StatusTooManyRequests {
		return nil, &pollRetry{after: time.Duration(max(1, min(result.Parameters.RetryAfter, 3600))) * time.Second}
	}
	if response.StatusCode != http.StatusOK || !result.OK {
		return nil, fmt.Errorf("код ошибки Telegram: %d", response.StatusCode)
	}
	updates := make([]*rawTelegramUpdate, 0, len(result.Result))
	for _, item := range result.Result {
		if len(item) == 0 || string(item) == "null" {
			return nil, fmt.Errorf("пустое сообщение Telegram")
		}
		var parsed rawTelegramUpdate
		if err := json.Unmarshal(item, &parsed); err != nil {
			return nil, fmt.Errorf("некорректный ответ Telegram")
		}
		parsed.Raw = item
		updates = append(updates, &parsed)
	}
	return updates, nil
}

type pollRetry struct{ after time.Duration }

func (e *pollRetry) Error() string {
	return "Telegram ограничил частоту получения сообщений"
}

func (h *Handler) rejectInboxUpdate(ctx context.Context, b *bot.Bot, update *rawTelegramUpdate) {
	if q := update.WidgetQuery; q != nil {
		_ = h.answerWidgetQuery(ctx, b, q.ID, "")
		return
	}
	if q := update.CallbackQuery; q != nil {
		if _, err := b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: q.ID, Text: textAIUserBusy, ShowAlert: true}); err != nil {
			h.logger.Warn("не удалось сообщить о заполненной очереди", "error", err)
		}
		return
	}
	if m := update.Message; m != nil && m.From != nil && m.Chat.Type == models.ChatTypePrivate && m.Chat.ID == m.From.ID {
		h.sendWithMenu(ctx, b, m.Chat.ID, textAIUserBusy)
	}
}
