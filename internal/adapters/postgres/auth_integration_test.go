//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestPostgresAuthTokens(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	user := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, user, "member"); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveToken(ctx, "login-hash", user, "login", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.TokenUser(ctx, "login-hash", "session"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("wrong kind accepted: %v", err)
	}
	if got, err := p.ConsumeToken(ctx, "login-hash", "login"); err != nil || got != user {
		t.Fatalf("consume = %d, %v", got, err)
	}
	if _, err := p.ConsumeToken(ctx, "login-hash", "login"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("token reused: %v", err)
	}
	if err := p.SaveToken(ctx, "expired-hash", user, "session", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.TokenUser(ctx, "expired-hash", "session"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expired session accepted: %v", err)
	}
	if err := p.SaveToken(ctx, "session-hash", user, "session", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _, err := p.TokenUser(ctx, "session-hash", "session"); err != nil || got != user {
		t.Fatalf("session = %d, %v", got, err)
	}
	later := time.Now().Add(60 * 24 * time.Hour).Truncate(time.Second)
	if err := p.ExtendToken(ctx, "session-hash", later); err != nil {
		t.Fatal(err)
	}
	if _, expires, err := p.TokenUser(ctx, "session-hash", "session"); err != nil || !expires.Equal(later) {
		t.Fatalf("extended expires = %v, err = %v", expires, err)
	}
	if err := p.DeleteToken(ctx, "session-hash"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.TokenUser(ctx, "session-hash", "session"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("deleted session accepted: %v", err)
	}
}
