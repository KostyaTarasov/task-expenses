package domain

import "testing"

func TestSplitShares(t *testing.T) {
	for _, c := range []struct {
		total      Money
		people     int
		share, own Money
	}{
		{2810, 3, 937, 936},
		{1000, 3, 333, 334},
		{1405, 2, 703, 702},
		{100, 4, 25, 25},
	} {
		share, own, err := SplitShares(c.total, c.people)
		if err != nil || share != c.share || own != c.own || share*Money(c.people-1)+own != c.total {
			t.Fatalf("SplitShares(%d, %d) = %d, %d, %v; want %d, %d", c.total, c.people, share, own, err, c.share, c.own)
		}
	}
	for _, c := range []struct {
		total  Money
		people int
	}{{1000, 1}, {1000, MaxSplitPeople + 1}, {2, 3}, {0, 2}} {
		if _, _, err := SplitShares(c.total, c.people); err == nil {
			t.Fatalf("SplitShares(%d, %d) must fail", c.total, c.people)
		}
	}
}

func TestSplitPlaceholder(t *testing.T) {
	if !IsSplitPlaceholder(SplitPlaceholder(2)) || IsSplitPlaceholder("Участник") || IsSplitPlaceholder("Участник 0") || IsSplitPlaceholder("Вася") || IsSplitPlaceholder("Участник 1а") {
		t.Fatal("placeholder detection is wrong")
	}
}
