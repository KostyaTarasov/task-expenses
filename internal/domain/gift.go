package domain

import "errors"

var (
	ErrGiftNotFound = errors.New("сбор недоступен")
	ErrGiftActive   = errors.New("у тебя уже есть открытый сбор")
)

type GiftCollection struct {
	Token    string
	Title    string
	Currency string
	Closed   bool
}

type GiftContribution struct {
	ID       int64
	Name     string
	Amount   Money
	Received bool
}

type GiftGuest struct {
	GiftCollection
	OwnCollection bool
	OrganizerName string
	Contribution  GiftContribution
}

type GiftOwner struct {
	GiftCollection
	Total     Money
	Pending   []GiftContribution
	Confirmed []GiftContribution
}

type GiftNotice struct {
	UserID   int64
	Title    string
	Currency string
	Amount   Money
}
