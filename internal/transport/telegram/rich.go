package telegram

import (
	"context"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func richReport(text string) string {
	text, pre, hasPre := strings.Cut(text, "<pre>")
	var out strings.Builder
	var rows []string
	flush := func() {
		if len(rows) > 0 {
			out.WriteString("<table striped>" + strings.Join(rows, "") + "</table>")
			rows = nil
		}
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			continue
		}
		label, value, ok := strings.Cut(line, ": ")
		if !ok {
			flush()
			out.WriteString("<p>" + line + "</p>")
			continue
		}
		rows = append(rows, "<tr><td>"+label+"</td><td align=\"right\">"+value+"</td></tr>")
	}
	flush()
	if hasPre {
		out.WriteString("<pre>" + pre)
	}
	return out.String()
}

func (h *Handler) sendRichReport(ctx context.Context, b *bot.Bot, chatID int64, text string, markup models.ReplyMarkup) bool {
	_, err := b.SendRichMessage(ctx, &bot.SendRichMessageParams{ChatID: chatID, RichMessage: models.InputRichMessage{HTML: richReport(text)}, ReplyMarkup: markup})
	if err != nil {
		h.logger.Warn("Telegram не принял отчёт таблицей, отправляю обычным текстом", "error", err)
	}
	return err == nil
}
