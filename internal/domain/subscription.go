package domain

import "time"

type SubscriptionReminder struct {
	ID          int64
	UserID      int64
	Version     int64
	Name        string
	DueOn       Date
	Zone        string
	NotifyAt    time.Time
	NotifyUntil time.Time
	Sent        bool
}
