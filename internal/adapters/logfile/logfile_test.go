package logfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func line(at time.Time, level, msg string) string {
	return fmt.Sprintf(`{"time":%q,"level":%q,"msg":%q}`+"\n", at.Format(time.RFC3339Nano), level, msg)
}

func TestWriterRotatesAndKeepsLimitedFiles(t *testing.T) {
	dir := t.TempDir()
	w, err := Open(dir, "bot")
	if err != nil {
		t.Fatal(err)
	}
	w.limit = 100
	start := time.Date(2026, 10, 24, 10, 0, 0, 0, time.UTC)
	for i := range 20 {
		if _, err := w.Write([]byte(line(start.Add(time.Duration(i)*time.Minute), "INFO", fmt.Sprintf("запись %02d", i)))); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bot.log", "bot.log.1", "bot.log.2"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Size() > 200 {
			t.Fatalf("%s: %v, %v", name, info, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "bot.log.3")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("too many files kept: %v", err)
	}
	lines, err := Reader{Dir: dir}.Tail("bot", domain.LogFilter{Lines: 2})
	if err != nil || len(lines) != 2 || lines[1] != line(start.Add(19*time.Minute), "INFO", "запись 19")[:len(lines[1])] {
		t.Fatalf("lines = %q, err = %v", lines, err)
	}
}

func TestTailFilters(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2026, 10, 24, 10, 0, 0, 0, time.UTC)
	old := line(start, "ERROR", "старая ошибка долга")
	content := line(start.Add(time.Hour), "INFO", "Запрос принят") + line(start.Add(2*time.Hour), "WARN", "медленный ДОЛГ") + line(start.Add(3*time.Hour), "ERROR", "сбой")
	if err := os.WriteFile(filepath.Join(dir, "api.log.1"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "api.log"), []byte(content+"не json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	reader := Reader{Dir: dir}
	count := func(filter domain.LogFilter) int {
		t.Helper()
		if filter.Lines == 0 {
			filter.Lines = 100
		}
		lines, err := reader.Tail("api", filter)
		if err != nil {
			t.Fatal(err)
		}
		return len(lines)
	}
	if got := count(domain.LogFilter{}); got != 5 {
		t.Fatalf("all = %d", got)
	}
	if got := count(domain.LogFilter{Level: "warn"}); got != 3 {
		t.Fatalf("warn and above = %d", got)
	}
	if got := count(domain.LogFilter{Contains: "долг"}); got != 2 {
		t.Fatalf("contains = %d", got)
	}
	if got := count(domain.LogFilter{Since: start.Add(90 * time.Minute)}); got != 2 {
		t.Fatalf("since = %d", got)
	}
	if _, err := reader.Tail("db", domain.LogFilter{Lines: 1}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown service err = %v", err)
	}
	if _, err := reader.Tail("../../etc/passwd", domain.LogFilter{Lines: 1}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("path traversal err = %v", err)
	}
	if lines, err := (Reader{Dir: t.TempDir()}).Tail("bot", domain.LogFilter{Lines: 5}); err != nil || len(lines) != 0 {
		t.Fatalf("missing files = %q, %v", lines, err)
	}
}
