package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"
)

var (
	ErrReceiptLimit    = errors.New("слишком много чеков: максимум 20 активных черновиков и 20 новых чеков за час")
	ErrReceiptNotFound = errors.New("чек не найден или недоступен")
	ErrReceiptStale    = errors.New("чек изменился: обновите страницу и проверьте доли")
	ErrReceiptExpired  = errors.New("срок редактирования чека истёк — создайте новый")
)

type ReceiptItem struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	OriginalName string `json:"original_name,omitempty"`
	Amount       Money  `json:"amount"`
}
type ReceiptCharge struct {
	Amount   Money   `json:"amount"`
	Included bool    `json:"included"`
	Method   string  `json:"method"`
	Custom   []Money `json:"custom,omitempty"`
}
type ReceiptDiscount struct {
	Amount   Money `json:"amount"`
	Included bool  `json:"included"`
}
type ReceiptInput struct {
	Currency     string           `json:"currency"`
	Date         Date             `json:"date"`
	Total        Money            `json:"total"`
	Items        []ReceiptItem    `json:"items"`
	Participants []string         `json:"participants"`
	Allocations  map[string][]int `json:"allocations"`
	Service      ReceiptCharge    `json:"service"`
	Tip          ReceiptCharge    `json:"tip"`
	Discount     ReceiptDiscount  `json:"discount"`
	Shares       []Money          `json:"shares,omitempty"`
	AccountID    *int64           `json:"account_id,omitempty"`
	NeedsReview  bool             `json:"needs_review"`
}
type ReceiptShare struct {
	Name    string `json:"name"`
	Amount  Money  `json:"amount"`
	Comment string `json:"comment"`
}
type ReceiptPreview struct {
	Total  Money          `json:"total"`
	Shares []ReceiptShare `json:"shares"`
}
type ReceiptResult struct {
	Expense *Expense `json:"expense,omitempty"`
	Debts   []Debt   `json:"debts"`
}
type ReceiptDraft struct {
	Collaboration *ReceiptCollaboration `json:"-"`
	ID            string                `json:"id"`
	UserID        int64                 `json:"-"`
	CreatedAt     time.Time             `json:"-"`
	Input         ReceiptInput          `json:"input"`
	Revision      int64                 `json:"revision"`
	Status        string                `json:"status"`
	ExpiresAt     time.Time             `json:"expires_at"`
	Result        *ReceiptResult        `json:"result,omitempty"`
}
type ReceiptWrites struct {
	Expense *CreateExpense
	Debts   []CreateDebt
}

func (in *ReceiptInput) UnmarshalJSON(data []byte) error {
	type rawCharge struct {
		Amount   json.RawMessage   `json:"amount"`
		Included bool              `json:"included"`
		Method   string            `json:"method"`
		Custom   []json.RawMessage `json:"custom"`
	}
	var raw struct {
		Currency string          `json:"currency"`
		Date     Date            `json:"date"`
		Total    json.RawMessage `json:"total"`
		Items    []struct {
			ID           string          `json:"id"`
			Name         string          `json:"name"`
			OriginalName string          `json:"original_name"`
			Amount       json.RawMessage `json:"amount"`
		} `json:"items"`
		Participants []string         `json:"participants"`
		Allocations  map[string][]int `json:"allocations"`
		Service      rawCharge        `json:"service"`
		Tip          rawCharge        `json:"tip"`
		Discount     struct {
			Amount   json.RawMessage `json:"amount"`
			Included bool            `json:"included"`
		} `json:"discount"`
		Shares      []json.RawMessage `json:"shares"`
		AccountID   *int64            `json:"account_id"`
		NeedsReview bool              `json:"needs_review"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&raw); err != nil {
		return fmt.Errorf("%w: неверные данные чека: %v", ErrValidation, err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("%w: лишние данные чека", ErrValidation)
	}
	parse := func(raw json.RawMessage) (Money, error) {
		if len(raw) == 0 || string(raw) == "null" {
			return 0, nil
		}
		return ParseMoneyOrZeroJSON(raw)
	}
	result := ReceiptInput{Currency: raw.Currency, Date: raw.Date, Participants: raw.Participants, Allocations: raw.Allocations, AccountID: raw.AccountID, NeedsReview: raw.NeedsReview, Items: []ReceiptItem{}}
	var err error
	if result.Total, err = parse(raw.Total); err != nil {
		return err
	}
	for _, item := range raw.Items {
		amount, err := parse(item.Amount)
		if err != nil {
			return err
		}
		result.Items = append(result.Items, ReceiptItem{ID: item.ID, Name: item.Name, OriginalName: item.OriginalName, Amount: amount})
	}
	charge := func(raw rawCharge) (ReceiptCharge, error) {
		c := ReceiptCharge{Included: raw.Included, Method: raw.Method}
		var err error
		c.Amount, err = parse(raw.Amount)
		if err != nil {
			return c, err
		}
		for _, v := range raw.Custom {
			m, err := parse(v)
			if err != nil {
				return c, err
			}
			c.Custom = append(c.Custom, m)
		}
		return c, nil
	}
	if result.Service, err = charge(raw.Service); err != nil {
		return err
	}
	if result.Tip, err = charge(raw.Tip); err != nil {
		return err
	}
	if result.Discount.Amount, err = parse(raw.Discount.Amount); err != nil {
		return err
	}
	result.Discount.Included = raw.Discount.Included
	if raw.Shares != nil {
		result.Shares = []Money{}
		for _, v := range raw.Shares {
			m, err := parse(v)
			if err != nil {
				return err
			}
			result.Shares = append(result.Shares, m)
		}
	}
	*in = result
	return nil
}

func (out *ReceiptResult) UnmarshalJSON(data []byte) error {
	var raw any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&raw); err != nil {
		return err
	}
	moneyKeys := map[string]bool{"amount": true, "account_amount": true, "repaid": true, "awaiting_confirmation": true, "remaining": true, "remaining_rub": true}
	var convert func(any) error
	convert = func(value any) error {
		switch item := value.(type) {
		case map[string]any:
			for key, v := range item {
				if moneyKeys[key] && v != nil {
					encoded, err := json.Marshal(v)
					if err != nil {
						return err
					}
					m, err := ParseMoneyOrZeroJSON(encoded)
					if err != nil {
						return err
					}
					item[key] = json.Number(strconv.FormatInt(int64(m), 10))
				} else if err := convert(v); err != nil {
					return err
				}
			}
		case []any:
			for _, v := range item {
				if err := convert(v); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := convert(raw); err != nil {
		return err
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	type plain ReceiptResult
	var decoded plain
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return err
	}
	*out = ReceiptResult(decoded)
	return nil
}
