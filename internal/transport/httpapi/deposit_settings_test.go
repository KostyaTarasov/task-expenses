package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type depositSettingsRepository struct {
	invest.Repository
	deposit domain.Deposit
	updated domain.UpdateDeposit
}

func (r *depositSettingsRepository) ListDeposits(context.Context, *int64) ([]domain.Deposit, error) {
	return []domain.Deposit{r.deposit}, nil
}

func (r *depositSettingsRepository) UpdateDeposit(_ context.Context, id int64, userID *int64, update domain.UpdateDeposit) (domain.Deposit, error) {
	if id != r.deposit.ID || userID == nil || *userID != r.deposit.UserID {
		return domain.Deposit{}, domain.ErrDepositNotFound
	}
	r.updated = update
	if update.Bank != nil {
		r.deposit.Bank = *update.Bank
	}
	if update.Payout != nil {
		r.deposit.Payout = *update.Payout
	}
	if update.TermMonths != nil {
		r.deposit.TermMonths, r.deposit.TermDays = update.TermMonths, nil
	}
	if update.TermDays != nil {
		r.deposit.TermDays, r.deposit.TermMonths = update.TermDays, nil
	}
	return r.deposit, nil
}

func TestMoveDepositUpdatesNameAndEndOfTermPayout(t *testing.T) {
	months := 6
	repository := &depositSettingsRepository{deposit: domain.Deposit{
		ID: 3, UserID: 7, Bank: "Банк", Principal: 100000, RateBP: 1200,
		OpenedAt:   domain.Date{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		TermMonths: &months, Payout: domain.PayoutMonthly,
	}}
	handler := &API{
		service:     budget.New(nil, time.UTC),
		investments: invest.New(repository, nil, time.Hour, time.UTC),
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	request := httptest.NewRequest(http.MethodPatch, "/api/deposits/3", strings.NewReader(`{"bank":"Мой вклад","payout":"end","maturity_at":"2026-07-01"}`))
	request.SetPathValue("id", "3")
	request = request.WithContext(context.WithValue(request.Context(), viewerKey{}, domain.Viewer{UserID: 7}))
	response := httptest.NewRecorder()

	handler.moveDeposit(response, request)

	if response.Code != http.StatusNoContent || repository.deposit.Bank != "Мой вклад" || repository.deposit.Payout != domain.PayoutAtEnd ||
		repository.updated.MaturityAt == nil || repository.updated.MaturityAt.Format("2006-01-02") != "2026-07-01" {
		t.Fatalf("status=%d deposit=%+v body=%s", response.Code, repository.deposit, response.Body.String())
	}
}
