package postgres

import (
	"strings"
	"testing"
)

func TestAdminQueriesCannotEscapeTransactionOrChangeSession(t *testing.T) {
	for _, query := range []string{"COMMIT; UPDATE users SET name='bad'", "SELECT set_config('default_transaction_read_only','off',false)", `SELECT pg_catalog."set_config"('x','y',false)`, "SET statement_timeout=0", "RESET ALL", "SELECT '\\'; COMMIT", "SELECT 1;-- comment\rCOMMIT", `SELECT U&"s\0065t_config"('x','y',false)`} {
		if err := validateAdminQuery(query, false); err == nil {
			t.Fatalf("escaped readonly: %s", query)
		}
	}
	for _, query := range []string{"SELECT 'COMMIT; SET'; SELECT 1", `SELECT $$SET_CONFIG('x','y',false)$$`, "SELECT 1 /* outer /* COMMIT */ SET */", `SELECT E'a\'COMMIT'`, "UPDATE users SET name='new'"} {
		write := query == "UPDATE users SET name='new'"
		if err := validateAdminQuery(query, write); err != nil {
			t.Fatalf("rejected valid query %s: %v", query, err)
		}
	}
}

func TestAdminReadOnlyStatementBudget(t *testing.T) {
	atLimit := strings.Repeat("SELECT ';' WHERE false; /* ; */", adminMaxSets)
	if err := validateAdminQuery(atLimit, false); err != nil {
		t.Fatalf("valid multiSELECT rejected: %v", err)
	}
	if err := validateAdminQuery(atLimit+"SELECT 1", false); err == nil {
		t.Fatal("empty result sets bypassed the statement budget")
	}
	if err := validateAdminQuery(atLimit+"UPDATE users SET name=name WHERE false", true); err != nil {
		t.Fatalf("write batch was limited by the read-only budget: %v", err)
	}
}

func TestAdminWriteCannotCommitOrRollbackOutsideWrapper(t *testing.T) {
	for _, query := range []string{
		"UPDATE users SET name=name; END; SELECT 1/0",
		"UPDATE users SET name=name; ABORT; UPDATE users SET name='bad'",
		"UPDATE users SET name=name; PREPARE TRANSACTION 'detached'",
	} {
		if err := validateAdminQuery(query, true); err == nil {
			t.Fatalf("write transaction escaped: %s", query)
		}
	}
}
