package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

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
