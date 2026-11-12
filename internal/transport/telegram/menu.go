package telegram

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type menuAction string

const (
	actionNone      menuAction = ""
	actionStart     menuAction = "start"
	actionBudget    menuAction = "budget"
	actionCapital   menuAction = "capital"
	actionPortfolio menuAction = "portfolio"
	actionStocks    menuAction = "stocks"
	actionCrypto    menuAction = "crypto"
	actionRecent    menuAction = "recent"
	actionDeposits  menuAction = "deposits"
	actionWealth    menuAction = "wealth"
	actionPanel     menuAction = "panel"
	actionWebPanel  menuAction = "web_panel"
	actionDebts     menuAction = "debts"
	actionCredits   menuAction = "credits"
	actionMenu      menuAction = "menu"
	actionBack      menuAction = "back"
	actionFeedback  menuAction = "feedback"
	actionReceipt   menuAction = "receipt"
	actionDigest    menuAction = "digest"

	actionDebtNew      menuAction = "debt_new"
	actionDebtOwed     menuAction = "debt_owed"
	actionDebtOwe      menuAction = "debt_owe"
	actionDebtSplit    menuAction = "debt_split"
	actionDebtItems    menuAction = "debt_items"
	actionDebtRepaidMe menuAction = "debt_repaid_me"
	actionDebtRepaidI  menuAction = "debt_repaid_i"
)

func (h *Handler) WithMenu(investments *invest.Service) *Handler {
	h.investments = investments
	return h
}

func (h *Handler) WithDebts(debts *debt.Service) *Handler {
	h.debts = debts
	return h
}

func (h *Handler) WithCredits(credits *credit.Service) *Handler {
	h.credits = credits
	return h
}

func menuKeyboard() models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: buttonBudget}, {Text: buttonWealth}},
			{{Text: buttonDebts}, {Text: buttonHelp}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func (h *Handler) feedbackLabel(ctx context.Context, userID int64) string {
	if !h.auth.IsAdmin(userID) || h.feedback == nil {
		return buttonFeedbackInvite
	}
	countCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	count, err := h.feedback.CountNew(countCtx)
	if err != nil {
		h.logger.Warn("не удалось обновить счётчик предложений", "error", err)
		return buttonFeedbackAdmin
	}
	return fmt.Sprintf("%s (%d)", buttonFeedbackAdmin, count)
}

// wealthKeyboard — раздел «Капитал»: остаётся на экране, пока не нажата «Назад».
func wealthKeyboard() models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: buttonCapital}, {Text: buttonDeposits}},
			{{Text: buttonStocks}, {Text: buttonCrypto}},
			{{Text: buttonBack}, {Text: buttonCredits}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func actionFor(text string) menuAction {
	if suffix, ok := strings.CutPrefix(strings.TrimSpace(text), buttonFeedback+" ("); ok {
		if digits, closed := strings.CutSuffix(suffix, ")"); closed && len(digits) > 0 && len(digits) <= 19 && strings.Trim(digits, "0123456789") == "" {
			return actionFeedback
		}
	}
	switch strings.TrimSpace(text) {
	case buttonBudget:
		return actionBudget
	case buttonCapital:
		return actionCapital
	case buttonWealth:
		return actionWealth
	case buttonDeposits:
		return actionDeposits
	case buttonStocks:
		return actionStocks
	case buttonCrypto:
		return actionCrypto
	case buttonPanel:
		return actionPanel
	case buttonDebts, buttonDebtsOld:
		return actionDebts
	case buttonCredits:
		return actionCredits
	case buttonFeedback:
		return actionFeedback
	case buttonHelp:
		return actionStart
	case buttonBack:
		return actionBack
	case buttonDebtNew:
		return actionDebtNew
	case buttonDebtOwed:
		return actionDebtOwed
	case buttonDebtOwe:
		return actionDebtOwe
	case buttonDebtSplit:
		return actionDebtSplit
	case buttonDebtItems:
		return actionDebtItems
	case buttonDebtRepaidMe:
		return actionDebtRepaidMe
	case buttonDebtRepaidI:
		return actionDebtRepaidI
	}
	if action, ok := legacyButtons[strings.TrimSpace(text)]; ok {
		return action
	}
	fields := strings.Fields(strings.ToLower(text))
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return actionNone
	}
	command := strings.TrimPrefix(strings.SplitN(fields[0], "@", 2)[0], "/")
	switch command {
	case "start":
		if len(fields) > 1 && fields[1] == "panel" {
			return actionPanel
		}
		if len(fields) > 1 && fields[1] == "web" {
			return actionWebPanel
		}
		if len(fields) > 1 && fields[1] == "feedback" {
			return actionFeedback
		}
		return actionStart
	case "help":
		return actionStart
	case "menu":
		return actionMenu
	case "budget":
		return actionBudget
	case "capital":
		return actionCapital
	case "portfolio":
		return actionPortfolio
	case "stocks":
		return actionStocks
	case "crypto":
		return actionCrypto
	case "recent":
		return actionRecent
	case "wealth", "invest", "investments":
		return actionWealth
	case "deposits":
		return actionDeposits
	case "panel":
		return actionPanel
	case "debts":
		return actionDebts
	case "credits":
		return actionCredits
	case "feedback":
		return actionFeedback
	case "split", "receipt":
		return actionReceipt
	case "digest", "week":
		return actionDigest
	}
	return actionNone
}

