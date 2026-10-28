//go:build integration

package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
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
	out, err = a.Run(context.Background(), strings.Repeat("SELECT 1;", adminMaxSets+10), false)
	if err != nil || len(out.Sets) > adminMaxSets || !out.Sets[len(out.Sets)-1].Truncated {
		t.Fatalf("set bound: sets=%d err=%v", len(out.Sets), err)
	}
	if _, err = a.Run(context.Background(), "SELECT repeat('x',9000000)", false); err == nil {
		t.Fatal("oversized protocol message accepted")
	}
	out, err = a.Run(context.Background(), "SELECT 1", false)
	if err != nil || len(out.Sets) != 1 || *out.Sets[0].Rows[0][0] != "1" {
		t.Fatalf("pool did not recover after bounded read: %+v %v", out, err)
	}
}
