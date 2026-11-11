package domain

import "time"

type WidgetMode string

const (
	WidgetModeAuto WidgetMode = "auto"
	WidgetModeOn   WidgetMode = "on"
	WidgetModeOff  WidgetMode = "off"
)

type WidgetSettings struct {
	Mode             WidgetMode
	TelegramVersion  string
	TelegramPlatform string
	SeenAt           time.Time
	Enabled          bool
	SwitchedOff      bool
}
