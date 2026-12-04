package telegram

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

func TestLanguagePickerKeyboard(t *testing.T) {
	kb := languagePickerKeyboard()
	if len(kb.InlineKeyboard) != 1 || len(kb.InlineKeyboard[0]) != 2 {
		t.Fatalf("нужен один ряд из двух кнопок: %+v", kb.InlineKeyboard)
	}
	ru, en := kb.InlineKeyboard[0][0], kb.InlineKeyboard[0][1]
	if ru.Text != "Русский" || ru.CallbackData != "lang:"+domain.LanguageRussian {
		t.Fatalf("слева должна быть «Русский»: %+v", ru)
	}
	if en.Text != "English" || en.CallbackData != "lang:"+domain.LanguageEnglish {
		t.Fatalf("справа должна быть «English»: %+v", en)
	}
}

func TestHandleLanguageCallbackIgnoresOther(t *testing.T) {
	h := New(nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if h.handleLanguageCallback(context.Background(), nil, &models.CallbackQuery{Data: "cur:x"}) {
		t.Fatal("чужой callback не должен обрабатываться")
	}
}
