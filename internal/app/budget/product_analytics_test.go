package budget

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type productStartRepo struct {
	fakeRepo
	name string
	tag  string
}

func (r *productStartRepo) RecordProductStart(_ context.Context, _ int64, name, tag string) (bool, error) {
	r.name, r.tag = name, tag
	return false, nil
}

type photoIntentRepo struct {
	fakeRepo
	key    string
	choice string
}

func (r *photoIntentRepo) RecordPhotoIntent(_ context.Context, key, choice string, _ domain.Date) error {
	r.key, r.choice = key, choice
	return nil
}

func TestRecordPhotoIntent(t *testing.T) {
	for _, intent := range []string{"expense", "income", "debt", "split", "statement", "investments", "inspect"} {
		r := &photoIntentRepo{}
		if err := (&Service{repo: r, now: time.Now}).RecordPhotoIntent(context.Background(), "token", intent); err != nil || r.choice != intent || r.key != "token" {
			t.Fatalf("%s: err=%v, key=%q, choice=%q", intent, err, r.key, r.choice)
		}
	}
	if err := (&Service{repo: &photoIntentRepo{}, now: time.Now}).RecordPhotoIntent(context.Background(), "token", "unknown"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown intent: %v", err)
	}
}

func TestRecordProductStartTag(t *testing.T) {
	for _, test := range []struct{ payload, want string }{
		{"src_Pilot-2026", "pilot-2026"},
		{"src__hidden", ""},
		{"src_bad.tag", ""},
		{"receipt_42", ""},
		{"", ""},
	} {
		t.Run(test.payload, func(t *testing.T) {
			r := &productStartRepo{}
			s := &Service{repo: r}
			if _, err := s.RecordProductStart(context.Background(), 42, " Имя ", test.payload); err != nil {
				t.Fatal(err)
			}
			if r.tag != test.want || r.name != "Имя" {
				t.Fatalf("имя=%q метка=%q, нужна метка %q", r.name, r.tag, test.want)
			}
		})
	}
}
