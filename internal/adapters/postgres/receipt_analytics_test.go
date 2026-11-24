package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func analyticsDatabase(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("RECEIPT_ANALYTICS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("RECEIPT_ANALYTICS_TEST_DATABASE_URL is not set")
	}
	p, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func analyticsUsers(t *testing.T, p *Store, count int) []int64 {
	t.Helper()
	ctx := context.Background()
	base := time.Now().UnixNano()
	users := make([]int64, count)
	for i := range users {
		users[i] = base + int64(i)
		if err := p.UpsertUser(ctx, users[i], "Проверка аналитики"); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, user := range users {
			for _, query := range []string{
				`DELETE FROM receipt_drafts WHERE user_id=$1`,
				`DELETE FROM expenses WHERE user_id=$1`,
				`DELETE FROM debts WHERE created_by=$1`,
				`DELETE FROM users WHERE telegram_id=$1`,
			} {
				if _, err := p.pool.Exec(ctx, query, user); err != nil {
					t.Error(err)
				}
			}
		}
	})
	return users
}

func TestReceiptAnalyticsEventsAreAtomicAndDeduplicated(t *testing.T) {
	p := analyticsDatabase(t)
	users := analyticsUsers(t, p, 2)
	ctx := context.Background()
	s := receipt.New(p).WithShareDebts(debt.New(p, time.UTC))
	draft, err := s.Create(ctx, users[0], domain.ReceiptInput{
		Currency: "RUB", Total: 1001, Participants: []string{"Я"}, NeedsReview: true,
		Items: []domain.ReceiptItem{{ID: "a", Name: "Пицца", Amount: 1001}},
	})
	if err != nil {
		t.Fatal(err)
	}
	in := draft.Input
	in.NeedsReview = false
	draft, err = s.Update(ctx, draft.ID, users[0], draft.Revision, in)
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, draft.ID, users[0], draft.Revision, "items")
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.AddCollaborationParticipant(ctx, draft.ID, users[0], view.Revision, users[1], "Друг")
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.PublishCollaboration(ctx, draft.ID, users[0], view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.RecordInvitationDelivery(ctx, draft.ID, users[0], users[1], true); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Collaboration(ctx, draft.ID, users[1]); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordParticipantOpen(ctx, draft.ID, users[1]); err != nil {
			t.Fatal(err)
		}
	}
	view, err = s.SubmitCollaboration(ctx, draft.ID, users[1], 1, []string{"a"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := s.FinishCollaboration(ctx, draft.ID, users[0], view.Revision); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"created", "reviewed", "published", "invite_sent", "participant_opened", "share_saved", "completed"} {
		var count int
		if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM receipt_analytics_events WHERE receipt_id=$1 AND kind=$2`, draft.ID, kind).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s count = %d, err = %v", kind, count, err)
		}
	}
	rollback := errors.New("rollback")
	var rolledBackID string
	err = p.Atomic(ctx, func(txCtx context.Context) error {
		d, err := s.Create(txCtx, users[0], in)
		if err != nil {
			return err
		}
		rolledBackID = d.ID
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	var count int
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM receipt_analytics_events WHERE receipt_id=$1`, rolledBackID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rolled back events = %d, err = %v", count, err)
	}
	if _, err := p.pool.Exec(ctx, `DELETE FROM receipt_drafts WHERE id=$1 AND user_id=$2`, draft.ID, users[0]); err != nil {
		t.Fatal(err)
	}
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM receipt_analytics_events WHERE receipt_id=$1`, draft.ID).Scan(&count); err != nil || count != 7 {
		t.Fatalf("draft cleanup lost observations: %d, err = %v", count, err)
	}
	equal, err := s.Create(ctx, users[0], in)
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.StartCollaboration(ctx, equal.ID, users[0], equal.Revision, "equal")
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.AddCollaborationParticipant(ctx, equal.ID, users[0], view.Revision, users[1], "Друг")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PublishCollaboration(ctx, equal.ID, users[0], view.Revision); err != nil {
		t.Fatal(err)
	}
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM receipt_analytics_events WHERE receipt_id=$1 AND kind IN ('share_saved','participant_opened','invite_sent')`, equal.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("automatic equal split counted as user activity: %d, err = %v", count, err)
	}
}

