package domain

import "time"

type ReceiptEvent struct {
	ReceiptID string
	OwnerID   int64
	UserID    int64
	Kind      string
	At        time.Time
}
