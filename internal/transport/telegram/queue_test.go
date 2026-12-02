package telegram

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/go-telegram/bot/models"
)

func TestAIQueueLimitsSlotsAndWaiting(t *testing.T) {
	ctx := context.Background()
	q := newAIQueue(1, 1)
	release, err := q.enter(ctx, 1, func() { t.Error("the first message must not wait") })
	if err != nil {
		t.Fatal(err)
	}
	queued := make(chan struct{})
	done := make(chan error)
	go func() {
		release, err := q.enter(ctx, 2, func() { close(queued) })
		if err == nil {
			release()
		}
		done <- err
	}()
	<-queued
	if _, err := q.enter(ctx, 3, nil); !errors.Is(err, errAIQueueFull) {
		t.Fatalf("err = %v; want a full queue", err)
	}
	release()
	if err := <-done; err != nil {
		t.Fatalf("waiting message: %v", err)
	}
	assertQueueEmpty(t, q)

	release, err = q.enter(ctx, 1, func() {})
	if err != nil {
		t.Fatal(err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := q.enter(waitCtx, 2, func() {}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v; want the wait to time out", err)
	}
	release()
	assertQueueEmpty(t, q)
}

func TestAIQueueRejectionsTellUserToWaitBeforeResending(t *testing.T) {
	for _, tc := range []struct {
		err  error
		wait string
	}{{errAIQueueFull, "подожди"}, {errAIUserBusy, "дождись"}, {context.DeadlineExceeded, "дождись"}} {
		text := aiQueueText(tc.err)
		lower := strings.ToLower(text)
		if !strings.Contains(lower, "не записано") || !strings.Contains(lower, tc.wait) || !strings.Contains(lower, "отправь") {
			t.Errorf("сообщение об ошибке очереди не объясняет, когда отправлять повторно: %q", text)
		}
	}
	if text := strings.ToLower(aiQueueText(context.DeadlineExceeded)); !strings.Contains(text, "не обработается") || !strings.Contains(text, "другие сообщения") || !strings.Contains(text, "несколько минут") {
		t.Errorf("таймаут не объясняет судьбу сообщения и ожидание остальных: %q", text)
	}
}

func TestAIQueueKeepsOneUserFromTakingSharedSlots(t *testing.T) {
	ctx := context.Background()
	q := newAIQueue(2, 10)
	release, err := q.enter(ctx, 1, func() {})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range aiQueuePerUser - 1 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := q.enter(ctx, 1, func() { t.Error("the next message of the same user must wait only for its turn") })
			if err != nil {
				t.Error(err)
				return
			}
			release()
		}()
	}
	waitUntil(t, func() bool {
		q.mu.Lock()
		defer q.mu.Unlock()
		return q.users[1].pending == aiQueuePerUser
	})
	if _, err := q.enter(ctx, 1, nil); !errors.Is(err, errAIUserBusy) {
		t.Fatalf("err = %v; want the user to be busy", err)
	}
	other, err := q.enter(ctx, 2, func() { t.Error("another user must get the free slot at once") })
	if err != nil {
		t.Fatal(err)
	}
	other()
	release()
	wg.Wait()
	assertQueueEmpty(t, q)
}

type blockingLLM struct {
	started chan struct{}
	finish  chan struct{}
}

func (c *blockingLLM) Chat(ctx context.Context, _ []llm.Message, _ []llm.Tool) (llm.Message, error) {
	c.started <- struct{}{}
	select {
	case <-c.finish:
	case <-ctx.Done():
		return llm.Message{}, ctx.Err()
	}
	return llm.Message{Role: "assistant", Content: "Привет!"}, nil
}

func TestHandlerQueuesAIMessagesAndRejectsOverflow(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	client := &blockingLLM{started: make(chan struct{}, 4), finish: make(chan struct{})}
	var logs strings.Builder
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	runner := assistant.New(client, budget.New(d.store, time.UTC), time.UTC).WithLogger(logger)
	d.handler = New(runner, budget.New(d.store, time.UTC), logger).WithAIQueue(1, 1)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		d.message(1, "привет", nil)
	}()
	<-client.started
	go func() {
		defer wg.Done()
		d.handler.Handle(ctx, d.client, &models.Update{Message: &models.Message{
			ID: 99, From: &models.User{ID: 2}, Chat: models.Chat{ID: 2, Type: models.ChatTypePrivate}, Text: "привет",
		}})
	}()
	waitUntil(t, func() bool { return d.fake.sentTo("2") > 0 })
	d.fake.find(t, "sendMessage", "2", textAIQueued)
	ack := d.fake.find(t, "setMessageReaction", "2", "")
	if ack.form["message_id"] != "99" || !strings.Contains(ack.form["reaction"], "👀") {
		t.Fatalf("ответ перед очередью: %+v", ack.form)
	}

	d.handler.Handle(ctx, d.client, &models.Update{Message: &models.Message{
		ID: 100, From: &models.User{ID: 3}, Chat: models.Chat{ID: 3, Type: models.ChatTypePrivate}, Text: "привет",
	}})
	d.fake.find(t, "sendMessage", "3", textAIQueueFull)
	var rejected bool
	for _, call := range callsOf(d.fake, "setMessageReaction") {
		rejected = rejected || call.form["chat_id"] == "3" && call.form["message_id"] == "100" && strings.Contains(call.form["reaction"], "✍️")
	}
	if !rejected {
		t.Error("rejected message had no rejection reaction")
	}

	close(client.finish)
	wg.Wait()
	d.fake.find(t, "sendMessage", "1", "Привет!")
	d.fake.find(t, "sendMessage", "2", "Привет!")
	assertQueueEmpty(t, d.handler.queue)
	for _, part := range []string{
		`msg="сообщение к ИИ обработано" user_id=1`, `msg="сообщение к ИИ обработано" user_id=2`,
		`msg="агент ответил" user_id=2`, "queue_ms=", "agent_ms=", "llm_ms=", "tools_ms=",
		`msg="сообщение к ИИ обработано" user_id=3`, `error="очередь к ИИ заполнена"`,
	} {
		if !strings.Contains(logs.String(), part) {
			t.Errorf("log has no %q:\n%s", part, logs.String())
		}
	}
}

func assertQueueEmpty(t *testing.T, q *aiQueue) {
	t.Helper()
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.entered != 0 || len(q.users) != 0 || len(q.slots) != 0 {
		t.Fatalf("queue is not empty: entered=%d users=%v slots=%d", q.entered, q.users, len(q.slots))
	}
}

func waitUntil(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("condition was not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
