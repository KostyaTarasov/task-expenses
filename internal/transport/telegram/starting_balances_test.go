package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

type startingBudgetRepo = memory.Repository

type startingBalancesRepo struct {
	*startingBudgetRepo
	budget.AccountRepository
	invest.Repository
	accounts []domain.AccountTotals
	deposits []domain.Deposit
	opening  domain.Opening
	fail     bool
}

func (r *startingBalancesRepo) Atomic(ctx context.Context, run func(context.Context) error) error {
	opening, accounts, deposits := r.opening, r.accounts, r.deposits
	if err := run(ctx); err != nil {
		r.opening, r.accounts, r.deposits = opening, accounts, deposits
		return err
	}
	return nil
}

func (r *startingBalancesRepo) ListAccounts(_ context.Context, user *int64) ([]domain.AccountTotals, error) {
	if user == nil || *user != 42 {
		return nil, errors.New("ожидался владелец счёта")
	}
	return r.accounts, nil
}

func (r *startingBalancesRepo) CreateAccount(_ context.Context, in domain.CreateAccount) (domain.Account, error) {
	account := domain.Account{UserID: in.UserID, Name: in.Name, Currency: in.Currency, OpeningBalance: in.OpeningBalance, OpeningUntracked: in.OpeningUntracked}
	r.accounts = append(r.accounts, domain.AccountTotals{Account: account})
	return account, nil
}

func (r *startingBalancesRepo) ListOpenings(_ context.Context, user *int64) ([]domain.Opening, error) {
	if user == nil || *user != 42 {
		return nil, errors.New("ожидался владелец основного счёта")
	}
	if r.opening.Set {
		return []domain.Opening{r.opening}, nil
	}
	return nil, nil
}

func (r *startingBalancesRepo) SetOpening(_ context.Context, opening domain.Opening) (domain.Opening, error) {
	opening.Set = true
	r.opening = opening
	return opening, nil
}

func (r *startingBalancesRepo) ListDeposits(_ context.Context, user *int64) ([]domain.Deposit, error) {
	if user == nil || *user != 42 {
		return nil, errors.New("ожидался владелец вклада")
	}
	return r.deposits, nil
}

func (r *startingBalancesRepo) CreateDeposit(_ context.Context, in domain.CreateDeposit) (domain.Deposit, error) {
	if r.fail {
		return domain.Deposit{}, errors.New("тестовый сбой записи вклада")
	}
	deposit := domain.Deposit{UserID: in.UserID, Bank: in.Bank, Principal: in.Principal, RateBP: in.RateBP, PreStart: in.PreStart}
	r.deposits = append(r.deposits, deposit)
	return deposit, nil
}

