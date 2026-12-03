package budget

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type languageStore struct {
	lang string
	err  error
}

func (f *languageStore) Language(_ context.Context, _ int64) (string, error) { return f.lang, f.err }
func (f *languageStore) SetLanguage(_ context.Context, _ int64, lang string) error {
	f.lang = lang
	return f.err
}

func TestLanguageDefaultWhenStoreMissing(t *testing.T) {
	s := New(nil, time.UTC)
	lang, err := s.Language(context.Background(), 7)
	if err != nil || lang != domain.LanguageRussian {
		t.Fatalf("lang=%q err=%v; want %q nil", lang, err, domain.LanguageRussian)
	}
}

func TestLanguageReadAndSet(t *testing.T) {
	store := &languageStore{lang: "en"}
	s := New(nil, time.UTC).WithLanguage(store)
	lang, err := s.Language(context.Background(), 7)
	if err != nil || lang != "en" {
		t.Fatalf("lang=%q err=%v; want en nil", lang, err)
	}
	got, err := s.SetLanguage(context.Background(), 7, "ru")
	if err != nil || got != "ru" {
		t.Fatalf("got=%q err=%v; want ru nil", got, err)
	}
	back, err := s.Language(context.Background(), 7)
	if err != nil || back != "ru" {
		t.Fatalf("after set lang=%q err=%v; want ru nil", back, err)
	}
}

func TestLanguageRejectsUnknown(t *testing.T) {
	s := New(nil, time.UTC).WithLanguage(&languageStore{})
	_, err := s.SetLanguage(context.Background(), 7, "de")
	if err == nil || !strings.Contains(err.Error(), "ru и en") {
		t.Fatalf("expected validation error, got %v", err)
	}
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
}
