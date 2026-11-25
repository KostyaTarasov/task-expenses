package receipt

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestCollaborationContactNamesAreBoundedAndDistinct(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo)
	d, err := s.Create(ctx, 1, itemInput())
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.StartCollaboration(ctx, d.ID, 1, d.Revision, "items")
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"Саша", "саша", strings.Repeat("А", 100), strings.Repeat("А", 100)} {
		v, err = s.AddCollaborationParticipant(ctx, d.ID, 1, v.Revision, int64(i+2), name)
		if err != nil {
			t.Fatal(err)
		}
	}
	for i, p := range v.Participants {
		if !utf8.ValidString(p.Name) || utf8.RuneCountInString(p.Name) > 64 {
			t.Fatalf("invalid name: %q", p.Name)
		}
		for _, earlier := range v.Participants[:i] {
			if strings.EqualFold(p.Name, earlier.Name) {
				t.Fatalf("ambiguous participants: %+v", v.Participants)
			}
		}
	}
}

func collaborativeFixture(t *testing.T, mode string) (*Service, *memory.Repository, domain.ReceiptCollaborationView) {
	t.Helper()
	ctx := context.Background()
	repo := memory.New()
	s := New(repo)
	in := itemInput()
	in.Items = append(in.Items, domain.ReceiptItem{ID: "common", Name: "Хлеб", Amount: 101})
	in.Total += 101
	d, err := s.Create(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, d.ID, 1, d.Revision, mode)
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.AddCollaborationParticipant(ctx, d.ID, 1, view.Revision, 2, "Вася")
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.PublishCollaboration(ctx, d.ID, 1, view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return s, repo, view
}
func TestCollaborativeReceiptWaitsAcrossDaysAndDoesNotAffectOtherDrafts(t *testing.T) {
	s, repo, view := collaborativeFixture(t, "items")
	ctx := context.Background()
	oldNow := s.now()
	s.now = func() time.Time { return oldNow.Add(48 * time.Hour) }
	s2 := New(repo)
	s2.now = s.now
	if _, err := s2.Collaboration(ctx, view.ReceiptID, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Get(ctx, view.ReceiptID, 2); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("participant got owner input: %v", err)
	}
	if _, err := s2.Collaboration(ctx, view.ReceiptID, 3); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("forwarded link exposed receipt: %v", err)
	}
	separate, err := s2.Create(ctx, 2, itemInput())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s2.Commit(ctx, separate.ID, 2, separate.Revision); err != nil {
		t.Fatalf("shared waiting blocked normal debt creation: %v", err)
	}
	if _, err = s2.Preview(ctx, view.ReceiptID, 1, view.Revision); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("premature preview: %v", err)
	}
	account := int64(7)
	d, _ := s2.Get(ctx, view.ReceiptID, 1)
	d.Input.AccountID = &account
	if _, err = s2.Update(ctx, d.ID, 1, d.Revision, d.Input); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("changed frozen input: %v", err)
	}
}
func TestCollaborativeReceiptMergesParallelAnswersAndSharesCommonItem(t *testing.T) {
	s, repo, view := collaborativeFixture(t, "items")
	ctx := context.Background()
	var wg sync.WaitGroup
	for _, answer := range []struct {
		user int64
		ids  []string
	}{{1, []string{"1", "common"}}, {2, []string{"2", "common"}}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, answer.user, 1, answer.ids, nil); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	view, err := s.Collaboration(ctx, view.ReceiptID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, []string{"1"}, nil); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("stale own edit accepted: %v", err)
	}
	again, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, []string{"2", "common"}, nil)
	if err != nil || again.Revision != view.Revision {
		t.Fatalf("idempotent replay: %+v %v", again, err)
	}
	view, err = s.FinishCollaboration(ctx, view.ReceiptID, 1, view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.Preview(ctx, view.ReceiptID, 1, view.Revision)
	if err != nil || preview.Total != 3101 || preview.Shares[0].Amount != 1051 || preview.Shares[1].Amount != 2050 {
		t.Fatalf("preview=%+v err=%v", preview, err)
	}
	s = New(repo)
	result, err := s.Commit(ctx, view.ReceiptID, 1, view.Revision)
	if err != nil || len(result.Debts) != 1 || result.Debts[0].Amount != 2050 || result.Expense.Amount != 1051 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	duplicate, err := s.Commit(ctx, view.ReceiptID, 1, view.Revision)
	if err != nil || duplicate.Debts[0].ID != result.Debts[0].ID {
		t.Fatalf("duplicate commit: %+v %v", duplicate, err)
	}
}
func TestCollaborationFinishKeepsPendingAnswersOpenAndAssignsRemainderToPayer(t *testing.T) {
	s, _, view := collaborativeFixture(t, "items")
	ctx := context.Background()
	view, err := s.SubmitCollaboration(ctx, view.ReceiptID, 1, 1, []string{"1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if partial, err := s.FinishCollaboration(ctx, view.ReceiptID, 1, view.Revision); err != nil || partial.State != "collecting" {
		t.Fatalf("pending reply blocks independent shares: %+v, err = %v", partial, err)
	}
	view, err = s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, []string{"2"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if saved, err := s.FinishCollaboration(ctx, view.ReceiptID, 1, view.Revision); err != nil || saved.State != "committed" {
		t.Fatalf("receipt requires payer review: %+v, err = %v", saved, err)
	}
	if _, err = s.SubmitCollaboration(ctx, view.ReceiptID, 2, 2, []string{"nonexistent"}, nil); err == nil {
		t.Fatal("unknown item accepted")
	}
}
func TestCollaborativeReceiptEqualRoundingAndAmountsZero(t *testing.T) {
	for _, mode := range []string{"equal", "amounts"} {
		t.Run(mode, func(t *testing.T) {
			s, _, view := collaborativeFixture(t, mode)
			ctx := context.Background()
			if mode == "amounts" {
				zero, all := domain.Money(0), domain.Money(3101)
				var err error
				view, err = s.SubmitCollaboration(ctx, view.ReceiptID, 1, 1, nil, &zero)
				if err != nil {
					t.Fatal(err)
				}
				view, err = s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, nil, &all)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				participant, err := s.Collaboration(ctx, view.ReceiptID, 2)
				if err != nil {
					t.Fatal(err)
				}
				view, err = s.RespondEqualCollaboration(ctx, view.ReceiptID, 2, participant.SelfVersion, true)
				if err != nil {
					t.Fatal(err)
				}
			}
			view, err := s.FinishCollaboration(ctx, view.ReceiptID, 1, view.Revision)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := s.Preview(ctx, view.ReceiptID, 1, view.Revision)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "equal" && (preview.Shares[0].Amount != 1551 || preview.Shares[1].Amount != 1550) {
				t.Fatalf("equal shares=%+v", preview)
			}
			if mode == "amounts" && (preview.Shares[0].Amount != 0 || preview.Shares[1].Amount != 3101) {
				t.Fatalf("zero shares=%+v", preview)
			}
		})
	}
}
func TestCollaborativeReceiptContactBindingNotificationsCancellationAndExpiry(t *testing.T) {
	s, repo, view := collaborativeFixture(t, "items")
	ctx := context.Background()
	d, err := s.Get(ctx, view.ReceiptID, 1)
	if err != nil {
		t.Fatal(err)
	}
	requestID := d.Collaboration.RequestID
	resolved, err := New(repo).ResolveContactRequest(ctx, 1, requestID)
	if err != nil || resolved.ReceiptID != view.ReceiptID {
		t.Fatalf("persisted contact mapping=%+v %v", resolved, err)
	}
	if _, err = s.ResolveContactRequest(ctx, 2, requestID); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("cross-user mapping: %v", err)
	}
	for i := 0; i < 2; i++ {
		recipient, claimed, err := s.ClaimCollaborationNotification(ctx, view.ReceiptID, 1, 1)
		if err != nil || claimed != (i == 0) || recipient.UserID != 2 {
			t.Fatalf("claim=%+v %v %v", recipient, claimed, err)
		}
	}
	friend, err := s.Collaboration(ctx, view.ReceiptID, 2)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(friend)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "user_id") || strings.Contains(string(encoded), "request_id") || strings.Contains(string(encoded), "account_id") {
		t.Fatalf("private data: %s", encoded)
	}
	view, err = s.Collaboration(ctx, view.ReceiptID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CancelCollaboration(ctx, view.ReceiptID, 1, view.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Collaboration(ctx, view.ReceiptID, 2); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("cancelled invite still grants access: %v", err)
	}
	s, _, view = collaborativeFixture(t, "items")
	s.now = func() time.Time { return view.ExpiresAt.Add(time.Second) }
	if _, err = s.Collaboration(ctx, view.ReceiptID, 2); !errors.Is(err, domain.ErrReceiptExpired) {
		t.Fatalf("expired: %v", err)
	}
}
func TestCollaborativeReceiptPayerNameComesFromScopedUserAndPersists(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo)
	for _, payer := range []struct {
		id   int64
		name string
	}{{1, "Анна"}, {3, "Борис"}} {
		if err := repo.UpsertUser(ctx, payer.id, payer.name); err != nil {
			t.Fatal(err)
		}
		draft, err := s.Create(ctx, payer.id, itemInput())
		if err != nil {
			t.Fatal(err)
		}
		view, err := s.StartCollaboration(ctx, draft.ID, payer.id, draft.Revision, "equal")
		if err != nil {
			t.Fatal(err)
		}
		if view.PayerName != payer.name || view.Participants[0].Name != "Я" {
			t.Fatalf("owner identity=%+v", view)
		}
		view, err = s.AddCollaborationParticipant(ctx, draft.ID, payer.id, view.Revision, 2, "Друг")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.PublishCollaboration(ctx, draft.ID, payer.id, view.Revision); err != nil {
			t.Fatal(err)
		}
		if err = repo.UpsertUser(ctx, payer.id, "Новое имя"); err != nil {
			t.Fatal(err)
		}
		participant, err := New(repo).Collaboration(ctx, draft.ID, 2)
		if err != nil {
			t.Fatal(err)
		}
		if participant.PayerName != payer.name || participant.Input.Participants[0] != payer.name || participant.Participants[0].Name != payer.name {
			t.Fatalf("lost receipt payer identity=%+v", participant)
		}
	}
}

