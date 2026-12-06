package telegram

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	photoChoiceTTL      = 10 * time.Minute
	maxPhotoChoices     = 256
	maxUserPhotoChoices = 10
	photoBatchSeconds   = 60
	photoCallbackPrefix = "photo:"
)

type photoChoice struct {
	mu       sync.Mutex
	token    string
	until    time.Time
	message  models.Message
	file     attachment
	promptID int
	finished bool
	offered  bool
}

type photoChoiceStore struct {
	mu       sync.Mutex
	choices  map[string]*photoChoice
	messages map[string]string
	seen     map[string]time.Time
	awaiting map[int64]*photoChoice
}

func newPhotoChoiceStore() *photoChoiceStore {
	return &photoChoiceStore{choices: make(map[string]*photoChoice), messages: make(map[string]string), seen: make(map[string]time.Time), awaiting: make(map[int64]*photoChoice)}
}

func (h *Handler) WithReceipts(service *receipt.Service) *Handler {
	h.receipts = service
	return h
}

func photoKey(m *models.Message) string {
	return strconv.FormatInt(m.From.ID, 10) + ":" + strconv.FormatInt(m.Chat.ID, 10) + ":" + strconv.Itoa(m.ID)
}

func (s *photoChoiceStore) prune(now time.Time) {
	for key, until := range s.seen {
		if !now.Before(until) {
			delete(s.seen, key)
		}
	}
	for token, choice := range s.choices {
		if !now.Before(choice.until) {
			delete(s.choices, token)
			delete(s.messages, photoKey(&choice.message))
			if s.awaiting[choice.message.From.ID] == choice {
				delete(s.awaiting, choice.message.From.ID)
			}
		}
	}
}

func (h *Handler) newPhotoChoice(m *models.Message) (*photoChoice, bool, error) {
	s := h.photoChoices
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(time.Now())
	if token := s.messages[photoKey(m)]; token != "" {
		return s.choices[token], false, nil
	}
	if s.seen[photoKey(m)].After(time.Now()) {
		return nil, false, nil
	}
	active := 0
	for _, choice := range s.choices {
		if choice.message.From.ID == m.From.ID {
			active++
		}
	}
	if active >= maxUserPhotoChoices {
		return nil, false, fmt.Errorf("too many pending photos for user")
	}
	if len(s.choices) >= maxPhotoChoices {
		return nil, false, fmt.Errorf("too many pending photos")
	}
	var fileID, mime string
	if len(m.Photo) > 0 {
		fileID, mime = photoSize(m.Photo).FileID, "image/jpeg"
	} else if m.Document != nil && (m.Document.MimeType == "image/png" || m.Document.MimeType == "image/jpeg") && m.Document.FileSize <= maxPhotoBytes {
		fileID, mime = m.Document.FileID, m.Document.MimeType
	} else {
		return nil, false, fmt.Errorf("photo required")
	}
	if len(fileID) > 1024 {
		return nil, false, fmt.Errorf("invalid file identifier")
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, false, err
	}
	caption := []rune(m.Caption)
	if len(caption) > 1024 {
		caption = caption[:1024]
	}
	choice := &photoChoice{
		token: hex.EncodeToString(random[:]), until: time.Now().Add(photoChoiceTTL),
		message: models.Message{ID: m.ID, Date: m.Date, From: &models.User{ID: m.From.ID, FirstName: m.From.FirstName, LastName: m.From.LastName}, Chat: models.Chat{ID: m.Chat.ID, Type: models.ChatTypePrivate}, Caption: string(caption)},
		file:    attachment{fileID: fileID, mime: mime},
	}
	s.choices[choice.token] = choice
	s.messages[photoKey(m)] = choice.token
	return choice, true, nil
}

func photoIntentReplyKeyboard(lang string) models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: langText(buttonPhotoSplit, buttonPhotoSplitEN, lang)}},
			{{Text: langText(buttonPhotoStatement, buttonPhotoStatementEN, lang)}},
			{{Text: langText(buttonPhotoInvestments, buttonPhotoInvestmentsEN, lang)}},
			{{Text: langText(buttonPhotoCancel, buttonPhotoCancelEN, lang)}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func photoDebtKeyboard(lang string) models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{Keyboard: [][]models.KeyboardButton{{{Text: langText(buttonPhotoCancel, buttonPhotoCancelEN, lang)}}}, ResizeKeyboard: true, IsPersistent: true}
}

func photoIntentFromText(text string) string {
	switch strings.TrimSpace(text) {
	case buttonPhotoSplit, buttonPhotoSplitEN, "Разделить чек", "разделить чек":
		return "split"
	case buttonPhotoExpense, buttonPhotoExpenseEN:
		return "expense"
	case buttonPhotoIncome, buttonPhotoIncomeEN:
		return "income"
	case buttonPhotoStatement, buttonPhotoStatementEN:
		return "statement"
	case buttonPhotoInvestments, buttonPhotoInvestmentsEN:
		return "investments"
	case buttonPhotoInspect, buttonPhotoInspectEN:
		return "inspect"
	case buttonPhotoDebt, buttonPhotoDebtEN:
		return "debt"
	case buttonPhotoCancel, buttonPhotoCancelEN, "/cancel":
		return "cancel"
	}
	return ""
}

func explicitPhotoIntent(caption string) string {
	t := strings.ToLower(strings.TrimSpace(caption))
	for _, prefix := range []string{"просто прочитай", "просто разбери", "прочитай", "что на фото", "посмотри"} {
		if strings.HasPrefix(t, prefix) {
			return "inspect"
		}
	}
	if strings.Contains(t, "не записывай") || strings.Contains(t, "не сохраняй") {
		return "inspect"
	}
	if strings.Contains(t, "не дели") || strings.Contains(t, "не разделяй") {
		return ""
	}
	if strings.Contains(t, "раздели") || strings.Contains(t, "подели") || strings.Contains(t, "делим") || strings.HasPrefix(t, "/split") || splitCaption.MatchString(t) {
		return "split"
	}
	intent := ""
	set := func(value string) {
		if intent == "" {
			intent = value
		} else if intent != value {
			intent = "ambiguous"
		}
	}
	if strings.HasPrefix(t, "расход") || strings.HasPrefix(t, "запиши расход") || strings.HasPrefix(t, "потратил") || strings.HasPrefix(t, "купил") || strings.HasPrefix(t, "списали") {
		set("expense")
	}
	if strings.HasPrefix(t, "доход") || strings.HasPrefix(t, "запиши доход") || strings.HasPrefix(t, "зарплата") {
		set("income")
	}
	if !strings.Contains(t, "не долг") && (strings.Contains(t, "должен") || strings.Contains(t, "должна") || strings.Contains(t, "должны") || strings.Contains(t, "в долг") || strings.Contains(t, "занял") || strings.Contains(t, "одолжил")) {
		set("debt")
	}
	if strings.HasPrefix(t, "крипта") || strings.HasPrefix(t, "портфель") || strings.HasPrefix(t, "инвестиции") || strings.HasPrefix(t, "активы") {
		set("investments")
	}
	if strings.HasPrefix(t, "выписка") || strings.HasPrefix(t, "запиши выписку") || strings.HasPrefix(t, "история") || strings.HasPrefix(t, "операции") {
		set("statement")
	}
	if intent == "ambiguous" {
		return ""
	}
	return intent
}

