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
	actionNone          menuAction = ""
	actionStart         menuAction = "start"
	actionBudget        menuAction = "budget"
	actionCapital       menuAction = "capital"
	actionPortfolio     menuAction = "portfolio"
	actionStocks        menuAction = "stocks"
	actionCrypto        menuAction = "crypto"
	actionRecent        menuAction = "recent"
	actionDeposits      menuAction = "deposits"
	actionWealth        menuAction = "wealth"
	actionPanel         menuAction = "panel"
	actionTratKotPanel  menuAction = "panel_tratkot"
	actionSpendCatPanel menuAction = "panel_spendcat"
	actionDebts         menuAction = "debts"
	actionCredits       menuAction = "credits"
	actionMenu          menuAction = "menu"
	actionBack          menuAction = "back"
	actionFeedback      menuAction = "feedback"
	actionReceipt       menuAction = "receipt"
	actionDigest        menuAction = "digest"

	actionDebtNew      menuAction = "debt_new"
	actionDebtOwed     menuAction = "debt_owed"
	actionDebtOwe      menuAction = "debt_owe"
	actionDebtSplit    menuAction = "debt_split"
	actionDebtItems    menuAction = "debt_items"
	actionDebtRepay    menuAction = "debt_repay"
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

func menuKeyboard(lang string) models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: langText(buttonBudget, buttonBudgetEN, lang)}, {Text: langText(buttonWealth, buttonWealthEN, lang)}},
			{{Text: langText(buttonDebts, buttonDebtsEN, lang)}, {Text: langText(buttonHelp, buttonHelpEN, lang)}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func (h *Handler) feedbackLabel(ctx context.Context, userID int64, lang string) string {
	if !h.auth.IsAdmin(userID) || h.feedback == nil {
		return langText(buttonFeedbackInvite, buttonFeedbackInviteEN, lang)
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
func wealthKeyboard(lang string) models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: langText(buttonCapital, buttonCapitalEN, lang)}, {Text: langText(buttonDeposits, buttonDepositsEN, lang)}},
			{{Text: langText(buttonStocks, buttonStocksEN, lang)}, {Text: langText(buttonCrypto, buttonCryptoEN, lang)}},
			{{Text: langText(buttonBack, buttonBackEN, lang)}, {Text: langText(buttonCredits, buttonCreditsEN, lang)}},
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
	case buttonBudget, buttonBudgetEN:
		return actionBudget
	case buttonCapital, buttonCapitalEN:
		return actionCapital
	case buttonWealth, buttonWealthEN:
		return actionWealth
	case buttonDeposits, buttonDepositsEN:
		return actionDeposits
	case buttonStocks, buttonStocksEN:
		return actionStocks
	case buttonCrypto, buttonCryptoEN:
		return actionCrypto
	case buttonPanel:
		return actionPanel
	case buttonDebts, buttonDebtsOld, buttonDebtsEN:
		return actionDebts
	case buttonCredits, buttonCreditsEN:
		return actionCredits
	case buttonFeedback:
		return actionFeedback
	case buttonHelp, buttonHelpEN:
		return actionStart
	case buttonBack, buttonBackEN:
		return actionBack
	case buttonDebtNew, buttonDebtNewEN:
		return actionDebtNew
	case buttonDebtOwed, buttonDebtOwedEN:
		return actionDebtOwed
	case buttonDebtOwe, buttonDebtOweEN:
		return actionDebtOwe
	case buttonDebtSplit:
		return actionDebtSplit
	case buttonDebtItems, buttonNewReceipt, buttonNewReceiptEN:
		return actionDebtItems
	case buttonDebtRepay, buttonDebtRepayEN:
		return actionDebtRepay
	case buttonDebtRepaidMe, buttonDebtRepaidMeEN:
		return actionDebtRepaidMe
	case buttonDebtRepaidI, buttonDebtRepaidIEN:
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
		if len(fields) == 2 {
			switch fields[1] {
			case "panel_tratkot":
				return actionTratKotPanel
			case "panel_spendcat":
				return actionSpendCatPanel
			}
		}
		if len(fields) > 1 && (fields[1] == "panel" || fields[1] == "web") {
			return actionPanel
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
	lang := h.language(ctx, userID)
	if (action == actionStart || action == actionMenu) && h.panelApp() != "" {
		h.setMainMenuButton(ctx, b, chatID)
	}
	if action == actionPanel || action == actionTratKotPanel || action == actionSpendCatPanel {
		app, title, button := h.panelApp(), textPanelTitle, textPanelButton
		if app != "" && action == actionTratKotPanel {
			app = "https://tratkot.ward-hub.com/app"
		} else if app != "" && action == actionSpendCatPanel {
			app, title, button = "https://spendcat.ward-hub.com/app", textSpendCatPanelTitle, textSpendCatPanelButton
		}
		h.sendNamedPanel(ctx, b, chatID, title, app, button)
		return
	}
	if action == actionDebts {
		h.sendDebts(ctx, b, chatID, userID)
		return
	}
	if action == actionCredits {
		h.sendCredits(ctx, b, chatID, userID)
		return
	}
	if action == actionDigest {
		h.sendWeeklyDigest(ctx, b, chatID, userID)
		return
	}
	if action == actionBack {
		h.sendWithMenu(ctx, b, chatID, langText(textBack, textBackEN, lang))
		return
	}
	if action == actionBudget && h.investments != nil {
		h.sendBudget(ctx, b, chatID, userID)
		return
	}
	if action == actionWealth {
		if h.investments == nil {
			h.send(ctx, b, chatID, langText(textSectionUnavailable, textSectionUnavailableEN, lang))
			return
		}
		go func() {
			warmCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			if _, _, err := h.investments.CapitalForUser(warmCtx, userID, h.service); err != nil {
				h.logger.Warn("не удалось заранее посчитать капитал", "user_id", userID, "error", err)
			}
		}()
		h.sendKeyboardMessage(ctx, b, chatID, langText(textWealthMenu, textWealthMenuEN, lang), models.ParseModeHTML, wealthKeyboard(lang))
		return
	}
	if action == actionMenu {
		h.sendWithMenu(ctx, b, chatID, langText(textMenuRestored, textMenuRestoredEN, lang))
		return
	}
	started := time.Now()
	text, err := h.menuText(ctx, userID, action)
	h.logger.Info("экран меню", "user_id", userID, "action", action, "ms", time.Since(started).Milliseconds(), "error", errText(err))
	if err != nil {
		h.logger.Error("не удалось подготовить ответ меню", "error", err, "user_id", userID, "action", action)
		h.sendWithMenu(ctx, b, chatID, langText(textMenuFailed, textMenuFailedEN, lang))
		return
	}
	mode := models.ParseMode("")
	if action != actionCapital {
		mode = models.ParseModeHTML
	}
	if h.investments != nil && inWealth(action) {
		h.sendKeyboardMessage(ctx, b, chatID, text, mode, wealthKeyboard(lang))
		return
	}
	h.sendMenuMessage(ctx, b, chatID, lang, text, mode)
}

// inWealth — разделы «Капитала»: после ответа остаётся его клавиатура.
func inWealth(action menuAction) bool {
	return action == actionCapital || action == actionDeposits || action == actionStocks || action == actionCrypto || action == actionCredits
}

func (h *Handler) menuText(ctx context.Context, userID int64, action menuAction) (string, error) {
	lang := h.language(ctx, userID)
	if action == actionStart {
		return h.greetingText(lang), nil
	}
	if action == actionRecent {
		return h.recentText(ctx, userID, true)
	}
	if action == actionDebts {
		text, _, err := h.debtsScreen(ctx, userID)
		return text, err
	}
	if h.investments == nil {
		return langText(textSectionUnavailable, textSectionUnavailableEN, lang), nil
	}
	switch action {
	case actionBudget:
		return h.budgetScreen(ctx, userID)
	case actionCapital:
		worth, accounts, err := h.investments.CapitalForUser(ctx, userID, h.service)
		if err != nil {
			return "", err
		}
		return formatNetWorth(worth, accounts.Items, lang), nil
	case actionPortfolio, actionStocks, actionCrypto:
		portfolio, err := h.investments.Portfolio(ctx, &userID)
		if err != nil {
			return "", err
		}
		return formatPortfolio(portfolio, action, h.service.Today().Location(), lang), nil
	case actionDeposits:
		deposits, err := h.investments.ListDeposits(ctx, &userID)
		if err != nil {
			return "", err
		}
		return formatDeposits(deposits, lang), nil
	}
	return h.greetingText(lang), nil
}
