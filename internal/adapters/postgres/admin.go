package postgres

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	adminMaxRows  = 500
	adminMaxValue = 2000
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
	conn, err := a.pool.Acquire(ctx)
	if err != nil {
		return domain.AdminSQLResult{}, err
	}
	// Соединение в незавершённой транзакции пул закрывает сам, в следующий запрос оно не попадёт.
	defer conn.Release()
	pg := conn.Conn().PgConn()
	// Режим чтения задаётся и на всю сессию: если запрос сам завершит транзакцию («COMMIT; UPDATE …»),
	// дальше он всё равно только читает. Соединение переиспользуется, поэтому режим ставится при каждом запуске.
	mode, begin := "on", "BEGIN READ ONLY"
	if write {
		mode, begin = "off", "BEGIN"
	}
	// SET — отдельным запросом: в одном запросе с BEGIN он попал бы в ту же транзакцию со старым режимом.
	if _, err := pg.Exec(ctx, "SET default_transaction_read_only = "+mode).ReadAll(); err != nil {
		return domain.AdminSQLResult{}, err
	}
	if _, err := pg.Exec(ctx, begin+"; SET LOCAL statement_timeout = '15s'; SET LOCAL lock_timeout = '5s'").ReadAll(); err != nil {
		return domain.AdminSQLResult{}, err
	}
	results, err := pg.Exec(ctx, query).ReadAll()
	if err != nil {
		_, _ = pg.Exec(context.WithoutCancel(ctx), "ROLLBACK").ReadAll()
		return domain.AdminSQLResult{}, err
	}
	if _, err := pg.Exec(ctx, "COMMIT").ReadAll(); err != nil {
		return domain.AdminSQLResult{}, fmt.Errorf("не удалось сохранить: %w", err)
	}
	out := domain.AdminSQLResult{Sets: []domain.AdminSQLSet{}}
	left := adminMaxRows
	for _, result := range results {
		set := domain.AdminSQLSet{Command: result.CommandTag.String()}
		for _, field := range result.FieldDescriptions {
			set.Columns = append(set.Columns, field.Name)
		}
		for _, row := range result.Rows {
			if left == 0 {
				set.Truncated = true
				break
			}
			left--
			values := make([]*string, len(row))
			for i, raw := range row {
				if raw == nil {
					continue
				}
				value := string(raw)
				if len(value) > adminMaxValue {
					cut := adminMaxValue
					for cut > 0 && !utf8.RuneStart(value[cut]) {
						cut--
					}
					value = value[:cut] + "…"
				}
				values[i] = &value
			}
			set.Rows = append(set.Rows, values)
		}
		out.Sets = append(out.Sets, set)
	}
	return out, nil
}
