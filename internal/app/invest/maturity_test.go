package invest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type prolongRepo struct{ *memoryInvestments }

func (r prolongRepo) CreateDeposit(_ context.Context, in domain.CreateDeposit) (domain.Deposit, error) {
	d := domain.Deposit{ID: int64(len(r.deposits) + 1), UserID: in.UserID, Bank: in.Bank, Principal: in.Principal, Currency: in.Currency, RateBP: in.RateBP, OpenedAt: domain.Date{Time: in.OpenedAt}, TermMonths: in.TermMonths, TermDays: in.TermDays, Payout: in.Payout, Capitalization: in.Capitalization, AccountID: in.AccountID}
	r.deposits = append(r.deposits, d)
	return d, nil
}

type maturityLog struct {
	repo     *memoryInvestments
	notified []int64
	owners   map[int64]int64
	fail     error
	disabled bool
}

func (m *maturityLog) NotificationsEnabled(context.Context, int64) (bool, error) {
	return !m.disabled, nil
}

func (m *maturityLog) NotifyDepositMatured(_ context.Context, deposit domain.DepositView) error {
	if m.fail != nil {
		return m.fail
	}
	m.notified = append(m.notified, deposit.ID)
	if m.owners != nil {
		m.owners[deposit.ID] = deposit.UserID
	}
	return nil
}

func (m *maturityLog) MarkDepositReminded(_ context.Context, id, userID int64, day time.Time) error {
	for i := range m.repo.deposits {
		if m.repo.deposits[i].ID == id && m.repo.deposits[i].UserID == userID {
			m.repo.deposits[i].RemindedOn, m.repo.deposits[i].Snoozed = &domain.Date{Time: day}, false
		}
	}
	return nil
}

func (m *maturityLog) SnoozeDepositReminder(_ context.Context, id, userID int64) error {
	for i := range m.repo.deposits {
		if m.repo.deposits[i].ID == id && m.repo.deposits[i].UserID == userID {
			m.repo.deposits[i].Snoozed = true
			return nil
		}
	}
	return domain.ErrDepositNotFound
}

func maturedDeposit() domain.Deposit {
	days, account := 14, int64(5)
	return domain.Deposit{ID: 1, UserID: 1, Bank: "Яндекс Банк", Principal: 10000000, Currency: "RUB", RateBP: 1400,
		OpenedAt: domain.Date{Time: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)}, TermDays: &days, Payout: domain.PayoutAtEnd, AccountID: &account}
}

func TestProlongDepositRollsMaturedSumWithInterestIntoNewDeposit(t *testing.T) {
	s, memory, _, _ := newTestInvestments()
	s.repo = prolongRepo{memory}
	memory.deposits = []domain.Deposit{maturedDeposit()}
	userID := int64(1)
	created, err := s.ProlongDeposit(context.Background(), 1, &userID, domain.ProlongDeposit{RateBP: 1500})
	if err != nil {
		t.Fatal(err)
	}
	old := memory.deposits[0]
	if old.ClosedAt == nil || old.ClosedAt.Format(domain.DateLayout) != "2026-10-19" {
		t.Fatalf("old deposit closed at %v, want maturity day", old.ClosedAt)
	}
	if created.Principal != 10053698 || created.RateBP != 1500 || created.OpenedAt.Format(domain.DateLayout) != "2026-10-19" ||
		created.TermDays == nil || *created.TermDays != 14 || created.Bank != "Яндекс Банк" || *created.AccountID != 5 || created.Payout != domain.PayoutAtEnd {
		t.Fatalf("new deposit = %+v", created.Deposit)
	}
	from, to := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	budget, err := s.Budget(context.Background(), &userID, &from, &to, domain.Summary{})
	if err != nil {
		t.Fatal(err)
	}
	if budget.DepositPaidOut != 53698 {
		t.Fatalf("interest income = %d, want 53698", budget.DepositPaidOut)
	}
	if _, err := s.ProlongDeposit(context.Background(), 1, &userID, domain.ProlongDeposit{RateBP: 1500}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("second prolongation err = %v", err)
	}
	if _, err := s.ProlongDeposit(context.Background(), 2, &userID, domain.ProlongDeposit{RateBP: 1500}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("prolonging before maturity err = %v", err)
	}
	other := int64(2)
	if _, err := s.ProlongDeposit(context.Background(), 2, &other, domain.ProlongDeposit{RateBP: 1500}); !errors.Is(err, domain.ErrDepositNotFound) {
		t.Fatalf("foreign deposit err = %v", err)
	}
}

func TestCloseMaturedDepositReturnsMoneyOnMaturityDay(t *testing.T) {
	s, memory, _, now := newTestInvestments()
	memory.deposits = []domain.Deposit{maturedDeposit()}
	*now = now.AddDate(0, 0, 3)
	userID := int64(1)
	closed, err := s.CloseDeposit(context.Background(), 1, &userID)
	if err != nil || closed.ClosedAt.Format(domain.DateLayout) != "2026-10-19" {
		t.Fatalf("closed = %+v, err = %v", closed.ClosedAt, err)
	}
}

