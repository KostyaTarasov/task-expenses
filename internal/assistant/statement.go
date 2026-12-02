package assistant

import (
	"strings"
	"unicode"
)

func StatementWithoutOverlap(previous, current string) string {
	head, _, found := strings.Cut(current, photoMarker)
	if !found {
		return current
	}
	before, after := statementLines(previous), statementLines(current)
	for k := min(len(before), len(after)); k > 0; k-- {
		if sameOperations(before[len(before)-k:], after[:k]) {
			after = after[k:]
			break
		}
		if sameOperations(before[:k], after[len(after)-k:]) {
			after = after[:len(after)-k]
			break
		}
	}
	if len(after) == 0 {
		return ""
	}
	return head + photoMarker + strings.Join(after, "\n")
}

func CombineStatementPhotos(photos []string) string {
	previous := ""
	var parts []string
	for _, photo := range photos {
		if photo == "" {
			previous = ""
			continue
		}
		part := StatementWithoutOverlap(previous, photo)
		previous = photo
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "\n")
}

func statementLines(photo string) []string {
	_, body, found := strings.Cut(photo, photoMarker)
	if !found {
		return nil
	}
	var lines []string
	for line := range strings.Lines(body) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func sameOperations(a, b []string) bool {
	for i := range a {
		if operationKey(a[i]) != operationKey(b[i]) {
			return false
		}
	}
	return true
}

func operationKey(line string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, line)
}