func TestCollaborativeReceiptNotifiesOwnerWhenLastGuestAnswered(t *testing.T) {
	ctx := context.Background()
	for _, order := range [][]int64{{1, 2}, {2, 1}} {
		s, _, view := collaborativeFixture(t, "items")
		var answers []domain.ReceiptAnswer
		s.WithAnswered(func(_ context.Context, answer domain.ReceiptAnswer) { answers = append(answers, answer) })
		for _, user := range order {
			if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, user, 1, []string{"common"}, nil); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 2, []string{"2"}, nil); err != nil {
			t.Fatal(err)
		}
		if len(answers) != 1 || answers[0].Owner != 1 || answers[0].ReceiptID != view.ReceiptID || answers[0].Name != "Вася" {
			t.Fatalf("order %v: answers = %+v; want one notice when the last guest answered", order, answers)
		}
	}
}

func TestEqualReceiptShowsSharesBeforePublication(t *testing.T) {
	ctx := context.Background()
	setup := func(mode string) (*Service, domain.ReceiptCollaborationView) {
		s := New(memory.New())
		in := itemInput()
		in.Items = append(in.Items, domain.ReceiptItem{ID: "common", Name: "Хлеб", Amount: 101})
		in.Total += 101
		in.NeedsReview = true
		d, err := s.Create(ctx, 1, in)
		if err != nil {
			t.Fatal(err)
		}
		view, err := s.StartCollaboration(ctx, d.ID, 1, d.Revision, mode)
		if err != nil {
			t.Fatal(err)
		}
		if view, err = s.AddCollaborationParticipant(ctx, d.ID, 1, view.Revision, 2, "Вася"); err != nil {
			t.Fatal(err)
		}
		return s, view
	}
	s, view := setup("equal")
	if view.SetupIssue != "" || !view.Input.NeedsReview || view.Total != 3101 || len(view.Participants) != 2 ||
		view.Participants[0].Amount == nil || *view.Participants[0].Amount != 1551 ||
		view.Participants[1].Amount == nil || *view.Participants[1].Amount != 1550 {
		t.Fatalf("draft summary = %+v", view)
	}
	if _, err := s.PublishCollaboration(ctx, view.ReceiptID, 2, view.Revision); err == nil {
		t.Fatal("participant split the payer's receipt")
	}
	if _, err := s.PublishCollaboration(ctx, view.ReceiptID, 1, view.Revision-1); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("stale confirmation accepted: %v", err)
	}
	collecting, err := s.PublishCollaboration(ctx, view.ReceiptID, 1, view.Revision)
	if err != nil || collecting.Input.NeedsReview || collecting.State != domain.ReceiptStateCollecting || collecting.Participants[1].Status != domain.ReceiptParticipantPending {
		t.Fatalf("published = %+v, err = %v", collecting, err)
	}
	participant, err := s.Collaboration(ctx, view.ReceiptID, 2)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := s.RespondEqualCollaboration(ctx, view.ReceiptID, 2, participant.SelfVersion, true)
	if err != nil || accepted.Participants[1].Status != domain.ReceiptParticipantSubmitted {
		t.Fatalf("accepted = %+v, err = %v", accepted, err)
	}
	if _, err := s.RespondEqualCollaboration(ctx, view.ReceiptID, 2, participant.SelfVersion, false); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("participant changed an existing answer: %v", err)
	}
	finished, err := s.FinishCollaboration(ctx, view.ReceiptID, 1, accepted.Revision)
	if err != nil || finished.State != domain.ReceiptStateCommitted {
		t.Fatalf("finish = %+v, err = %v", finished, err)
	}
}

