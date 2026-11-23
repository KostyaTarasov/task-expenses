package telegram

import (
	"fmt"
	"html"
	"strings"

	"github.com/go-telegram/bot/models"
)

func richDebtsHTML(text string, rows [][]models.InlineKeyboardButton) string {
	var out strings.Builder
	out.WriteString(text)
	for _, row := range rows {
		if len(row) == 1 && row[0].CallbackData == cbDebtsDivider {
			out.WriteString("\n\n")
			out.WriteString(html.EscapeString(row[0].Text))
			continue
		}
		if len(row) == 1 {
			out.WriteString("\n<tg-button-row>")
		} else {
			out.WriteString("\n<tg-button-row align=\"right\">")
		}
		for _, btn := range row {
			out.WriteString(richDebtButton(btn))
		}
		out.WriteString("</tg-button-row>")
	}
	return out.String()
}

func richDebtButton(btn models.InlineKeyboardButton) string {
	style := btn.Style
	if btn.Text == buttonDebtCancelSmall {
		style = "link"
	}
	styleAttr := ""
	switch style {
	case "primary", "danger", "success", "link":
		styleAttr = fmt.Sprintf(` style="%s"`, style)
	}
	kind, attr, value := "callback_data", "data", btn.CallbackData
	switch {
	case btn.CopyText != nil:
		kind, attr, value = "copy_text", "text", btn.CopyText.Text
	case btn.WebApp != nil:
		kind, attr, value = "web_app", "url", btn.WebApp.URL
	case btn.URL != "":
		kind, attr, value = "url", "url", btn.URL
	}
	return fmt.Sprintf(`<tg-button type="%s"%s %s="%s">%s</tg-button>`, kind, styleAttr, attr, html.EscapeString(value), html.EscapeString(btn.Text))
}
