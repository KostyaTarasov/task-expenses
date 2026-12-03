package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestReofferChangedInviteRestoresMenu(t *testing.T) {
	for _, tt := range []struct {
		name  string
		stale bool
	}{
		{name: "условия не изменились"},
		{name: "долг больше не личный", stale: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := newDebtBot(t)
			d.handler.investments = &invest.Service{}
			ctx := context.Background()
			created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500})
			if err != nil {
				t.Fatal(err)
			}
			if tt.stale {
				if _, _, err := d.debts.CreateInvite(ctx, created.ID, 1); err != nil {
					t.Fatal(err)
				}
			}
			invite := newPendingInvite(created.ID, "", "", domain.LanguageRussian, nil)
			d.handler.rememberInvite(1, invite)
			d.fake.reset()

			d.handler.reofferChangedInvite(ctx, d.client, 1, 1, invite, debtTerms(created))

			if _, ok := d.handler.pendingInvite(1); ok {
				t.Fatal("forgotten invite step must not stay pending")
			}
			menu := d.fake.find(t, "sendMessage", "1", textMenuRestored)
			if !strings.Contains(menu.form["reply_markup"], buttonBudget) {
				t.Fatalf("menu keyboard missing: %s", menu.form["reply_markup"])
			}
		})
	}
}

func TestReofferChangedInviteKeepsUpdatedOffer(t *testing.T) {
	d := newDebtBot(t)
	d.handler.investments = &invest.Service{}
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500})
	if err != nil {
		t.Fatal(err)
	}
	invite := newPendingInvite(created.ID, "", "", domain.LanguageRussian, nil)
	d.handler.rememberInvite(1, invite)
	amount := domain.Money(900)
	if _, err := d.debts.Update(ctx, created.ID, 1, domain.UpdateDebt{Amount: &amount}); err != nil {
		t.Fatal(err)
	}
	d.fake.reset()

	d.handler.reofferChangedInvite(ctx, d.client, 1, 1, invite, debtTerms(created)+"old")

	if _, ok := d.handler.pendingInvite(1); !ok {
		t.Fatal("changed invite step must stay pending")
	}
	d.fake.find(t, "sendMessage", "1", "Кому? Выбери внизу")
	d.fake.mu.Lock()
	defer d.fake.mu.Unlock()
	for _, call := range d.fake.calls {
		if strings.Contains(call.form["text"], textMenuRestored) {
			t.Fatalf("menu restored instead of reoffering invite: %+v", call)
		}
	}
}

func TestEnglishInviteStepUsesEnglishButtons(t *testing.T) {
	d := newDebtBot(t)
	d.handler.investments = &invest.Service{}
	d.handler.service = budget.New(d.store, time.UTC).WithLanguage(d.store)
	ctx := context.Background()
	if err := d.store.SetLanguage(ctx, 1, domain.LanguageEnglish); err != nil {
		t.Fatal(err)
	}
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Bob", Amount: 500})
	if err != nil {
		t.Fatal(err)
	}
	d.fake.reset()
	d.handler.offerInvites(ctx, d.client, 1, 1, []int64{created.ID})
	step := d.fake.find(t, "sendMessage", "1", "To whom? Choose below")
	for _, want := range []string{buttonPickContactEN, buttonBackEN} {
		if !strings.Contains(step.form["reply_markup"], want) {
			t.Fatalf("keyboard %s lacks %q", step.form["reply_markup"], want)
		}
	}
}