func TestSetupReceiptContactChangesByMode(t *testing.T) {
	for _, mode := range []string{domain.ReceiptModeEqual, domain.ReceiptModeManual, domain.ReceiptModeItems, domain.ReceiptModeAmounts} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			s := New(memory.New())
			draft, err := s.Create(ctx, 1, itemInput())
			if err != nil {
				t.Fatal(err)
			}
			list, err := s.ListCollaborations(ctx, 1)
			if err != nil || len(list) != 1 || list[0].ReceiptID != draft.ID || list[0].Mode != "" {
				t.Fatalf("standalone draft: %+v, %v", list, err)
			}
			list, err = s.ListCollaborations(ctx, 2)
			if err != nil || len(list) != 0 {
				t.Fatalf("another owner's draft: %+v, %v", list, err)
			}
			view, err := s.StartCollaboration(ctx, draft.ID, 1, draft.Revision, mode)
			if err != nil {
				t.Fatal(err)
			}
			contacts := []Contact{{UserID: 2, Name: "Анна"}, {UserID: 3, Name: "Борис"}}
			view, err = s.AddCollaborationContacts(ctx, draft.ID, 1, view.Revision, contacts)
			if err != nil || len(view.Participants) != 3 || view.Participants[2].Name != "Борис" {
				t.Fatalf("people: %+v, %v", view.Participants, err)
			}
			repeated, err := s.AddCollaborationContacts(ctx, draft.ID, 1, view.Revision, contacts)
			if err != nil || repeated.Revision != view.Revision {
				t.Fatalf("duplicate: revision %d, %v", repeated.Revision, err)
			}
			updated, err := s.RemoveCollaborationContact(ctx, draft.ID, 1, repeated.Revision, 1)
			if err != nil || len(updated.Participants) != 2 || updated.Participants[1].Name != "Борис" || len(updated.Input.Participants) != len(repeated.Input.Participants)-1 {
				t.Fatalf("after removal: %+v, %v", updated, err)
			}
			if _, err := s.RemoveCollaborationContact(ctx, draft.ID, 1, view.Revision, 1); !errors.Is(err, domain.ErrReceiptStale) {
				t.Fatalf("stale removal: %v", err)
			}
			if mode == domain.ReceiptModeEqual && (updated.Participants[1].Amount == nil || *updated.Participants[1].Amount != updated.Total/2) {
				t.Fatalf("equal share after removal: %+v", updated.Participants)
			}
		})
	}
}

