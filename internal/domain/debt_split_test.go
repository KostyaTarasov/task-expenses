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

func TestSplitBillWithPersonalAmounts(t *testing.T) {
	// «Оплатил 52 лари, из них Володя и Самвел должны по 9, а ещё 8 делим на троих».
	others, own, err := SplitBill(5200, 800, 3, []Money{900, 900})
	if err != nil || len(others) != 2 || others[0] != 1167 || others[1] != 1167 || own != 2866 {
		t.Fatalf("others = %v, own = %d, err = %v", others, own, err)
	}
	// Без shared поровну делится всё, кроме личных сумм.
	if others, own, err := SplitBill(3000, 0, 3, []Money{300, 0}); err != nil || others[0] != 1200 || others[1] != 900 || own != 900 {
		t.Fatalf("others = %v, own = %d, err = %v", others, own, err)
	}
	if others, own, err := SplitBill(2810, 0, 3, nil); err != nil || others[0] != 937 || own != 936 {
		t.Fatalf("plain split = %v, %d, %v", others, own, err)
	}
	for _, c := range []struct {
		total, shared Money
		extra         []Money
	}{
		{5200, 800, []Money{900}},
		{5200, 800, []Money{900, -1}},
		{1000, 800, []Money{900, 900}},
		{1800, 0, []Money{900, 900}},
	} {
		if _, _, err := SplitBill(c.total, c.shared, 3, c.extra); err == nil {
			t.Fatalf("SplitBill(%d, %d, %v) must fail", c.total, c.shared, c.extra)
		}
	}
}
