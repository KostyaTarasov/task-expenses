package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	adminMaxRows    = 500
	adminMaxValue   = 2000
	adminMaxBytes   = 1 << 20
	adminMaxSets    = 20
	adminMaxColumns = 128
)

// AdminSQL выполняет служебные запросы отдельным подключением с ограниченной ролью (agent_rw):
// права задаёт роль, а здесь — одна транзакция, тайм-ауты и предел ответа.
type AdminSQL struct{ pool *pgxpool.Pool }

func OpenAdminSQL(ctx context.Context, url string) (*AdminSQL, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	config.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	return &AdminSQL{pool: pool}, nil
}

func (a *AdminSQL) Close() { a.pool.Close() }

// Run выполняет запрос (можно несколько команд через «;») одной транзакцией: при любой ошибке ничего
// не сохраняется. Без write транзакция только на чтение.
func (a *AdminSQL) Run(ctx context.Context, query string, write bool) (domain.AdminSQLResult, error) {
	if err := validateAdminQuery(query, write); err != nil {
		return domain.AdminSQLResult{}, err
	}
	conn, err := a.pool.Acquire(ctx)
	if err != nil {
		return domain.AdminSQLResult{}, err
	}
	// Соединение в незавершённой транзакции пул закрывает сам, в следующий запрос оно не попадёт.
	defer releaseAdminConn(conn)
	pg := conn.Conn().PgConn()
	pg.Frontend().SetMaxBodyLen(8 << 20)
	// Режим чтения задаётся и на всю сессию: если запрос сам завершит транзакцию («COMMIT; UPDATE …»),
	// дальше он всё равно только читает. Соединение переиспользуется, поэтому режим ставится при каждом запуске.
	mode, begin := "on", "BEGIN READ ONLY"
	if write {
		mode, begin = "off", "BEGIN"
	}
	// SET — отдельным запросом: в одном запросе с BEGIN он попал бы в ту же транзакцию со старым режимом.
	if _, err := pg.Exec(ctx, "SET standard_conforming_strings = on; SET default_transaction_read_only = "+mode).ReadAll(); err != nil {
		return domain.AdminSQLResult{}, err
	}
	if _, err := pg.Exec(ctx, begin+"; SET LOCAL statement_timeout = '15s'; SET LOCAL lock_timeout = '5s'").ReadAll(); err != nil {
		return domain.AdminSQLResult{}, err
	}
	out, truncated, err := readAdminResults(ctx, pg, query, write)
	if err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, _ = pg.Exec(rollbackCtx, "ROLLBACK").ReadAll()
		return domain.AdminSQLResult{}, err
	}
	if truncated && !write {
		return out, nil
	}
	if _, err := pg.Exec(ctx, "COMMIT").ReadAll(); err != nil {
		return domain.AdminSQLResult{}, fmt.Errorf("не удалось сохранить: %w", err)
	}
	return out, nil
}

func releaseAdminConn(conn *pgxpool.Conn) {
	pg := conn.Conn().PgConn()
	if !pg.IsClosed() && pg.TxStatus() == 'I' {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if _, err := pg.Exec(ctx, "DISCARD ALL").ReadAll(); err != nil {
			_ = pg.Close(ctx)
		}
		cancel()
	}
	conn.Release()
}

func readAdminResults(ctx context.Context, pg *pgconn.PgConn, query string, write bool) (domain.AdminSQLResult, bool, error) {
	queryCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	reader := pg.Exec(queryCtx, query)
	out := domain.AdminSQLResult{Sets: []domain.AdminSQLSet{}}
	left, used := adminMaxRows, 0
	limited := false
	for reader.NextResult() {
		if len(out.Sets) >= adminMaxSets && !write {
			out.Sets[len(out.Sets)-1].Truncated = true
			cancel()
			_ = reader.Close()
			return out, true, nil
		}
		rows := reader.ResultReader()
		set := domain.AdminSQLSet{}
		fields := rows.FieldDescriptions()
		if len(fields) > adminMaxColumns {
			cancel()
			_ = reader.Close()
			return domain.AdminSQLResult{}, false, fmt.Errorf("слишком много колонок в служебном запросе")
		}
		for _, field := range fields {
			set.Columns = append(set.Columns, field.Name)
			used += len(field.Name)
		}
		keepSet := len(out.Sets) < adminMaxSets
		for rows.NextRow() {
			if !keepSet || left == 0 || used >= adminMaxBytes {
				limited = true
				set.Truncated = true
				if !write {
					break
				}
				continue
			}
			values := make([]*string, len(rows.Values()))
			for i, raw := range rows.Values() {
				if raw == nil {
					continue
				}
				n := min(len(raw), adminMaxValue, max(0, adminMaxBytes-used))
				for n > 0 && n < len(raw) && !utf8.RuneStart(raw[n]) {
					n--
				}
				value := string(raw[:n])
				if n < len(raw) {
					value += "…"
					set.Truncated = true
				}
				values[i] = &value
				used += len(value)
			}
			left--
			set.Rows = append(set.Rows, values)
		}
		if limited && !write {
			if keepSet {
				out.Sets = append(out.Sets, set)
			} else if len(out.Sets) > 0 {
				out.Sets[len(out.Sets)-1].Truncated = true
			}
			cancel()
			_ = reader.Close()
			return out, true, nil
		}
		tag, err := rows.Close()
		if err != nil {
			_ = reader.Close()
			return domain.AdminSQLResult{}, false, err
		}
		set.Command = tag.String()
		if keepSet {
			out.Sets = append(out.Sets, set)
		} else if len(out.Sets) > 0 {
			out.Sets[len(out.Sets)-1].Truncated = true
		}
	}
	if err := reader.Close(); err != nil {
		return domain.AdminSQLResult{}, false, err
	}
	return out, false, nil
}