var splitCaption = regexp.MustCompile(`поровну|пополам|кажд(?:ый|ому)\s+сво[её]|на\s+(?:двоих|троих|четверых|пятерых|шестерых|семерых|восьмерых|девятерых|десятерых)|на\s+\d+\s*(?:-?(?:х|ых|ерых)(?:$|[^а-яё])|человек|чел(?:$|[^а-яё])|персон|людей)`)

var photoReference = regexp.MustCompile(`(?:^|[^\pL])(?:из|с|со|по)\s+(?:(?:этого|этой|первого|первой|второго|второй|третьего|третьей|последнего|последней|этих|предыдущих|предыдущего)\s+)?(?:фото|скрин|снимк)`)

var photoDebtAmount = regexp.MustCompile(`[0-9]`)
var photoPersonBefore = regexp.MustCompile(`(?i)([\pL][\pL-]{1,40})\s+(?:мне\s+)?долж(?:ен|на|ны)`)
var photoPersonAfter = regexp.MustCompile(`(?i)(?:мне\s+долж(?:ен|на|ны)|я\s+долж(?:ен|на)|дал|одолжил|занял|взял)\s+(?:у\s+)?([\pL][\pL-]{1,40})`)

func photoDebtReady(text string) bool {
	if !photoDebtAmount.MatchString(text) {
		return false
	}
	for _, pattern := range []*regexp.Regexp{photoPersonBefore, photoPersonAfter} {
		for _, match := range pattern.FindAllStringSubmatch(text, -1) {
			switch strings.ToLower(match[1]) {
			case "я", "мне", "он", "она", "они", "мы", "ему", "ей", "им", "нам", "тебе", "долг", "должен", "должна", "должны":
				continue
			}
			return true
		}
	}
	return false
}

func (h *Handler) handlePhotoMessage(ctx context.Context, b *bot.Bot, m *models.Message, started time.Time) bool {
	if fields := strings.Fields(m.Text); len(fields) == 2 && strings.SplitN(strings.ToLower(fields[0]), "@", 2)[0] == "/start" && strings.HasPrefix(fields[1], "receipt_") {
		h.clearPending(m.From.ID)
		h.receiptResult(ctx, b, m, strings.TrimPrefix(fields[1], receiptInvitePrefix))
		return true
	}
	if actionFor(m.Text) == actionReceipt {
		h.clearPending(m.From.ID)
		h.createReceiptDraft(ctx, b, m, nil, 0, false)
		return true
	}
	intent := ""
	if photoReference.MatchString(strings.ToLower(m.Text)) {
		reply := m.ReplyToMessage
		if reply == nil || reply.From == nil || reply.From.ID != m.From.ID || reply.Chat.ID != m.Chat.ID || !isPhotoMessage(reply) {
			h.clearPending(m.From.ID)
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoReplyToImage, textPhotoReplyToImageEN, h.language(ctx, m.From.ID)))
			return true
		}
		copy := *m
		copy.Photo, copy.Document = reply.Photo, reply.Document
		m, intent = &copy, "inspect"
	}
	if isPhotoMessage(m) {
		if m.Document != nil && m.Document.FileSize > maxPhotoBytes {
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoTooLarge, textPhotoTooLargeEN, h.language(ctx, m.From.ID)))
			return true
		}
		choice, fresh, err := h.newPhotoChoice(m)
		if err != nil {
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoTooMany, textPhotoTooManyEN, h.language(ctx, m.From.ID)))
			return true
		}
		if !fresh {
			return true
		}
		alreadyWaiting := h.peekDebtPending(m.From.ID).step == debtStepPhotoIntent
		h.clearPendingKeepPhoto(m.From.ID)
		if intent == "" {
			intent = explicitPhotoIntent(m.Caption)
		}
		if intent != "" {
			h.usePhotoChoice(ctx, b, choice, intent, m.Caption, started)
			return true
		}
		if !alreadyWaiting {
			keyboard := photoIntentReplyKeyboard(h.language(ctx, m.From.ID))
			if app := h.offerPhotoEditor(ctx, m, choice); app != "" {
				keyboard.Keyboard[0][0].WebApp = &models.WebAppInfo{URL: app}
			}
			text := langText(textPhotoChoose, textPhotoChooseEN, h.language(ctx, m.From.ID))
			if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: m.Chat.ID, Text: text, ReplyMarkup: keyboard}); err != nil {
				h.logger.Warn("не удалось предложить действие для фото", "error", err)
				h.discardPhotoChoice(choice)
				return true
			}
		}
		h.setPhotoIntentStep(m.From.ID, choice.token)
		return true
	}
	s := h.photoChoices
	s.mu.Lock()
	choice := s.awaiting[m.From.ID]
	s.mu.Unlock()
	if choice == nil || choice.message.Chat.ID != m.Chat.ID {
		return false
	}
	text := strings.TrimSpace(m.Text)
	if actionFor(text) != actionNone {
		return false
	}
	if text == buttonPhotoCancel || text == buttonPhotoCancelEN || text == "/cancel" || strings.EqualFold(text, "Отмена") || strings.EqualFold(text, "Cancel") {
		h.discardPhotoChoice(choice)
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoChoiceCanceled, textPhotoChoiceCanceledEN, h.language(ctx, m.From.ID)))
		return true
	}
	if !time.Now().Before(choice.until) {
		h.discardPhotoChoice(choice)
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoChoiceExpired, textPhotoChoiceExpiredEN, h.language(ctx, m.From.ID)))
		return true
	}
	if !photoDebtReady(text) {
		h.sendDebtKeyboard(ctx, b, m.Chat.ID, langText(textPhotoDebtDetails, textPhotoDebtDetailsEN, h.language(ctx, m.From.ID)), photoDebtKeyboard(h.language(ctx, m.From.ID)))
		return true
	}
	h.usePhotoChoice(ctx, b, choice, "debt", text, started)
	return true
}

