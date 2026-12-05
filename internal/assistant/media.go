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

var (
	readPhotoPrompt         = newPrompt("read_photo.tmpl")
	readBankStatementPrompt = newPrompt("read_bank_statement.tmpl")
	speechPrompt            = newPrompt("speech.tmpl")
)

type Transcriber interface {
	Transcribe(context.Context, llm.Audio) (string, error)
}

type Media struct {
	speech      Transcriber
	vision      llm.Client
	visionRetry llm.Client
}

func NewMedia(speech Transcriber, vision llm.Client) *Media {
	return &Media{speech: speech, vision: vision}
}

func (m *Media) WithVisionRetry(vision llm.Client) *Media {
	m.visionRetry = vision
	return m
}

func (m *Media) Hears() bool { return m != nil && m.speech != nil }

func (m *Media) Sees() bool { return m != nil && m.vision != nil }

func (m *Media) Voice(ctx context.Context, audio []byte, name string) (string, error) {
	lang := promptLanguage(ctx)
	text, err := m.speech.Transcribe(ctx, llm.Audio{Data: audio, Name: name, Language: lang, Prompt: speechPrompt.For(lang)})
	if err != nil {
		return "", err
	}
	return withoutSilence(text), nil
}

func (m *Media) Photo(ctx context.Context, image []byte, mime, caption string) (string, bool, error) {
	lang := promptLanguage(ctx)
	prompt := readPhotoPrompt.For(lang)
	if statementMode(ctx) {
		prompt = readBankStatementPrompt.For(lang)
	}
	answer, err := m.readImage(ctx, m.vision, image, mime, prompt)
	if err != nil {
		return "", false, err
	}
	text := strings.TrimSpace(thinking.ReplaceAllString(answer.Content, ""))
	if text == "" {
		return "", false, nil
	}
	truncated := false
	if runes := []rune(text); len(runes) > maxPhotoText {
		text = string(runes[:maxPhotoText]) + "…"
		truncated = true
	}
	return strings.TrimSpace(caption) + photoMarker + text, truncated, nil
}

func (m *Media) readImage(ctx context.Context, client llm.Client, image []byte, mime, prompt string) (llm.Message, error) {
	url := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(image)
	answer, err := client.Chat(ctx, []llm.Message{{Role: "user", Content: prompt, Images: []string{url}}}, nil)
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
