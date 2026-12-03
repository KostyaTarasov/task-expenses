package telegram

import (
	"context"
	"errors"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
)

type badgeFeedbackRepository struct {
	feedback.Repository
	queries int
	fail    bool
}

func (r *badgeFeedbackRepository) CountNewFeedback(ctx context.Context) (int64, error) {
	r.queries++
	if r.fail {
		return 0, errors.New("count unavailable")
	}
	return r.Repository.CountNewFeedback(ctx)
}

func TestFeedbackBadgeIsAdminOnlyAndKeepsButtonWorking(t *testing.T) {
	f := newFeedbackBot(t)
	repo := &badgeFeedbackRepository{Repository: f.store}
	f.service = feedback.New(repo)
	f.handler.WithFeedback(f.service).WithPanel(auth.New(nil, map[int64]struct{}{42: {}}), "")
	ctx := context.Background()
	first, err := f.service.Submit(ctx, 7, "Идея", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.Submit(ctx, 8, "Ошибка", nil); err != nil {
		t.Fatal(err)
	}
	label := func(userID int64) string { return f.handler.feedbackLabel(ctx, userID, "ru") }
	if got := label(7); got != buttonFeedbackInvite || repo.queries != 0 {
		t.Fatalf("member label=%s queries=%d", got, repo.queries)
	}
	if got := label(42); got != buttonFeedbackAdmin+" (2)" || repo.queries != 1 {
		t.Fatalf("admin label=%s queries=%d", got, repo.queries)
	}
	if err = f.service.SetStatus(ctx, first.ID, "reviewed"); err != nil {
		t.Fatal(err)
	}
	if got := label(42); got != buttonFeedbackAdmin+" (1)" {
		t.Fatalf("outdated count=%s", got)
	}
	if got := label(7); got != buttonFeedbackInvite {
		t.Fatalf("admin label leaked=%s", got)
	}
	f.message(1, 42, buttonFeedback+" (2)", false)
	f.fake.find(t, "sendMessage", "42", "Предложения и ошибки")
	if len(f.chat.asks) != 0 || f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("badge triggered LLM or notifications")
	}
	repo.fail = true
	if got := label(42); got != buttonFeedbackAdmin {
		t.Fatalf("count error broke menu=%s", got)
	}
	f.handler.auth = nil
	before := repo.queries
	if got := label(42); got != buttonFeedbackInvite || repo.queries != before {
		t.Fatalf("unconfigured auth got privileged badge=%s", got)
	}
}

func TestFeedbackBadgeRoutingAcceptsOnlyButtonLabels(t *testing.T) {
	for _, text := range []string{buttonFeedback, buttonFeedback + " (0)", buttonFeedback + " (2000)", " " + buttonFeedback + " (3) "} {
		if actionFor(text) != actionFeedback {
			t.Fatalf("button not recognized: %q", text)
		}
	}
	for _, text := range []string{buttonFeedback + " ()", buttonFeedback + " (-1)", buttonFeedback + " (1) удали долг", buttonFeedback + " (abc)"} {
		if actionFor(text) != actionNone {
			t.Fatalf("non-button captured: %q", text)
		}
	}
}
