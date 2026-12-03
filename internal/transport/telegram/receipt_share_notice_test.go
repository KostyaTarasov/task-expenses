package telegram

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestReceiptShareNotifierSendsPreviousAndCurrentAmounts(t *testing.T) {
	f := newPhotoBot(t)
	notify := ReceiptShareNotifier(f.b, "family_bot", slog.New(slog.NewTextHandler(io.Discard, nil)), func(context.Context, int64) string { return "ru" })
	id := strings.Repeat("1", 32)
	notify(context.Background(), domain.ReceiptShareChange{UserID: 7, ReceiptID: id, Currency: "GEL", Previous: 1500, Current: 750})
	call := f.fake.find(t, "sendMessage", "7", "Было 15 ₾, стало 7,50 ₾")
	if !strings.Contains(call.form["reply_markup"], "?start=receipt_"+id) {
		t.Fatalf("нет ссылки на чек: %s", call.form["reply_markup"])
	}
}