func (h *Handler) offerPhotoEditor(ctx context.Context, m *models.Message, choice *photoChoice) string {
	app := h.panelApp()
	if app == "" || h.auth == nil || h.receipts == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := h.service.UpsertUser(ctx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.logger.Warn("не удалось подготовить открытие фото в панели", "error", err)
		return ""
	}
	if err := h.receipts.OfferPhoto(ctx, choice.token, m.From.ID, choice.file.fileID, choice.file.mime); err != nil {
		if !errors.Is(err, domain.ErrReceiptNotFound) {
			h.logger.Warn("не удалось предложить открытие фото в панели", "error", err)
		}
		return ""
	}
	choice.mu.Lock()
	choice.offered = true
	choice.mu.Unlock()
	values := url.Values{"receipt_photo": {choice.token}}
	if token := h.auth.PanelToken(m.From.ID); token != "" {
		values.Set("t", token)
	}
	return app + "?" + values.Encode()
}

func isPhotoMessage(m *models.Message) bool {
	return len(m.Photo) > 0 || m.Document != nil && (m.Document.MimeType == "image/png" || m.Document.MimeType == "image/jpeg")
}

func (h *Handler) discardPhotoChoice(choice *photoChoice) {
	choice.mu.Lock()
	choice.finished = true
	h.clearPhotoAwaiting(choice)
	choice.mu.Unlock()
}

func (h *Handler) clearPhotoAwaiting(choice *photoChoice) {
	s := h.photoChoices
	s.mu.Lock()
	if choice.finished {
		delete(s.choices, choice.token)
		delete(s.messages, photoKey(&choice.message))
		if len(s.seen) >= 4096 {
			var oldest string
			var until time.Time
			for key, expiry := range s.seen {
				if oldest == "" || expiry.Before(until) {
					oldest, until = key, expiry
				}
			}
			delete(s.seen, oldest)
		}
		s.seen[photoKey(&choice.message)] = choice.until
	}

	if s.awaiting[choice.message.From.ID] == choice {
		delete(s.awaiting, choice.message.From.ID)
	}
	s.mu.Unlock()
}

func (h *Handler) feedbackActive(ctx context.Context, userID int64) bool {
	if h.feedback == nil {
		return false
	}
	if s := h.feedbackDrafts; s != nil {
		s.mu.Lock()
		_, draft := s.drafts[userID]
		_, expired := s.expired[userID]
		s.mu.Unlock()
		if draft || expired {
			return true
		}
	}
	guardCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	guard, err := h.feedback.Intake(guardCtx, userID)
	return err != nil || guard.Active
}

func (h *Handler) handlePhotoCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if !strings.HasPrefix(q.Data, photoCallbackPrefix) {
		return false
	}
	lang := h.language(ctx, q.From.ID)
	parts := strings.Split(q.Data, ":")
	if len(parts) != 3 {
		h.answer(ctx, b, q.ID, langText(textPhotoChoiceExpired, textPhotoChoiceExpiredEN, lang), true)
		return true
	}
	s := h.photoChoices
	s.mu.Lock()
	choice := s.choices[parts[1]]
	s.mu.Unlock()
	if choice == nil {
		h.answer(ctx, b, q.ID, langText(textPhotoChoiceExpired, textPhotoChoiceExpiredEN, lang), true)
		return true
	}
	choice.mu.Lock()
	valid := q.Message.Message != nil && q.Message.Message.Chat.Type == models.ChatTypePrivate && q.From.ID == choice.message.From.ID && q.Message.Message.Chat.ID == choice.message.Chat.ID && choice.promptID > 0 && q.Message.Message.ID == choice.promptID
	finished, expired := choice.finished, !time.Now().Before(choice.until)
	choice.mu.Unlock()
	if !valid {
		h.answer(ctx, b, q.ID, langText(textPhotoAuthorOnly, textPhotoAuthorOnlyEN, lang), true)
		return true
	}
	if finished || expired {
		h.answer(ctx, b, q.ID, langText(textPhotoChoiceExpired, textPhotoChoiceExpiredEN, lang), true)
		return true
	}
	if h.feedbackActive(ctx, q.From.ID) {
		h.answer(ctx, b, q.ID, langText(textPhotoFinishFeedback, textPhotoFinishFeedbackEN, lang), true)
		return true
	}
	switch parts[2] {
	case "expense", "income", "statement", "split", "investments", "inspect":
	default:
		h.answer(ctx, b, q.ID, langText(textPhotoChoiceExpired, textPhotoChoiceExpiredEN, lang), true)
		return true
	}
	h.answer(ctx, b, q.ID, "", false)
	h.usePhotoChoice(ctx, b, choice, parts[2], choice.message.Caption, time.Now())
	return true
}

func (h *Handler) photoIntentInput(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	if h.photoChoices == nil || m.Chat.Type != models.ChatTypePrivate {
		return false
	}
	intent := photoIntentFromText(m.Text)
	pending := h.peekDebtPending(m.From.ID)
	if intent == "" && pending.step == debtStepPhotoIntent && (strings.EqualFold(strings.TrimSpace(m.Text), "Отмена") || strings.EqualFold(strings.TrimSpace(m.Text), "Cancel")) {
		intent = "cancel"
	}
	if intent == "" {
		if pending.step == debtStepPhotoIntent {
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoChoiceExpired, textPhotoChoiceExpiredEN, h.language(ctx, m.From.ID)))
			return true
		}
		return false
	}
	if intent == "cancel" && m.Text == "/cancel" && pending.step != debtStepPhotoIntent {
		return false
	}
	if pending.step != debtStepPhotoIntent {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoChoiceExpired, textPhotoChoiceExpiredEN, h.language(ctx, m.From.ID)))
		return true
	}
	h.photoChoices.mu.Lock()
	choice := h.photoChoices.choices[pending.photoToken]
	h.photoChoices.mu.Unlock()
	if choice == nil {
		h.takeDebtPending(m.From.ID)
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoChoiceExpired, textPhotoChoiceExpiredEN, h.language(ctx, m.From.ID)))
		return true
	}
	choice.mu.Lock()
	author := m.From.ID == choice.message.From.ID && m.Chat.ID == choice.message.Chat.ID
	fresh := !choice.finished && time.Now().Before(choice.until)
	choice.mu.Unlock()
	if !author {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoAuthorOnly, textPhotoAuthorOnlyEN, h.language(ctx, m.From.ID)))
		return true
	}
	if !fresh {
		h.takeDebtPending(m.From.ID)
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoChoiceExpired, textPhotoChoiceExpiredEN, h.language(ctx, m.From.ID)))
		return true
	}
	if intent != "cancel" && h.feedbackActive(ctx, m.From.ID) {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoFinishFeedback, textPhotoFinishFeedbackEN, h.language(ctx, m.From.ID)))
		return true
	}
	h.debtStepsMu.Lock()
	if h.debtSteps[m.From.ID] != pending {
		h.debtStepsMu.Unlock()
		return true
	}
	delete(h.debtSteps, m.From.ID)
	h.debtStepsMu.Unlock()
	if intent != "cancel" {
		h.acknowledgeAI(ctx, b, m)
	}
	h.usePhotoChoice(ctx, b, choice, intent, choice.message.Caption, time.Now())
	return true
}