func TestRemoveManualContactKeepsOtherSharesAndUnlinksName(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New())
	draft, err := s.Create(ctx, 1, itemInput())
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, draft.ID, 1, draft.Revision, domain.ReceiptModeManual)
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.AddCollaborationContacts(ctx, draft.ID, 1, view.Revision, []Contact{{UserID: 2, Name: "Анна"}, {UserID: 3, Name: "Борис"}})
	if err != nil {
		t.Fatal(err)
	}
	in := view.Input
	in.Shares = []domain.Money{500, 500, 1000, 1000}
	in.Service = domain.ReceiptCharge{Amount: 400, Method: domain.ChargeCustom, Custom: []domain.Money{50, 50, 200, 100}}
	in.Allocations["2"] = []int{1, 2, 3}
	draft, err = s.Update(ctx, draft.ID, 1, view.Revision, in)
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.RemoveCollaborationContact(ctx, draft.ID, 1, draft.Revision, 1)
	if err != nil {
		t.Fatal(err)
	}
	in = view.Input
	if !slices.Equal(in.Participants, []string{"Я", "Вася", "Борис"}) || !slices.Equal(in.Shares, []domain.Money{500, 500, 1000}) ||
		!slices.Equal(in.Allocations["2"], []int{1, 2}) || !slices.Equal(in.Service.Custom, []domain.Money{50, 50, 100}) || !in.NeedsReview {
		t.Fatalf("reindexed receipt: %+v", in)
	}
	in.Participants = append(in.Participants, "Анна")
	in.Shares = append(in.Shares, 1000)
	if _, err := s.Update(ctx, draft.ID, 1, view.Revision, in); err != nil {
		t.Fatal(err)
	}
	recipients, err := s.Recipients(ctx, draft.ID, 1)
	if err != nil || len(recipients) != 1 || recipients[0].UserID != 3 {
		t.Fatalf("receipt recipients: %+v, %v", recipients, err)
	}
}

