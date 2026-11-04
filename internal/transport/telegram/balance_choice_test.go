package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

type balanceInvestRepo struct{ invest.Repository }

func (balanceInvestRepo) ListHoldings(context.Context, *int64) ([]domain.Holding, error) {
	return nil, nil
}
func (balanceInvestRepo) ListDeposits(context.Context, *int64) ([]domain.Deposit, error) {
	return nil, nil
}
func (balanceInvestRepo) ListOpenings(context.Context, *int64) ([]domain.Opening, error) {
	return []domain.Opening{{UserID: 42, Set: true, StartedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}}}, nil
}

func TestBalanceChoiceButtonsRequireOwnerAndRunOnce(t *testing.T) {
	f := newPhotoBot(t)
	f.h.agent = assistant.New(f.chat, f.h.service, time.UTC).WithInvestments(invest.New(balanceInvestRepo{}, nil, time.Hour, time.UTC))
	choice := assistant.BalanceChoice{UserID: 42, Name: domain.MainAccountName, Currency: "RUB", Before: 0, After: -200}
	f.h.offerBalanceChoice(context.Background(), f.b, 42, 42, choice)
	prompt := f.fake.find(t, "sendMessage", "42", "Корректировка · в бюджет")
	if !strings.Contains(prompt.form["reply_markup"], "Стартовый · без операции") || !strings.Contains(prompt.form["text"], "без операции в бюджете") {
		t.Fatalf("prompt = %+v", prompt.form)
	}
	var token string
	var pending *pendingBalanceChoice
	for key, item := range f.h.balanceChoices {
		token, pending = key, item
	}
	click := func(userID int64) {
		f.h.Handle(context.Background(), f.b, &models.Update{CallbackQuery: &models.CallbackQuery{ID: "cb", From: models.User{ID: userID}, Data: "balance:" + token + ":operation", Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: pending.messageID, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}}}}})
	}
	click(43)
	before, err := f.store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: &choice.UserID})
	if err != nil || len(before.Items) != 0 {
		t.Fatalf("other user changed balance: %+v, %v", before.Items, err)
	}
	click(42)
	click(42)
	after, err := f.store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: &choice.UserID})
	if err != nil || len(after.Items) != 1 || after.Items[0].Category != domain.BalanceCorrection {
		t.Fatalf("balance correction = %+v, %v", after.Items, err)
	}
}
