package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	feedbackTTL         = 15 * time.Minute
	maxFeedbackDrafts   = 128
	maxFeedbackMetadata = 1024
	maxFeedbackMemory   = 12 << 20
)

type feedbackDraft struct {
	mu           sync.Mutex
	text         string
	uploads      []domain.FeedbackUpload
	seen         map[int]bool
	submissionID int
}

type feedbackEntry struct {
	draft *feedbackDraft
	until time.Time
	bytes int
}

type feedbackReceipt struct {
	messageID int
	until     time.Time
}

type feedbackState struct {
	mu       sync.Mutex
	drafts   map[int64]feedbackEntry
	expired  map[int64]time.Time
	receipts map[int64]feedbackReceipt
	bytes    int
}

func (h *Handler) WithFeedback(service *feedback.Service) *Handler {
	h.feedback = service
	h.feedbackDrafts = &feedbackState{drafts: make(map[int64]feedbackEntry), expired: make(map[int64]time.Time), receipts: make(map[int64]feedbackReceipt)}
	h.feedbackDownloads = make(chan struct{}, 3)
	return h
}

func feedbackKeyboard(lang string) models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard:       [][]models.KeyboardButton{{{Text: langText(buttonFeedbackSend, buttonFeedbackSendEN, lang)}, {Text: langText(buttonFeedbackCancel, buttonFeedbackCancelEN, lang)}}},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func (s *feedbackState) sweep(now time.Time) {
	for id, entry := range s.drafts {
		if !now.Before(entry.until) {
			s.bytes -= entry.bytes
			delete(s.drafts, id)
			s.expired[id] = now.Add(24 * time.Hour)
		}
	}
	for id, until := range s.expired {
		if !now.Before(until) {
			delete(s.expired, id)
		}
	}
	for id, receipt := range s.receipts {
		if !now.Before(receipt.until) {
			delete(s.receipts, id)
		}
	}
}

func (s *feedbackState) remove(userID int64) {
	if entry, ok := s.drafts[userID]; ok {
		s.bytes -= entry.bytes
		delete(s.drafts, userID)
	}
}

func (s *feedbackState) boundary(userID int64, messageID int) {
	if _, exists := s.receipts[userID]; !exists && len(s.drafts)+len(s.expired)+len(s.receipts) >= maxFeedbackMetadata {
		return
	}
	previous := s.receipts[userID]
	if messageID > previous.messageID {
		previous.messageID = messageID
	}
	previous.until = time.Now().Add(24 * time.Hour)
	s.receipts[userID] = previous
}

func (h *Handler) feedbackReply(ctx context.Context, b *bot.Bot, chatID int64, text, lang string) {
	h.sendKeyboardMessage(ctx, b, chatID, text, "", feedbackKeyboard(lang))
}

func (h *Handler) handleFeedback(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	text := strings.TrimSpace(m.Text)
	start := actionFor(text) == actionFeedback
	if h.feedback == nil || h.feedbackDrafts == nil {
		if start {
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textSectionUnavailable, textSectionUnavailableEN, h.language(ctx, m.From.ID)))
		}
		return start
	}
	s := h.feedbackDrafts
	now := time.Now()
	s.mu.Lock()
	s.sweep(now)
	if receipt, ok := s.receipts[m.From.ID]; ok && m.ID > 0 && m.ID <= receipt.messageID {
		s.mu.Unlock()
		return true
	}
	entry, active := s.drafts[m.From.ID]
	_, expired := s.expired[m.From.ID]
	s.mu.Unlock()
	requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	t := &feedbackTurn{ctx: ctx, request: requestCtx, b: b, m: m, text: text, store: s, now: now, entry: entry, active: active, expired: expired}
	if !active && !expired && h.restoreFeedbackIntake(t) {
		return true
	}
	send := text == buttonFeedbackSend || text == buttonFeedbackSendEN
	if !start && !t.active && !t.expired && !send {
		return false
	}
	t.lang = h.language(ctx, m.From.ID)
	switch {
	case start:
		return h.startFeedback(t)
	case (t.active || t.expired) && (text == buttonFeedbackCancel || text == buttonFeedbackCancelEN || text == "/cancel"):
		return h.cancelFeedback(t)
	case (t.active || t.expired) && actionFor(text) != actionNone:
		return h.leaveFeedback(t)
	case t.expired:
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackExpired, textFeedbackExpiredEN, t.lang))
		return true
	case !active:
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackNoDraft, textFeedbackNoDraftEN, t.lang))
		return true
	}
	return h.collectFeedback(t)
}

