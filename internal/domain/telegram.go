package domain

type TelegramUpdate struct {
	Rejected bool
	BotID    int64
	ID       int64
	UserID   int64
	Priority int
	Payload  []byte
}
