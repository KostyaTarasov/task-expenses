package debt

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"strings"
)

func TestCreateNormalizesAndSplitsTotalsByDirection(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	lent, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "  Вася   Петров ", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if lent.Counterparty != "Вася Петров" || lent.Direction != domain.OwedToMe || lent.Remaining != 500000 || !lent.LentAt.Equal(s.today()) {
		t.Fatalf("lent = %+v", lent)
	}
	borrowed, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "Мама", Amount: 300000, Currency: "RUB"})
	if err != nil {
		t.Fatal(err)
	}
	share(t, s, 2, lent, borrowed)
	list, err := s.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 2 || list.OwedToMe != 500000 || list.IOwe != 300000 || list.Items[1].Direction != domain.IOwe {
		t.Fatalf("list = %+v", list)
	}
}

func TestListDoesNotSuggestSettlementProposals(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC).WithRates(geLari{})
	debts := []domain.CreateDebt{
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Гиорги", Amount: 10000, Currency: "GEL"},
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: " гиорги ", Amount: 7500, Currency: "GEL"},
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "ГИОРГИ", Amount: 2500, Currency: "GEL"},
		{UserID: 1, Direction: domain.IOwe, Counterparty: "Гиорги", Amount: 8000, Currency: "GEL"},
		{UserID: 1, Direction: domain.IOwe, Counterparty: "гиорги", Amount: 3500, Currency: "GEL"},
		{UserID: 1, Direction: domain.IOwe, Counterparty: "гиорги", Amount: 20000, Currency: "RUB"},
	}
	var created []domain.Debt
	for _, in := range debts {
		d, err := s.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		created = append(created, d)
	}
	share(t, s, 2, created...)

	list, err := s.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Settlements) != 0 || len(list.SettlementRequests) != 0 {
		t.Fatalf("unexpected settlements: %+v %+v", list.Settlements, list.SettlementRequests)
	}
	if len(list.Items) != 6 || list.OwedToMe != 690000 || list.IOwe != 416750 {
		t.Fatalf("list = %+v", list)
	}
}

func TestListDoesNotNetDebtsAwaitingConfirmation(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	owed, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 10000})
	if err != nil {
		t.Fatal(err)
	}
	owe, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "Вася", Amount: 5000})
	if err != nil {
		t.Fatal(err)
	}
	share(t, s, 2, owed)
	if _, _, _, err := s.InviteUser(ctx, owe.ID, 1, 2); err != nil {
		t.Fatal(err)
	}

	list, err := s.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Settlements) != 0 {
		t.Fatalf("pending debt included in settlement: %+v", list.Settlements)
	}
	if len(list.Items) != 1 || len(list.Outgoing) != 1 || list.Outgoing[0].ID != owe.ID || list.IOwe != 0 {
		t.Fatalf("list = %+v", list)
	}
}

func createSettlementDebts(t *testing.T, ctx context.Context, s *Service, repo *memory.Repository) (domain.Debt, domain.Debt) {
	t.Helper()
	if err := repo.UpsertUser(ctx, 1, "Константин"); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertUser(ctx, 2, "Гиорги"); err != nil {
		t.Fatal(err)
	}
	create := func(direction domain.DebtDirection, amount domain.Money) domain.Debt {
		d, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: direction, Counterparty: "Гиорги", Amount: amount})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	owed, owe := create(domain.OwedToMe, 10000), create(domain.IOwe, 5000)
	invitee := int64(2)
	for _, d := range []domain.Debt{owed, owe} {
		if _, err := repo.SetDebtInvite(ctx, d.ID, 1, domain.DebtInvite{InviteeID: &invitee}); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.AcceptDebtInvite(ctx, d.ID, 2, false); err != nil {
			t.Fatal(err)
		}
	}
	return owed, owe
}

