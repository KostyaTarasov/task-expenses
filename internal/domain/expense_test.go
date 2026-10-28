package domain

import (
	"encoding/json"
	"testing"
	"time"
)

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

func TestMoneySourceAndTransferJSONRoundTrip(t *testing.T) {
	source := &OperationSource{Amount: 12345, Currency: "GEL", Rate: 3000000000, Date: Date{Time: time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)}}
	raw, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	var got OperationSource
	if err = json.Unmarshal(raw, &got); err != nil || got.Amount != source.Amount || got.Rate != source.Rate || got.Currency != source.Currency {
		t.Fatalf("source=%+v %v", got, err)
	}
	for _, value := range []Money{0, 1, -1, 12345, -12345} {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var got Money
		if err = json.Unmarshal(raw, &got); err != nil || got != value {
			t.Fatalf("money=%d want=%d %v", got, value, err)
		}
	}
}
