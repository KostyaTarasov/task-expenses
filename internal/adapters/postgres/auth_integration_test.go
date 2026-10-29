//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestPostgresLoginConfirmationFlow(t *testing.T) {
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
	adminID := time.Now().UnixNano()
	memberID := adminID + 1
	for _, id := range []int64{adminID, memberID} {
		if err := p.UpsertUser(ctx, id, "login test"); err != nil {
			t.Fatal(err)
		}
	}
	a := auth.New(p, map[int64]struct{}{adminID: {}})
	adminLink, err := a.IssueLogin(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	adminSession, _, err := a.Login(ctx, adminLink)
	if err != nil {
		t.Fatal(err)
	}
	memberLink, err := a.IssueLogin(ctx, memberID)
	if err != nil {
		t.Fatal(err)
	}
	ticket, target, err := a.PrepareLogin(ctx, memberLink)
	if err != nil {
		t.Fatal(err)
	}
	if target.UserID != memberID || target.Admin {
		t.Fatal("confirmation targets the wrong account or grants admin access")
	}
	if _, _, err := a.Login(ctx, memberLink); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("prepared login link reused: %v", err)
	}
	if _, _, err := a.Session(ctx, ticket); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("confirmation ticket accepted as a session: %v", err)
	}
	memberSession, viewer, err := a.ConfirmLogin(ctx, ticket)
	if err != nil {
		t.Fatal(err)
	}
	if viewer.UserID != memberID || viewer.Admin {
		t.Fatal("confirmation logged into the wrong account or granted admin access")
	}
	if viewer, _, err := a.Session(ctx, memberSession); err != nil || viewer.UserID != memberID || viewer.Admin {
		t.Fatalf("member session failed: %v", err)
	}
	if _, _, err := a.ConfirmLogin(ctx, ticket); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("confirmation ticket reused: %v", err)
	}
	if viewer, _, err := a.Session(ctx, adminSession); err != nil || viewer.UserID != adminID || !viewer.Admin {
		t.Fatalf("existing admin session changed: %v", err)
	}
}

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
