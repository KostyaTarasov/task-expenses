package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	maxRecording      = 2 * time.Minute
	maxRecordingBytes = 10 << 20
)

const (
	maxPhotoSide  = 1600
	maxPhotoBytes = 2 << 20
)

type attachment struct {
	fileID, name, mime string
	voice              bool
	duration           time.Duration
	text               string
}

func (h *Handler) WithMedia(media *assistant.Media) *Handler {
	h.media = media
	return h
}

func (h *Handler) attachmentOf(m *models.Message) (attachment, bool) {
	switch {
	case m.Voice != nil && h.media.Hears():
		return attachment{fileID: m.Voice.FileID, name: "voice.ogg", voice: true, duration: time.Duration(m.Voice.Duration) * time.Second}, true
	case m.VideoNote != nil && h.media.Hears():
		return attachment{fileID: m.VideoNote.FileID, name: "note.mp4", voice: true, duration: time.Duration(m.VideoNote.Duration) * time.Second}, true
	case len(m.Photo) > 0 && h.media.Sees():
		return attachment{fileID: photoSize(m.Photo).FileID, mime: "image/jpeg"}, true
	}
	return attachment{}, false
}

func photoSize(sizes []models.PhotoSize) models.PhotoSize {
	best, smallest := -1, 0
	for i, size := range sizes {
		area := size.Width * size.Height
		if area < sizes[smallest].Width*sizes[smallest].Height {
			smallest = i
		}
		fits := max(size.Width, size.Height) <= maxPhotoSide && size.FileSize <= maxPhotoBytes
		if fits && (best < 0 || area > sizes[best].Width*sizes[best].Height) {
			best = i
		}
	}
	if best < 0 {
		return sizes[smallest]
	}
	return sizes[best]
}

func (h *Handler) unsupportedText(m *models.Message) string {
	hears, sees := h.media.Hears(), h.media.Sees()
	switch {
	case sees && m.Document != nil && strings.HasPrefix(m.Document.MimeType, "image/"):
		return textPhotoAsFile
	case hears && sees:
		return textTextVoiceAndPhoto
	case hears:
		return textTextAndVoice
	case sees:
		return textTextAndPhoto
	}
	return textOnlyText
}

func (h *Handler) read(ctx context.Context, b *bot.Bot, m *models.Message, file attachment) (text, quote string, err error) {
	if file.text != "" {
		return file.text, "", nil
	}
	limit := int64(maxPhotoBytes)
	if file.voice {
		limit = maxRecordingBytes
	}
	data, err := download(ctx, b, file.fileID, limit)
	if err != nil {
		return "", "", err
	}
	if !file.voice {
		text, _, err = h.media.Photo(ctx, data, file.mime, m.Caption)
		return text, "", err
	}
	text, err = h.media.Voice(ctx, data, file.name)
	if err != nil || text == "" {
		return "", "", err
	}
	return text, "🎙 «" + text + "»\n\n", nil
}

func download(ctx context.Context, b *bot.Bot, fileID string, limit int64) ([]byte, error) {
	file, err := b.GetFile(ctx, &bot.GetFileParams{FileID: fileID})
	if err != nil {
		return nil, fmt.Errorf("не удалось получить файл из Telegram: %w", withoutURL(err))
	}
	if file.FileSize > limit {
		return nil, fmt.Errorf("файл из Telegram больше %d байт", limit)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.FileDownloadLink(file), nil)
	if err != nil {
		return nil, fmt.Errorf("не удалось скачать файл из Telegram: %w", withoutURL(err))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("не удалось скачать файл из Telegram: %w", withoutURL(err))
	}
	defer closeTelegramResponse(ctx, res.Body, "download")
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("не удалось скачать файл из Telegram: HTTP-статус %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("не удалось скачать файл из Telegram: %w", withoutURL(err))
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("файл из Telegram больше %d байт", limit)
	}
	return data, nil
}

func closeTelegramResponse(ctx context.Context, body io.Closer, method string) {
	if err := body.Close(); err != nil {
		slog.WarnContext(ctx, "could not close Telegram response", "method", method)
	}
}

func withoutURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

func (h *Handler) greetingText(lang string) string {
	hint := ""
	switch hears, sees := h.media.Hears(), h.media.Sees(); {
	case hears && sees:
		hint = langText(textGreetingVoicePhoto, textGreetingVoicePhotoEN, lang)
	case hears:
		hint = langText(textGreetingVoice, textGreetingVoiceEN, lang)
	case sees:
		hint = langText(textGreetingPhoto, textGreetingPhotoEN, lang)
	default:
		return langText(greeting, BotDescriptionEN, lang)
	}
	base := langText(greeting, BotDescriptionEN, lang)
	return strings.Replace(base, "\n\n<b>С чего начать</b>", "\n"+hint+"\n\n<b>С чего начать</b>", 1)
}
