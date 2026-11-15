package domain

import (
	"errors"
	"time"
)

var (
	ErrCreditNotFound        = errors.New("кредит не найден")
	ErrCreditPaymentNotFound = errors.New("платёж по кредиту не найден или уже обработан")
)

type Credit struct {
	ID             int64     `json:"id"`
	UserID         int64     `json:"-"`
	Name           string    `json:"name"`
	Amount         Money     `json:"amount"`
	DueDay         int       `json:"due_day"`
	Active         bool      `json:"active"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	LastPaidPeriod time.Time `json:"-"`
}

type CreateCredit struct {
	UserID int64
	Name   string
	Amount Money
	DueDay int
}

type UpdateCredit struct {
	Name   *string
	Amount *Money
	DueDay *int
	Active *bool
}

type CreditPaymentStatus string

const (
	CreditPaymentPending CreditPaymentStatus = "pending"
	CreditPaymentSending CreditPaymentStatus = "sending"
	CreditPaymentSent    CreditPaymentStatus = "sent"
	CreditPaymentPaid    CreditPaymentStatus = "paid"
	CreditPaymentFailed  CreditPaymentStatus = "failed"
)

type CreditPayment struct {
	ID            int64               `json:"id"`
	CreditID      int64               `json:"credit_id"`
	UserID        int64               `json:"-"`
	CreditName    string              `json:"credit_name"`
	Amount        Money               `json:"amount"`
	DueAt         Date                `json:"due_at"`
	Period        Date                `json:"period"`
	Status        CreditPaymentStatus `json:"status"`
	Attempts      int                 `json:"attempts"`
	ExpenseID     *int64              `json:"-"`
	NextAttemptAt time.Time           `json:"-"`
	LeaseUntil    *time.Time          `json:"-"`
	CreatedAt     time.Time           `json:"created_at"`
	UpdatedAt     time.Time           `json:"updated_at"`
}

func (c Credit) NextDueAt(today time.Time) time.Time {
	due := creditDue(today.Year(), today.Month(), c.DueDay, today.Location())
	if today.Day() > due.Day() {
		due = creditDue(today.Year(), today.Month()+1, c.DueDay, today.Location())
	}
	if !c.LastPaidPeriod.IsZero() && due.Year() == c.LastPaidPeriod.Year() && due.Month() == c.LastPaidPeriod.Month() {
		due = creditDue(due.Year(), due.Month()+1, c.DueDay, today.Location())
	}
	return due
}

func creditDue(year int, month time.Month, day int, location *time.Location) time.Time {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, location).Day()
	return time.Date(year, month, min(day, last), 0, 0, 0, 0, location)
}