func (h *Handler) runMenu(ctx context.Context, b *bot.Bot, chatID, userID int64, action menuAction) {
	if app := h.panelApp(); app != "" && (action == actionStart || action == actionMenu) {
		if _, err := b.SetChatMenuButton(ctx, &bot.SetChatMenuButtonParams{ChatID: chatID, MenuButton: models.MenuButtonWebApp{Type: models.MenuButtonTypeWebApp, Text: PanelButton, WebApp: models.WebAppInfo{URL: app}}}); err != nil {
			h.logger.Warn("не удалось поставить кнопку веб-панели в чате", "error", err, "chat_id", chatID)
		}
	}
	if action == actionPanel || action == actionWebPanel {
		text, link := h.panelLink(ctx, userID)
		app := h.panelApp()
		if action == actionWebPanel {
			app = ""
		}
		h.sendPanel(ctx, b, chatID, text, link, app)
		return
	}
	if action == actionDebts {
		h.sendDebts(ctx, b, chatID, userID)
		return
	}
	if action == actionDigest {
		h.sendWeeklyDigest(ctx, b, chatID, userID)
		return
	}
	if action == actionBack {
		h.sendWithMenu(ctx, b, chatID, textBack)
		return
	}
	if action == actionBudget && h.investments != nil {
		h.sendBudget(ctx, b, chatID, userID)
		return
	}
	if action == actionWealth {
		if h.investments == nil {
			h.send(ctx, b, chatID, textSectionUnavailable)
			return
		}
		go h.investments.CapitalForUser(context.WithoutCancel(ctx), userID, h.service)
		h.sendKeyboardMessage(ctx, b, chatID, textWealthMenu, models.ParseModeHTML, wealthKeyboard())
		return
	}
	if action == actionMenu {
		h.sendWithMenu(ctx, b, chatID, textMenuRestored)
		return
	}
	started := time.Now()
	text, err := h.menuText(ctx, userID, action)
	// Время подготовки экрана: по нему видно, что тормозит — база или внешние котировки.
	h.logger.Info("экран меню", "user_id", userID, "action", action, "ms", time.Since(started).Milliseconds(), "error", errText(err))
	if err != nil {
		h.logger.Error("не удалось подготовить ответ меню", "error", err, "user_id", userID, "action", action)
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	mode := models.ParseMode("")
	if action != actionCapital {
		mode = models.ParseModeHTML
	}
	if h.investments != nil && inWealth(action) {
		h.sendKeyboardMessage(ctx, b, chatID, text, mode, wealthKeyboard())
		return
	}
	h.sendMenuMessage(ctx, b, chatID, text, mode)
}

// inWealth — разделы «Капитала»: после ответа остаётся его клавиатура.
func inWealth(action menuAction) bool {
	return action == actionCapital || action == actionDeposits || action == actionStocks || action == actionCrypto || action == actionCredits
}

func (h *Handler) menuText(ctx context.Context, userID int64, action menuAction) (string, error) {
	if action == actionStart {
		return h.greetingText(), nil
	}
	if action == actionRecent {
		return h.recentText(ctx, userID, true)
	}
	if action == actionDebts {
		text, _, err := h.debtsScreen(ctx, userID)
		return text, err
	}
	if action == actionCredits {
		if h.credits == nil {
			return textSectionUnavailable, nil
		}
		credits, err := h.credits.List(ctx, userID, true)
		if err != nil {
			return "", err
		}
		return formatCredits(credits, h.service.Today()), nil
	}
	if h.investments == nil {
		return textSectionUnavailable, nil
	}
	switch action {
	case actionBudget:
		return h.budgetScreen(ctx, userID)
	case actionCapital:
		worth, accounts, err := h.investments.CapitalForUser(ctx, userID, h.service)
		if err != nil {
			return "", err
		}
		return formatNetWorth(worth, accounts.Items), nil
	case actionPortfolio, actionStocks, actionCrypto:
		portfolio, err := h.investments.Portfolio(ctx, &userID)
		if err != nil {
			return "", err
		}
		return formatPortfolio(portfolio, action, h.service.Today().Location()), nil
	case actionDeposits:
		deposits, err := h.investments.ListDeposits(ctx, &userID)
		if err != nil {
			return "", err
		}
		return formatDeposits(deposits), nil
	}
	return h.greetingText(), nil
}
