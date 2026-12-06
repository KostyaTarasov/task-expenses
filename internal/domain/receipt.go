package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

var (
	ErrReceiptLimit       = errors.New("слишком много чеков: максимум 20 активных черновиков и 20 новых чеков за час")
	ErrReceiptNotFound    = errors.New("чек не найден или недоступен")
	ErrReceiptStale       = errors.New("чек изменился: обнови страницу и проверь доли")
	ErrReceiptExpired     = errors.New("срок редактирования чека истёк — создай новый")
	ErrReceiptShareLocked = errors.New("долг по этому чеку уже начали возвращать или объединили с другими — изменить долю нельзя")
)

type ReceiptItem struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	OriginalName string `json:"original_name,omitempty"`
	Quantity     int    `json:"quantity,omitempty"`
	Amount       Money  `json:"amount"`
}

func (i ReceiptItem) Label() string {
	if i.Quantity > 1 {
		return fmt.Sprintf("%s ×%d", i.Name, i.Quantity)
	}
	return i.Name
}

const (
	ReceiptSharePrefix        = "Доля по чеку"
	ReceiptShareComment       = ReceiptSharePrefix + " (сервис, чаевые и скидки включены)"
	ReceiptItemsCommentPrefix = "По чеку: "
	ReceiptMarker             = "🧾 Чек №"
)

const (
	ChargeProportional = "proportional"
	ChargeEqual        = "equal"
	ChargePayer        = "payer"
	ChargeCustom       = "custom"
)

type ReceiptCharge struct {
	Amount   Money   `json:"amount"`
	Included bool    `json:"included"`
	Method   string  `json:"method"`
	Custom   []Money `json:"custom,omitempty"`
}
type ReceiptDiscount struct {
	Amount   Money  `json:"amount"`
	Included bool   `json:"included"`
	Method   string `json:"method,omitempty"`
}
type ReceiptInput struct {
	Place        string           `json:"place,omitempty"`
	Category     Category         `json:"category,omitempty"`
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
type ReceiptPhotoRequest struct {
	ID        string
	Owner     int64
	FileID    string
	MIME      string
	Image     []byte
	Intent    string
	AccountID *int64
	ClaimedAt time.Time
}

type StatementPhoto struct {
	MIME  string
	Image []byte
}

type StatementPhotoBatch struct {
	ID         string
	Owner      int64
	Photos     []StatementPhoto
	AccountID  *int64
	UploadedAt time.Time
	ClaimedAt  time.Time
}

type PhotoUploadResult struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Result    string `json:"result"`
	EditToken string `json:"edit_token"`
	Currency  string `json:"currency"`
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
	Expense  *CreateExpense
	Debts    []CreateDebt
	Existing []int64
}

func (in *ReceiptInput) UnmarshalJSON(data []byte) error {
	type rawCharge struct {
		Amount   json.RawMessage   `json:"amount"`
		Included bool              `json:"included"`
		Method   string            `json:"method"`
		Custom   []json.RawMessage `json:"custom"`
	}
	var raw struct {
		Place    string          `json:"place"`
		Category Category        `json:"category"`
		Currency string          `json:"currency"`
		Date     Date            `json:"date"`
		Total    json.RawMessage `json:"total"`
		Items    []struct {
			ID           string          `json:"id"`
			Name         string          `json:"name"`
			OriginalName string          `json:"original_name"`
			Quantity     int             `json:"quantity"`
			Amount       json.RawMessage `json:"amount"`
		} `json:"items"`
		Participants []string         `json:"participants"`
		Allocations  map[string][]int `json:"allocations"`
		Service      rawCharge        `json:"service"`
		Tip          rawCharge        `json:"tip"`
		Discount     struct {
			Amount   json.RawMessage `json:"amount"`
			Included bool            `json:"included"`
			Method   string          `json:"method"`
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
	result := ReceiptInput{Place: raw.Place, Category: raw.Category, Currency: raw.Currency, Date: raw.Date, Participants: raw.Participants, Allocations: raw.Allocations, AccountID: raw.AccountID, NeedsReview: raw.NeedsReview, Items: []ReceiptItem{}}
	var err error
	if result.Total, err = parse(raw.Total); err != nil {
		return err
	}
	for _, item := range raw.Items {
		amount, err := parse(item.Amount)
		if err != nil {
			return err
		}
		result.Items = append(result.Items, ReceiptItem{ID: item.ID, Name: item.Name, OriginalName: item.OriginalName, Quantity: item.Quantity, Amount: amount})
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
	result.Discount.Method = raw.Discount.Method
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
