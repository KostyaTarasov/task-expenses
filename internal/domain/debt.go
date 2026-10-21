package domain

import (
	"errors"
	"time"
)

var (
	ErrDebtNotFound    = errors.New("долг не найден")
	ErrPaymentNotFound = errors.New("возврат долга не найден")
)

type DebtDirection string

const (
	OwedToMe DebtDirection = "owed_to_me"
	IOwe     DebtDirection = "i_owe"
)

func (d DebtDirection) Valid() bool { return d == OwedToMe || d == IOwe }

func DebtParties(userID int64, direction DebtDirection) (creditor, debtor *int64) {
	if direction == IOwe {
		return nil, &userID
	}
	return &userID, nil
}

type Debt struct {
	ID           int64         `json:"id"`
	CreatedBy    int64         `json:"-"`
	CreditorID   *int64        `json:"-"`
	DebtorID     *int64        `json:"-"`
	Direction    DebtDirection `json:"direction"`
	Counterparty string        `json:"counterparty"`
	Amount       Money         `json:"amount"`
	Repaid       Money         `json:"repaid"`
	Remaining    Money         `json:"remaining"`
	LentAt       Date          `json:"lent_at"`
	DueAt        *Date         `json:"due_at"`
	Comment      string        `json:"comment"`
	Payments     []DebtPayment `json:"payments"`
	CreatedAt    time.Time     `json:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

func (d Debt) ViewedBy(userID int64) Debt {
	d.Direction = IOwe
	if d.CreditorID != nil && *d.CreditorID == userID {
		d.Direction = OwedToMe
	}
	d.Remaining = d.Amount - d.Repaid
	if d.Payments == nil {
		d.Payments = []DebtPayment{}
	}
	return d
}

type DebtPayment struct {
	ID        int64     `json:"id"`
	DebtID    int64     `json:"debt_id"`
	CreatedBy int64     `json:"-"`
	Amount    Money     `json:"amount"`
	PaidAt    Date      `json:"paid_at"`
	Comment   string    `json:"comment"`
	CreatedAt time.Time `json:"created_at"`
}

type CreateDebt struct {
	UserID         int64
	Direction      DebtDirection
	Counterparty   string
	Amount         Money
	Currency       string
	LentAt         time.Time
	DueAt          *time.Time
	Comment        string
	AllowDuplicate bool
}

type UpdateDebt struct {
	Counterparty *string
	Amount       *Money
	LentAt       *time.Time
	DueAt        *time.Time
	Comment      *string
}

type CreateDebtPayment struct {
	UserID   int64
	DebtID   int64
	Amount   Money
	Currency string
	PaidAt   time.Time
	Comment  string
}

type DebtFilter struct {
	UserID        int64
	IncludeClosed bool
}

type DebtList struct {
	Items    []Debt `json:"items"`
	OwedToMe Money  `json:"owed_to_me"`
	IOwe     Money  `json:"i_owe"`
}
