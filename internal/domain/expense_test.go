package domain

import "testing"

func TestParseMoney(t *testing.T) {
	for input, want := range map[string]Money{"350": 35000, "2 340,50": 234050, "1.5к": 150000} {
		got, err := ParseMoney(input)
		if err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %v, %v; want %v", input, got, err, want)
		}
	}
}

func TestCategory(t *testing.T) {
	if !Food.Valid() || Category("unknown").Valid() {
		t.Fatal("category validation is wrong")
	}
}
