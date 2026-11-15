//go:build integration

package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestEntryReminderSeesRecordsCreatedDuringLocalDay(t *testing.T) {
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
	if err := p.UpsertUser(ctx, user, "reminder"); err != nil {
		t.Fatal(err)
	}
	if err := p.SetNotificationZone(ctx, user, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	serverDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if _, err := p.CreateExpense(ctx, domain.CreateExpense{UserID: user, Amount: 100_00, Category: domain.Food, SpentAt: serverDay.AddDate(0, 0, 1)}); err != nil {
		t.Fatal(err)
	}
	localDay := serverDay.AddDate(0, 0, -3)
	if claimed, err := p.ClaimEntryReminder(ctx, user, "America/New_York", localDay, now.Add(-time.Hour), now.Add(time.Hour)); err != nil || claimed {
		t.Fatalf("reminder despite record made today: claimed=%v err=%v", claimed, err)
	}
	if claimed, err := p.ClaimEntryReminder(ctx, user, "America/New_York", localDay, now.Add(-48*time.Hour), now.Add(-24*time.Hour)); err != nil || !claimed {
		t.Fatalf("no reminder for empty day: claimed=%v err=%v", claimed, err)
	}
	claim := func(day time.Time, want bool) {
		t.Helper()
		if claimed, err := p.ClaimEntryReminder(ctx, user, "America/New_York", day, now.Add(-48*time.Hour), now.Add(-24*time.Hour)); err != nil || claimed != want {
			t.Fatalf("claim at %s = %v, %v; want %v", day, claimed, err, want)
		}
	}
	nextDay := localDay.AddDate(0, 0, 1)
	claim(nextDay, true)
	if err := p.ReleaseEntryReminder(ctx, user, localDay, time.Time{}); err != nil {
		t.Fatal(err)
	}
	claim(nextDay, false)
	if err := p.ReleaseEntryReminder(ctx, user, nextDay, localDay); err != nil {
		t.Fatal(err)
	}
	claim(localDay, false)
	claim(nextDay, true)
}
