package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestPostgresPaymentDetails(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	owner, other := time.Now().UnixNano(), time.Now().UnixNano()+1
	for _, id := range []int64{owner, other} {
		if err := p.UpsertUser(ctx, id, "Реквизиты"); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		if _, err := p.pool.Exec(ctx, `DELETE FROM users WHERE telegram_id = ANY($1)`, []int64{owner, other}); err != nil {
			t.Error(err)
		}
	}()
	if first, err := p.MarkPaymentPrompted(ctx, owner); err != nil || !first {
		t.Fatalf("first prompt = %v %v", first, err)
	}
	if again, err := p.MarkPaymentPrompted(ctx, owner); err != nil || again {
		t.Fatalf("second prompt = %v %v", again, err)
	}
	want := domain.PaymentDetails{Bank: "Т-Банк", Number: "+79001234567"}
	if err := p.SetPaymentDetails(ctx, owner, want); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertUser(ctx, owner, "Новое имя"); err != nil {
		t.Fatal(err)
	}
	details, err := p.PaymentDetails(ctx, []int64{owner, other})
	if err != nil || len(details) != 1 || details[owner] != want {
		t.Fatalf("details = %+v err %v", details, err)
	}
	if prompted, err := p.MarkPaymentPrompted(ctx, other); err != nil || !prompted {
		t.Fatalf("other prompt = %v %v", prompted, err)
	}
	if err := p.SetPaymentDetails(ctx, owner, domain.PaymentDetails{}); err != nil {
		t.Fatal(err)
	}
	if details, err = p.PaymentDetails(ctx, []int64{owner}); err != nil || len(details) != 0 {
		t.Fatalf("cleared details = %+v err %v", details, err)
	}
}