func TestChangeCollaborationModePreservesReceiptAndLinkedContacts(t *testing.T) {
	modes := []string{domain.ReceiptModeManual, domain.ReceiptModeEqual, domain.ReceiptModeItems, domain.ReceiptModeAmounts}
	for _, previous := range modes {
		for _, next := range modes {
			if previous == next {
				continue
			}
			t.Run(previous+"/"+next, func(t *testing.T) {
				ctx := context.Background()
				s := New(memory.New())
				draft, err := s.Create(ctx, 1, itemInput())
				if err != nil {
					t.Fatal(err)
				}
				view, err := s.StartCollaboration(ctx, draft.ID, 1, draft.Revision, previous)
				if err != nil {
					t.Fatal(err)
				}
				view, err = s.AddCollaborationContact(ctx, draft.ID, 1, view.Revision, 2, "Анна", "anna")
				if err != nil {
					t.Fatal(err)
				}
				in := view.Input
				in.Place = "  Кафе у   дома "
				in.Total++
				if previous == domain.ReceiptModeManual {
					in.Participants = append(in.Participants, "Маша")
					in.Shares = []domain.Money{1000, 1000, 1000}
					in.Allocations = map[string][]int{in.Items[0].ID: {2}}
					in.Service = domain.ReceiptCharge{Amount: 50, Method: domain.ChargeCustom, Custom: []domain.Money{0, 20, 30}}
				}
				if _, err := s.ChangeCollaborationMode(ctx, draft.ID, 1, view.Revision-1, next, in); !errors.Is(err, domain.ErrReceiptStale) {
					t.Fatalf("stale mode change: %v", err)
				}
				changed, err := s.ChangeCollaborationMode(ctx, draft.ID, 1, view.Revision, next, in)
				if err != nil {
					t.Fatal(err)
				}
				if changed.Mode != next || changed.State != domain.ReceiptStateSetup || changed.Revision != view.Revision+1 ||
					changed.CallbackVersion == view.CallbackVersion || !changed.Input.NeedsReview || changed.Input.Place != "Кафе у дома" ||
					changed.Input.Total != in.Total || !slices.Equal(changed.Input.Items, in.Items) ||
					!slices.Equal(changed.Input.Participants, []string{"Я", "Анна"}) || len(changed.Input.Allocations) != 0 ||
					len(changed.Input.Shares) != 0 || changed.Input.Service.Amount != in.Service.Amount ||
					changed.Input.Service.Method == domain.ChargeCustom || len(changed.Input.Service.Custom) != 0 {
					t.Fatalf("changed mode: %+v", changed)
				}
				people, err := s.Recipients(ctx, draft.ID, 1)
				if err != nil || len(people) != 1 || people[0].UserID != 2 || people[0].Username != "anna" || people[0].Notified {
					t.Fatalf("linked contacts: %+v, %v", people, err)
				}
			})
		}
	}
}

