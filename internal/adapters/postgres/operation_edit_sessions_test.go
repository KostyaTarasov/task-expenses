package postgres

import (
	"context"
	"testing"
	"time"
)

func TestCreateOperationEditSessionRemovesOnlyExpired(t *testing.T) {
	p := analyticsDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	users := analyticsUsers(t, p, 2)
	now := time.Now()
	expired, err := p.CreateOperationEditSession(ctx, users[0], nil, []int64{10}, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	active, err := p.CreateOperationEditSession(ctx, users[1], []int64{20}, nil, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	var expiredExists bool
	if err := p.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM operation_edit_sessions WHERE id=$1)`, expired).Scan(&expiredExists); err != nil {
		t.Fatal(err)
	}
	if expiredExists {
		t.Fatal("истёкшая сессия осталась в PostgreSQL")
	}
	expenseIDs, incomeIDs, err := p.GetOperationEditSession(ctx, active, users[1])
	if err != nil {
		t.Fatalf("действующая сессия удалена: %v", err)
	}
	if len(expenseIDs) != 1 || expenseIDs[0] != 20 || len(incomeIDs) != 0 {
		t.Fatalf("списки операций = %v, %v", expenseIDs, incomeIDs)
	}
}
