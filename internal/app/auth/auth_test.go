package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestPanelKeyExpires(t *testing.T) {
	service := New(nil, nil).WithBotToken("123:secret")
	key, err := service.PanelKey(2)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return time.Now().Add(panelKeyTTL + time.Minute) }
	if _, _, err := service.PanelKeyLogin(context.Background(), key); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expired key accepted: %v", err)
	}
}
