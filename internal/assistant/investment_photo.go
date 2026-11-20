package assistant

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
)

type InvestmentPhoto struct {
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	Paid      string `json:"paid"`
	Received  string `json:"received"`
	Date      string `json:"date"`
	UnitPrice string `json:"unit_price"`
	Fee       string `json:"fee"`
	Contract  string `json:"contract"`
	Direction string `json:"direction"`
	CashFlow  string `json:"cash_flow"`
	Position  string `json:"position"`
	Balances  []struct {
		Ticker   string `json:"ticker"`
		Quantity string `json:"quantity"`
		Value    string `json:"value"`
	} `json:"balances"`
}

const photoDecimal = `[0-9]{1,24}([.,][0-9]{1,18})?`
const photoTicker = `[A-Za-z0-9][A-Za-z0-9._-]{0,19}`

var (
	readInvestmentPhotoPrompt = mustRender("read_investment_photo.tmpl")
	photoQuantityPattern      = regexp.MustCompile(`^` + photoDecimal + `$`)
	photoTickerPattern        = regexp.MustCompile(`^` + photoTicker + `$`)
	photoAmountPattern        = regexp.MustCompile(`^\+?` + photoDecimal + ` (` + photoTicker + `|[₽$€₾£¥])$`)
	photoDatePattern          = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	photoCashFlowPattern      = regexp.MustCompile(`^[+-]?` + photoDecimal + ` ` + photoTicker + `$`)
	photoPositionPattern      = regexp.MustCompile(`^[+-]?` + photoDecimal + `$`)
	photoJournalKind          = regexp.MustCompile(`"kind"\s*:\s*"journal"`)
)

func (m *Media) InvestmentPhoto(ctx context.Context, image []byte, mime string) (InvestmentPhoto, error) {
	answer, err := m.readImage(ctx, image, mime, readInvestmentPhotoPrompt)
	if err != nil {
		return InvestmentPhoto{}, err
	}
	if len(answer.ToolCalls) != 0 {
		return InvestmentPhoto{}, nil
	}
	return parseInvestmentPhoto(strings.TrimSpace(thinking.ReplaceAllString(answer.Content, ""))), nil
}

func TradeJournalFromPhoto(text string) (InvestmentPhoto, bool) {
	_, body, found := strings.Cut(text, photoMarker)
	if !found || !strings.HasPrefix(body, "{") && !strings.HasPrefix(body, "```json\n") {
		return InvestmentPhoto{}, false
	}
	photo := parseInvestmentPhoto(body)
	if photo.Kind != "journal" {
		return InvestmentPhoto{}, photo.Kind == "" && photoJournalKind.MatchString(body)
	}
	return photo, true
}

func parseInvestmentPhoto(text string) InvestmentPhoto {
	var photo InvestmentPhoto
	if len(text) > 8<<10 {
		return InvestmentPhoto{}
	}
	text = investmentPhotoJSONObject(text)
	if text == "" || uniqueJSONKeys(text) != nil || json.Unmarshal([]byte(text), &photo) != nil {
		return InvestmentPhoto{}
	}
	photo.UnitPrice = investmentPhotoField(photo.UnitPrice, photoAmountPattern)
	if photo.Kind == "journal" {
		photo.Contract = investmentPhotoField(photo.Contract, photoTickerPattern)
		photo.Direction = strings.ToLower(strings.TrimSpace(photo.Direction))
		photo.CashFlow = investmentPhotoField(photo.CashFlow, photoCashFlowPattern)
		photo.Position = investmentPhotoField(photo.Position, photoPositionPattern)
		return photo
	}
	photo.Paid = investmentPhotoField(photo.Paid, photoAmountPattern)
	photo.Received = investmentPhotoField(photo.Received, photoAmountPattern)
	photo.Paid = strings.TrimPrefix(photo.Paid, "+")
	photo.Received = strings.TrimPrefix(photo.Received, "+")
	photo.Date = investmentPhotoField(photo.Date, photoDatePattern)
	photo.Fee = investmentPhotoField(photo.Fee, photoAmountPattern)
	photo.Balances = photo.Balances[:min(len(photo.Balances), 20)]
	for i := range photo.Balances {
		item := &photo.Balances[i]
		item.Ticker = investmentPhotoField(item.Ticker, photoTickerPattern)
		item.Quantity = investmentPhotoField(item.Quantity, photoQuantityPattern)
		item.Value = investmentPhotoField(item.Value, photoAmountPattern)
	}
	return photo
}

func investmentPhotoJSONObject(text string) string {
	start := strings.IndexByte(text, '{')
	if start < 0 {
		return ""
	}
	depth := 0
	inString, escaped := false, false
	for i := start; i < len(text); i++ {
		switch r := text[i]; {
		case inString && escaped:
			escaped = false
		case inString && r == '\\':
			escaped = true
		case r == '"':
			inString = !inString
		case !inString && r == '{':
			depth++
		case !inString && r == '}':
			depth--
			if depth == 0 {
				return text[start : i+1]
			}
		}
	}
	return ""
}

func investmentPhotoField(value string, pattern *regexp.Regexp) string {
	value = strings.TrimSpace(value)
	if !pattern.MatchString(value) {
		return ""
	}
	return value
}
