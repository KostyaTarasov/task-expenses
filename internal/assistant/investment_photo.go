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
	UnitPrice string `json:"unit_price"`
	Fee       string `json:"fee"`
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
	photoAmountPattern        = regexp.MustCompile(`^` + photoDecimal + ` (` + photoTicker + `|[₽$€₾£¥])$`)
)

func (m *Media) InvestmentPhoto(ctx context.Context, image []byte, mime string) (InvestmentPhoto, error) {
	answer, err := m.readImage(ctx, image, mime, readInvestmentPhotoPrompt)
	if err != nil {
		return InvestmentPhoto{}, err
	}
	if len(answer.ToolCalls) != 0 {
		return InvestmentPhoto{}, nil
	}
	text := strings.TrimSpace(thinking.ReplaceAllString(answer.Content, ""))
	if strings.HasPrefix(text, "```json\n") && strings.HasSuffix(text, "\n```") {
		text = strings.TrimSuffix(strings.TrimPrefix(text, "```json\n"), "\n```")
	}
	var photo InvestmentPhoto
	if len(text) > 8<<10 || uniqueJSONKeys(text) != nil || json.Unmarshal([]byte(text), &photo) != nil {
		return InvestmentPhoto{}, nil
	}
	photo.Paid = investmentPhotoField(photo.Paid, photoAmountPattern)
	photo.Received = investmentPhotoField(photo.Received, photoAmountPattern)
	photo.UnitPrice = investmentPhotoField(photo.UnitPrice, photoAmountPattern)
	photo.Fee = investmentPhotoField(photo.Fee, photoAmountPattern)
	photo.Balances = photo.Balances[:min(len(photo.Balances), 20)]
	for i := range photo.Balances {
		item := &photo.Balances[i]
		item.Ticker = investmentPhotoField(item.Ticker, photoTickerPattern)
		item.Quantity = investmentPhotoField(item.Quantity, photoQuantityPattern)
		item.Value = investmentPhotoField(item.Value, photoAmountPattern)
	}
	return photo, nil
}

func investmentPhotoField(value string, pattern *regexp.Regexp) string {
	value = strings.TrimSpace(value)
	if !pattern.MatchString(value) {
		return ""
	}
	return value
}
