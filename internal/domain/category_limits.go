package domain

type CategoryLimitStatus struct {
	Category  Category `json:"category"`
	Limit     Money    `json:"limit"`
	Currency  string   `json:"currency"`
	Spent     Money    `json:"spent"`
	SpentRUB  Money    `json:"spent_rub"`
	Remaining Money    `json:"remaining"`
	Level     int      `json:"level"`
}

type CategoryLimitStatuses struct {
	Month Date                  `json:"month"`
	Items []CategoryLimitStatus `json:"items"`
}

type CategoryLimitEvent struct {
	UserID   int64
	Category Category
	Month    Date
	Revision int64
}

type CategoryLimitNotification struct {
	CategoryLimitStatus
	UserID int64
	Month  Date
}
