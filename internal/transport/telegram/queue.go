package telegram

import (
	"context"
	"errors"
	"sync"
)

type aiQueue struct {
	slots          chan struct{}
	statementSlots chan struct{}
	capacity       int
	perUser        int

	mu      sync.Mutex
	entered int
	users   map[int64]*aiTurn
}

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
	return &aiQueue{slots: make(chan struct{}, slots), statementSlots: make(chan struct{}, 1), capacity: slots + waiting, perUser: aiQueuePerUser, users: map[int64]*aiTurn{}}
}

func (q *aiQueue) enter(ctx context.Context, userID int64, queued func()) (release func(), err error) {
	return q.enterSlots(ctx, userID, q.slots, queued)
}

func (q *aiQueue) enterStatement(ctx context.Context, userID int64, queued func()) (release func(), err error) {
	return q.enterSlots(ctx, userID, q.statementSlots, queued)
}

func (q *aiQueue) enterSlots(ctx context.Context, userID int64, slots chan struct{}, queued func()) (release func(), err error) {
	turn, err := q.join(userID)
	if err != nil {
		return nil, err
	}
	if err := q.take(ctx, turn, slots, queued); err != nil {
		q.leave(userID)
		return nil, err
	}
	return func() {
		<-slots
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

func (q *aiQueue) take(ctx context.Context, turn *aiTurn, slots chan struct{}, queued func()) error {
	select {
	case turn.lock <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case slots <- struct{}{}:
		return nil
	default:
	}
	queued()
	select {
	case slots <- struct{}{}:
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
