package telegram

import (
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/assistant"
)

func investmentPhotoText(photo assistant.InvestmentPhoto) string {
	switch photo.Kind {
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
