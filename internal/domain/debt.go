package domain

import (
	"errors"
	"time"
)

var (
	ErrDebtNotFound    = errors.New("долг не найден")
	ErrPaymentNotFound = errors.New("возврат долга не найден")
	ErrInviteNotFound  = errors.New("приглашение не найдено или уже неактуально")
	ErrDebtOverpaid    = errors.New("возврат больше остатка долга")
	ErrUnreachable     = errors.New("пользователь недоступен в Telegram")
)

type DebtDirection string

const (
	OwedToMe DebtDirection = "owed_to_me"
	IOwe     DebtDirection = "i_owe"
)

func (d DebtDirection) Valid() bool { return d == OwedToMe || d == IOwe }

type DebtStatus string

const (
	DebtPersonal  DebtStatus = "personal"
	DebtPending   DebtStatus = "pending"
	DebtConfirmed DebtStatus = "confirmed"
	DebtDeclined  DebtStatus = "rejected"
)

func DebtParties(userID int64, direction DebtDirection) (creditor, debtor *int64) {
	if direction == IOwe {
		return nil, &userID
	}
	return &userID, nil
}

type Debt struct {
	ID           int64         `json:"id"`
	CreatedBy    int64         `json:"-"`
	CreatorName  string        `json:"-"`
	PartnerName  string        `json:"-"`
	PartnerLabel string        `json:"-"`
	InviteeName  string        `json:"-"`
	CreditorID   *int64        `json:"-"`
	DebtorID     *int64        `json:"-"`
	InviteeID    *int64        `json:"-"`
	InviteUntil  *time.Time    `json:"-"`
	Status       DebtStatus    `json:"status"`
	Direction    DebtDirection `json:"direction"`
	Counterparty string        `json:"counterparty"`
	Account      string        `json:"account,omitempty"`
	Currency     string        `json:"currency"`
	Amount       Money         `json:"amount"`
	Repaid       Money         `json:"repaid"`
	Unconfirmed  Money         `json:"awaiting_confirmation"`
	Remaining    Money         `json:"remaining"`
	RemainingRUB *Money        `json:"remaining_rub,omitempty"`
	LentAt       Date          `json:"lent_at"`
	DueAt        *Date         `json:"due_at"`
	Comment      string        `json:"comment"`
	Payments     []DebtPayment `json:"payments"`
	CreatedAt    time.Time     `json:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

func (d Debt) ViewedBy(userID int64) Debt {
	creatorLent := d.CreditorID != nil && *d.CreditorID == d.CreatedBy
	d.Direction = IOwe
	if creatorLent == (userID == d.CreatedBy) {
		d.Direction = OwedToMe
	}
	d.Account = ""
	if userID == d.CreatedBy {
		d.Account = d.InviteeName
		if d.Status == DebtConfirmed {
			d.Account = d.PartnerName
		}
	} else if d.PartnerLabel != "" {
		d.Counterparty, d.Account = d.PartnerLabel, d.CreatorName
	} else if d.CreatorName != "" {
		d.Counterparty = d.CreatorName
	}
	if d.Payments == nil {
		d.Payments = []DebtPayment{}
	}
	d.Repaid, d.Unconfirmed = 0, 0
	for i, payment := range d.Payments {
		d.Payments[i].Currency = d.Currency
		if payment.Confirmed {
			d.Repaid += payment.Amount
		} else {
			d.Unconfirmed += payment.Amount
		}
	}
	d.Remaining = d.Amount - d.Repaid
	return d
}

func (d Debt) Creditor(userID int64) bool { return d.CreditorID != nil && *d.CreditorID == userID }

func (d Debt) Debtor(userID int64) bool { return d.DebtorID != nil && *d.DebtorID == userID }

func (d Debt) Other(userID int64) int64 {
	switch {
	case d.Creditor(userID) && d.DebtorID != nil:
		return *d.DebtorID
	case d.Debtor(userID) && d.CreditorID != nil:
		return *d.CreditorID
	}
	return 0
}

type DebtPayment struct {
	ID        int64     `json:"id"`
	DebtID    int64     `json:"debt_id"`
	CreatedBy int64     `json:"-"`
	Amount    Money     `json:"amount"`
	Currency  string    `json:"currency"`
	Confirmed bool      `json:"confirmed"`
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
	PartnerLabel *string
	Amount       *Money
	Currency     string
	LentAt       *time.Time
	DueAt        *time.Time
	Comment      *string
}

type CreateDebtPayment struct {
	UserID         int64
	DebtID         int64
	Amount         Money
	Currency       string
	PaidAt         time.Time
	Comment        string
	Confirmed      bool
	AllowDuplicate bool
}

type DebtInvite struct {
	InviteeID *int64
	Hash      string
	ExpiresAt time.Time
}

type InviteEvent string

const (
	InviteSent     InviteEvent = "sent"
	InviteRejected InviteEvent = "rejected"
)

type InviteEventFilter struct {
	CreatorID int64
	InviteeID *int64
	Event     InviteEvent
	Since     time.Time
}

type DebtFilter struct {
	UserID        int64
	IncludeClosed bool
}

type DebtList struct {
	Items    []Debt `json:"items"`
	Invites  []Debt `json:"invites"`
	OwedToMe Money  `json:"owed_to_me_rub"`
	IOwe     Money  `json:"i_owe_rub"`
	Warning  string `json:"warning,omitempty"`
}

type DebtBalance struct {
	OwedToMe  Money
	IOwe      Money
	CashShift Money
	Warning   string
}

type DebtEventKind string

const (
	DebtInvited      DebtEventKind = "invited"
	DebtAccepted     DebtEventKind = "accepted"
	DebtRejected     DebtEventKind = "rejected"
	DebtChanged      DebtEventKind = "changed"
	DebtForgiven     DebtEventKind = "forgiven"
	PaymentAdded     DebtEventKind = "payment_added"
	PaymentProposed  DebtEventKind = "payment_proposed"
	PaymentConfirmed DebtEventKind = "payment_confirmed"
	PaymentRejected  DebtEventKind = "payment_rejected"
	PaymentRemoved   DebtEventKind = "payment_removed"
	DebtDue          DebtEventKind = "due"
	DebtOverdue      DebtEventKind = "overdue"
)

type DebtEvent struct {
	Kind    DebtEventKind
	Debt    Debt
	Payment *DebtPayment
}