func (h *Handler) usePhotoChoice(ctx context.Context, b *bot.Bot, choice *photoChoice, intent, caption string, started time.Time) {
	lang := h.language(ctx, choice.message.From.ID)
	choice.mu.Lock()
	if choice.finished || !time.Now().Before(choice.until) {
		choice.mu.Unlock()
		return
	}
	released, err := h.releasePhotoOffer(ctx, choice)
	if err != nil {
		choice.mu.Unlock()
		h.logger.Warn("не удалось обновить выбор действия с фото", "error", err)
		h.send(ctx, b, choice.message.Chat.ID, langText(textUnavailable, textUnavailableEN, lang))
		return
	}
	if !released {
		choice.mu.Unlock()
		h.send(ctx, b, choice.message.Chat.ID, langText(textReceiptPhotoOpenInPanel, textReceiptPhotoOpenInPanelEN, lang))
		return
	}
	if intent == "debt" && !photoDebtReady(caption) {
		h.photoChoices.mu.Lock()
		h.photoChoices.awaiting[choice.message.From.ID] = choice
		h.photoChoices.mu.Unlock()
		choice.mu.Unlock()
		h.sendDebtKeyboard(ctx, b, choice.message.Chat.ID, langText(textPhotoDebtDetails, textPhotoDebtDetailsEN, lang), photoDebtKeyboard(lang))
		return
	}
	choice.finished = true
	promptID := choice.promptID
	h.clearPhotoAwaiting(choice)
	choice.mu.Unlock()
	if intent == "cancel" {
		h.sendWithMenu(ctx, b, choice.message.Chat.ID, langText(textPhotoChoiceCanceled, textPhotoChoiceCanceledEN, lang))
		return
	}
	h.recordPhotoIntent(ctx, choice.token, intent)
	if intent == "split" {
		h.createReceiptDraft(ctx, b, &choice.message, &choice.file, promptID, true)
		return
	}
	h.runPhotoIntent(ctx, b, choice, intent, caption, started)
}

func (h *Handler) releasePhotoOffer(ctx context.Context, choice *photoChoice) (bool, error) {
	if !choice.offered {
		return true, nil
	}
	dismissCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dismissed, err := h.receipts.DismissPhoto(dismissCtx, choice.token, choice.message.From.ID)
	if err != nil || !dismissed {
		return false, err
	}
	choice.offered = false
	return true, nil
}

func (h *Handler) runStatementAll(ctx context.Context, b *bot.Bot, choice *photoChoice, caption string, started time.Time) {
	m := choice.message
	lang := h.language(ctx, m.From.ID)
	h.acknowledgeAI(ctx, b, &m)
	h.send(ctx, b, m.Chat.ID, langText(textStatementProcessing, textStatementProcessingEN, lang))
	all := []*photoChoice{choice}
	var others []*photoChoice
	s := h.photoChoices
	s.mu.Lock()
	for _, other := range s.choices {
		if other != choice && other.message.From.ID == choice.message.From.ID && max(other.message.Date, choice.message.Date)-min(other.message.Date, choice.message.Date) <= photoBatchSeconds {
			others = append(others, other)
		}
	}
	s.mu.Unlock()
	for _, other := range others {
		other.mu.Lock()
		if other.finished || !time.Now().Before(other.until) {
			other.mu.Unlock()
			continue
		}
		released, err := h.releasePhotoOffer(ctx, other)
		if err != nil {
			h.logger.Warn("не удалось забрать фото для выписки", "error", err)
		}
		if !released {
			other.mu.Unlock()
			continue
		}
		other.finished = true
		h.clearPhotoAwaiting(other)
		other.mu.Unlock()
		all = append(all, other)
	}
	slices.SortFunc(all, func(a, b *photoChoice) int { return a.message.ID - b.message.ID })
	var photos []string
	ocrFailed := 0
	for _, c := range all {
		captionFor := c.message.Caption
		if c == choice {
			captionFor = caption
		}
		text, ok := h.readStatement(ctx, b, c, captionFor)
		if !ok {
			ocrFailed++
			photos = append(photos, "")
			continue
		}
		photos = append(photos, text)
	}
	combined := assistant.CombineStatementPhotos(photos)
	if combined == "" {
		h.runStatementFallback(ctx, b, choice, caption, started)
		return
	}
	file := choice.file
	file.text = combined
	h.askAgent(assistant.WithOCRFailed(assistant.WithPhotoIntent(ctx, "statement"), ocrFailed), b, &m, &file, started)
}

func (h *Handler) readStatement(ctx context.Context, b *bot.Bot, choice *photoChoice, caption string) (string, bool) {
	lang := h.language(ctx, choice.message.From.ID)
	m := choice.message
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	release, err := h.photoSlot(requestCtx, b, &m)
	if err != nil {
		h.rejectAIQueue(ctx, b, &m, err)
		return "", false
	}
	defer release()
	data, err := download(requestCtx, b, choice.file.fileID, maxPhotoBytes)
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoDownloadFailed, textPhotoDownloadFailedEN, lang))
		return "", false
	}
	request := langText(requestStatementPhoto, requestStatementPhotoEN, lang)
	if strings.TrimSpace(caption) != "" {
		request += langText(requestUserCaption, requestUserCaptionEN, lang) + caption
	}
	ocrCtx, usage := llm.WithUsage(assistant.WithPhotoIntent(requestCtx, "statement"))
	text, truncated, err := h.media.Photo(ocrCtx, data, choice.file.mime, request)
	h.recordAIUsage(ctx, m.From.ID, domain.AIUsagePhoto, usage, err == nil && text != "")
	if err != nil {
		h.sendFailure(ctx, b, &m, err)
		return "", false
	}
	if text == "" {
		return "", false
	}
	if truncated {
		h.send(ctx, b, m.Chat.ID, langText(textPhotoTruncated, textPhotoTruncatedEN, lang))
	}
	return text, true
}

