//go:build integration

package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestDeleteProfilePreservesConfirmedDebtAnonymously(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	user := time.Now().UnixNano()
	other := user + 1
	ownReceipt := fmt.Sprintf("%032x", user)
	sharedReceipt := fmt.Sprintf("%032x", other)
	openReceipt := fmt.Sprintf("%032x", other+1)
	day := time.Now().Format("2006-01-02")
	for _, id := range []int64{user, other} {
		if err := p.UpsertUser(ctx, id, fmt.Sprint(id)); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := p.pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, id := range []int64{user, other} {
			if err := p.DeleteProfile(ctx, id); err != nil {
				t.Error(err)
			}
		}
	}()
	var debtID, settledID, incomingID, settlementID int64
	if err := p.pool.QueryRow(ctx, `INSERT INTO debt_settlement_requests
		(creator_id,counterparty_id,creator_name,counterparty_name,kind,net_rub,rate_date,status)
		VALUES ($1,$2,'Личное имя','Сосед','net',0,$3::text::date,'accepted') RETURNING id`, user, other, day).Scan(&settlementID); err != nil {
		t.Fatal(err)
	}
	if err := p.pool.QueryRow(ctx, `INSERT INTO debts (created_by,creditor_id,debtor_id,counterparty,partner_label,amount,lent_at,status,comment)
		VALUES ($1,$1,$2,'Сосед','Личное имя',2000,$3::text::date,'confirmed','Личный комментарий') RETURNING id`, user, other, day).Scan(&debtID); err != nil {
		t.Fatal(err)
	}
	if err := p.pool.QueryRow(ctx, `INSERT INTO debts (created_by,creditor_id,debtor_id,counterparty,amount,lent_at,status,settlement_id)
		VALUES ($2,$2,$1,'Личное имя',300,$3::text::date,'confirmed',$4) RETURNING id`, user, other, day, settlementID).Scan(&settledID); err != nil {
		t.Fatal(err)
	}
	if err := p.pool.QueryRow(ctx, `INSERT INTO debts (created_by,creditor_id,invitee_id,counterparty,amount,lent_at,status,invite_hash,invite_expires_at)
		VALUES ($2,$2,$1,'Личное имя',50,$3::text::date,'pending',$4,now()+interval '2 days') RETURNING id`, user, other, day, ownReceipt).Scan(&incomingID); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO debt_payments (debt_id,created_by,amount,confirmed,paid_at,comment,settlement_id) VALUES
		($1,$2,100,true,$4::text::date,'Личные банковские детали',NULL),($1,$3,200,true,$4::text::date,'Взаимозачёт',$5),
		($1,$2,50,false,$4::text::date,'Черновик возврата',NULL)`, debtID, user, other, day, settlementID)
	exec(`INSERT INTO debt_invite_events(creator_id,invitee_id,event,debt_id) VALUES ($1,$2,'sent',$3),($2,$1,'sent',$4)`, user, other, debtID, incomingID)
	exec(`INSERT INTO auth_tokens(token_hash,user_id,kind,expires_at) VALUES ($1,$2,'session',now()+interval '1 day')`, ownReceipt, user)
	exec(`INSERT INTO expenses(user_id,amount,category,spent_at) VALUES ($1,100,'продукты',$2::text::date),($3,200,'продукты',$2::text::date)`, user, day, other)
	exec(`INSERT INTO receipt_drafts(id,user_id,input,expires_at) VALUES ($1,$2,'{}',now()+interval '1 day')`, ownReceipt, user)
	exec(`INSERT INTO receipt_images(receipt_id,mime,data) VALUES ($1,'image/png',decode('abcd','hex'))`, ownReceipt)
	members := fmt.Sprintf(`{"members":[{"user_id":%d,"name":"Я","submitted":true},{"user_id":%d,"name":"Личное имя","submitted":true,"debt_id":%d}],"mode":"items","state":"committed","request_id":-1}`, other, user, settledID)
	in := fmt.Sprintf(`{"participants":["Я","Личное имя"],"date":%q,"total":10,"shares":[7,3],"items":[],"service":{},"tip":{},"discount":{}}`, day)
	result := fmt.Sprintf(`{"debts":[{"id":%d,"counterparty":"Личное имя","amount":3,"lent_at":%q,"comment":"Личный комментарий"}]}`, settledID, day)
	exec(`INSERT INTO receipt_drafts(id,user_id,input,expires_at,status,collaboration,result)
		VALUES ($1,$2,$3,now()+interval '1 day','committed',$4,$5),
		($6,$2,$3,now()+interval '1 day','draft',$4::jsonb || '{"state":"collecting","request_id":-2}',NULL)`, sharedReceipt, other, in, members, result, openReceipt)

	service := debt.New(p, time.UTC)
	started := time.Now().Add(-48 * time.Hour)
	before, err := service.Balance(ctx, other, started)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteProfile(ctx, user); err != nil {
		t.Fatal(err)
	}
	after, err := service.Balance(ctx, other, started)
	if err != nil || before.CashShift != after.CashShift || before.IOwe != after.IOwe || before.OwedToMe != after.OwedToMe {
		t.Fatalf("баланс изменился: до %+v, после %+v, ошибка %v", before, after, err)
	}
	item, err := service.Get(ctx, debtID, other)
	if err != nil || !item.HasDeletedParty() || item.Counterparty != "Удалённый аккаунт" || item.Other(other) != 0 ||
		item.Comment != "" || item.Remaining != 1700 || item.Unconfirmed != 0 || len(item.Payments) != 2 ||
		item.Payments[0].CreatedBy != other || item.Payments[0].Comment != "" || !item.Payments[1].FromSettlement() {
		t.Fatalf("остаток или история не сохранились: %+v, %v", item, err)
	}
	isClean := false
	if err := p.pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM auth_tokens WHERE user_id=$1)
		AND NOT EXISTS(SELECT FROM receipt_images WHERE receipt_id=$2)
		AND NOT EXISTS(SELECT FROM expenses WHERE user_id=$1)
		AND EXISTS(SELECT FROM expenses WHERE user_id=$3)
		AND NOT EXISTS(SELECT FROM debt_invite_events WHERE creator_id=$1 OR invitee_id=$1)
		AND NOT EXISTS(SELECT FROM debt_settlement_requests WHERE creator_id=$1 OR counterparty_id=$1)`, user, ownReceipt, other).Scan(&isClean); err != nil || !isClean {
		t.Fatalf("личные данные не удалены из рабочей базы: %v", err)
	}
	previousInvite, err := p.GetDebt(ctx, incomingID, other)
	if err != nil || previousInvite.InviteeID != nil || previousInvite.InviteUntil != nil || previousInvite.Counterparty != "Удалённый аккаунт" {
		t.Fatalf("приглашение не отозвано: %+v, %v", previousInvite, err)
	}
	scrubbed, err := p.GetCollaborationReceipt(ctx, sharedReceipt, other)
	if err != nil || scrubbed.Collaboration.Members[1].UserID != 0 || scrubbed.Collaboration.Members[1].Name != "Удалённый аккаунт" ||
		scrubbed.Input.Participants[1] != "Удалённый аккаунт" || scrubbed.Result.Debts[0].Comment != "" || scrubbed.Result.Debts[0].Counterparty != "Удалённый аккаунт" {
		t.Fatalf("следы имени в общем чеке: %+v, %v", scrubbed, err)
	}
	draft, err := p.GetReceipt(ctx, openReceipt, other)
	if err != nil || draft.Collaboration == nil || draft.Collaboration.Members[1].UserID != 0 || draft.Collaboration.Members[1].Amount != "3.00" {
		t.Fatalf("общий черновик потерял обезличенную долю: %+v, %v", draft, err)
	}
	if _, err := p.GetCollaborationReceipt(ctx, openReceipt, user); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("общий черновик доступен удалённому участнику: %v", err)
	}
	if err := p.DeleteProfile(ctx, user); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertUser(ctx, user, "Новый профиль"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.GetDebt(ctx, debtID, user); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("старая запись доступна после регистрации: %v", err)
	}
	if _, err := p.GetCollaborationReceipt(ctx, sharedReceipt, user); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("старый чек доступен после регистрации: %v", err)
	}
	payment, _, err := service.Repay(ctx, domain.CreateDebtPayment{UserID: other, DebtID: debtID, Amount: 70})
	if err != nil || !payment.Confirmed {
		t.Fatalf("возврат обезличенного долга не записан: %+v, %v", payment, err)
	}
	if err := p.DeleteProfile(ctx, other); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteParticipantKeepsOtherReceiptAnswers(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := t.Context()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	users := analyticsUsers(t, p, 4)
	owner, answered, pending, remaining := users[0], users[1], users[2], users[3]
	s := receipt.New(p).WithShareDebts(debt.New(p, time.UTC))
	draft, err := s.Create(ctx, owner, domain.ReceiptInput{Currency: "RUB", Total: 2000,
		Items: []domain.ReceiptItem{{ID: "1", Name: "Суп", Amount: 1000}, {ID: "2", Name: "Чай", Amount: 1000}}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, draft.ID, owner, draft.Revision, domain.ReceiptModeItems)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range users[1:] {
		view, err = s.AddCollaborationParticipant(ctx, draft.ID, owner, view.Revision, id, fmt.Sprint("Гость ", i+1))
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.PublishCollaboration(ctx, draft.ID, owner, view.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SubmitCollaboration(ctx, draft.ID, answered, 1, []string{"1"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{pending, answered} {
		if err := p.DeleteProfile(ctx, id); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Collaboration(ctx, draft.ID, id); !errors.Is(err, domain.ErrReceiptNotFound) {
			t.Fatalf("deleted participant still sees receipt: %v", err)
		}
	}
	view, err = s.Collaboration(ctx, draft.ID, remaining)
	if err != nil || view.SelfSlot != 3 || view.Participants[1].Amount == nil || *view.Participants[1].Amount != 1000 {
		t.Fatalf("remaining participant lost the saved share: %+v, %v", view, err)
	}
	if _, err := s.SubmitCollaboration(ctx, draft.ID, remaining, view.SelfVersion, []string{"1"}, nil); err != nil {
		t.Fatal(err)
	}
	saved, err := s.Get(ctx, draft.ID, owner)
	if err != nil || saved.Result == nil || saved.Result.Expense == nil || saved.Result.Expense.Amount != 500 ||
		len(saved.Result.Debts) != 2 || saved.Result.Debts[0].Amount != 1000 || !saved.Result.Debts[0].Anonymized ||
		saved.Result.Debts[1].Amount != 500 {
		t.Fatalf("receipt accounting changed on profile deletion: %+v, %v", saved.Result, err)
	}
}