func TestReceiptPositionMismatchBlocksOnlyItemBasedInvitations(t *testing.T) {
	for _, test := range []struct {
		mode       string
		needsItems bool
	}{{domain.ReceiptModeItems, true}, {domain.ReceiptModeEqual, false}, {domain.ReceiptModeAmounts, false}} {
		t.Run(test.mode, func(t *testing.T) {
			ctx := context.Background()
			s := New(memory.New())
			in := itemInput()
			in.Total += 200
			in.NeedsReview = true
			draft, err := s.Create(ctx, 1, in)
			if err != nil {
				t.Fatal(err)
			}
			view, err := s.StartCollaboration(ctx, draft.ID, 1, draft.Revision, test.mode)
			if err != nil {
				t.Fatal(err)
			}
			view, err = s.AddCollaborationParticipant(ctx, draft.ID, 1, view.Revision, 2, "Анна")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.PublishCollaboration(ctx, draft.ID, 1, view.Revision); !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("published with mismatched items before review: %v", err)
			}
			in = view.Input
			in.NeedsReview = false
			draft, err = s.Update(ctx, draft.ID, 1, view.Revision, in)
			if err != nil {
				t.Fatal(err)
			}
			view, err = s.Collaboration(ctx, draft.ID, 1)
			if err != nil {
				t.Fatal(err)
			}
			if (view.SetupIssue != "") != test.needsItems {
				t.Fatalf("unexpected issue: %q", view.SetupIssue)
			}
			sent, err := s.PublishCollaboration(ctx, draft.ID, 1, view.Revision)
			if test.needsItems {
				if !errors.Is(err, domain.ErrValidation) {
					t.Fatalf("published with inconsistent items: %v", err)
				}
				return
			}
			if err != nil || sent.State != domain.ReceiptStateCollecting {
				t.Fatalf("publish: %+v, %v", sent, err)
			}
			if _, err := s.ChangeCollaborationMode(ctx, draft.ID, 1, sent.Revision, domain.ReceiptModeManual, in); !errors.Is(err, domain.ErrReceiptStale) {
				t.Fatalf("changed published receipt: %v", err)
			}
		})
	}
}

func TestManualContactLinksTypedNameAndSlotsWorkBeforeStart(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New())
	draft, err := s.Create(ctx, 1, itemInput())
	if err != nil {
		t.Fatal(err)
	}
	if slots, err := s.ContactSlots(ctx, draft.ID, 1); err != nil || len(slots) != 0 {
		t.Fatalf("slots before collaboration: %+v, %v", slots, err)
	}
	if _, err := s.ContactSlots(ctx, draft.ID, 2); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("another user's receipt: %v", err)
	}
	view, err := s.StartCollaboration(ctx, draft.ID, 1, draft.Revision, domain.ReceiptModeManual)
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.AddCollaborationContacts(ctx, draft.ID, 1, view.Revision, []Contact{{UserID: 2, Name: "вася"}})
	if err != nil || !slices.Equal(view.Input.Participants, []string{"Я", "Вася"}) {
		t.Fatalf("typed name not linked: %+v, %v", view.Input.Participants, err)
	}
	if slots, err := s.ContactSlots(ctx, draft.ID, 1); err != nil || slots[2] != 1 {
		t.Fatalf("linked slot: %+v, %v", slots, err)
	}
	view, err = s.AddCollaborationContacts(ctx, draft.ID, 1, view.Revision, []Contact{{UserID: 3, Name: "Вася"}})
	if err != nil || !slices.Equal(view.Input.Participants, []string{"Я", "Вася", "Вася (2)"}) {
		t.Fatalf("second namesake: %+v, %v", view.Input.Participants, err)
	}
}