func (h *Handler) runStatementFallback(ctx context.Context, b *bot.Bot, choice *photoChoice, caption string, started time.Time) {
	lang := h.language(ctx, choice.message.From.ID)
	m := choice.message
	h.acknowledgeAI(ctx, b, &m)
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	data, err := download(requestCtx, b, choice.file.fileID, maxPhotoBytes)
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoDownloadFailed, textPhotoDownloadFailedEN, lang))
		return
	}
	ocrCtx, usage := llm.WithUsage(requestCtx)
	text, truncated, err := h.media.Photo(ocrCtx, data, choice.file.mime, "")
	h.recordAIUsage(ctx, m.From.ID, domain.AIUsagePhoto, usage, err == nil && text != "")
	if err != nil {
		h.sendFailure(ctx, b, &m, err)
		return
	}
	if strings.TrimSpace(text) == "" {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoUnreadable, textPhotoUnreadableEN, lang))
		return
	}
	if truncated {
		h.send(ctx, b, m.Chat.ID, langText(textPhotoTruncated, textPhotoTruncatedEN, lang))
	}
	file := choice.file
	file.text = text
	h.askAgent(assistant.WithPhotoIntent(ctx, "statement"), b, &m, &file, started)
}

func (h *Handler) recordPhotoIntent(ctx context.Context, token, intent string) {
	requestCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := h.service.RecordPhotoIntent(requestCtx, token, intent); err != nil {
		h.logger.Warn("не удалось учесть действие с фото", "error", err)
	}
}

func (h *Handler) runPhotoIntent(ctx context.Context, b *bot.Bot, choice *photoChoice, intent, caption string, started time.Time) {
	lang := h.language(ctx, choice.message.From.ID)
	m := choice.message
	if !h.media.Sees() {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoUnavailable, textPhotoUnavailableEN, lang))
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	if err := h.service.UpsertUser(requestCtx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textUnavailable, textUnavailableEN, lang))
		return
	}
	if intent == "inspect" || intent == "investments" {
		h.acknowledgeAI(ctx, b, &m)
		release, err := h.photoSlot(requestCtx, b, &m)
		if err != nil {
			h.rejectAIQueue(ctx, b, &m, err)
			return
		}
		defer release()
		data, err := download(requestCtx, b, choice.file.fileID, maxPhotoBytes)
		if err != nil {
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoDownloadFailed, textPhotoDownloadFailedEN, lang))
			return
		}
		if intent == "investments" {
			_ = h.replyInvestmentPhoto(ctx, requestCtx, b, m, data, choice.file.mime, lang)
			return
		}
		ocrCtx, usage := llm.WithUsage(requestCtx)
		text, _, err := h.media.Photo(ocrCtx, data, choice.file.mime, "")
		if photo, ok := assistant.TradeJournalFromPhoto(text); ok {
			text = investmentPhotoText(photo, false, false, lang)
		}
		h.recordAIUsage(ctx, m.From.ID, domain.AIUsagePhoto, usage, err == nil && strings.TrimSpace(text) != "")
		if err != nil {
			h.sendFailure(ctx, b, &m, err)
			return
		}
		if strings.TrimSpace(text) == "" {
			text = langText(textPhotoUnreadable, textPhotoUnreadableEN, lang)
		}
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoNotSaved, textPhotoNotSavedEN, lang)+"\n"+strings.TrimSpace(text))
		return
	}
	if intent == "statement" {
		h.runStatementAll(ctx, b, choice, caption, started)
		return
	}
	prefix := map[string]string{
		"expense": langText(requestPhotoExpense, requestPhotoExpenseEN, lang),
		"income":  langText(requestPhotoIncome, requestPhotoIncomeEN, lang),
		"debt":    langText(requestPhotoDebt, requestPhotoDebtEN, lang),
	}[intent]
	if prefix == "" {
		return
	}
	m.Caption = prefix
	if strings.TrimSpace(caption) != "" {
		m.Caption += langText(requestUserCaption, requestUserCaptionEN, lang) + caption
	}
	h.askAgent(assistant.WithPhotoIntent(ctx, intent), b, &m, &choice.file, started)
}

func (h *Handler) photoSlot(ctx context.Context, b *bot.Bot, m *models.Message) (func(), error) {
	lang := h.language(ctx, m.From.ID)
	if h.queue == nil {
		return func() {}, nil
	}
	return h.queue.enter(ctx, m.From.ID, func() {
		if m.ID > 0 {
			h.send(ctx, b, m.Chat.ID, langText(textAIQueued, textAIQueuedEN, lang))
		}
	})
}

func (h *Handler) emptyReceiptInput() domain.ReceiptInput {
	return domain.ReceiptInput{Currency: "RUB", Date: domain.Date{Time: h.service.Today()}, Participants: []string{"Я"}, NeedsReview: true}
}

func (h *Handler) createReceiptDraft(ctx context.Context, b *bot.Bot, m *models.Message, file *attachment, promptID int, replyModes bool) {
	lang := h.language(ctx, m.From.ID)
	if h.receipts == nil || h.auth == nil || h.panelApp() == "" {
		h.sendReceiptDraftMessage(ctx, b, m.Chat.ID, promptID, langText(textReceiptDraftUnavailable, textReceiptDraftUnavailableEN, lang), nil)
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	if err := h.service.UpsertUser(requestCtx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.sendReceiptDraftMessage(ctx, b, m.Chat.ID, promptID, langText(textUnavailable, textUnavailableEN, lang), nil)
		return
	}
	if file != nil && h.media.Sees() {
		if promptID == 0 {
			h.acknowledgeAI(ctx, b, m)
		} else {
			progressCtx, stopProgress := context.WithTimeout(ctx, 3*time.Second)
			_, err := b.EditMessageText(progressCtx, &bot.EditMessageTextParams{
				ChatID: m.Chat.ID, MessageID: promptID, Text: langText(textReceiptDraftReading, textReceiptDraftReadingEN, lang),
				ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}},
			})
			stopProgress()
			if err != nil {
				h.logger.Warn("не удалось показать чтение чека", "error", err)
			}
		}
	}
	input, photo, fallback := h.readReceiptPhoto(requestCtx, b, m, file, nil)
	saveCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	draft, err := h.receipts.Create(saveCtx, m.From.ID, input)
	if err != nil && errors.Is(err, domain.ErrValidation) {
		fallback = true
		draft, err = h.receipts.Create(saveCtx, m.From.ID, h.emptyReceiptInput())
	}
	if err != nil {
		if errors.Is(err, domain.ErrReceiptLimit) {
			h.sendReceiptDraftMessage(saveCtx, b, m.Chat.ID, promptID, err.Error(), nil)
			return
		}
		h.sendReceiptDraftMessage(saveCtx, b, m.Chat.ID, promptID, langText(textReceiptDraftFailed, textReceiptDraftFailedEN, lang), nil)
		return
	}
	if file != nil && photo == nil {
		if data, downloadErr := download(saveCtx, b, file.fileID, maxPhotoBytes); downloadErr == nil {
			photo = data
		}
	}
	if photo != nil {
		if err := h.receipts.SaveImage(saveCtx, draft.ID, m.From.ID, receiptPhotoMime(file.mime), photo); err != nil {
			h.logger.Warn("не удалось сохранить фото чека", "receipt_id", draft.ID, "error", err)
		}
	}
	text := langText(textReceiptDraftReady, textReceiptDraftReadyEN, lang)
	if fallback {
		text = langText(textReceiptDraftManual, textReceiptDraftManualEN, lang)
	}
	if file != nil && explicitPhotoIntent(m.Caption) == "split" && wantsEqualReceipt(m.Caption) {
		view, err := h.receipts.StartCollaboration(saveCtx, draft.ID, m.From.ID, draft.Revision, domain.ReceiptModeEqual)
		if err == nil {
			h.showReceiptCollaboration(saveCtx, b, m.Chat.ID, m.From.ID, view)
			return
		}
		h.logger.Warn("не удалось выбрать режим чека по подписи", "error", err)
	}
	if replyModes {
		prompt := langText(textReceiptModePrompt, textReceiptModePromptEN, lang)
		if fallback {
			prompt = text + "\n\n" + prompt
		}
		h.sendReceiptModeKeyboard(saveCtx, b, m.From.ID, draft, prompt, file != nil)
		return
	}
	h.sendReceiptModes(saveCtx, b, m, draft, promptID, text)
}

