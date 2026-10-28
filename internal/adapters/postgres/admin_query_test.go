package postgres

import "testing"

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
