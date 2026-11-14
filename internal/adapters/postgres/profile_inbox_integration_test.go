//go:build integration

package postgres

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestProfileDeleteWaitsForOtherUserUpdates(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	botID := time.Now().UnixNano()
	defer func() {
		if _, err := p.pool.Exec(ctx, `DELETE FROM telegram_inbox WHERE bot_id=$1`, botID); err != nil {
			t.Error(err)
		}
	}()
	for _, update := range []struct {
		id, user int64
		priority int
		payload  string
	}{
		{1, 7, 0, "{}"},
		{2, 7, 1, `{"callback_query":{"data":"profile:delete:example"}}`},
		{3, 7, 2, "{}"},
		{4, 8, 2, "{}"},
	} {
		if _, err := p.pool.Exec(ctx, `INSERT INTO telegram_inbox(bot_id,update_id,user_id,priority,payload) VALUES ($1,$2,$3,$4,$5)`, botID, update.id, update.user, update.priority, json.RawMessage(update.payload)); err != nil {
			t.Fatal(err)
		}
	}
	claim := func(priority int, want int64) {
		t.Helper()
		update, ok, err := p.ClaimUpdate(ctx, botID, priority)
		if err != nil || ok != (want != 0) || update.ID != want {
			t.Fatalf("priority %d: claim=%+v ok=%v err=%v want=%d", priority, update, ok, err, want)
		}
	}
	finish := func(id int64) {
		t.Helper()
		if err := p.FinishUpdate(ctx, botID, id); err != nil {
			t.Fatal(err)
		}
	}
	claim(0, 1)
	claim(1, 0)
	claim(2, 4)
	finish(1)
	claim(1, 2)
	claim(2, 0)
	if _, err := p.pool.Exec(ctx, `UPDATE telegram_inbox SET payload='{"profile_deleted":true}' WHERE bot_id=$1 AND update_id=2`, botID); err != nil {
		t.Fatal(err)
	}
	claim(2, 0)
	if err := p.RecoverUpdates(ctx, botID); err != nil {
		t.Fatal(err)
	}
	claim(2, 3)
	var userID int64
	if err := p.pool.QueryRow(ctx, `SELECT user_id FROM telegram_inbox WHERE bot_id=$1 AND update_id=2`, botID).Scan(&userID); err != nil || userID != 0 {
		t.Fatalf("recovered deletion still identifies the user: %d, %v", userID, err)
	}
}
