package telegram

import (
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/assistant"
)

func investmentPhotoText(photo assistant.InvestmentPhoto) string {
	switch photo.Kind {
	case "journal":
		lines := []string{textPhotoTradeJournal}
		direction := ""
		switch photo.Direction {
		case "buy":
			direction = "Buy"
		case "sell":
			direction = "Sell"
		}
		for _, field := range [][2]string{
			{textPhotoTradeContract, photo.Contract},
			{textPhotoTradeDirection, direction},
			{textPhotoTradeCashFlow, photo.CashFlow},
			{textPhotoTradePosition, photo.Position},
			{textPhotoTradeExecution, photo.UnitPrice},
		} {
			if field[1] != "" {
				lines = append(lines, field[0]+" — "+field[1])
			}
		}
		asset := textPhotoCoins
		if _, currency, ok := strings.Cut(photo.UnitPrice, " "); ok {
			if base, found := strings.CutSuffix(photo.Contract, currency); found && base != "" {
				asset = base
			}
		}
		return strings.Join(append(lines, "", fmt.Sprintf(textPhotoTradeJournalCheck, asset)), "\n")
	case "balances":
		lines := []string{textPhotoBalances}
		for _, item := range photo.Balances {
			if item.Ticker == "" || item.Quantity == "" && item.Value == "" {
				continue
			}
			line := item.Ticker
			for _, value := range []string{item.Quantity, item.Value} {
				if value != "" {
					line += " · " + value
				}
			}
			lines = append(lines, line)
		}
		if len(lines) > 1 {
			return strings.Join(lines, "\n")
		}
	case "buy", "sell":
		if photo.Paid == "" && photo.Received == "" && photo.UnitPrice == "" && photo.Fee == "" {
			return ""
		}
		side := textPhotoBuy
		if photo.Kind == "sell" {
			side = textPhotoSell
		}
		status, next := textPhotoTradeUnknown, textPhotoTradeCheck
		switch photo.Status {
		case "preview":
			status = textPhotoTradePreview
		case "pending":
			status = textPhotoTradePending
		case "filled":
			status, next = textPhotoTradeFilled, textPhotoTradeRecord
		case "closed":
			status, next = textPhotoTradeClosed, ""
		}
		lines := []string{side + " · " + status}
		for _, field := range [][2]string{
			{textPhotoTradePaid, photo.Paid},
			{textPhotoTradeReceived, photo.Received},
			{textPhotoTradeUnitPrice, photo.UnitPrice},
			{textPhotoTradeFee, photo.Fee},
		} {
			if field[1] != "" {
				lines = append(lines, field[0]+" — "+field[1])
			}
		}
		if next != "" {
			lines = append(lines, "", next)
		}
		return strings.Join(lines, "\n")
	}
	return ""
}