type feedbackTurn struct {
	ctx     context.Context
	request context.Context
	b       *bot.Bot
	m       *models.Message
	text    string
	store   *feedbackState
	now     time.Time
	entry   feedbackEntry
	active  bool
	expired bool
	lang    string
}

func (s *feedbackState) used() int { return len(s.drafts) + len(s.expired) + len(s.receipts) }

func (h *Handler) restoreFeedbackIntake(t *feedbackTurn) bool {
	ctx, b, m, s, now, requestCtx := t.ctx, t.b, t.m, t.store, t.now, t.request
	intake, err := h.feedback.Intake(requestCtx, m.From.ID)
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackCheckFailed, textFeedbackCheckFailedEN, h.language(ctx, m.From.ID)))
		return true
	}
	if intake.BoundaryID > 0 {
		s.mu.Lock()
		s.boundary(m.From.ID, int(intake.BoundaryID))
		s.mu.Unlock()
		if m.ID > 0 && int64(m.ID) <= intake.BoundaryID {
			return true
		}
	}
	if intake.Active {
		t.expired = true
		s.mu.Lock()
		if s.used() < maxFeedbackMetadata {
			s.expired[m.From.ID] = now.Add(24 * time.Hour)
		}
		s.mu.Unlock()
	}
	return false
}

func (h *Handler) startFeedback(t *feedbackTurn) bool {
	ctx, b, m, s, now, requestCtx, entry, active, expired := t.ctx, t.b, t.m, t.store, t.now, t.request, t.entry, t.active, t.expired
	if h.auth.IsAdmin(m.From.ID) {
		if active || expired {
			if active {
				entry.draft.mu.Lock()
				defer entry.draft.mu.Unlock()
			}
			if err := h.feedback.SetIntake(requestCtx, m.From.ID, false, int64(m.ID)); err != nil {
				h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackDraftCloseFailed, textFeedbackDraftCloseFailedEN, t.lang), t.lang)
				return true
			}
			s.mu.Lock()
			s.remove(m.From.ID)
			delete(s.expired, m.From.ID)
			s.boundary(m.From.ID, m.ID)
			s.mu.Unlock()
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackAdminClosed, textFeedbackAdminClosedEN, t.lang))
		}
		h.sendAdminFeedbackList(requestCtx, b, m.From.ID, 0)
		return true
	}
	s.mu.Lock()
	full := !active && (len(s.drafts) >= maxFeedbackDrafts || s.used() >= maxFeedbackMetadata)
	s.mu.Unlock()
	if full {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackBusy, textFeedbackBusyEN, t.lang))
		return true
	}
	err := h.service.UpsertUser(requestCtx, m.From.ID, fullName(m.From.FirstName, m.From.LastName))
	if err == nil {
		err = h.feedback.SetIntake(requestCtx, m.From.ID, true, int64(m.ID))
	}
	var intake domain.FeedbackIntake
	if err == nil {
		intake, err = h.feedback.Intake(requestCtx, m.From.ID)
	}
	if err != nil {
		s.mu.Lock()
		if !active && s.used() < maxFeedbackMetadata {
			s.expired[m.From.ID] = now.Add(24 * time.Hour)
		}
		s.mu.Unlock()
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackOpenFailed, textFeedbackOpenFailedEN, t.lang))
		return true
	}
	if !intake.Active || intake.BoundaryID > int64(m.ID) {
		return true
	}
	s.mu.Lock()
	delete(s.expired, m.From.ID)
	if _, ok := s.drafts[m.From.ID]; !ok {
		if len(s.drafts) >= maxFeedbackDrafts || s.used() >= maxFeedbackMetadata {
			s.mu.Unlock()
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackBusy, textFeedbackBusyEN, t.lang)+langText(textFeedbackBusyMenu, textFeedbackBusyMenuEN, t.lang))
			return true
		}
		s.drafts[m.From.ID] = feedbackEntry{draft: &feedbackDraft{seen: make(map[int]bool)}, until: now.Add(feedbackTTL)}
	}
	s.boundary(m.From.ID, m.ID)
	s.mu.Unlock()
	h.sendKeyboardMessage(ctx, b, m.Chat.ID, langText(textFeedbackStart, textFeedbackStartEN, t.lang), models.ParseModeHTML, feedbackKeyboard(t.lang))
	return true

}

