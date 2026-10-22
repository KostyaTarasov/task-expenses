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

func TestValidTelegramBotUsername(t *testing.T) {
	for _, username := range []string{"family_expense_diary_bot", "Abc12"} {
		if !validTelegramBotUsername(username) {
			t.Errorf("validTelegramBotUsername(%q) = false", username)
		}
	}
	for _, username := range []string{"", "four", "has space", "name/path", "name?start=other", "too_long_username_that_is_not_valid"} {
		if validTelegramBotUsername(username) {
			t.Errorf("validTelegramBotUsername(%q) = true", username)
		}
	}
}