func createLinkedDebt(t *testing.T, ctx context.Context, s *Service, repo *memory.Repository, direction domain.DebtDirection, amount domain.Money, currency string) domain.Debt {
	t.Helper()
	if err := repo.UpsertUser(ctx, 1, "Константин"); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertUser(ctx, 2, "Гиорги"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Create(ctx, domain.CreateDebt{
		UserID: 1, Direction: direction, Counterparty: "Гиорги", Amount: amount, Currency: currency,
	})
	if err != nil {
		t.Fatal(err)
	}
	invitee := int64(2)
	if _, err := repo.SetDebtInvite(ctx, d.ID, 1, domain.DebtInvite{InviteeID: &invitee}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AcceptDebtInvite(ctx, d.ID, 2, false); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCreateValidates(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	lent := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	due := lent.AddDate(0, 0, -1)
	for name, in := range map[string]domain.CreateDebt{
		"без имени":         {UserID: 1, Direction: domain.OwedToMe, Counterparty: "  ", Amount: 100},
		"нулевая сумма":     {UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася"},
		"без направления":   {UserID: 1, Counterparty: "Вася", Amount: 100},
		"в долларах":        {UserID: 1, Direction: domain.IOwe, Counterparty: "Вася", Amount: 100, Currency: "usd"},
		"срок раньше долга": {UserID: 1, Direction: domain.IOwe, Counterparty: "Вася", Amount: 100, LentAt: lent, DueAt: &due},
		"без пользователя":  {Direction: domain.IOwe, Counterparty: "Вася", Amount: 100},
	} {
		if _, err := s.Create(ctx, in); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

func TestCreateRejectsDuplicateOfSentDebtOnly(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	in := domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000}
	if _, err := s.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
	// Неотправленный черновик не мешает записать долг заново.
	sent, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateInvite(ctx, sent.ID, 1); err != nil {
		t.Fatal(err)
	}
	in.Counterparty = "вася"
	if _, err := s.Create(ctx, in); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate err = %v", err)
	}
	in.AllowDuplicate = true
	if _, err := s.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
}

func TestRepayPartlyThenRestAndHideClosed(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	payment, updated, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 200000})
	if err != nil {
		t.Fatal(err)
	}
	if payment.Amount != 200000 || updated.Repaid != 200000 || updated.Remaining != 300000 || len(updated.Payments) != 1 {
		t.Fatalf("payment = %+v, debt = %+v", payment, updated)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 300001}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("overpayment err = %v", err)
	}
	payment, updated, err = s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	if payment.Amount != 300000 || updated.Remaining != 0 {
		t.Fatalf("full repayment: payment = %+v, debt = %+v", payment, updated)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 100}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("repaying closed debt err = %v", err)
	}
	_, restored, err := s.DeletePayment(ctx, payment.ID, 1)
	if err != nil || restored.Remaining != 300000 {
		t.Fatalf("restored = %+v, err = %v", restored, err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, AllowDuplicate: true}); err != nil {
		t.Fatal(err)
	}
	share(t, s, 2, d)
	open, err := s.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil || len(open.Items) != 0 || open.OwedToMe != 0 {
		t.Fatalf("open = %+v, err = %v", open, err)
	}
	all, err := s.List(ctx, domain.DebtFilter{UserID: 1, IncludeClosed: true})
	if err != nil || len(all.Items) != 1 {
		t.Fatalf("all = %+v, err = %v", all, err)
	}
}

func TestUpdateKeepsAmountAboveRepaidAndDueAfterLent(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	lent := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "Петя", Amount: 500000, LentAt: lent})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 200000}); err != nil {
		t.Fatal(err)
	}
	less := domain.Money(100000)
	if _, err := s.Update(ctx, d.ID, 1, domain.UpdateDebt{Amount: &less}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("amount below repaid err = %v", err)
	}
	early := lent.AddDate(0, 0, -1)
	if _, err := s.Update(ctx, d.ID, 1, domain.UpdateDebt{DueAt: &early}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("due before lent err = %v", err)
	}
	more, name, due := domain.Money(700000), " Пётр ", lent.AddDate(0, 1, 0)
	updated, err := s.Update(ctx, d.ID, 1, domain.UpdateDebt{Amount: &more, Counterparty: &name, DueAt: &due})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Counterparty != "Пётр" || updated.Remaining != 500000 || updated.DueAt == nil || !updated.DueAt.Equal(due) {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestOtherUserCannotReachDebt(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	payment, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 100000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, d.ID, 2); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("get err = %v", err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 2, DebtID: d.ID, Amount: 100}); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("repay err = %v", err)
	}
	comment := "чужой"
	if _, err := s.Update(ctx, d.ID, 2, domain.UpdateDebt{Comment: &comment}); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("update err = %v", err)
	}
	if _, _, err := s.DeletePayment(ctx, payment.ID, 2); !errors.Is(err, domain.ErrPaymentNotFound) {
		t.Fatalf("delete payment err = %v", err)
	}
	if _, err := s.Delete(ctx, d.ID, 2); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("delete err = %v", err)
	}
	list, err := s.List(ctx, domain.DebtFilter{UserID: 2, IncludeClosed: true})
	if err != nil || len(list.Items) != 0 {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
	if _, err := s.Delete(ctx, d.ID, 1); err != nil {
		t.Fatal(err)
	}
}

