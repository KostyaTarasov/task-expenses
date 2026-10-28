package domain

import (
	"errors"
	"time"
)

var (
	ErrFeedbackNotFound  = errors.New("предложение не найдено")
	ErrFeedbackRateLimit = errors.New("за час можно отправить не больше 5 предложений")
)

type Feedback struct {
	ID          int64                `json:"id"`
	UserID      int64                `json:"user_id"`
	UserName    string               `json:"user_name"`
	Text        string               `json:"text"`
	Status      string               `json:"status"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
	Attachments []FeedbackAttachment `json:"attachments"`
}

type FeedbackAttachment struct {
	ID          int64  `json:"id"`
	ContentType string `json:"content_type"`
	Size        int    `json:"size"`
}

type FeedbackUpload struct{ Data []byte }

type FeedbackImage struct {
	Data        []byte
	ContentType string
}

type CreateFeedback struct {
	UserID    int64
	MessageID int64
	Text      string
	Images    []FeedbackImage
	CreatedAt time.Time
}

type FeedbackList struct {
	Items      []Feedback `json:"items"`
	TotalCount int        `json:"total_count"`
}

type FeedbackIntake struct {
	Active     bool
	BoundaryID int64
}