func TestMaturityRemindersComeAtThreeOnceAndAfterSnoozeNextDay(t *testing.T) {
	s, memory, _, now := newTestInvestments()
	memory.deposits = []domain.Deposit{maturedDeposit()}
	log := &maturityLog{repo: memory}
	s.WithMaturityReminders(log, log)
	ctx := context.Background()
	*now = time.Date(2026, 10, 19, 14, 59, 0, 0, time.UTC)
	if sent, err := s.SendMaturityReminders(ctx); err != nil || sent != 0 {
		t.Fatalf("before 15:00 sent = %d, err = %v", sent, err)
	}
	*now = time.Date(2026, 10, 19, 15, 0, 0, 0, time.UTC)
	log.disabled = true
	if sent, err := s.SendMaturityReminders(ctx); err != nil || sent != 0 || len(log.notified) != 0 || memory.deposits[0].RemindedOn != nil {
		t.Fatalf("opted out: sent = %d, err = %v", sent, err)
	}
	log.disabled = false
	log.fail = errors.New("telegram down")
	if sent, err := s.SendMaturityReminders(ctx); err == nil || sent != 0 || memory.deposits[0].RemindedOn != nil {
		t.Fatalf("failed delivery: sent = %d, err = %v", sent, err)
	}
	log.fail = nil
	for range 2 {
		if _, err := s.SendMaturityReminders(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(log.notified) != 1 {
		t.Fatalf("notified %v, want once", log.notified)
	}
	if err := s.SnoozeMaturityReminder(ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendMaturityReminders(ctx); err != nil || len(log.notified) != 1 {
		t.Fatalf("snoozed reminder repeated the same day: %v", log.notified)
	}
	*now = time.Date(2026, 10, 20, 15, 0, 0, 0, time.UTC)
	if _, err := s.SendMaturityReminders(ctx); err != nil || len(log.notified) != 2 {
		t.Fatalf("snoozed reminder did not come next day: %v", log.notified)
	}
	if err := s.SnoozeMaturityReminder(ctx, 1, 2); !errors.Is(err, domain.ErrDepositNotFound) {
		t.Fatalf("foreign snooze err = %v", err)
	}
}

func TestMaturityReminderSkipsDayWithActionAndGoesOnlyToOwner(t *testing.T) {
	s, memory, _, now := newTestInvestments()
	s.location = time.FixedZone("MSK", 3*60*60)
	*now = time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	renamed, withEvent, untouched, foreign := maturedDeposit(), maturedDeposit(), maturedDeposit(), maturedDeposit()
	renamed.UpdatedAt = time.Date(2026, 10, 19, 6, 0, 0, 0, time.UTC)
	withEvent.ID, withEvent.Events = 2, []domain.DepositEvent{{Kind: domain.DepositCorrection, Amount: 100, HappenedAt: withEvent.OpenedAt, CreatedAt: time.Date(2026, 10, 18, 22, 30, 0, 0, time.UTC)}}
	untouched.ID, untouched.UpdatedAt = 3, time.Date(2026, 10, 18, 20, 0, 0, 0, time.UTC)
	foreign.ID, foreign.UserID = 4, 2
	memory.deposits = []domain.Deposit{renamed, withEvent, untouched, foreign}
	log := &maturityLog{repo: memory, owners: map[int64]int64{}}
	s.WithMaturityReminders(log, log)
	if _, err := s.SendMaturityReminders(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(log.notified) != 2 || log.owners[3] != 1 || log.owners[4] != 2 {
		t.Fatalf("notified %v owners %v; deposits touched today must wait, others go to their owners", log.notified, log.owners)
	}
	*now = now.AddDate(0, 0, 1)
	if _, err := s.SendMaturityReminders(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(log.notified) != 4 || log.owners[1] != 1 || log.owners[2] != 1 {
		t.Fatalf("next day notified %v owners %v", log.notified, log.owners)
	}
}

func TestAdvanceMaturityReminderThreeDaysBeforeDoesNotSuppressMaturityDay(t *testing.T) {
	s, memory, _, now := newTestInvestments()
	memory.deposits = []domain.Deposit{maturedDeposit()}
	log := &maturityLog{repo: memory}
	s.WithMaturityReminders(log, log)
	ctx := context.Background()

	*now = time.Date(2026, 10, 15, 15, 0, 0, 0, time.UTC)
	if sent, err := s.SendMaturityReminders(ctx); err != nil || sent != 0 {
		t.Fatalf("4 days before maturity: sent = %d, err = %v", sent, err)
	}

	*now = time.Date(2026, 10, 16, 15, 0, 0, 0, time.UTC)
	if sent, err := s.SendMaturityReminders(ctx); err != nil || sent != 1 || len(log.notified) != 1 {
		t.Fatalf("3 days before maturity: sent = %d, notified = %v, err = %v", sent, log.notified, err)
	}

	*now = time.Date(2026, 10, 17, 15, 0, 0, 0, time.UTC)
	if sent, err := s.SendMaturityReminders(ctx); err != nil || sent != 0 || len(log.notified) != 1 {
		t.Fatalf("2 days before maturity should not repeat: sent = %d, notified = %v, err = %v", sent, log.notified, err)
	}

	*now = time.Date(2026, 10, 19, 15, 0, 0, 0, time.UTC)
	if sent, err := s.SendMaturityReminders(ctx); err != nil || sent != 1 || len(log.notified) != 2 {
		t.Fatalf("maturity day reminder after advance warning: sent = %d, notified = %v, err = %v", sent, log.notified, err)
	}
}
