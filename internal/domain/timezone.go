package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var timeZoneCities = map[string]string{
	"Europe/Moscow":       "Москва",
	"Europe/Simferopol":   "Симферополь",
	"Europe/Minsk":        "Минск",
	"Europe/Istanbul":     "Стамбул",
	"Europe/Kaliningrad":  "Калининград",
	"Europe/Kyiv":         "Киев",
	"Europe/Kiev":         "Киев",
	"Europe/Berlin":       "Берлин",
	"Europe/Belgrade":     "Белград",
	"Europe/Warsaw":       "Варшава",
	"Europe/Prague":       "Прага",
	"Europe/Vienna":       "Вена",
	"Europe/Paris":        "Париж",
	"Europe/Madrid":       "Мадрид",
	"Europe/Rome":         "Рим",
	"Europe/Lisbon":       "Лиссабон",
	"Europe/London":       "Лондон",
	"Europe/Samara":       "Самара",
	"Asia/Tbilisi":        "Тбилиси",
	"Asia/Yerevan":        "Ереван",
	"Asia/Baku":           "Баку",
	"Asia/Dubai":          "Дубай",
	"Asia/Yekaterinburg":  "Екатеринбург",
	"Asia/Almaty":         "Алматы",
	"Asia/Qyzylorda":      "Алматы",
	"Asia/Aqtobe":         "Актобе",
	"Asia/Aqtau":          "Актау",
	"Asia/Atyrau":         "Атырау",
	"Asia/Oral":           "Уральск",
	"Asia/Tashkent":       "Ташкент",
	"Asia/Samarkand":      "Самарканд",
	"Asia/Bishkek":        "Бишкек",
	"Asia/Omsk":           "Омск",
	"Asia/Novosibirsk":    "Новосибирск",
	"Asia/Krasnoyarsk":    "Красноярск",
	"Asia/Bangkok":        "Бангкок",
	"Asia/Ho_Chi_Minh":    "Хошимин",
	"Asia/Irkutsk":        "Иркутск",
	"Asia/Makassar":       "Бали",
	"Asia/Singapore":      "Сингапур",
	"Asia/Yakutsk":        "Якутск",
	"Asia/Tokyo":          "Токио",
	"Asia/Seoul":          "Сеул",
	"Asia/Vladivostok":    "Владивосток",
	"Asia/Sakhalin":       "Южно-Сахалинск",
	"Asia/Magadan":        "Магадан",
	"Asia/Kamchatka":      "Камчатка",
	"Asia/Jerusalem":      "Тель-Авив",
	"Asia/Tel_Aviv":       "Тель-Авив",
	"Asia/Nicosia":        "Кипр",
	"Europe/Nicosia":      "Кипр",
	"Asia/Famagusta":      "Кипр",
	"Asia/Kolkata":        "Индия",
	"America/New_York":    "Нью-Йорк",
	"America/Chicago":     "Чикаго",
	"America/Denver":      "Денвер",
	"America/Los_Angeles": "Лос-Анджелес",
}

func ParseTimeZone(raw string) (string, *time.Location, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "local") || len(trimmed) > 50 ||
		strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, "..") || strings.Contains(trimmed, "\\") ||
		strings.ContainsFunc(trimmed, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", nil, fmt.Errorf("%w: указан неизвестный часовой пояс", ErrValidation)
	}
	if canonical, loc, ok := parseUTCOffset(trimmed); ok {
		return canonical, loc, nil
	}
	loc, err := time.LoadLocation(trimmed)
	if err != nil {
		return "", nil, fmt.Errorf("%w: указан неизвестный часовой пояс", ErrValidation)
	}
	return trimmed, loc, nil
}

func LoadTimeZone(zone string) (*time.Location, error) {
	_, loc, err := ParseTimeZone(zone)
	return loc, err
}

func OffsetZoneName(hours int) string {
	if hours == 0 {
		return "UTC"
	}
	return fmt.Sprintf("UTC%+d", hours)
}

func FormatUTCOffset(t time.Time) string {
	_, sec := t.Zone()
	if sec == 0 {
		return "UTC"
	}
	sign := "+"
	if sec < 0 {
		sign = "-"
		sec = -sec
	}
	minutes := sec / 60
	if minutes%60 == 0 {
		return fmt.Sprintf("UTC%s%d", sign, minutes/60)
	}
	return fmt.Sprintf("UTC%s%d:%02d", sign, minutes/60, minutes%60)
}

func TimeZoneLabel(zone string, now time.Time) string {
	canonical, loc, err := ParseTimeZone(zone)
	if err != nil {
		return "UTC"
	}
	offset := FormatUTCOffset(now.In(loc))
	if city, ok := timeZoneCities[canonical]; ok {
		return city + ", " + offset
	}
	return offset
}

func parseUTCOffset(raw string) (string, *time.Location, bool) {
	if strings.EqualFold(raw, "UTC") || strings.EqualFold(raw, "GMT") {
		return "UTC", time.UTC, true
	}
	if len(raw) < 5 || len(raw) > 6 || !strings.EqualFold(raw[:3], "UTC") || (raw[3] != '+' && raw[3] != '-') {
		return "", nil, false
	}
	hours, err := strconv.Atoi(raw[4:])
	if err != nil {
		return "", nil, false
	}
	if raw[3] == '-' {
		hours = -hours
	}
	if hours < -12 || hours > 14 {
		return "", nil, false
	}
	canonical := OffsetZoneName(hours)
	if hours == 0 {
		return canonical, time.UTC, true
	}
	return canonical, time.FixedZone(canonical, hours*3600), true
}
