package config

import "testing"

func TestParseIDs(t *testing.T) {
	ids, err := parseIDs("12, 34")
	if err != nil || len(ids) != 2 {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	if _, err := parseIDs("0"); err == nil {
		t.Fatal("expected error")
	}
}
