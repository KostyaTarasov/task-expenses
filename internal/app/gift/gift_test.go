package gift

import (
	"context"
	"errors"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type createRepo struct {
	Repository
	created domain.GiftCollection
}

func (r *createRepo) CreateGift(_ context.Context, _ int64, _ int, gift domain.GiftCollection) error {
	r.created = gift
	return nil
}

func TestGiftCreateAndValidate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		title    string
		currency string
		want     string
	}{
		{"valid", "  Подарок  коллеге ", "GEL", "GEL"},
		{"default currency", "Подарок", "", "RUB"},
		{"empty title", " ", "RUB", ""},
		{"invalid currency", "Подарок", "руб", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &createRepo{}
			view, err := New(repo).Create(t.Context(), 1, 1, tc.title, tc.currency)
			if tc.want == "" {
				if !errors.Is(err, domain.ErrValidation) || repo.created.Token != "" {
					t.Fatalf("invalid input saved: err=%v repo=%+v", err, repo.created)
				}
				return
			}
			if err != nil || view.Currency != tc.want || !ValidToken(view.Token) || view != repo.created {
				t.Fatalf("create = %+v, err=%v", view, err)
			}
			if tc.name == "valid" && view.Title != "Подарок коллеге" {
				t.Fatalf("title = %q", view.Title)
			}
		})
	}
}

func TestGiftAmountAcceptsOptionalDecimals(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  domain.Money
	}{
		{"1 000", 1000_00},
		{"500,50", 500_50},
		{"0,01", 1},
		{"1000000000", 1000000000_00},
		{"0", 0},
		{"-10", 0},
		{"500 руб", 0},
		{"1,000.25", 0},
		{"1,005", 0},
		{"1000000000,01", 0},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := ParseAmount(tc.input)
			if got != tc.want || (tc.want == 0) != errors.Is(err, domain.ErrValidation) {
				t.Fatalf("parse = %v, err=%v, want %v", got, err, tc.want)
			}
		})
	}
}
