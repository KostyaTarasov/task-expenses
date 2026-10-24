package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	// MinAdminToken — короче токен не принимается: его нельзя подобрать перебором.
	MinAdminToken      = 32
	adminRequestsLimit = 60
	adminFailuresLimit = 5
	adminWindow        = 10 * time.Minute
	adminMaxQuery      = 64 << 10
	adminSQLTimeout    = 20 * time.Second
	adminMaxLogLines   = 2000
)

// AdminSQL выполняет служебный SQL ограниченной ролью.
type AdminSQL interface {
	Run(ctx context.Context, query string, write bool) (domain.AdminSQLResult, error)
}

// AdminLogs отдаёт последние строки логов сервиса.
type AdminLogs interface {
	Tail(service string, filter domain.LogFilter) ([]string, error)
}

// admin — служебный доступ по токену из ADMIN_TOKEN: SQL и логи. Без токена адреса отвечают 404, как
// будто их нет. Сессии панели здесь не действуют, а в лог пишется только факт запроса, без его текста.
type admin struct {
	token  [32]byte
	on     bool
	sql    AdminSQL
	logs   AdminLogs
	logger *slog.Logger
	now    func() time.Time

	mu       sync.Mutex
	requests []time.Time
	failures []time.Time
}

// NewAdmin возвращает обработчик /api/admin/. sql и logs могут быть nil — тогда соответствующий адрес
// отвечает, что он не настроен.
func NewAdmin(token string, sql AdminSQL, logs AdminLogs, logger *slog.Logger) http.Handler {
	return newAdmin(token, sql, logs, logger, time.Now)
}

func newAdmin(token string, sql AdminSQL, logs AdminLogs, logger *slog.Logger, now func() time.Time) http.Handler {
	a := &admin{sql: sql, logs: logs, logger: logger, now: now}
	if len(token) >= MinAdminToken {
		a.token, a.on = sha256.Sum256([]byte(token)), true
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/admin/sql", a.runSQL)
	mux.HandleFunc("GET /api/admin/logs", a.tailLogs)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := a.allow(r)
		if status != http.StatusOK {
			if status == http.StatusNotFound {
				http.NotFound(w, r)
			} else {
				writeJSON(w, status, map[string]string{"error": http.StatusText(status)})
			}
			a.logger.Warn("служебный запрос отклонён", "path", r.URL.Path, "status", status)
			return
		}
		mux.ServeHTTP(w, r)
		a.logger.Info("служебный запрос", "method", r.Method, "path", r.URL.Path)
	})
}

// allow проверяет токен и частоту. Неверных токенов — не больше adminFailuresLimit за adminWindow, дальше
// подбор получает 429. Верный токен этот счётчик не закрывает, иначе любой мог бы заблокировать служебный
// доступ владельцу; его запросы ограничены отдельно — adminRequestsLimit за adminWindow.
func (a *admin) allow(r *http.Request) int {
	if !a.on {
		return http.StatusNotFound
	}
	given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	sum := sha256.Sum256([]byte(given))
	valid := ok && subtle.ConstantTimeCompare(sum[:], a.token[:]) == 1
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if !valid {
		a.failures = recent(a.failures, now)
		if len(a.failures) >= adminFailuresLimit {
			return http.StatusTooManyRequests
		}
		a.failures = append(a.failures, now)
		return http.StatusUnauthorized
	}
	a.requests = recent(a.requests, now)
	if len(a.requests) >= adminRequestsLimit {
		return http.StatusTooManyRequests
	}
	a.requests = append(a.requests, now)
	return http.StatusOK
}

func recent(times []time.Time, now time.Time) []time.Time {
	kept := times[:0]
	for _, t := range times {
		if now.Sub(t) < adminWindow {
			kept = append(kept, t)
		}
	}
	return kept
}

type adminSQLInput struct {
	Query string `json:"query"`
	Write bool   `json:"write"`
}

func (a *admin) runSQL(w http.ResponseWriter, r *http.Request) {
	if a.sql == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "служебный SQL не настроен: задайте ADMIN_DATABASE_URL"})
		return
	}
	var input adminSQLInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, adminMaxQuery))
	if err := decoder.Decode(&input); err != nil || strings.TrimSpace(input.Query) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "нужен JSON {\"query\": \"…\", \"write\": false}"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), adminSQLTimeout)
	defer cancel()
	result, err := a.sql.Run(ctx, input.Query, input.Write)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *admin) tailLogs(w http.ResponseWriter, r *http.Request) {
	if a.logs == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "логи в файлы не пишутся: задайте LOG_DIR"})
		return
	}
	query := r.URL.Query()
	filter := domain.LogFilter{Lines: 200, Level: query.Get("level"), Contains: query.Get("grep")}
	if raw := query.Get("lines"); raw != "" {
		lines, err := strconv.Atoi(raw)
		if err != nil || lines < 1 || lines > adminMaxLogLines {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "lines — от 1 до 2000"})
			return
		}
		filter.Lines = lines
	}
	if raw := query.Get("since"); raw != "" {
		ago, err := time.ParseDuration(raw)
		if err != nil || ago <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "since — длительность, например 30m или 2h"})
			return
		}
		filter.Since = a.now().Add(-ago)
	}
	lines, err := a.logs.Tail(query.Get("service"), filter)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, domain.ErrValidation) {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"lines": lines})
}
