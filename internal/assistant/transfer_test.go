package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type transferTestWallets struct {
	currencyWallets
	writes []domain.NewTransfer
}

func (w *transferTestWallets) CreateTransfer(ctx context.Context, in domain.NewTransfer) (domain.TransferResult, error) {
	if in.Destination != nil {
		account, err := w.CreateAccount(ctx, *in.Destination)
		if err != nil {
			return domain.TransferResult{}, err
		}
		in.ToAccountID = account.ID
	}
	w.writes = append(w.writes, in)
	get := func(id int64) (domain.Account, error) {
		if id == 0 {
			return domain.MainAccount(in.UserID), nil
		}
		return w.GetAccount(ctx, id, &in.UserID)
	}
	from, err := get(in.FromAccountID)
	if err != nil {
		return domain.TransferResult{}, err
	}
	to, err := get(in.ToAccountID)
	if err != nil {
		return domain.TransferResult{}, err
	}
	return domain.TransferResult{Transfer: domain.Transfer{
		ID: int64(len(w.writes)), FromName: from.Name, FromCurrency: from.Currency, ToName: to.Name, ToCurrency: to.Currency,
		FromAccountID: &from.ID, ToAccountID: &to.ID, Amount: in.Amount, Received: in.Received, Fee: in.Fee,
		Loss: in.FromRUB - in.ToRUB, MadeAt: domain.Date{Time: in.MadeAt},
	}}, nil
}

func TestExchangeUsesStatedMoneyAndCompatibleWallet(t *testing.T) {
	ctx := domain.WithUpdateKey(context.Background(), "tg:exchange")
	wallets := &transferTestWallets{}
	store := memory.New()
	svc := budget.New(store, time.UTC).WithAccounts(wallets).WithRates(followupRates{})
	for _, account := range []domain.CreateAccount{{UserID: 7, Name: "TBC", Currency: "GEL"}, {UserID: 7, Name: "Walt", Currency: "USD"}} {
		if _, err := svc.CreateAccount(ctx, account); err != nil {
			t.Fatal(err)
		}
	}
	fake := &scriptedLLM{messages: []llm.Message{securityResponse(
		securityCall("add_income", `{"amount":190.11,"category":"прочее"}`),
		securityCall("add_transfer", `{"from_account":"Основной","amount":100,"received":600}`),
		securityCall("add_transfer", `{"from_account":"TBC","to_account":"Walt","amount":500,"received":190.11,"comment":"дубль"}`),
	)}}
	a := New(fake, svc, time.UTC).WithEffects(&testEffects{results: map[string]recordedEffect{}})
	text := "Перевел 500 лари на walt, получил 190.11 usdt"
	reply, err := a.Handle(ctx, 7, text)
	if err != nil || !strings.Contains(reply, "«TBC» · 500 ₾ → «Walt» · 190,11 $") || !strings.Contains(reply, replyTransferUSDTAsUSD) || len(wallets.writes) != 1 {
		t.Fatalf("reply=%q, transfers=%+v, err=%v", reply, wallets.writes, err)
	}
	if again, err := a.Handle(ctx, 7, text); err != nil || len(wallets.writes) != 1 || !strings.Contains(again, "Повторные записи не создавал") {
		t.Fatalf("repeat = %q, writes=%+v, err=%v", again, wallets.writes, err)
	}
	user := int64(7)
	incomes, err := store.ListIncomes(ctx, domain.IncomeFilter{UserID: &user})
	if err != nil || incomes.TotalCount != 0 {
		t.Fatalf("extra model income = %+v, err=%v", incomes, err)
	}
}

func TestExchangeAsksBeforeOpeningDestination(t *testing.T) {
	for _, tc := range []struct {
		name, answer, want string
		writes             int
	}{
		{"confirm", "Да", "Перевод записан", 1},
		{"cancel", "Отмена", replyTransferCanceled, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			wallets := &transferTestWallets{}
			svc := budget.New(memory.New(), time.UTC).WithAccounts(wallets).WithRates(followupRates{})
			for _, account := range []domain.CreateAccount{{UserID: 7, Name: "TBC", Currency: "GEL"}, {UserID: 7, Name: "Другой", Currency: "USD"}} {
				if _, err := svc.CreateAccount(ctx, account); err != nil {
					t.Fatal(err)
				}
			}
			fake := &scriptedLLM{messages: []llm.Message{securityResponse(securityCall("add_transfer", `{"from_currency":"GEL","to_account":"Walt","to_currency":"USDT","amount":500,"received":190.11}`))}}
			a := New(fake, svc, time.UTC)
			preview, err := a.Handle(ctx, 7, "Перевёл 500 лари на Walt получил 190,11 USDT")
			if err != nil || !strings.Contains(preview, "«Walt» (USD)") || !strings.Contains(preview, "190,11 USDT") || len(wallets.accounts) != 2 || len(wallets.writes) != 0 {
				t.Fatalf("preview=%q, accounts=%+v, writes=%+v, err=%v", preview, wallets.accounts, wallets.writes, err)
			}
			if foreign, err := a.Handle(ctx, 8, "Создай счёт и запиши перевод"); err != nil || foreign != replyTransferNoPending {
				t.Fatalf("foreign confirmation=%q, err=%v", foreign, err)
			}
			reply, err := a.Handle(ctx, 7, tc.answer)
			if err != nil || !strings.Contains(reply, tc.want) || len(wallets.writes) != tc.writes || len(wallets.accounts) != 2+tc.writes {
				t.Fatalf("reply=%q, accounts=%+v, writes=%+v, err=%v", reply, wallets.accounts, wallets.writes, err)
			}
			if again, err := a.Handle(ctx, 7, "Создай счёт и запиши перевод"); err != nil || again != replyTransferNoPending || len(wallets.writes) != tc.writes {
				t.Fatalf("second confirmation=%q, writes=%+v, err=%v", again, wallets.writes, err)
			}
		})
	}
}