func (h *Handler) readReceiptPhoto(ctx context.Context, b *bot.Bot, m *models.Message, file *attachment, photo []byte) (domain.ReceiptInput, []byte, bool) {
	input := h.emptyReceiptInput()
	fallback := file != nil
	if file != nil && h.media.Sees() {
		release, err := h.photoSlot(ctx, b, m)
		if err == nil {
			defer release()
			if len(photo) == 0 {
				photo, err = download(ctx, b, file.fileID, maxPhotoBytes)
			}
			if err == nil && len(photo) > 0 {
				ocrCtx, usage := llm.WithUsage(ctx)
				extraction, readErr := h.media.Receipt(ocrCtx, photo, file.mime)
				h.recordAIUsage(ctx, m.From.ID, domain.AIUsageReceiptOCR, usage, readErr == nil && !extraction.Unreadable)
				if readErr == nil {
					input = extraction.Input
					if input.Date.IsZero() {
						input.Date = domain.Date{Time: h.service.Today()}
					}
					input.NeedsReview = true
					fallback = !extraction.Complete || extraction.Unreadable
				}
			}
		} else if m.ID > 0 {
			h.rejectAIQueue(ctx, b, m, err)
		}
	}
	return input, photo, fallback
}

func (h *Handler) RunReceiptPhotoImports(ctx context.Context, b *bot.Bot) {
	concurrency := 1
	if h.queue != nil {
		concurrency = max(1, cap(h.queue.slots))
	}
	active := make(chan struct{}, concurrency)
	var jobs sync.WaitGroup
	defer jobs.Wait()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if len(active) == cap(active) {
			continue
		}
		claimCtx, stop := context.WithTimeout(ctx, 5*time.Second)
		job, err := h.receipts.ClaimPhoto(claimCtx)
		stop()
		if errors.Is(err, domain.ErrReceiptNotFound) {
			continue
		}
		if err != nil {
			h.logger.Warn("не удалось получить фото чека", "error", err)
			continue
		}
		active <- struct{}{}
		jobs.Go(func() {
			defer func() { <-active }()
			h.importReceiptPhoto(ctx, b, job)
		})
		if len(active) == cap(active) {
			continue
		}
		batchCtx, stopBatch := context.WithTimeout(ctx, 5*time.Second)
		batch, err := h.receipts.ClaimStatementPhotoBatch(batchCtx)
		stopBatch()
		if err != nil && !errors.Is(err, domain.ErrReceiptNotFound) {
			h.logger.Warn("не удалось получить выписку из очереди", "error", err)
		}
		if err == nil {
			active <- struct{}{}
			jobs.Go(func() {
				defer func() { <-active }()
				h.importStatementBatch(ctx, b, batch)
			})
		}
	}
}

func (h *Handler) importReceiptPhoto(ctx context.Context, b *bot.Bot, job domain.ReceiptPhotoRequest) {
	ctx = assistant.WithLanguage(ctx, h.language(ctx, job.Owner))
	if job.Intent == "statement" {
		h.importStatementPhoto(ctx, b, job)
		return
	}
	if job.Intent == "investments" {
		h.importInvestmentPhoto(ctx, b, job)
		return
	}
	h.recordPhotoIntent(ctx, job.ID, "split")
	m := &models.Message{From: &models.User{ID: job.Owner}, Chat: models.Chat{ID: job.Owner, Type: models.ChatTypePrivate}}
	request, stop := context.WithTimeout(ctx, min(h.timeout, 2*time.Minute))
	input, photo, manual := h.readReceiptPhoto(request, b, m, &attachment{fileID: job.FileID, mime: job.MIME}, job.Image)
	if photo == nil {
		var err error
		photo, err = download(request, b, job.FileID, maxPhotoBytes)
		if err != nil {
			h.logger.Warn("не удалось загрузить фото черновика", "error", withoutURL(err))
		}
	}
	stop()
	save, finish := context.WithTimeout(ctx, 10*time.Second)
	defer finish()
	if err := h.receipts.FinishPhoto(save, job, input, job.MIME, photo, manual); err != nil {
		h.logger.Warn("не удалось сохранить чек с фото", "error", err)
	}
}

