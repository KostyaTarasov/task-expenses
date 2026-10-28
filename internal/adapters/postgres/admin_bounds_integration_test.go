//go:build integration

package postgres

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestAdminSQLBoundsResultsAndRejectsSessionEscape(t *testing.T) {
	url := os.Getenv("ADMIN_DATABASE_URL")
	if url == "" {
		t.Skip("ADMIN_DATABASE_URL is not set")
	}
	a, err := OpenAdminSQL(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, query := range []string{"SET default_transaction_read_only=off; COMMIT; UPDATE users SET name=name WHERE false", `SELECT set_config('default_transaction_read_only','off',false); COMMIT`} {
		if _, err := a.Run(context.Background(), query, false); err == nil || !strings.Contains(err.Error(), "read-only") {
			t.Fatalf("session escape: %v", err)
		}
	}
	out, err := a.Run(context.Background(), "SELECT generate_series(1,1000000)", false)
	if err != nil || len(out.Sets) != 1 || len(out.Sets[0].Rows) != adminMaxRows || !out.Sets[0].Truncated {
		t.Fatalf("row bound: sets=%d err=%v", len(out.Sets), err)
	}
	out, err = a.Run(context.Background(), strings.Repeat("SELECT 1;", adminMaxSets), false)
	if err != nil || len(out.Sets) != adminMaxSets {
		t.Fatalf("set bound at limit: sets=%d err=%v", len(out.Sets), err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	if _, err = a.Run(ctx, strings.Repeat("SELECT 1 WHERE false;", adminMaxSets)+"SELECT pg_sleep(5)", false); err == nil || !strings.Contains(err.Error(), "не более") {
		t.Fatalf("empty result sets bypassed the pre-execution budget: %v", err)
	}
	if _, err = a.Run(context.Background(), "SELECT repeat('x',9000000)", false); err == nil {
		t.Fatal("oversized protocol message accepted")
	}
	out, err = a.Run(context.Background(), "SELECT 1", false)
	if err != nil || len(out.Sets) != 1 || *out.Sets[0].Rows[0][0] != "1" {
		t.Fatalf("pool did not recover after bounded read: %+v %v", out, err)
	}
}

func TestAdminSQLReleasesSessionLocks(t *testing.T) {
	url := os.Getenv("ADMIN_DATABASE_URL")
	if url == "" {
		t.Skip("ADMIN_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a, err := OpenAdminSQL(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	observer, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := observer.Close(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	for _, tc := range []struct {
		name  string
		write bool
		fail  bool
	}{{"read-success", false, false}, {"read-error", false, true}, {"write-success", true, false}, {"write-error", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			query := "SELECT pg_try_advisory_lock(2147282511, 715)"
			if tc.fail {
				query += "; SELECT 1/0"
			}
			out, err := a.Run(ctx, query, tc.write)
			if tc.fail != (err != nil) {
				t.Fatalf("query error=%v, want failure=%v", err, tc.fail)
			}
			if !tc.fail && (len(out.Sets) != 1 || *out.Sets[0].Rows[0][0] != "t") {
				t.Fatalf("session lock was not acquired: %+v", out)
			}
			var released bool
			if err := observer.QueryRow(ctx, "SELECT pg_try_advisory_lock(2147282511, 715)").Scan(&released); err != nil {
				t.Fatal(err)
			}
			if !released {
				t.Fatal("session lock escaped the administrative query into the pool")
			}
			if _, err := observer.Exec(ctx, "SELECT pg_advisory_unlock(2147282511, 715)"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAdminSQLRejectsEarlyTransactionEndBeforeAnyWrite(t *testing.T) {
	url := os.Getenv("ADMIN_DATABASE_URL")
	if url == "" {
		t.Skip("ADMIN_DATABASE_URL is not set")
	}
	ctx := context.Background()
	a, err := OpenAdminSQL(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	defer func() {
		if _, err := a.Run(ctx, "DELETE FROM users WHERE telegram_id = -425243", true); err != nil {
			t.Error(err)
		}
	}()
	for _, command := range []string{"END", "ABORT", "PREPARE TRANSACTION 'admin-detached'"} {
		query := fmt.Sprintf("INSERT INTO users (telegram_id, name) VALUES (-425243, 'transaction-test'); %s; SELECT 1/0", command)
		if _, err := a.Run(ctx, query, true); err == nil || !strings.Contains(err.Error(), "управление транзакцией") {
			t.Fatalf("transaction command %s was not rejected before execution: %v", command, err)
		}
		out, err := a.Run(ctx, "SELECT count(*) FROM users WHERE telegram_id = -425243", false)
		if err != nil || len(out.Sets) != 1 || *out.Sets[0].Rows[0][0] != "0" {
			t.Fatalf("transaction command %s committed a partial write: %+v, %v", command, out, err)
		}
	}
}
