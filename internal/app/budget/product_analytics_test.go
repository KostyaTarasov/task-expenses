package budget

import (
	"context"
	"testing"
)

type productStartRepo struct {
	fakeRepo
	name string
	tag  string
}

func (r *productStartRepo) RecordProductStart(_ context.Context, _ int64, name, tag string) error {
	r.name, r.tag = name, tag
	return nil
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
			if err := s.RecordProductStart(context.Background(), 42, " Имя ", test.payload); err != nil {
				t.Fatal(err)
			}
			if r.tag != test.want || r.name != "Имя" {
				t.Fatalf("имя=%q метка=%q, нужна метка %q", r.name, r.tag, test.want)
			}
		})
	}
}