func TestCreateLeavesSharedDebtWithSameNameAlone(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	notifier := &recordingNotifier{fail: map[int64]bool{}, unreachable: map[int64]bool{}}
	s := New(repo, time.UTC).WithNotifier(notifier)
	shared := createLinkedDebt(t, ctx, s, repo, domain.OwedToMe, 10000, "RUB")
	notifier.sent = nil

	separate, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "гиорги", Amount: 3000})
	if err != nil || separate.ID == shared.ID || separate.Status != domain.DebtPersonal || separate.SettlementRequest != nil {
		t.Fatalf("separate = %+v, err = %v", separate, err)
	}
	if len(notifier.sent) != 0 {
		t.Fatalf("other person notified about a separate debt: %+v", notifier.sent)
	}
	theirs, err := s.List(ctx, domain.DebtFilter{UserID: 2, IncludeClosed: true})
	if err != nil || len(theirs.Items) != 1 || theirs.Items[0].ID != shared.ID || len(theirs.SettlementRequests) != 0 {
		t.Fatalf("other person sees = %+v, err = %v", theirs, err)
	}
}

func TestDropDuplicateOnlyRemovesOwnPersonalRecord(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo, time.UTC)
	shared := createLinkedDebt(t, ctx, s, repo, domain.OwedToMe, 10000, "RUB")
	if _, err := s.DropDuplicate(ctx, shared.ID, 1); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("shared debt dropped as duplicate: %v", err)
	}
	if _, err := s.Get(ctx, shared.ID, 2); err != nil {
		t.Fatalf("shared debt gone for the other side: %v", err)
	}
	own, err := s.Create(ctx, domain.CreateDebt{UserID: 2, Direction: domain.IOwe, Counterparty: "Костя", Amount: 10000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DropDuplicate(ctx, own.ID, 1); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("someone else's record dropped: %v", err)
	}
	if _, err := s.DropDuplicate(ctx, own.ID, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, own.ID, 2); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("own duplicate still there: %v", err)
	}
}

func TestCommentLengthIsLimited(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	long, limit := strings.Repeat("я", maxComment+1), strings.Repeat("я", maxComment)
	if _, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 100, Comment: long}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("long comment on create: %v", err)
	}
	d, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 100, Comment: limit})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, d.ID, 1, domain.UpdateDebt{Comment: &long}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("long comment on update: %v", err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 10, Comment: long}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("long comment on repayment: %v", err)
	}
}

func TestRepositoryRefusesAmountBelowRepaid(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.repo.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: d.ID, Amount: 300000, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	less := domain.Money(200000)
	if _, err := s.repo.UpdateDebt(ctx, d.ID, 1, domain.UpdateDebt{Amount: &less}); !errors.Is(err, domain.ErrDebtBelowRepaid) {
		t.Fatalf("amount below repaid: %v", err)
	}
}

type racingRepo struct {
	*memory.Repository
	t       *testing.T
	invitee int64
}

func (r racingRepo) accept(ctx context.Context, id int64) {
	r.t.Helper()
	if _, err := r.AcceptDebtInvite(ctx, id, r.invitee, false); err != nil {
		r.t.Fatalf("accepting debt invite before mutation: %v", err)
	}
}

