package domain

import "time"

type WidgetMode string

const (
	WidgetModeAuto WidgetMode = "auto"
	WidgetModeOn   WidgetMode = "on"
	WidgetModeOff  WidgetMode = "off"
)

type WidgetSettings struct {
	Mode               WidgetMode
	TelegramVersion    string
	TelegramPlatform   string
	SeenAt             time.Time
	Enabled            bool
	SwitchedOff        bool
	AwaitingWidgetSeen bool
	WidgetSentAt       time.Time
	WidgetSentID       int
	WidgetSeenID       int
	WidgetIncomingID   int
	WidgetIncoming     int
	UnseenFallback     bool
	DashboardMessageID int
	DashboardIsWidget  bool
}

type DashboardLimit struct {
	Category Category
	Spent    Money
	Limit    Money
	Percent  int
}

type QuickExpense struct {
	Label    string
	Category Category
	Comment  string
	Amount   Money
	Currency string
}

type DailyDashboard struct {
	HasBudgetBase bool
	CanSpendToday Money
	MonthBase     Money
	MonthSpent    Money
	MonthPercent  int
	TodaySpent    Money
	DaysLeft      int
	StreakDays    int
	Limits        []DashboardLimit
	QuickExpenses []QuickExpense
}
