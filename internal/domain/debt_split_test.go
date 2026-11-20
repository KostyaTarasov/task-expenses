package domain

import (
	"strings"
	"testing"
)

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

func TestSettlementCommentListsParts(t *testing.T) {
	got := SettlementComment([]SettlementPart{
		{Amount: 533, Currency: "GEL", Comment: "за такси до квиза"},
		{Amount: 2231, Currency: "GEL", Plus: true},
		{Amount: 1625, Currency: "GEL", Comment: "за чизкейк", Plus: true},
	})
	if want := "🧮 объединено: 22,31 ₾ + 16,25 ₾ за чизкейк − 5,33 ₾ за такси до квиза"; got != want {
		t.Fatalf("got %q; want %q", got, want)
	}
	if got := MoneyText(150000, "RUB"); got != "1 500 ₽" {
		t.Fatalf("MoneyText = %q", got)
	}
	if got := IncreaseNote(900, "GEL", "долг за ресторан"); got != "+ 9 ₾ долг за ресторан" {
		t.Fatalf("IncreaseNote = %q", got)
	}
	many := make([]SettlementPart, 80)
	for i := range many {
		many[i] = SettlementPart{Amount: 100, Currency: "GEL", Comment: "очень длинный комментарий к долгу", Plus: true}
	}
	if got := SettlementComment(many); len([]rune(got)) > MaxDebtComment || !strings.Contains(got, "… и ещё") {
		t.Fatalf("long comment = %d runes: %q", len([]rune(got)), got)
	}
}

func TestSettlementCommentKeepsCompositionOfMergedDebt(t *testing.T) {
	first := "🧮 объединено: 22,31 ₾ + 16,25 ₾ за чизкейк − 5,33 ₾ за такси до квиза; + 9 ₾ долг за ресторан; + 19,33 ₾ за хинкали; + 5 ₾"
	second := SettlementComment([]SettlementPart{
		{Amount: 6656, Currency: "GEL", Comment: first, Plus: true},
		{Amount: 937, Currency: "GEL", Comment: "такси", Plus: true},
		{Amount: 1600, Currency: "GEL", Comment: "завтрак"},
	})
	want := "🧮 объединено: 22,31 ₾ + 16,25 ₾ за чизкейк − 5,33 ₾ за такси до квиза; + 9 ₾ долг за ресторан; + 19,33 ₾ за хинкали; + 5 ₾ + 9,37 ₾ такси − 16 ₾ завтрак"
	if second != want {
		t.Fatalf("got %q; want %q", second, want)
	}
	third := SettlementComment([]SettlementPart{{Amount: 7082, Currency: "GEL", Comment: second, Plus: true}, {Amount: 400, Currency: "GEL", Comment: "по 4 лари"}})
	if !strings.Contains(third, "за хинкали") || !strings.Contains(third, "такси − 16 ₾ завтрак − 4 ₾ по 4 лари") {
		t.Fatalf("third merge lost composition: %q", third)
	}
	long := SettlementComment([]SettlementPart{{Amount: 100, Currency: "GEL", Comment: "🧮 объединено: " + strings.Repeat("x", MaxDebtComment), Plus: true}, {Amount: 50, Currency: "GEL", Comment: "чай"}})
	if long != "🧮 объединено: 1 ₾ (объединённый) − 0,50 ₾ чай" {
		t.Fatalf("too long composition = %q", long)
	}
	if got := SettlementComment([]SettlementPart{{Amount: 100, Currency: "GEL", Comment: SettlementResidualComment, Plus: true}}); got != "🧮 объединено: 1 ₾ (объединённый)" {
		t.Fatalf("residual without composition = %q", got)
	}
	negative := SettlementComment([]SettlementPart{
		{Amount: 2231, Currency: "GEL", Plus: true},
		{Amount: 533, Currency: "GEL", Comment: "🧮 объединено: 4 ₾ такси + 1,33 ₾ чай"},
	})
	if want := "🧮 объединено: 22,31 ₾ − 4 ₾ такси − 1,33 ₾ чай"; negative != want {
		t.Fatalf("negative composition = %q; want %q", negative, want)
	}
	truncated := make([]SettlementPart, 80)
	truncated[0] = SettlementPart{Amount: 6948, Currency: "GEL", Comment: "🧮 объединено: 66 ₾ + 6 ₾ − 2,52 ₾", Plus: true}
	for i := 1; i < len(truncated); i++ {
		truncated[i] = SettlementPart{Amount: 100, Currency: "GEL", Comment: "очень длинный комментарий к долгу", Plus: true}
	}
	cut := SettlementComment(truncated)
	if !strings.Contains(cut, "… и ещё") || strings.Contains(cut, "(") {
		t.Fatalf("truncated composition = %q", cut)
	}
}

func TestSettlementCommentLines(t *testing.T) {
	for _, c := range []struct {
		name, comment, want string
	}{
		{
			"вложенные суммы разворачиваются",
			"🧮 объединено: 15,08 ₾ (37,91 ₾ (66 ₾ + 6 ₾ − 2,52 ₾ такси) + 9,17 ₾ такси − 32 ₾ 🧾 Чек) + 7,73 ₾ такси − 7,40 ₾ пицца",
			"+ 66 ₾\n+ 6 ₾\n− 2,52 ₾ такси\n+ 9,17 ₾ такси\n− 32 ₾ 🧾 Чек\n+ 7,73 ₾ такси\n− 7,40 ₾ пицца",
		},
		{
			"знак отрицательной вложенной суммы переворачивается",
			"🧮 объединено: 22,31 ₾ + 16,25 ₾ за чизкейк − 5,33 ₾ (4 ₾ такси + 1,33 ₾ чай)",
			"+ 22,31 ₾\n+ 16,25 ₾ за чизкейк\n− 4 ₾ такси\n− 1,33 ₾ чай",
		},
		{
			"скобки в тексте чека не считаются вложенностью",
			"🧮 объединено: − 21 ₾ 🧾 Чек: Хинкали с сыром (5 шт.) и соусом 14 ₾ + 7 ₾",
			"− 21 ₾ 🧾 Чек: Хинкали с сыром (5 шт.) и соусом 14 ₾\n+ 7 ₾",
		},
		{
			"одно значение без состава",
			"🧮 объединено: 1 ₾ (объединённый)",
			"+ 1 ₾ (объединённый)",
		},
		{
			"обычный комментарий",
			"за такси + за кофе",
			"за такси + за кофе",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SettlementCommentLines(c.comment); got != c.want {
				t.Fatalf("got %q; want %q", got, c.want)
			}
		})
	}
}