func (r racingRepo) UpdateDebt(ctx context.Context, id, userID int64, in domain.UpdateDebt) (domain.Debt, error) {
	r.accept(ctx, id)
	return r.Repository.UpdateDebt(ctx, id, userID, in)
}

func (r racingRepo) DeleteDebt(ctx context.Context, id, userID int64, status domain.DebtStatus) (domain.Debt, error) {
	r.accept(ctx, id)
	return r.Repository.DeleteDebt(ctx, id, userID, status)
}

func (r racingRepo) AddDebtPayment(ctx context.Context, in domain.CreateDebtPayment) (domain.DebtPayment, error) {
	r.accept(ctx, in.DebtID)
	return r.Repository.AddDebtPayment(ctx, in)
}

func TestDebtIsNotChangedWhenOtherSideConfirmsMeanwhile(t *testing.T) {
	ctx := context.Background()
	for name, change := range map[string]func(s *Service, id int64) error{
		"изменение суммы": func(s *Service, id int64) error {
			amount := domain.Money(900000)
			_, err := s.Update(ctx, id, 1, domain.UpdateDebt{Amount: &amount})
			return err
		},
		"удаление": func(s *Service, id int64) error {
			_, err := s.Delete(ctx, id, 1)
			return err
		},
		"возврат без подтверждения": func(s *Service, id int64) error {
			_, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: id, Amount: 100000})
			return err
		},
	} {
		repo := memory.New()
		s := New(repo, time.UTC)
		d, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "Вася", Amount: 500000})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := s.InviteUser(ctx, d.ID, 1, 2); err != nil {
			t.Fatal(err)
		}
		s.repo = racingRepo{Repository: repo, t: t, invitee: 2}
		if err := change(s, d.ID); !errors.Is(err, domain.ErrDebtChanged) {
			t.Fatalf("%s: err = %v", name, err)
		}
		got, err := s.Get(ctx, d.ID, 2)
		if err != nil || got.Status != domain.DebtConfirmed || got.Amount != 500000 || len(got.Payments) != 0 {
			t.Fatalf("%s: debt = %+v, err = %v", name, got, err)
		}
	}
}

func TestAppendCommentRespectsLimit(t *testing.T) {
	long := strings.Repeat("а", domain.MaxDebtComment-3)
	if got := domain.AppendComment(long, "за такси"); got != long {
		t.Fatalf("comment grew past the limit: %d", len([]rune(got)))
	}
}

func TestSentShareIsNamedAfterRecipientOnlyForPlaceholders(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo, time.UTC)
	createLinkedDebt(t, ctx, s, repo, domain.OwedToMe, 100, "RUB")
	share, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: domain.SplitPlaceholder(1), Amount: 300})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Гоша", Amount: 400})
	if err != nil {
		t.Fatal(err)
	}
	if _, sent, _, err := s.SendToPartner(ctx, share.ID, 1, 2); err != nil || sent.Counterparty != "Гиорги" {
		t.Fatalf("share = %q, err = %v", sent.Counterparty, err)
	}
	if _, sent, _, err := s.InviteUser(ctx, plain.ID, 1, 2); err != nil || sent.Counterparty != "Гоша" {
		t.Fatalf("plain debt renamed to %q, err = %v", sent.Counterparty, err)
	}
}

func TestMergeConfirmedPairsDoesNotMergeConfirmedPair(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo, time.UTC)
	owe, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "Максим", Amount: 3200, Currency: "RUB", Comment: "за падл"})
	if err != nil {
		t.Fatal(err)
	}
	owed, err := s.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Максим", Amount: 1200, Currency: "RUB", Comment: "чек"})
	if err != nil {
		t.Fatal(err)
	}
	share(t, s, 2, owe, owed)
	if err := s.MergeConfirmedPairs(ctx, 1); err != nil {
		t.Fatal(err)
	}
	open, err := s.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil || len(open.Items) != 2 || open.IOwe != 3200 || open.OwedToMe != 1200 {
		t.Fatalf("list = %+v, err = %v", open, err)
	}
	for _, d := range open.Items {
		if d.Remaining != d.Amount || len(d.Payments) != 0 {
			t.Fatalf("debt changed: %+v", d)
		}
	}
}