func TestVoiceStartingBalances(t *testing.T) {
	for _, scenario := range []struct {
		name, action string
		fail, save   bool
	}{
		{name: "подтверждение", action: "save", save: true},
		{name: "отмена", action: "cancel"},
		{name: "сбой записи вклада", action: "save", fail: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			f := newPhotoBot(t)
			repo := &startingBalancesRepo{startingBudgetRepo: f.store, fail: scenario.fail}
			budgetService := budget.New(repo, time.UTC).WithAccounts(repo)
			investmentService := invest.New(repo, nil, time.Hour, time.UTC)
			f.h.service = budgetService
			f.h.agent = assistant.New(f.chat, budgetService, time.UTC).WithInvestments(investmentService)
			speech := &fakeSpeech{}
			f.h.WithMedia(assistant.NewMedia(speech, nil))
			f.chat.text = `{"main_balance":5000,"accounts":[{"name":"Кошелёк","amount":2000,"currency":"RUB"}],"deposits":[{"bank":"Тест-Банк","amount":10000,"currency":"RUB","rate":12.5,"payout":"monthly"}]}`
			assertEmpty := func() {
				t.Helper()
				if repo.opening.Set || len(repo.accounts) != 0 || len(repo.deposits) != 0 {
					t.Fatalf("появились записи: %+v %+v %+v", repo.opening, repo.accounts, repo.deposits)
				}
			}
			chat := models.Chat{ID: 42, Type: models.ChatTypePrivate}
			click := func(user int64, msg int, data string) {
				f.h.Handle(t.Context(), f.b, &models.Update{CallbackQuery: &models.CallbackQuery{
					ID: "cb", From: models.User{ID: user}, Data: data,
					Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: msg, Chat: chat}},
				}})
			}

			f.message(1, "/help_accounts", false)
			f.fake.find(t, "sendMessage", "42", buttonStartingBalances)
			click(42, 1, startingBalancesCallback+"start")
			f.fake.find(t, "sendMessage", "42", textStartingBalancesAsk)
			f.h.Handle(t.Context(), f.b, &models.Update{Message: &models.Message{
				ID: 3, From: &models.User{ID: 42}, Chat: chat,
				Voice: &models.Voice{FileID: "synthetic-voice", Duration: 3},
			}})
			preview := f.fake.find(t, "sendMessage", "42", buttonStartingBalancesSave)
			for _, expected := range []string{"Кошелёк", "2 000,00 ₽", "5 000,00 ₽", "10 000,00 ₽", "12,50%", "ежемесячно"} {
				if !strings.Contains(preview.form["text"], expected) {
					t.Fatalf("в предпросмотре отсутствует %q: %s", expected, preview.form["text"])
				}
			}
			if f.chat.calls != 1 || speech.got.Name != "voice.ogg" {
				t.Fatalf("вызовы распознавания: %d, имя файла: %s", f.chat.calls, speech.got.Name)
			}
			assertEmpty()
			var keyboard models.InlineKeyboardMarkup
			if err := json.Unmarshal([]byte(preview.form["reply_markup"]), &keyboard); err != nil {
				t.Fatal(err)
			}
			buttons := keyboard.InlineKeyboard[0]
			messageID := int(f.sentMessages.Load())
			click(43, messageID, buttons[0].CallbackData)
			click(42, messageID-1, buttons[0].CallbackData)
			assertEmpty()
			button := buttons[0]
			if scenario.action == "cancel" {
				button = buttons[1]
			}
			click(42, messageID, button.CallbackData)
			click(42, messageID, buttons[0].CallbackData)
			if !scenario.save {
				if scenario.fail {
					f.fake.find(t, "sendMessage", "42", textStartingBalancesFailed)
				} else {
					f.fake.find(t, "sendMessage", "42", textStartingBalancesCanceled)
				}
				assertEmpty()
				return
			}
			if !repo.opening.Set || repo.opening.UserID != 42 || repo.opening.Cash != 500000 ||
				len(repo.accounts) != 1 || repo.accounts[0].UserID != 42 || repo.accounts[0].OpeningBalance != 200000 || !repo.accounts[0].OpeningUntracked ||
				len(repo.deposits) != 1 || repo.deposits[0].UserID != 42 || repo.deposits[0].Principal != 1000000 || repo.deposits[0].RateBP != 1250 || !repo.deposits[0].PreStart {
				t.Fatalf("сохранены неверные стартовые остатки: %+v %+v %+v", repo.opening, repo.accounts, repo.deposits)
			}
			f.fake.find(t, "sendMessage", "42", textStartingBalancesSaved)
		})
	}
}

func TestStartingBalancesPreviewInEnglish(t *testing.T) {
	text := startingBalancesPreview(domain.StartingBalances{Deposits: []domain.CreateDeposit{{
		Bank: "Chase", Principal: 100000, RateBP: 425, OpenedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), Payout: domain.PayoutMonthly, Capitalization: true, Currency: "USD",
	}}}, domain.LanguageEnglish)
	for _, want := range []string{"Check your starting balances", "Deposit at «Chase»", "at 4.25% a year, monthly, compounding, from 2026-01-02", "tap «Confirm»"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
}
