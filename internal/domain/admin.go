package domain

import "time"

// AdminSQLResult — ответ на служебный SQL: по набору на каждую команду запроса.
type AdminSQLResult struct {
	Sets []AdminSQLSet `json:"sets"`
}

// AdminSQLSet — итог одной команды: тег («SELECT 3», «UPDATE 1»), колонки и строки. Значения — текст
// как его отдаёт Postgres, nil — NULL. Truncated — строк было больше, чем вернули.
type AdminSQLSet struct {
	Command   string      `json:"command"`
	Columns   []string    `json:"columns,omitempty"`
	Rows      [][]*string `json:"rows,omitempty"`
	Truncated bool        `json:"truncated,omitempty"`
}

// LogFilter отбирает строки лога: Level — минимальный уровень (info, warn, error), Contains — подстрока
// без учёта регистра, Since — не раньше этого времени. Lines — сколько последних строк вернуть.
type LogFilter struct {
	Lines    int
	Level    string
	Contains string
	Since    time.Time
}
