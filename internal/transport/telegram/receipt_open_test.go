package telegram

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
)

type ownerCardStore struct {
	*memory.Repository
}

func (s *ownerCardStore) UpdateReceiptOwnerMessage(ctx context.Context, id string, owner int64, render func(context.Context, int) (int, error)) error {
	_, err := render(ctx, 1259)
	return err
}

func TestReceiptOpenFromListSendsFreshCard(t *testing.T) {
	f := newPhotoBot(t)
	view := sharedReceipt(t, f)
	f.h.WithReceipts(receipt.New(&ownerCardStore{Repository: f.store}).WithAccounts(budget.New(f.store, time.UTC)))
	f.fake.reset()

	sharedCallback(f, 42, collectionCallback(view, "open"))

	f.fake.find(t, "sendMessage", "42", "Чек №")
}
