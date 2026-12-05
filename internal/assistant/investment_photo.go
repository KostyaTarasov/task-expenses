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
	readInvestmentPhotoPrompt = newPrompt("read_investment_photo.tmpl")
	photoQuantityPattern      = regexp.MustCompile(`^` + photoDecimal + `$`)
	photoTickerPattern        = regexp.MustCompile(`^` + photoTicker + `$`)
	photoAmountPattern        = regexp.MustCompile(`^\+?` + photoDecimal + ` (` + photoTicker + `|[₽$€₾£¥])$`)
	photoPaidPattern          = regexp.MustCompile(`^[+−-]?` + photoDecimal + ` (` + photoTicker + `|[₽$€₾£¥])$`)
	photoDatePattern          = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	photoCashFlowPattern      = regexp.MustCompile(`^[+-]?` + photoDecimal + ` ` + photoTicker + `$`)
	photoPositionPattern      = regexp.MustCompile(`^[+-]?` + photoDecimal + `$`)
	photoJournalKind          = regexp.MustCompile(`"kind"\s*:\s*"journal"`)
	photoCommaThousands       = regexp.MustCompile(`^[+−-]?[0-9]{1,3}(,[0-9]{3})+(\.[0-9]+)$|^[+−-]?[0-9]{1,3}(,[0-9]{3}){2,}$`)
	photoDotThousands         = regexp.MustCompile(`^[+−-]?[0-9]{1,3}(\.[0-9]{3})+(,[0-9]+)$|^[+−-]?[0-9]{1,3}(\.[0-9]{3}){2,}$`)
	photoSpaceThousands       = regexp.MustCompile(`^[+−-]?[0-9]{1,3}([ \x{00a0}\x{202f}][0-9]{3})+([.,][0-9]+)?$`)
)

func (m *Media) InvestmentPhoto(ctx context.Context, image []byte, mime string) (InvestmentPhoto, error) {
	answer, err := m.readImage(ctx, m.vision, image, mime, readInvestmentPhotoPrompt.For(promptLanguage(ctx)))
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
	photo.UnitPrice = investmentPhotoAmount(photo.UnitPrice, photoAmountPattern)
	photo.Contract = investmentPhotoField(photo.Contract, photoTickerPattern)
	if photo.Kind == "journal" {
		photo.Direction = strings.ToLower(strings.TrimSpace(photo.Direction))
		photo.CashFlow = investmentPhotoAmount(photo.CashFlow, photoCashFlowPattern)
		photo.Position = investmentPhotoField(normalizePhotoDecimal(photo.Position), photoPositionPattern)
		return photo
	}
	photo.Paid = investmentPhotoAmount(photo.Paid, photoPaidPattern)
	photo.Received = investmentPhotoAmount(photo.Received, photoAmountPattern)
	photo.Paid = strings.TrimLeft(photo.Paid, "+-−")
	photo.Received = strings.TrimPrefix(photo.Received, "+")
	photo.Date = investmentPhotoField(photo.Date, photoDatePattern)
	photo.Fee = investmentPhotoAmount(photo.Fee, photoAmountPattern)
	if isZeroPhotoAmount(photo.Fee) {
		photo.Fee = ""
	}
	photo.Balances = photo.Balances[:min(len(photo.Balances), 20)]
	for i := range photo.Balances {
		item := &photo.Balances[i]
		item.Ticker = investmentPhotoField(item.Ticker, photoTickerPattern)
		item.Quantity = investmentPhotoField(normalizePhotoDecimal(item.Quantity), photoQuantityPattern)
		item.Value = investmentPhotoAmount(item.Value, photoAmountPattern)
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

func normalizePhotoDecimal(value string) string {
	value = strings.TrimSpace(value)
	switch {
	case photoCommaThousands.MatchString(value):
		return strings.ReplaceAll(value, ",", "")
	case photoDotThousands.MatchString(value):
		return strings.ReplaceAll(value, ".", "")
	case photoSpaceThousands.MatchString(value):
		return strings.NewReplacer(" ", "", "\u00a0", "", "\u202f", "").Replace(value)
	default:
		return value
	}
}

func investmentPhotoAmount(value string, pattern *regexp.Regexp) string {
	value = strings.TrimSpace(value)
	if idx := strings.LastIndexAny(value, " \u00a0\u202f"); idx > 0 {
		num := normalizePhotoDecimal(value[:idx])
		unit := strings.TrimSpace(value[idx+1:])
		value = num + " " + unit
	}
	return investmentPhotoField(value, pattern)
}

func isZeroPhotoAmount(value string) bool {
	num, _, ok := strings.Cut(value, " ")
	if !ok {
		return false
	}
	num = strings.TrimLeft(num, "+-")
	return num != "" && strings.Trim(num, "0.,") == ""
}
