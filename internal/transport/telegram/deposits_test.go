package telegram

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type maturedDepositsRepo struct {
	invest.Repository
	deposits []domain.Deposit
	snoozed  map[int64]bool
}

func (r *maturedDepositsRepo) ListDeposits(_ context.Context, userID *int64) ([]domain.Deposit, error) {
	var out []domain.Deposit
	for _, deposit := range r.deposits {
		if userID == nil || deposit.UserID == *userID {
			out = append(out, deposit)
		}
	}
	return out, nil
}

func (r *maturedDepositsRepo) CloseDeposit(_ context.Context, id int64, userID *int64, closedAt time.Time) (domain.Deposit, error) {
	for i := range r.deposits {
		if r.deposits[i].ID == id && userID != nil && r.deposits[i].UserID == *userID && r.deposits[i].ClosedAt == nil {
			r.deposits[i].ClosedAt = &domain.Date{Time: closedAt}
			return r.deposits[i], nil
		}
	}
	return domain.Deposit{}, domain.ErrDepositNotFound
}

func (r *maturedDepositsRepo) CreateDeposit(_ context.Context, in domain.CreateDeposit) (domain.Deposit, error) {
	d := domain.Deposit{ID: int64(len(r.deposits) + 1), UserID: in.UserID, Bank: in.Bank, Principal: in.Principal, Currency: in.Currency, RateBP: in.RateBP, OpenedAt: domain.Date{Time: in.OpenedAt}, TermMonths: in.TermMonths, TermDays: in.TermDays, Payout: in.Payout}
	r.deposits = append(r.deposits, d)
	return d, nil
}

func (r *maturedDepositsRepo) MarkDepositReminded(context.Context, int64, int64, time.Time) error {
	return nil
}

func (r *maturedDepositsRepo) NotificationsEnabled(context.Context, int64) (bool, error) {
	return false, nil
}

func (r *maturedDepositsRepo) SnoozeDepositReminder(_ context.Context, id, userID int64) error {
	for _, deposit := range r.deposits {
		if deposit.ID == id && deposit.UserID == userID {
			r.snoozed[id] = true
			return nil
		}
	}
	return domain.ErrDepositNotFound
}

type depositAccountRepo struct {
	budget.AccountRepository
	account domain.Account
}

func (r depositAccountRepo) GetAccount(_ context.Context, id int64, userID *int64) (domain.Account, error) {
	if id != r.account.ID || userID == nil || *userID != r.account.UserID {
		return domain.Account{}, domain.ErrAccountNotFound
	}
	return r.account, nil
}

func TestMaturedDepositButtonsCloseProlongAndSnoozeOnlyOwnDeposit(t *testing.T) {
	d := newDebtBot(t)
	days := 14
	account := domain.Account{ID: 3, UserID: 1, Name: "TBC & карта", Currency: "GEL", Archived: true}
	d.handler.service.WithAccounts(depositAccountRepo{account: account})
	opened := domain.Date{Time: time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)}
	repo := &maturedDepositsRepo{snoozed: map[int64]bool{}, deposits: []domain.Deposit{
		{ID: 1, UserID: 1, Bank: "Яндекс Банк", Principal: 10000000, Currency: "RUB", RateBP: 1400, OpenedAt: opened, TermDays: &days, Payout: domain.PayoutAtEnd},
		{ID: 2, UserID: 1, Bank: "TBC", Principal: 5000000, Currency: "GEL", RateBP: 1200, OpenedAt: opened, TermDays: &days, Payout: domain.PayoutMonthly, AccountID: &account.ID},
	}}
	notifier := NewNotifier(d.client, slog.New(slog.NewTextHandler(io.Discard, nil)))
	d.handler.WithMenu(invest.New(repo, nil, time.Hour, time.UTC).WithMaturityReminders(repo, notifier))
	view := domain.DepositView{Deposit: repo.deposits[0]}
	if err := notifier.NotifyDepositMatured(context.Background(), view); err != nil {
		t.Fatal(err)
	}
	d.fake.find(t, "sendMessage", "1", "100 536,98 ₽")
	d.fake.find(t, "sendMessage", "1", depositData(depositPaid, 1))
	if err := notifier.NotifyDepositMatured(context.Background(), domain.DepositView{Deposit: domain.Deposit{ID: 9, UserID: 2, Bank: "Тинькофф", Principal: 100000, Currency: "RUB", RateBP: 1000, OpenedAt: opened, TermDays: &days, Payout: domain.PayoutAtEnd}}); err != nil {
		t.Fatal(err)
	}
	if d.fake.sentTo("1") != 1 || d.fake.sentTo("2") != 1 {
		t.Fatalf("reminders went to the wrong chats: user 1 got %d, user 2 got %d", d.fake.sentTo("1"), d.fake.sentTo("2"))
	}

	d.press(2, depositData(depositPaid, 1))
	if repo.deposits[0].ClosedAt != nil {
		t.Fatal("another user closed the deposit")
	}
	d.press(1, depositData(depositRenew, 1))
	d.fake.find(t, "editMessageText", "1", "На тех же условиях · 14%, 14 дней")
	d.press(1, depositData(depositSame, 1))
	if repo.deposits[0].ClosedAt == nil || len(repo.deposits) != 3 || repo.deposits[2].Principal != 10053698 || repo.deposits[2].RateBP != 1400 {
		t.Fatalf("deposits after prolongation = %+v", repo.deposits)
	}
	d.fake.find(t, "editMessageText", "1", "продлён: <b>100 536,98 ₽</b> под 14%")

	d.press(1, depositData(depositLater, 2))
	d.fake.find(t, "editMessageText", "1", "напомню завтра в 15:00")
	d.press(1, depositData(depositPaid, 2))
	if !repo.snoozed[2] || repo.deposits[1].ClosedAt == nil || repo.deposits[1].ClosedAt.Format(domain.DateLayout) != "2021-01-15" {
		t.Fatalf("snoozed=%v closed=%v", repo.snoozed, repo.deposits[1].ClosedAt)
	}
	d.fake.find(t, "editMessageText", "1", "Сумма по вкладу: <b>50 230,13 ₾</b>\nПривязанный счёт: «TBC &amp; карта» · GEL")
}

func TestCloseForeignDepositWarnsWhenMainAccountCannotBeCreditedWithoutRate(t *testing.T) {
	d := newDebtBot(t)
	days := 14
	repo := &maturedDepositsRepo{deposits: []domain.Deposit{{
		ID: 1, UserID: 1, Bank: "TBC", Principal: 5000000, Currency: "GEL", RateBP: 1200, TermDays: &days,
		Payout: domain.PayoutMonthly, OpenedAt: domain.Date{Time: time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)},
	}}}
	d.handler.WithMenu(invest.New(repo, nil, time.Hour, time.UTC))

	d.press(1, depositData(depositPaid, 1))
	if repo.deposits[0].ClosedAt == nil {
		t.Fatal("deposit should close even without a rate")
	}
	d.fake.find(t, "editMessageText", "1", "Привязанный счёт: «Основной» · RUB"+textDepositRateMissing)
}