func validateAdminQuery(query string, write bool) error {
	blocked := map[string]bool{"SET": true, "RESET": true, "COMMIT": true, "END": true, "ROLLBACK": true, "ABORT": true, "BEGIN": true, "START": true, "SAVEPOINT": true, "RELEASE": true, "PREPARE": true, "DO": true, "CALL": true, "COPY": true, "SET_CONFIG": true, "UNSUPPORTED_ESCAPE": true}
	tokens := adminSQLTokens(query)
	first := true
	statements := 0
	for _, token := range tokens {
		if token == ";" {
			first = true
			continue
		}
		if first {
			statements++
			if !write && statements > adminMaxSets {
				return fmt.Errorf("read-only: не более %d команд в одном служебном запросе", adminMaxSets)
			}
		}
		if token == "SET_CONFIG" || token == "UNSUPPORTED_ESCAPE" || first && blocked[token] {
			prefix := ""
			if !write {
				prefix = "read-only: "
			}
			return fmt.Errorf("%sуправление транзакцией и настройками соединения в служебном запросе запрещено", prefix)
		}
		first = false
	}
	return nil
}

func adminSQLTokens(sql string) []string {
	var out []string
	for i := 0; i < len(sql); {
		if sql[i] == ';' {
			out = append(out, ";")
			i++
			continue
		}
		if sql[i] == '\'' {
			escaped := i > 0 && (sql[i-1] == 'e' || sql[i-1] == 'E') && (i < 2 || !unicode.IsLetter(rune(sql[i-2])) && sql[i-2] != '_')
			i++
			for i < len(sql) {
				if sql[i] == '\'' {
					i++
					if i < len(sql) && sql[i] == '\'' {
						i++
						continue
					}
					break
				}
				if escaped && sql[i] == '\\' && i+1 < len(sql) {
					i += 2
				} else {
					i++
				}
			}
			continue
		}
		if i+1 < len(sql) && sql[i:i+2] == "--" {
			for i < len(sql) && sql[i] != '\n' && sql[i] != '\r' {
				i++
			}
			continue
		}
		if i+1 < len(sql) && sql[i:i+2] == "/*" {
			depth := 1
			i += 2
			for i < len(sql) && depth > 0 {
				if i+1 < len(sql) && sql[i:i+2] == "/*" {
					depth++
					i += 2
				} else if i+1 < len(sql) && sql[i:i+2] == "*/" {
					depth--
					i += 2
				} else {
					i++
				}
			}
			continue
		}
		if sql[i] == '$' {
			end := i + 1
			for end < len(sql) && (unicode.IsLetter(rune(sql[end])) || unicode.IsDigit(rune(sql[end])) || sql[end] == '_') {
				end++
			}
			if end < len(sql) && sql[end] == '$' {
				tag := sql[i : end+1]
				if close := strings.Index(sql[end+1:], tag); close >= 0 {
					i = end + 1 + close + len(tag)
					continue
				}
			}
		}
		if sql[i] == '"' {
			i++
			var token strings.Builder
			for i < len(sql) {
				if sql[i] == '"' {
					i++
					if i < len(sql) && sql[i] == '"' {
						token.WriteByte('"')
						i++
						continue
					}
					break
				}
				token.WriteByte(sql[i])
				i++
			}
			if strings.Contains(token.String(), "\\") {
				out = append(out, "UNSUPPORTED_ESCAPE")
			}
			out = append(out, strings.ToUpper(token.String()))
			continue
		}
		if unicode.IsLetter(rune(sql[i])) || sql[i] == '_' {
			start := i
			i++
			for i < len(sql) && (unicode.IsLetter(rune(sql[i])) || unicode.IsDigit(rune(sql[i])) || sql[i] == '_') {
				i++
			}
			out = append(out, strings.ToUpper(sql[start:i]))
			continue
		}
		i++
	}
	return out
}