func (h *Handler) importStatementBatch(ctx context.Context, b *bot.Bot, batch domain.StatementPhotoBatch) {
	lang := h.language(ctx, batch.Owner)
	ctx = assistant.WithLanguage(ctx, lang)
	m := &models.Message{From: &models.User{ID: batch.Owner}, Chat: models.Chat{ID: batch.Owner, Type: models.ChatTypePrivate}}
	h.send(ctx, b, m.Chat.ID, langText(textStatementProcessing, textStatementProcessingEN, lang))
	request, stop := context.WithTimeout(ctx, min(h.timeout, 2*time.Minute))
	defer stop()
	var photos []string
	ocrFailed := 0
	for _, photo := range batch.Photos {
		ocrCtx, usage := llm.WithUsage(assistant.WithPhotoIntent(request, "statement"))
		text, _, ocrErr := h.media.Photo(ocrCtx, photo.Image, photo.MIME, langText(requestStatementPhoto, requestStatementPhotoEN, lang))
		h.recordAIUsage(ctx, batch.Owner, domain.AIUsagePhoto, usage, ocrErr == nil && text != "")
		if ocrErr != nil || strings.TrimSpace(text) == "" {
			ocrFailed++
			photos = append(photos, "")
			continue
		}
		photos = append(photos, text)
	}
	combined := assistant.CombineStatementPhotos(photos)
	if combined == "" {
		h.logger.Warn("не удалось распознать выписку", "user_id", batch.Owner)
		save, finish := context.WithTimeout(ctx, 10*time.Second)
		defer finish()
		_ = h.receipts.FinishStatementPhotoBatch(save, batch, "failed")
		h.send(ctx, b, m.Chat.ID, langText(textPhotoUnreadable, textPhotoUnreadableEN, lang))
		return
	}
	file := &attachment{mime: "image/jpeg"}
	file.text = combined
	runCtx, runResult := withPhotoRunResult(ctx)
	if batch.AccountID != nil {
		runCtx = assistant.WithChosenAccount(runCtx, *batch.AccountID)
	}
	result := h.askAgent(assistant.WithOCRFailed(assistant.WithPhotoIntent(runCtx, "statement"), ocrFailed), b, m, file, time.Now())
	if result == "" {
		result = "ready"
	}
	save, finish := context.WithTimeout(ctx, 10*time.Second)
	defer finish()
	if err := h.receipts.SaveStatementResult(save, batch.ID, batch.Owner, runResult.text, runResult.editToken, currencyFromText(runResult.text)); err != nil {
		h.logger.Warn("не удалось сохранить результат выписки для панели", "error", err)
	}
	if err := h.receipts.FinishStatementPhotoBatch(save, batch, result); err != nil {
		h.logger.Warn("не удалось завершить выписку", "error", err)
	}
}

func (h *Handler) importInvestmentPhoto(ctx context.Context, b *bot.Bot, job domain.ReceiptPhotoRequest) {
	lang := h.language(ctx, job.Owner)
	ctx = assistant.WithLanguage(ctx, lang)
	m := models.Message{From: &models.User{ID: job.Owner}, Chat: models.Chat{ID: job.Owner, Type: models.ChatTypePrivate}}
	request, stop := context.WithTimeout(ctx, min(h.timeout, 2*time.Minute))
	outcome := "ready"
	resultText := ""
	currency := ""
	if job.AccountID != nil {
		data := job.Image
		var err error
		if len(data) == 0 && job.FileID != "" {
			data, err = download(request, b, job.FileID, maxPhotoBytes)
		}
		var photo assistant.InvestmentPhoto
		if err == nil {
			ocrCtx, usage := llm.WithUsage(request)
			photo, err = h.media.InvestmentPhoto(ocrCtx, data, job.MIME)
			h.recordAIUsage(ctx, job.Owner, domain.AIUsagePhoto, usage, err == nil && len(data) > 0)
		}
		if err != nil {
			h.logger.Warn("не удалось распознать сделку по фото", "user_id", job.Owner, "error", withoutURL(err))
			outcome = "failed"
			resultText = langText(textPhotoUnreadable, textPhotoUnreadableEN, lang)
			h.send(ctx, b, m.Chat.ID, resultText)
		} else {
			resultText, currency = h.saveInvestmentPhotoWithAccount(ctx, b, m, photo, *job.AccountID, lang)
		}
	} else if err := h.replyInvestmentPhoto(ctx, request, b, m, job.Image, job.MIME, lang); err != nil {
		outcome = "failed"
	}
	stop()
	save, finish := context.WithTimeout(ctx, 10*time.Second)
	defer finish()
	if resultText != "" {
		if err := h.receipts.SavePhotoResult(save, job.ID, job.Owner, resultText, "", currency); err != nil {
			h.logger.Warn("не удалось сохранить результат сделки для панели", "error", err)
		}
	}
	if err := h.receipts.FinishIntentPhoto(save, job, outcome); err != nil {
		h.logger.Warn("не удалось завершить сделку по фото", "error", err)
	}
}

func (h *Handler) saveInvestmentPhotoWithAccount(ctx context.Context, b *bot.Bot, m models.Message, photo assistant.InvestmentPhoto, accountID int64, lang string) (string, string) {
	purchase, confirmable := parseInvestmentPhotoPurchase(photo)
	var sale *investmentPhotoSale
	if photo.Kind == "sell" {
		sale, confirmable = parseInvestmentPhotoSale(photo)
	}
	if !confirmable || h.investments == nil {
		text := investmentPhotoText(photo, false, false, lang)
		if strings.TrimSpace(text) == "" {
			text = langText(textPhotoUnreadable, textPhotoUnreadableEN, lang)
		}
		message := langText(textPhotoNotSaved, textPhotoNotSavedEN, lang) + "\n" + text
		h.sendWithMenu(ctx, b, m.Chat.ID, message)
		return message, ""
	}
	if photo.Date != "" {
		date, err := h.investments.ParseDate(photo.Date)
		if err != nil {
			message := langText(textPhotoTradeDateUnreadable, textPhotoTradeDateUnreadableEN, lang)
			h.sendWithMenu(ctx, b, m.Chat.ID, message)
			return message, ""
		}
		if sale != nil {
			sale.soldAt = date
		} else {
			purchase.boughtAt = date
		}
	}
	account := accountID
	if sale != nil {
		sale.account = &account
	} else {
		purchase.account = &account
	}
	pending := &pendingInvestPhoto{userID: m.From.ID, chatID: m.Chat.ID, purchase: purchase, sale: sale, processing: true}
	currency := ""
	if sale != nil {
		currency = string(sale.currency)
	} else {
		currency = string(purchase.costCurrency)
	}
	message := h.completeInvestmentPhotoTrade(ctx, b, pending, "")
	h.sendWithMenu(ctx, b, m.Chat.ID, message)
	return message, currency
}

func (h *Handler) replyInvestmentPhoto(ctx, request context.Context, b *bot.Bot, m models.Message, data []byte, mime, lang string) error {
	ocrCtx, usage := llm.WithUsage(request)
	photo, err := h.media.InvestmentPhoto(ocrCtx, data, mime)
	text := investmentPhotoText(photo, false, false, lang)
	h.recordAIUsage(ctx, m.From.ID, domain.AIUsagePhoto, usage, err == nil && strings.TrimSpace(text) != "")
	if err != nil {
		h.sendFailure(ctx, b, &m, err)
		return err
	}
	h.sendInvestmentPhoto(request, b, m, photo)
	return nil
}

