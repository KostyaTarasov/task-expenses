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
	expired, err := p.CreateOperationEditSession(ctx, users[0], nil, nil, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	active, err := p.CreateOperationEditSession(ctx, users[1], nil, nil, now.Add(time.Minute))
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
	if _, _, err := p.GetOperationEditSession(ctx, active, users[1]); err != nil {
		t.Fatalf("действующая сессия удалена: %v", err)
	}
}
