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

type newDepositRepository struct {
	invest.Repository
	created domain.CreateDeposit
}

func (r *newDepositRepository) ListDeposits(context.Context, *int64) ([]domain.Deposit, error) {
	return nil, nil
}

func (r *newDepositRepository) CreateDeposit(_ context.Context, in domain.CreateDeposit) (domain.Deposit, error) {
	r.created = in
	return domain.Deposit{ID: 9, UserID: in.UserID, Bank: in.Bank, Principal: in.Principal, Currency: in.Currency, RateBP: in.RateBP, OpenedAt: domain.Date{Time: in.OpenedAt}, TermMonths: in.TermMonths, TermDays: in.TermDays, Payout: in.Payout, Capitalization: in.Capitalization}, nil
}

func TestCreateDepositFromPanelUsesOwnUser(t *testing.T) {
	repository := &newDepositRepository{}
	handler := &API{
		service:     budget.New(nil, time.UTC),
		investments: invest.New(repository, nil, time.Hour, time.UTC),
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	for _, tc := range []struct {
		name     string
		term     string
		maturity string
	}{
		{name: "months", term: `"term_months":6`, maturity: "2027-04-01"},
		{name: "days", term: `"term_days":14`, maturity: "2026-10-15"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"user_id":99,"bank":" Альфа ","principal":"300000","currency":"RUB","rate":"16.5","opened_at":"2026-10-01","payout":"monthly","capitalization":true,"account_id":0,` + tc.term + `}`
			request := httptest.NewRequest(http.MethodPost, "/api/deposits", strings.NewReader(body))
			request = request.WithContext(context.WithValue(request.Context(), viewerKey{}, domain.Viewer{UserID: 7}))
			response := httptest.NewRecorder()

			handler.createDeposit(response, request)

			created := repository.created
			if response.Code != http.StatusCreated || created.UserID != 7 || created.Bank != "Альфа" || created.Principal != 30000000 || created.RateBP != 1650 ||
				!created.Capitalization || created.OpenedAt.Format("2006-01-02") != "2026-10-01" ||
				!strings.Contains(response.Body.String(), tc.term) || !strings.Contains(response.Body.String(), `"maturity_at":"`+tc.maturity+`"`) {
				t.Fatalf("status=%d created=%+v body=%s", response.Code, created, response.Body.String())
			}
		})
	}
}

func TestCreateHoldingRejectsTooBigFee(t *testing.T) {
	handler := &API{service: budget.New(nil, time.UTC), logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	request := httptest.NewRequest(http.MethodPost, "/api/holdings", strings.NewReader(`{"asset_type":"stock","ticker":"SBER","quantity":"10","fee_percent":"50"}`))
	request = request.WithContext(context.WithValue(request.Context(), viewerKey{}, domain.Viewer{UserID: 7}))
	response := httptest.NewRecorder()

	handler.createHolding(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

type prolongRepository struct {
	newDepositRepository
	deposit domain.Deposit
	closed  time.Time
}

func (r *prolongRepository) ListDeposits(_ context.Context, userID *int64) ([]domain.Deposit, error) {
	if userID != nil && *userID != r.deposit.UserID {
		return nil, nil
	}
	return []domain.Deposit{r.deposit}, nil
}

func (r *prolongRepository) CloseDeposit(_ context.Context, id int64, userID *int64, closedAt time.Time) (domain.Deposit, error) {
	if id != r.deposit.ID || userID == nil || *userID != r.deposit.UserID {
		return domain.Deposit{}, domain.ErrDepositNotFound
	}
	r.closed = closedAt
	return r.deposit, nil
}

func TestProlongDepositFromPanelStartsNewTermForViewerOnly(t *testing.T) {
	months := 6
	repository := &prolongRepository{deposit: domain.Deposit{
		ID: 3, UserID: 7, Bank: "Банк", Principal: 10000000, RateBP: 1200, Currency: "RUB",
		OpenedAt:   domain.Date{Time: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
		TermMonths: &months, Payout: domain.PayoutMonthly, Capitalization: true,
	}}
	handler := &API{
		service:     budget.New(nil, time.UTC),
		investments: invest.New(repository, nil, time.Hour, time.UTC),
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	send := func(viewer int64) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/deposits/3/prolong", strings.NewReader(`{"rate":"15,5","term_months":3}`))
		request.SetPathValue("id", "3")
		request = request.WithContext(context.WithValue(request.Context(), viewerKey{}, domain.Viewer{UserID: viewer}))
		response := httptest.NewRecorder()
		handler.prolongDeposit(response, request)
		return response
	}
	if response := send(8); response.Code != http.StatusNotFound || !repository.closed.IsZero() {
		t.Fatalf("foreign viewer: status=%d body=%s", response.Code, response.Body.String())
	}
	response := send(7)
	created := repository.created
	if response.Code != http.StatusCreated || repository.closed.Format("2006-01-02") != "2020-07-01" || created.UserID != 7 || created.RateBP != 1550 ||
		created.TermMonths == nil || *created.TermMonths != 3 || created.Principal <= 10000000 || created.OpenedAt.Format("2006-01-02") != "2020-07-01" {
		t.Fatalf("status=%d closed=%s created=%+v body=%s", response.Code, repository.closed, created, response.Body.String())
	}
}
