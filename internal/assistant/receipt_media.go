package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	maxReceiptJSON  = 48 << 10
	maxReceiptItems = 60
)

var (
	ErrReceiptExtraction = errors.New("не удалось полностью разобрать чек: проверь его или введи суммы вручную")
	readReceiptPrompt    = newPrompt("read_receipt.tmpl")
	receiptMoneyPattern  = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})([.,][0-9]{1,2})?$`)
	receiptIDPattern     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	receiptCurrency      = regexp.MustCompile(`^[A-Z]{3}$`)
)

type ReceiptExtraction struct {
	Input      domain.ReceiptInput
	Complete   bool
	Unreadable bool
}

type receiptOCRItem struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	OriginalName string          `json:"original_name"`
	Quantity     json.RawMessage `json:"quantity"`
	Amount       json.RawMessage `json:"amount"`
}

type receiptOCRCharge struct {
	Amount   json.RawMessage `json:"amount"`
	Included *bool           `json:"included"`
}

func (m *Media) Receipt(ctx context.Context, image []byte, mime string) (ReceiptExtraction, error) {
	if !m.Sees() || len(image) == 0 || len(image) > 2<<20 ||
		mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" {
		return ReceiptExtraction{}, ErrReceiptExtraction
	}
	extraction, err := m.extractReceipt(ctx, m.vision, image, mime)
	if err == nil && extraction.Complete && !extraction.Unreadable {
		return extraction, nil
	}
	if m.visionRetry == nil || ctx.Err() != nil || err != nil && !errors.Is(err, ErrReceiptExtraction) {
		return extraction, err
	}
	retry, retryErr := m.extractReceipt(ctx, m.visionRetry, image, mime)
	if retryErr == nil && (retry.Complete || err != nil) {
		return retry, nil
	}
	return extraction, err
}

func (m *Media) extractReceipt(ctx context.Context, client llm.Client, image []byte, mime string) (ReceiptExtraction, error) {
	answer, err := m.readImage(ctx, client, image, mime, readReceiptPrompt.For(promptLanguage(ctx)))
	if err != nil {
		return ReceiptExtraction{}, err
	}
	if len(answer.ToolCalls) != 0 {
		return ReceiptExtraction{}, ErrReceiptExtraction
	}
	return parseReceiptExtraction(answer.Content)
}

func parseReceiptExtraction(text string) (ReceiptExtraction, error) {
	if len(text) > maxReceiptJSON || !utf8.ValidString(text) {
		return ReceiptExtraction{}, ErrReceiptExtraction
	}
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "<think>") {
		end := strings.Index(text, "</think>")
		if end < 0 {
			return ReceiptExtraction{}, ErrReceiptExtraction
		}
		text = strings.TrimSpace(text[end+len("</think>"):])
	}
	if strings.HasPrefix(text, "```json\n") && strings.HasSuffix(text, "\n```") {
		text = strings.TrimSuffix(strings.TrimPrefix(text, "```json\n"), "\n```")
	}
	if err := uniqueJSONKeys(text); err != nil {
		return ReceiptExtraction{}, ErrReceiptExtraction
	}
	var raw struct {
		Place      string            `json:"place"`
		Category   domain.Category   `json:"category"`
		Currency   string            `json:"currency"`
		Date       string            `json:"date"`
		Total      json.RawMessage   `json:"total"`
		Items      []receiptOCRItem  `json:"items"`
		Service    *receiptOCRCharge `json:"service"`
		Tip        *receiptOCRCharge `json:"tip"`
		Discount   *receiptOCRCharge `json:"discount"`
		Complete   *bool             `json:"complete"`
		Unreadable *bool             `json:"unreadable"`
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil || raw.Complete == nil || raw.Unreadable == nil || len(raw.Items) > maxReceiptItems {
		return ReceiptExtraction{}, ErrReceiptExtraction
	}
	result := ReceiptExtraction{
		Input: domain.ReceiptInput{
			Currency: strings.ToUpper(strings.TrimSpace(raw.Currency)), Items: []domain.ReceiptItem{},
			Participants: []string{"Я"}, Allocations: map[string][]int{}, NeedsReview: true,
		},
		Complete: *raw.Complete, Unreadable: *raw.Unreadable,
	}
	if place := strings.Join(strings.Fields(raw.Place), " "); utf8.RuneCountInString(place) <= 120 && !strings.ContainsRune(place, 0) {
		result.Input.Place = place
	}
	if raw.Category.Valid() {
		result.Input.Category = raw.Category
	}
	if code, ok := currencySigns[result.Input.Currency]; ok {
		result.Input.Currency = code
	}
	if result.Input.Currency != "" && !receiptCurrency.MatchString(result.Input.Currency) {
		return ReceiptExtraction{}, ErrReceiptExtraction
	}
	if raw.Date != "" {
		date, err := time.Parse(domain.DateLayout, raw.Date)
		if err != nil {
			return ReceiptExtraction{}, ErrReceiptExtraction
		}
		result.Input.Date = domain.Date{Time: date}
	}
	total, err := receiptMoney(raw.Total)
	if err != nil {
		return ReceiptExtraction{}, err
	}
	result.Input.Total = total
	seen := make(map[string]bool, len(raw.Items))
	var itemTotal domain.Money
	for _, item := range raw.Items {
		item.ID, item.Name = strings.TrimSpace(item.ID), strings.TrimSpace(item.Name)
		item.OriginalName = strings.TrimSpace(item.OriginalName)
		if item.Name == "" && item.OriginalName != "" {
			item.Name = item.OriginalName
		}
		if item.Name == item.OriginalName {
			item.OriginalName = ""
		}
		if !receiptIDPattern.MatchString(item.ID) || seen[item.ID] || item.Name == "" ||
			utf8.RuneCountInString(item.Name) > 120 || strings.ContainsRune(item.Name, 0) ||
			utf8.RuneCountInString(item.OriginalName) > 120 || strings.ContainsRune(item.OriginalName, 0) {
			return ReceiptExtraction{}, ErrReceiptExtraction
		}
		seen[item.ID] = true
		amount, err := receiptMoney(item.Amount)
		if err != nil {
			return ReceiptExtraction{}, err
		}
		if amount == 0 {
			result.Complete = false
		}
		itemTotal += amount
		result.Input.Items = append(result.Input.Items, domain.ReceiptItem{ID: item.ID, Name: item.Name, OriginalName: item.OriginalName, Quantity: receiptQuantity(item.Quantity), Amount: amount})
	}
	charge := func(raw *receiptOCRCharge) (domain.ReceiptCharge, error) {
		var value domain.ReceiptCharge
		if raw == nil {
			return value, nil
		}
		if len(raw.Amount) == 0 || string(raw.Amount) == "null" {
			result.Complete = false
		}
		var err error
		value.Amount, err = receiptMoney(raw.Amount)
		if raw.Included == nil && value.Amount > 0 {
			result.Complete = false
		} else if raw.Included != nil {
			value.Included = *raw.Included
		}
		return value, err
	}
	if result.Input.Service, err = charge(raw.Service); err != nil {
		return ReceiptExtraction{}, err
	}
	if result.Input.Tip, err = charge(raw.Tip); err != nil {
		return ReceiptExtraction{}, err
	}
	discount, err := charge(raw.Discount)
	if err != nil {
		return ReceiptExtraction{}, err
	}
	result.Input.Discount = domain.ReceiptDiscount{Amount: discount.Amount, Included: discount.Included}
	if result.Input.Currency == "" && georgianReceipt(result.Input.Items) {
		result.Input.Currency = "GEL"
	}
	if result.Input.Currency == "" {
		result.Complete = false
	}
	if result.Input.Service.Included {
		itemTotal += result.Input.Service.Amount
	}
	if result.Input.Tip.Included {
		itemTotal += result.Input.Tip.Amount
	}
	if discount.Included {
		itemTotal -= discount.Amount
	}
	if result.Unreadable || len(raw.Items) == 0 || total == 0 || itemTotal != total {
		result.Complete = false
	}
	return result, nil
}

func receiptMoney(raw json.RawMessage) (domain.Money, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return 0, nil
	}
	if strings.HasPrefix(text, `"`) {
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, ErrReceiptExtraction
		}
	}
	if !receiptMoneyPattern.MatchString(text) {
		return 0, ErrReceiptExtraction
	}
	value, err := domain.ParseMoneyOrZeroJSON(json.RawMessage(text))
	if err != nil || value > receipt.MaxAmount {
		return 0, ErrReceiptExtraction
	}
	return value, nil
}