func (h *Handler) closeFeedbackIntake(t *feedbackTurn) (bool, error) {
	m, s := t.m, t.store
	if err := h.feedback.SetIntake(t.request, m.From.ID, false, int64(m.ID)); err != nil {
		return false, err
	}
	s.mu.Lock()
	current, exists := s.drafts[m.From.ID]
	removed := exists && (!t.active || current.draft == t.entry.draft)
	if removed {
		s.remove(m.From.ID)
	}
	delete(s.expired, m.From.ID)
	s.boundary(m.From.ID, m.ID)
	s.mu.Unlock()
	return removed, nil
}

func (h *Handler) cancelFeedback(t *feedbackTurn) bool {
	ctx, b, m := t.ctx, t.b, t.m
	if t.active {
		t.entry.draft.mu.Lock()
		defer t.entry.draft.mu.Unlock()
	}
	cancelled, err := h.closeFeedbackIntake(t)
	if err != nil {
		h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackCloseFailed, textFeedbackCloseFailedEN, t.lang), t.lang)
		return true
	}
	uncertain := t.active && t.entry.draft.submissionID != 0
	if uncertain {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackClosedUncertain, textFeedbackClosedUncertainEN, t.lang))
	} else if cancelled {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackCanceled, textFeedbackCanceledEN, t.lang))
	} else {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackClosed, textFeedbackClosedEN, t.lang))
	}
	return true
}

func (h *Handler) leaveFeedback(t *feedbackTurn) bool {
	if t.active {
		t.entry.draft.mu.Lock()
		defer t.entry.draft.mu.Unlock()
	}
	if _, err := h.closeFeedbackIntake(t); err != nil {
		h.feedbackReply(t.ctx, t.b, t.m.Chat.ID, langText(textFeedbackCloseFailed, textFeedbackCloseFailedEN, t.lang), t.lang)
		return true
	}
	return false
}

func (h *Handler) collectFeedback(t *feedbackTurn) bool {
	ctx, b, m, s, requestCtx, entry, text := t.ctx, t.b, t.m, t.store, t.request, t.entry, t.text
	draft := entry.draft
	draft.mu.Lock()
	defer draft.mu.Unlock()
	s.mu.Lock()
	current, ok := s.drafts[m.From.ID]
	valid := ok && current.draft == draft && time.Now().Before(current.until)
	s.mu.Unlock()
	if !valid {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackExpired, textFeedbackExpiredEN, t.lang))
		return true
	}
	if m.ID > 0 && draft.seen[m.ID] {
		return true
	}
	if text == buttonFeedbackSend || text == buttonFeedbackSendEN {
		return h.submitFeedback(t, draft)
	}
	if draft.submissionID != 0 {
		h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackSending, textFeedbackSendingEN, t.lang), t.lang)
		return true
	}
	if len(draft.seen) >= 64 {
		h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackTooManyMessages, textFeedbackTooManyMessagesEN, t.lang), t.lang)
		return true
	}
	addition := strings.TrimSpace(m.Text)
	if addition == "" {
		addition = strings.TrimSpace(m.Caption)
	}
	nextText := draft.text
	if addition != "" {
		if nextText != "" {
			nextText += "\n"
		}
		nextText += addition
	}
	if utf8.RuneCountInString(nextText) > feedback.MaxTextRunes {
		h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackTooLong, textFeedbackTooLongEN, t.lang), t.lang)
		return true
	}
	fileID, hasImage := feedbackFile(m)
	if !hasImage && (m.Document != nil || len(m.Photo) > 0 || m.Voice != nil || m.Video != nil || m.VideoNote != nil || m.Sticker != nil || addition == "") {
		h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackUnsupported, textFeedbackUnsupportedEN, t.lang), t.lang)
		return true
	}
	var data []byte
	if hasImage {
		if len(draft.uploads) >= feedback.MaxImages {
			h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackTooManyScreenshots, textFeedbackTooManyScreenshotsEN, t.lang), t.lang)
			return true
		}
		select {
		case h.feedbackDownloads <- struct{}{}:
		case <-requestCtx.Done():
			h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackScreenshotFailed, textFeedbackScreenshotFailedEN, t.lang), t.lang)
			return true
		}
		var err error
		data, err = download(requestCtx, b, fileID, feedback.MaxImageBytes)
		<-h.feedbackDownloads
		if err != nil {
			h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackScreenshotRetry, textFeedbackScreenshotRetryEN, t.lang), t.lang)
			return true
		}
		if _, err := feedback.ValidateImage(data); err != nil {
			h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackScreenshotInvalid, textFeedbackScreenshotInvalidEN, t.lang), t.lang)
			return true
		}
	}
	s.mu.Lock()
	current, ok = s.drafts[m.From.ID]
	if !ok || current.draft != draft || !time.Now().Before(current.until) {
		s.mu.Unlock()
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackExpired, textFeedbackExpiredEN, t.lang))
		return true
	}
	if s.bytes+len(data) > maxFeedbackMemory {
		s.mu.Unlock()
		h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackNoSpace, textFeedbackNoSpaceEN, t.lang), t.lang)
		return true
	}
	current.bytes += len(data)
	s.bytes += len(data)
	s.drafts[m.From.ID] = current
	s.mu.Unlock()
	draft.text = nextText
	if len(data) > 0 {
		draft.uploads = append(draft.uploads, domain.FeedbackUpload{Data: data})
	}
	if m.ID > 0 {
		draft.seen[m.ID] = true
	}
	h.feedbackReply(ctx, b, m.Chat.ID, fmt.Sprintf(langText(textFeedbackAdded, textFeedbackAddedEN, t.lang), utf8.RuneCountInString(draft.text), len(draft.uploads)), t.lang)
	return true
}

