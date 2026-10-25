package telegram

import (
	"context"
	"errors"
	"sync"
)

// aiQueue пускает к ИИ не больше slots сообщений сразу, остальные ждут свободного места. Всего в очереди и
// в работе не больше capacity сообщений: сверх этого бот сразу отвечает отказом, чтобы обработчики Telegram
// оставались свободны для кнопок и меню. Сообщения одного человека идут по одному и, пока ждут его же
// предыдущего, общего места не занимают; больше perUser сообщений от одного человека не ждут.
type aiQueue struct {
	slots    chan struct{}
	capacity int
	perUser  int

	mu      sync.Mutex
	entered int
	users   map[int64]*aiTurn
}

// aiTurn — очередь сообщений одного человека: lock держит то, что сейчас у ИИ, pending — сколько всего ждут и в работе.
type aiTurn struct {
	lock    chan struct{}
	pending int
}

const aiQueuePerUser = 5

var (
	errAIQueueFull = errors.New("очередь к ИИ заполнена")
	errAIUserBusy  = errors.New("у пользователя уже много сообщений в очереди к ИИ")
)

func newAIQueue(slots, waiting int) *aiQueue {
	return &aiQueue{slots: make(chan struct{}, slots), capacity: slots + waiting, perUser: aiQueuePerUser, users: map[int64]*aiTurn{}}
}

// enter ждёт, пока сообщение userID можно отдать ИИ; queued вызывается, если все места заняты и придётся
// подождать. После успешного enter обязателен вызов release.
func (q *aiQueue) enter(ctx context.Context, userID int64, queued func()) (release func(), err error) {
	turn, err := q.join(userID)
	if err != nil {
		return nil, err
	}
	if err := q.take(ctx, turn, queued); err != nil {
		q.leave(userID)
		return nil, err
	}
	return func() {
		<-q.slots
		<-turn.lock
		q.leave(userID)
	}, nil
}

func (q *aiQueue) join(userID int64) (*aiTurn, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.entered >= q.capacity {
		return nil, errAIQueueFull
	}
	turn := q.users[userID]
	if turn == nil {
		turn = &aiTurn{lock: make(chan struct{}, 1)}
		q.users[userID] = turn
	}
	if turn.pending >= q.perUser {
		return nil, errAIUserBusy
	}
	turn.pending++
	q.entered++
	return turn, nil
}

// take занимает сначала очередь человека, потом общее место; при отмене ctx занятое возвращается.
func (q *aiQueue) take(ctx context.Context, turn *aiTurn, queued func()) error {
	select {
	case turn.lock <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case q.slots <- struct{}{}:
		return nil
	default:
	}
	queued()
	select {
	case q.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		<-turn.lock
		return ctx.Err()
	}
}

func (q *aiQueue) leave(userID int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.entered--
	turn := q.users[userID]
	if turn.pending--; turn.pending == 0 {
		delete(q.users, userID)
	}
}