func (h *Handler) importStatementPhoto(ctx context.Context, b *bot.Bot, job domain.ReceiptPhotoRequest) {
	lang := h.language(ctx, job.Owner)
	ctx = assistant.WithLanguage(ctx, lang)
	m := &models.Message{From: &models.User{ID: job.Owner}, Chat: models.Chat{ID: job.Owner, Type: models.ChatTypePrivate}}
	h.send(ctx, b, m.Chat.ID, langText(textStatementProcessing, textStatementProcessingEN, lang))
	request, stop := context.WithTimeout(ctx, min(h.timeout, 2*time.Minute))
	var data []byte
	var err error
	if len(job.Image) > 0 {
		data = job.Image
	} else if job.FileID != "" {
		data, err = download(request, b, job.FileID, maxPhotoBytes)
		if err != nil {
			h.logger.Warn("не удалось скачать фото выписки", "error", withoutURL(err))
		}
	}
	if err != nil || len(data) == 0 {
		stop()
		save, finish := context.WithTimeout(ctx, 10*time.Second)
		defer finish()
		_ = h.receipts.FinishIntentPhoto(save, job, "failed")
		return
	}
	ocrCtx, usage := llm.WithUsage(assistant.WithPhotoIntent(request, "statement"))
	text, _, ocrErr := h.media.Photo(ocrCtx, data, job.MIME, langText(requestStatementPhoto, requestStatementPhotoEN, lang))
	h.recordAIUsage(ctx, job.Owner, domain.AIUsagePhoto, usage, ocrErr == nil && text != "")
	if ocrErr != nil {
		h.logger.Warn("не удалось распознать выписку", "error", ocrErr)
		stop()
		save, finish := context.WithTimeout(ctx, 10*time.Second)
		defer finish()
		_ = h.receipts.FinishIntentPhoto(save, job, "failed")
		return
	}
	if strings.TrimSpace(text) == "" {
		stop()
		save, finish := context.WithTimeout(ctx, 10*time.Second)
		defer finish()
		_ = h.receipts.FinishIntentPhoto(save, job, "failed")
		return
	}
	file := &attachment{fileID: job.FileID, mime: job.MIME}
	file.text = text
	runCtx, runResult := withPhotoRunResult(ctx)
	if job.AccountID != nil {
		runCtx = assistant.WithChosenAccount(runCtx, *job.AccountID)
	}
	result := h.askAgent(assistant.WithPhotoIntent(runCtx, "statement"), b, m, file, time.Now())
	stop()
	save, finish := context.WithTimeout(ctx, 10*time.Second)
	defer finish()
	if result == "" {
		result = "ready"
	}
	if err := h.receipts.SavePhotoResult(save, job.ID, job.Owner, runResult.text, runResult.editToken, currencyFromText(runResult.text)); err != nil {
		h.logger.Warn("не удалось сохранить результат выписки для панели", "error", err)
	}
	if err := h.receipts.FinishIntentPhoto(save, job, result); err != nil {
		h.logger.Warn("не удалось завершить выписку", "error", err)
	}
}

var equalSplitCaption = regexp.MustCompile(`(^|[^\p{L}])(?:поровну|пополам)($|[^\p{L}])`)
var negatedEqualSplitCaption = regexp.MustCompile(`(^|[^\p{L}])не\s+(?:поровну|пополам)($|[^\p{L}])`)

func wantsEqualReceipt(caption string) bool {
	caption = strings.ToLower(caption)
	return equalSplitCaption.MatchString(caption) && !negatedEqualSplitCaption.MatchString(caption)
}

func (h *Handler) sendReceiptEditor(ctx context.Context, b *bot.Bot, m *models.Message, id, text string) {
	h.sendPanel(ctx, b, m.Chat.ID, text, h.receiptApp(id))
}

func (h *Handler) receiptResult(ctx context.Context, b *bot.Bot, m *models.Message, id string) {
	lang := h.language(ctx, m.From.ID)
	slot := 0
	if target, generation, participant, ok := parseReceiptInviteTarget(id); ok && m.Chat.Type == models.ChatTypePrivate && m.Chat.ID == m.From.ID {
		id, slot = target, participant
		ctx = receipt.WithCollaborationGeneration(ctx, generation)
	}
	if h.receipts == nil || !receipt.ValidID(id) {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textReceiptNotFound, textReceiptNotFoundEN, lang))
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	if h.receiptCollaborationResult(requestCtx, b, m, id, slot) {
		return
	}
	if slot != 0 {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textReceiptForwardAccess, textReceiptForwardAccessEN, lang))
		return
	}
	draft, err := h.receipts.Get(requestCtx, id, m.From.ID)
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textReceiptNotYours, textReceiptNotYoursEN, lang))
		return
	}
	if draft.Status != domain.ReceiptStatusCommitted || draft.Result == nil {
		if h.auth == nil || h.panelApp() == "" {
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textReceiptUnconfirmed, textReceiptUnconfirmedEN, lang))
			return
		}
		h.sendReceiptEditor(ctx, b, m, id, langText(textReceiptCheckShares, textReceiptCheckSharesEN, lang))
		return
	}
	var ids []int64
	var lines []string
	for _, d := range draft.Result.Debts {
		ids = append(ids, d.ID)
		lines = append(lines, d.Counterparty+" — "+debtSum(d, lang))
	}
	if len(ids) == 0 {
		h.sendWithMenu(ctx, b, m.Chat.ID, langText(textReceiptSavedNoDebts, textReceiptSavedNoDebtsEN, lang))
		return
	}
	h.sendWithMenu(ctx, b, m.Chat.ID, fmt.Sprintf(langText(textReceiptSeparateDebts, textReceiptSeparateDebtsEN, lang), strings.Join(lines, "\n")))
	h.offerInvites(requestCtx, b, m.Chat.ID, m.From.ID, ids)
}

func receiptPhotoMime(mime string) string {
	if mime == "image/png" {
		return mime
	}
	return "image/jpeg"
}

var statementCurrencyCodes = []string{"USD", "EUR", "GEL", "RUB", "RUR", "KZT", "UZS", "AMD", "GBP", "CHF", "JPY", "TRY", "CNY", "AED", "THB", "BYN", "RSD", "AZN", "CAD", "AUD", "PLN", "CZK", "ILS", "INR", "KRW", "HKD", "SGD"}

func currencyFromText(text string) string {
	upper := strings.ToUpper(text)
	for _, code := range statementCurrencyCodes {
		if strings.Contains(upper, code) {
			return code
		}
	}
	return ""
}