func uniqueJSONKeys(text string) error {
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	var visit func(int) error
	visit = func(depth int) error {
		if depth > 8 {
			return ErrReceiptExtraction
		}
		token, err := d.Token()
		if err != nil {
			return err
		}
		delimiter, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delimiter {
		case '{':
			keys := map[string]bool{}
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok || keys[strings.ToLower(name)] {
					return ErrReceiptExtraction
				}
				keys[strings.ToLower(name)] = true
				if err := visit(depth + 1); err != nil {
					return err
				}
			}
		case '[':
			for d.More() {
				if err := visit(depth + 1); err != nil {
					return err
				}
			}
		default:
			return ErrReceiptExtraction
		}
		_, err = d.Token()
		return err
	}
	if err := visit(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return ErrReceiptExtraction
	}
	return nil
}

var currencySigns = map[string]string{"₾": "GEL", "ЛАРИ": "GEL", "ლარი": "GEL", "₽": "RUB", "РУБ": "RUB", "$": "USD", "€": "EUR"}

func georgianReceipt(items []domain.ReceiptItem) bool {
	for _, item := range items {
		for _, text := range []string{item.Name, item.OriginalName} {
			if strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Georgian, r) }) {
				return true
			}
		}
	}
	return false
}

func receiptQuantity(raw json.RawMessage) int {
	var value float64
	if json.Unmarshal(raw, &value) != nil || value < 2 || value > 999 || value != float64(int(value)) {
		return 0
	}
	return int(value)
}
