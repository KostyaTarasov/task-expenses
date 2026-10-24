package domain

import "testing"

func TestParseMoney(t *testing.T) {
	for input, want := range map[string]Money{"350": 35000, "2 340,50": 234050, "1.5к": 150000} {
		got, err := ParseMoney(input)
		if err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %v, %v; want %v", input, got, err, want)
		}
	}
	for _, input := range []string{"-0,50", "-5", "+5", "1.+5", "5-", "1e3"} {
		if got, err := ParseMoney(input); err == nil {
			t.Errorf("ParseMoney(%q) = %v; want error", input, got)
		}
	}
}

func TestCategory(t *testing.T) {
	if !Food.Valid() || Category("unknown").Valid() {
		t.Fatal("category validation is wrong")
	}
}

func TestIncomeCategories(t *testing.T) {
	for _, category := range []IncomeCategory{Investment, Deposits, IncomeCorrection} {
		if !category.Valid() {
			t.Errorf("income category %q should be valid", category)
		}
	}
	if len(IncomeCategories) != 10 {
		t.Fatalf("income category count = %d, want 10", len(IncomeCategories))
	}
}