func (h *Handler) submitFeedback(t *feedbackTurn, draft *feedbackDraft) bool {
	ctx, b, m, s, requestCtx := t.ctx, t.b, t.m, t.store, t.request
	if draft.text == "" && len(draft.uploads) == 0 {
		h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackEmpty, textFeedbackEmptyEN, t.lang), t.lang)
		return true
	}
	if err := h.service.UpsertUser(requestCtx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackSendFailed, textFeedbackSendFailedEN, t.lang), t.lang)
		return true
	}
	if draft.submissionID == 0 {
		draft.submissionID = m.ID
	}
	_, err := h.feedback.SubmitMessage(requestCtx, m.From.ID, int64(draft.submissionID), draft.text, draft.uploads)
	if err != nil {
		message := langText(textFeedbackSendFailed, textFeedbackSendFailedEN, t.lang)
		if errors.Is(err, domain.ErrFeedbackRateLimit) {
			message = langText(textFeedbackRateLimit, textFeedbackRateLimitEN, t.lang)
		}
		h.feedbackReply(ctx, b, m.Chat.ID, message, t.lang)
		return true
	}
	if err := h.feedback.SetIntake(requestCtx, m.From.ID, false, int64(m.ID)); err != nil {
		h.feedbackReply(ctx, b, m.Chat.ID, langText(textFeedbackSubmitUncertain, textFeedbackSubmitUncertainEN, t.lang), t.lang)
		return true
	}
	s.mu.Lock()
	if current, ok := s.drafts[m.From.ID]; ok && current.draft == draft {
		s.remove(m.From.ID)
	}
	s.boundary(m.From.ID, m.ID)
	s.mu.Unlock()
	h.sendWithMenu(ctx, b, m.Chat.ID, langText(textFeedbackSaved, textFeedbackSavedEN, t.lang))
	return true

}

func feedbackFile(m *models.Message) (string, bool) {
	if len(m.Photo) > 0 {
		best := -1
		for i, size := range m.Photo {
			if size.FileSize > feedback.MaxImageBytes || int64(size.Width)*int64(size.Height) > feedback.MaxImagePixels {
				continue
			}
			if best < 0 || int64(size.Width)*int64(size.Height) > int64(m.Photo[best].Width)*int64(m.Photo[best].Height) {
				best = i
			}
		}
		if best >= 0 {
			return m.Photo[best].FileID, true
		}
	}
	if m.Document != nil && m.Document.FileSize <= feedback.MaxImageBytes &&
		(m.Document.MimeType == "image/jpeg" || m.Document.MimeType == "image/png") {
		return m.Document.FileID, true
	}
	return "", false
}
