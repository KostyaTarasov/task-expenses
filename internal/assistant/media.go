package assistant

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
)

const photoMarker = "\n\n📷 С фото переписано:\n"

const maxPhotoText = 2000

type Transcriber interface {
	Transcribe(context.Context, llm.Audio) (string, error)
}

type Media struct {
	speech Transcriber
	vision llm.Client
}

func NewMedia(speech Transcriber, vision llm.Client) *Media {
	return &Media{speech: speech, vision: vision}
}

func (m *Media) Hears() bool { return m != nil && m.speech != nil }

func (m *Media) Sees() bool { return m != nil && m.vision != nil }

func (m *Media) Voice(ctx context.Context, audio []byte, name string) (string, error) {
	text, err := m.speech.Transcribe(ctx, llm.Audio{Data: audio, Name: name, Language: "ru", Prompt: speechPrompt})
	if err != nil {
		return "", err
	}
	return withoutSilence(text), nil
}

func (m *Media) Photo(ctx context.Context, image []byte, mime, caption string) (string, error) {
	answer, err := m.readImage(ctx, image, mime, readPhotoPrompt)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(thinking.ReplaceAllString(answer.Content, ""))
	if text == "" {
		return "", nil
	}
	if runes := []rune(text); len(runes) > maxPhotoText {
		text = string(runes[:maxPhotoText]) + "…"
	}
	return strings.TrimSpace(caption) + photoMarker + text, nil
}

func (m *Media) BankStatement(ctx context.Context, image []byte, mime string) (string, error) {
	answer, err := m.readImage(ctx, image, mime, readBankStatementPrompt)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(thinking.ReplaceAllString(answer.Content, ""))
	if text == "" {
		return "", nil
	}
	if runes := []rune(text); len(runes) > maxPhotoText {
		text = string(runes[:maxPhotoText]) + "…"
	}
	return photoMarker + text, nil
}

func (m *Media) readImage(ctx context.Context, image []byte, mime, prompt string) (llm.Message, error) {
	url := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(image)
	answer, err := m.vision.Chat(ctx, []llm.Message{{Role: "user", Content: prompt, Images: []string{url}}}, nil)
	if err != nil {
		return llm.Message{}, fmt.Errorf("read image: %w", err)
	}
	return answer, nil
}

func ownWords(content string) string {
	words, _, _ := strings.Cut(content, photoMarker)
	return words
}

var thinking = regexp.MustCompile(`(?s)<think>.*?(?:</think>|$)`)

var sentence = regexp.MustCompile(`(?s)\S.*?(?:[.!?…]\s|$)`)

var silenceStems = []string{"субтитр", "продолжение следует", "dimatorzok", "спасибо за просмотр", "подписывайтесь", "подпишись"}

func withoutSilence(text string) string {
	var kept []string
	for _, part := range sentence.FindAllString(text, -1) {
		part = strings.TrimSpace(part)
		lower := strings.ToLower(part)
		heard := strings.ContainsFunc(lower, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
		for _, stem := range silenceStems {
			heard = heard && !strings.Contains(lower, stem)
		}
		if heard {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " ")
}
