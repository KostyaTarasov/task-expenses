//go:build integration

package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
)

// ADMIN_DATABASE_URL — подключение роли agent_rw, созданной deploy/agent_rw.sql.
func TestAdminSQLRespectsRoleAndTransaction(t *testing.T) {
	url := os.Getenv("ADMIN_DATABASE_URL")
	if url == "" {
		t.Skip("ADMIN_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := OpenAdminSQL(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()

	result, err := admin.Run(ctx, "SELECT 1 AS one, NULL AS nothing; SELECT 'два'", false)
	if err != nil || len(result.Sets) != 2 || result.Sets[0].Columns[0] != "one" || *result.Sets[0].Rows[0][0] != "1" || result.Sets[0].Rows[0][1] != nil || *result.Sets[1].Rows[0][0] != "два" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if _, err := admin.Run(ctx, "UPDATE users SET name = name", false); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("read-only update err = %v", err)
	}
	// Запрос не выходит из режима чтения, завершив транзакцию сам.
	if _, err := admin.Run(ctx, "COMMIT; UPDATE users SET name = name WHERE false", false); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("read-only escaped via COMMIT: err = %v", err)
	}
	result, err = admin.Run(ctx, "UPDATE users SET name = name WHERE false", true)
	if err != nil || result.Sets[0].Command != "UPDATE 0" {
		t.Fatalf("write = %+v, err = %v", result, err)
	}
	for _, query := range []string{"DROP TABLE expenses", "TRUNCATE expenses", "ALTER TABLE users ADD COLUMN x int", "SELECT * FROM auth_tokens"} {
		if _, err := admin.Run(ctx, query, true); err == nil {
			t.Fatalf("%s: allowed", query)
		}
	}
	// Ошибка в середине откатывает всё, что было до неё.
	if _, err := admin.Run(ctx, "INSERT INTO users (telegram_id, name) VALUES (-424242, 'тест'); SELECT 1/0", true); err == nil {
		t.Fatal("division by zero passed")
	}
	result, err = admin.Run(ctx, "SELECT count(*) FROM users WHERE telegram_id = -424242", false)
	if err != nil || *result.Sets[0].Rows[0][0] != "0" {
		t.Fatalf("failed transaction kept a row: %+v, %v", result, err)
	}
	result, err = admin.Run(ctx, "SELECT g FROM generate_series(1, 600) g", false)
	if err != nil || len(result.Sets[0].Rows) != adminMaxRows || !result.Sets[0].Truncated {
		t.Fatalf("rows = %d, truncated = %v, err = %v", len(result.Sets[0].Rows), result.Sets[0].Truncated, err)
	}
	if _, err := admin.Run(ctx, "SELECT pg_sleep(16)", false); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("timeout err = %v", err)
	}
	// После ошибок соединения пула снова работают.
	if _, err := admin.Run(ctx, "SELECT 1", false); err != nil {
		t.Fatal(err)
	}
}
