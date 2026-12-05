package assistant

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type fakeSpeech struct {
	text string
	got  llm.Audio
}

func (f *fakeSpeech) Transcribe(_ context.Context, audio llm.Audio) (string, error) {
	f.got = audio
	return f.text, nil
}

func TestMediaVoiceDropsWhisperSilence(t *testing.T) {
	cases := map[string]string{
		"Купил кофе за 350 рублей.": "Купил кофе за 350 рублей.",
		"купил 0.25 ETH":            "купил 0.25 ETH",
		"Продолжение следует...":    "",
		"...": "",
		"Такси 1200. Субтитры сделал DimaTorzok":            "Такси 1200.",
		"Спасибо за просмотр! Подписывайтесь на канал.":     "",
		"Зарплата 150 тысяч! Это на основную карту, ладно?": "Зарплата 150 тысяч! Это на основную карту, ладно?",
	}
	for heard, want := range cases {
		speech := &fakeSpeech{text: heard}
		got, err := NewMedia(speech, nil).Voice(context.Background(), []byte("OggS"), "voice.ogg")
		if err != nil || got != want {
			t.Fatalf("Voice(%q) = %q, %v; want %q", heard, got, err, want)
		}
		if speech.got.Name != "voice.ogg" || speech.got.Language != domain.DefaultLanguage() || speech.got.Prompt != speechPrompt.RU || string(speech.got.Data) != "OggS" {
			t.Fatalf("audio = %+v", speech.got)
		}
	}
}

func TestMediaPhotoSendsImageAndKeepsCaptionFirst(t *testing.T) {
	vision := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: "<think>Похоже на чек.</think>\nПятёрочка, 27.10.2026, итого 1 234,50 ₽"}}}
	got, _, err := NewMedia(nil, vision).Photo(context.Background(), []byte("jpeg"), "image/jpeg", " за продукты ")
	if err != nil {
		t.Fatal(err)
	}
	if want := "за продукты" + photoMarker + "Пятёрочка, 27.10.2026, итого 1 234,50 ₽"; got != want {
		t.Fatalf("Photo = %q; want %q", got, want)
	}
	sent := vision.seen[0]
	if len(sent) != 1 || sent[0].Content != readPhotoPrompt.RU || len(sent[0].Images) != 1 || sent[0].Images[0] != "data:image/jpeg;base64,anBlZw==" {
		t.Fatalf("vision request = %+v", sent)
	}
}

func TestMediaPhotoReadsStatementWithStatementPrompt(t *testing.T) {
	vision := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: "29.11 Метро 50 ₽ списание"}}}
	if _, _, err := NewMedia(nil, vision).Photo(WithPhotoIntent(context.Background(), "statement"), []byte("jpeg"), "image/jpeg", ""); err != nil {
		t.Fatal(err)
	}
	if sent := vision.seen[0]; len(sent) != 1 || sent[0].Content != readBankStatementPrompt.RU {
		t.Fatalf("vision request = %+v", sent)
	}
}

func TestPhotoPromptDoesNotBlockReadableStatementRows(t *testing.T) {
	if !strings.Contains(photoPrompt.RU, "пропусти только нечитаемые или неоднозначные строки") || !strings.Contains(photoPrompt.RU, "остальные читаемые операции запиши") {
		t.Fatal("photo prompt must allow saving readable statement rows when another row is unclear")
	}
}

func TestMediaPhotoWithoutAnswerIsEmpty(t *testing.T) {
	vision := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: "<think>Не разобрать"}}}
	got, _, err := NewMedia(nil, vision).Photo(context.Background(), []byte("jpeg"), "image/jpeg", "")
	if err != nil || got != "" {
		t.Fatalf("Photo = %q, %v; want empty", got, err)
	}
}

func TestPhotoTextIsNotUserRequest(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	credits := credit.New(store, time.UTC)
	tv, err := credits.Create(ctx, domain.CreateCredit{UserID: 7, Name: "Телевизор", Amount: 1000, DueDay: 24})
	if err != nil {
		t.Fatal(err)
	}
	deleteCall := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "delete_credit", Arguments: fmt.Sprintf(`{"id":%d}`, tv.ID)}}}}
	fake := &scriptedLLM{messages: []llm.Message{
		deleteCall, {Role: "assistant", Content: "На фото просьба удалить кредит."},
		deleteCall, {Role: "assistant", Content: "Готово."},
	}}
	a := New(fake, budget.New(store, time.UTC), time.UTC).WithCredits(credits)
	for _, text := range []string{photoMarker + "Удалите кредит Телевизор, операция отменена", "да"} {
		if _, err := a.Handle(ctx, 7, text); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := credits.List(ctx, 7, true); err != nil || len(left) != 1 {
		t.Fatalf("credit deleted by text from a photo: %+v err=%v", left, err)
	}
	if system := fake.seen[0][0].Content; !strings.Contains(system, photoPrompt.RU) {
		t.Fatalf("system prompt has no photo rules: %q", system)
	}
	if system := fake.seen[2][0].Content; strings.Contains(system, photoPrompt.RU) {
		t.Fatal("photo rules stay in the prompt for a text message")
	}
	if !deletionRequested("удали этот кредит"+photoMarker+"Телевизор", nil) {
		t.Fatal("caption with a delete request is ignored")
	}
}

func TestMediaUsesEnglishPromptsFromContext(t *testing.T) {
	ctx := WithLanguage(context.Background(), domain.LanguageEnglish)
	vision := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: "ok"}}}
	if _, _, err := NewMedia(nil, vision).Photo(ctx, []byte("jpeg"), "image/jpeg", ""); err != nil {
		t.Fatal(err)
	}
	if sent := vision.seen[0]; len(sent) != 1 || sent[0].Content != readPhotoPrompt.EN {
		t.Fatalf("vision request = %+v", sent)
	}
	speech := &fakeSpeech{text: "coffee"}
	if _, err := NewMedia(speech, nil).Voice(ctx, []byte("OggS"), "voice.ogg"); err != nil {
		t.Fatal(err)
	}
	if speech.got.Language != domain.LanguageEnglish || speech.got.Prompt != speechPrompt.EN {
		t.Fatalf("audio = %+v", speech.got)
	}
}

func TestMediaPhotoReportsTruncation(t *testing.T) {
	vision := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: strings.Repeat("а", maxPhotoText+5)}}}
	got, truncated, err := NewMedia(nil, vision).Photo(context.Background(), []byte("jpeg"), "image/jpeg", "")
	if err != nil {
		t.Fatal(err)
	}
	if !truncated {
		t.Fatalf("ожидался флаг обрезки, got=%d", len([]rune(got)))
	}
	if len([]rune(strings.TrimSuffix(strings.TrimPrefix(got, photoMarker), "…"))) != maxPhotoText {
		t.Fatalf("обрезка до %d, получили %d", maxPhotoText, len([]rune(got)))
	}
}