func TestReceiptFunnelReportRespectsSourcesAndObservationWindows(t *testing.T) {
	p := analyticsDatabase(t)
	users := analyticsUsers(t, p, 4)
	ctx := context.Background()
	now := time.Now().UTC()
	receipts := make([]string, 4)
	for i, user := range users {
		source := "personal_invite"
		if i == 3 {
			source = "external"
		}
		if _, err := p.pool.Exec(ctx, `INSERT INTO receipt_analytics_cohorts(user_id,source) VALUES ($1,$2)`, user, source); err != nil {
			t.Fatal(err)
		}
		firstDay := -40
		switch i {
		case 2:
			firstDay = -5
		case 3:
			firstDay = -35
		}
		receipts[i] = fmt.Sprintf("%032x", user)
		for _, kind := range []string{"created", "published"} {
			if err := p.RecordReceiptEvent(ctx, domain.ReceiptEvent{ReceiptID: receipts[i], OwnerID: user, UserID: user, Kind: kind, At: now.AddDate(0, 0, firstDay)}); err != nil {
				t.Fatal(err)
			}
		}
		if i < 3 {
			day := []int{-20, -10, -1}[i]
			second := fmt.Sprintf("%032x", user+100)
			for _, kind := range []string{"created", "published"} {
				for retry := 0; retry < 2; retry++ {
					if err := p.RecordReceiptEvent(ctx, domain.ReceiptEvent{ReceiptID: second, OwnerID: user, UserID: user, Kind: kind, At: now.AddDate(0, 0, day)}); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	if err := p.RecordReceiptEvent(ctx, domain.ReceiptEvent{ReceiptID: receipts[0], OwnerID: users[0], UserID: users[3], Kind: "participant_opened", At: now.AddDate(0, 0, -39)}); err != nil {
		t.Fatal(err)
	}
	query, err := os.ReadFile("../../../deploy/receipt_funnel.sql")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := p.pool.Query(ctx, string(query))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			t.Fatal(err)
		}
		row := map[string]any{}
		for i, field := range rows.FieldDescriptions() {
			row[field.Name] = values[i]
		}
		source := row["source"].(string)
		seen[source] = true
		switch source {
		case "personal_invite":
			for key, want := range map[string]int64{"shared_receipts_published": 6, "organizers": 3, "organizers_with_full_30d_window": 2, "returned_organizers_30d": 1, "organizers_still_in_30d_window": 1, "observed_second_receipt_30d": 2} {
				if row[key] != want {
					t.Fatalf("%s = %v, want %d; row = %+v", key, row[key], want, row)
				}
			}
		case "external":
			if row["organizers"] != int64(1) || row["participants_who_organized"] != int64(1) || row["returned_organizers_30d"] != int64(0) {
				t.Fatalf("external = %+v", row)
			}
		case "unknown":
			if row["organizers"] != int64(0) {
				t.Fatalf("unknown source was inferred: %+v", row)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 4 {
		t.Fatalf("report sources = %+v", seen)
	}
	admin, err := OpenAdminSQL(ctx, os.Getenv("RECEIPT_ANALYTICS_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	result, err := admin.Run(ctx, string(query), false)
	if err != nil || len(result.Sets) != 1 || len(result.Sets[0].Rows) != 4 {
		t.Fatalf("read-only admin report = %+v, err = %v", result, err)
	}
}

func TestReceiptOwnerMessageIsStoredAndScoped(t *testing.T) {
	p := analyticsDatabase(t)
	users := analyticsUsers(t, p, 2)
	ctx := context.Background()
	s := receipt.New(p)
	d, err := s.Create(ctx, users[0], domain.ReceiptInput{Currency: "RUB", Total: 100, Participants: []string{"Я"}})
	if err != nil {
		t.Fatal(err)
	}
	remember := func(_ context.Context, current int) (int, error) {
		if current != 0 {
			t.Fatalf("new receipt has card %d", current)
		}
		return 1234, nil
	}
	if err := s.UpdateOwnerMessage(ctx, d.ID, users[1], remember); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("another user reached the owner card: %v", err)
	}
	if err := s.UpdateOwnerMessage(ctx, d.ID, users[0], remember); err != nil {
		t.Fatal(err)
	}
	err = s.UpdateOwnerMessage(ctx, d.ID, users[0], func(_ context.Context, current int) (int, error) {
		if current != 1234 {
			t.Fatalf("expected the original card, got %d", current)
		}
		return current, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
