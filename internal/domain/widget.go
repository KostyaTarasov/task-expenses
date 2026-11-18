package domain

import "time"

type WidgetMode string

type WidgetEvent string

const (
	WidgetModeAuto WidgetMode = "auto"
	WidgetModeOn   WidgetMode = "on"
	WidgetModeOff  WidgetMode = "off"
)

const (
	WidgetEventDashboardSent   WidgetEvent = "dashboard_sent"
	WidgetEventDashboardSeen   WidgetEvent = "dashboard_seen"
	WidgetEventExpenseSent     WidgetEvent = "expense_sent"
	WidgetEventExpenseSeen     WidgetEvent = "expense_seen"
	WidgetEventCategoryChanged WidgetEvent = "category_changed"
	WidgetEventWidgetUndo      WidgetEvent = "widget_undo"
	WidgetEventButtonUndo      WidgetEvent = "button_undo"
	WidgetEventWidgetQuick     WidgetEvent = "widget_quick"
	WidgetEventButtonQuick     WidgetEvent = "button_quick"
	WidgetEventAutoFallback    WidgetEvent = "auto_fallback"
	WidgetEventTextFallback    WidgetEvent = "text_fallback"
)

type WidgetSettings struct {
	GlobalMode         WidgetMode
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
	APIBlockedUntil    time.Time
	APIBlockReason     string
}

type DashboardLimit struct {
	Category Category
	Spent    Money
	SpentRUB Money
	Limit    Money
	Currency string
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
	MonthSpent    Money
	TodaySpent    Money
	StreakDays    int
	Limits        []DashboardLimit
	QuickExpenses []QuickExpense
}
