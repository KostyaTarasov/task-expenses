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
		if _, err := p.pool.Exec(ctx, `DELETE FROM payment_details WHERE user_id = ANY($1)`, []int64{owner, other}); err != nil {
			t.Error(err)
		}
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
	if err := p.AddPaymentDetails(ctx, owner, []domain.PaymentDetails{{Bank: "Т-Банк", Number: "+79001234567"}, {Bank: "BoG", Number: "GE29BG00000000000000"}}); err != nil {
		t.Fatal(err)
	}
	if err := p.AddPaymentDetails(ctx, owner, []domain.PaymentDetails{{Bank: "Яндекс", Number: "+79001234567"}}); err != nil {
		t.Fatal(err)
	}
	details, err := p.PaymentDetails(ctx, []int64{owner, other})
	mine := details[owner]
	if err != nil || len(details) != 1 || len(mine) != 2 || mine[0].Bank != "Яндекс" || mine[1].Number != "GE29BG00000000000000" {
		t.Fatalf("details = %+v err %v", details, err)
	}
	if prompted, err := p.MarkPaymentPrompted(ctx, other); err != nil || !prompted {
		t.Fatalf("other prompt = %v %v", prompted, err)
	}
	if err := p.DeletePaymentDetails(ctx, other, mine[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := p.DeletePaymentDetails(ctx, owner, mine[0].ID); err != nil {
		t.Fatal(err)
	}
	if details, err = p.PaymentDetails(ctx, []int64{owner}); err != nil || len(details[owner]) != 1 || details[owner][0].ID != mine[1].ID {
		t.Fatalf("after delete = %+v err %v", details, err)
	}
}
