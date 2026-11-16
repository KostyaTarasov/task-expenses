// Package logfile пишет JSON-логи сервиса в файл с ограничением размера и отдаёт их последние строки.
package logfile

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	// MaxBytes и Keep ограничивают место на диске: текущий файл и Keep старых, каждый не больше MaxBytes.
	MaxBytes = 5 << 20
	Keep     = 2
	maxLine  = 64 << 10
)

// Services — сервисы, чьи логи можно читать.
var Services = []string{"api", "bot"}

// Writer дописывает лог в <dir>/<name>.log и при переполнении сдвигает файлы: .log → .log.1 → .log.2.
type Writer struct {
	mu    sync.Mutex
	path  string
	limit int64
	file  *os.File
	size  int64
}

func Open(dir, name string) (*Writer, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	w := &Writer{path: filepath.Join(dir, name+".log"), limit: MaxBytes}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Writer) open() error {
	file, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		if closeErr := file.Close(); closeErr != nil {
			return errors.Join(err, fmt.Errorf("закрыть файл логов: %w", closeErr))
		}
		return err
	}
	w.file, w.size = file, info.Size()
	return nil
}

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.size > 0 && w.size+int64(len(p)) > w.limit {
		if err := w.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *Writer) rotate() error {
	if err := w.file.Close(); err != nil {
		return err
	}
	for i := Keep; i > 0; i-- {
		from := w.path
		if i > 1 {
			from = fmt.Sprintf("%s.%d", w.path, i-1)
		}
		if err := os.Rename(from, fmt.Sprintf("%s.%d", w.path, i)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return w.open()
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.file.Close()
}

// NewLogger возвращает JSON-логгер в stdout, а если dir задан, ещё и в файл <dir>/<name>.log. Если файл
// открыть не удалось, логи идут только в stdout, а ошибка возвращается вместе с логгером.
func NewLogger(dir, name string) (*slog.Logger, error) {
	if dir == "" {
		return slog.New(slog.NewJSONHandler(os.Stdout, nil)), nil
	}
	file, err := Open(dir, name)
	if err != nil {
		return slog.New(slog.NewJSONHandler(os.Stdout, nil)), err
	}
	return slog.New(slog.NewJSONHandler(io.MultiWriter(os.Stdout, file), nil)), nil
}

// Reader читает логи сервисов из папки, куда их пишут Writer'ы.
type Reader struct{ Dir string }

var levels = map[string]int{"debug": 0, "info": 1, "warn": 2, "error": 3}

// Tail возвращает последние строки лога сервиса, подходящие под фильтр, от старых к новым.
func (r Reader) Tail(service string, filter domain.LogFilter) ([]string, error) {
	known := false
	for _, s := range Services {
		known = known || s == service
	}
	if !known {
		return nil, fmt.Errorf("%w: сервис — %s", domain.ErrValidation, strings.Join(Services, " или "))
	}
	minLevel, ok := levels[strings.ToLower(filter.Level)]
	if filter.Level != "" && !ok {
		return nil, fmt.Errorf("%w: уровень — debug, info, warn или error", domain.ErrValidation)
	}
	contains := strings.ToLower(filter.Contains)
	path := filepath.Join(r.Dir, service+".log")
	files := []string{}
	for i := Keep; i > 0; i-- {
		files = append(files, fmt.Sprintf("%s.%d", path, i))
	}
	files = append(files, path)
	ring := make([]string, 0, filter.Lines)
	for _, name := range files {
		file, err := os.Open(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 0, 64<<10), maxLine)
		for scanner.Scan() {
			line := scanner.Text()
			if !match(line, minLevel, filter.Level != "", contains, filter.Since) {
				continue
			}
			if len(ring) == filter.Lines {
				ring = append(ring[:0], ring[1:]...)
			}
			ring = append(ring, line)
		}
		err = scanner.Err()
		if closeErr := file.Close(); closeErr != nil {
			slog.Warn("не удалось закрыть файл при чтении логов", "service", service)
		}
		if err != nil {
			return nil, err
		}
	}
	return ring, nil
}

func match(line string, minLevel int, byLevel bool, contains string, since time.Time) bool {
	if contains != "" && !strings.Contains(strings.ToLower(line), contains) {
		return false
	}
	if !byLevel && since.IsZero() {
		return true
	}
	var entry struct {
		Time  time.Time `json:"time"`
		Level string    `json:"level"`
	}
	if json.Unmarshal([]byte(line), &entry) != nil {
		return false
	}
	if byLevel && levels[strings.ToLower(entry.Level)] < minLevel {
		return false
	}
	return since.IsZero() || !entry.Time.Before(since)
}
