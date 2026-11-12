package domain

import "time"

type AdminSQLResult struct {
	Sets []AdminSQLSet `json:"sets"`
}

type AdminSQLSet struct {
	Command   string      `json:"command"`
	Columns   []string    `json:"columns,omitempty"`
	Rows      [][]*string `json:"rows,omitempty"`
	Truncated bool        `json:"truncated,omitempty"`
}

type LogFilter struct {
	Lines    int
	Level    string
	Contains string
	Since    time.Time
}

type AIUsageKind string

const (
	AIUsageText       AIUsageKind = "text"
	AIUsageVoice      AIUsageKind = "voice"
	AIUsagePhoto      AIUsageKind = "photo"
	AIUsageReceiptOCR AIUsageKind = "receipt_ocr"
)

type AIUsageEvent struct {
	UserID           int64
	Kind             AIUsageKind
	Calls            int
	Attempts         int
	FailedAttempts   int
	PromptTokens     int
	CachedTokens     int
	CompletionTokens int
	RequestBytes     int64
	Succeeded        bool
	At               time.Time
}