func TestDistinctTransfersSurviveRetryWithDifferentComment(t *testing.T) {
	ctx := context.Background()
	wallets := &transferTestWallets{}
	svc := budget.New(memory.New(), time.UTC).WithAccounts(wallets).WithRates(followupRates{})
	if _, err := svc.CreateAccount(ctx, domain.CreateAccount{UserID: 7, Name: "Наличные", Currency: "RUB"}); err != nil {
		t.Fatal(err)
	}
	fake := &scriptedLLM{messages: []llm.Message{
		securityResponse(securityCall("add_transfer", `{"from_account":"Основной","to_account":"Наличные","amount":100}`)),
		securityResponse(securityCall("add_transfer", `{"from_account":"Основной","to_account":"Наличные","amount":100,"received":100,"comment":"другая формулировка"}`),
			securityCall("add_transfer", `{"from_account":"Основной","to_account":"Наличные","amount":200}`)),
		securityAnswer("Готово."),
	}}
	_, err := New(fake, svc, time.UTC).Handle(ctx, 7, "Перевёл с Основного на Наличные 100, потом ещё 200")
	if err != nil || len(wallets.writes) != 2 || wallets.writes[0].Amount != 10000 || wallets.writes[1].Amount != 20000 {
		t.Fatalf("writes=%+v, err=%v", wallets.writes, err)
	}
}

func TestExchangeProtectsSourceAndFee(t *testing.T) {
	for _, tc := range []struct {
		text, args, want      string
		amount, received, fee domain.Money
		multiple              bool
	}{
		{"Перевёл с Основного 500 лари на Walt, получил 190 USDT", `{"amount":500,"received":190,"to_account":"Walt"}`, "счёт «Основной» в RUB", 0, 0, 0, false},
		{"Перевёл 500 лари на Walt, получил 190 USDT", `{"amount":500,"received":190,"to_account":"Walt"}`, "несколько счетов в GEL", 0, 0, 0, true},
		{"Перевёл с TBC 500 лари на Walt, получил 190 USDT, комиссия 5 лари", `{"amount":500,"received":190,"to_account":"Walt"}`, "Комиссия: 5 ₾", 50000, 19000, 500, false},
		{"Перевёл с TBC 500 лари на Walt, получил 190 USDT, комиссия 5 USD", `{"amount":500,"received":190,"to_account":"Walt"}`, replyTransferFeeCurrency, 0, 0, 0, false},
		{"Перевёл 500 лари на Walt, получил 190.115 USDT", `{"amount":500,"received":190.12,"to_account":"Walt"}`, replyTransferAmounts, 0, 0, 0, false},
		{"Перевёл −500 лари на Walt, получил 190 USDT", `{"amount":500,"received":190,"to_account":"Walt"}`, replyTransferAmounts, 0, 0, 0, false},
		{"Получил 190 USDT на Walt за 500 лари при обмене", `{"amount":190,"received":500,"to_account":"Walt"}`, "500 ₾ → «Walt» · 190 USDT", 50000, 19000, 0, false},
	} {
		t.Run(tc.text, func(t *testing.T) {
			ctx := context.Background()
			wallets := &transferTestWallets{}
			svc := budget.New(memory.New(), time.UTC).WithAccounts(wallets).WithRates(followupRates{})
			accounts := []domain.CreateAccount{{UserID: 7, Name: "TBC", Currency: "GEL"}, {UserID: 7, Name: "Walt", Currency: "USDT"}}
			if tc.multiple {
				accounts = append(accounts, domain.CreateAccount{UserID: 7, Name: "BOG", Currency: "GEL"})
			}
			for _, account := range accounts {
				if _, err := svc.CreateAccount(ctx, account); err != nil {
					t.Fatal(err)
				}
			}
			fake := &scriptedLLM{messages: []llm.Message{securityResponse(securityCall("add_transfer", tc.args))}}
			reply, err := New(fake, svc, time.UTC).Handle(ctx, 7, tc.text)
			if err != nil || !strings.Contains(reply, tc.want) {
				t.Fatalf("reply=%q, want %q, err=%v", reply, tc.want, err)
			}
			if tc.amount == 0 {
				if len(wallets.writes) != 0 {
					t.Fatalf("unexpected writes: %+v", wallets.writes)
				}
				return
			}
			if len(wallets.writes) != 1 || wallets.writes[0].Amount != tc.amount || wallets.writes[0].Received != tc.received || wallets.writes[0].Fee != tc.fee {
				t.Fatalf("wrong writes: %+v", wallets.writes)
			}
		})
	}
}
