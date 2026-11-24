package receipt

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func sharedWithDebts(t *testing.T, mode string, in domain.ReceiptInput) (*Service, *memory.Repository, domain.ReceiptCollaborationView, *[]domain.ReceiptAnswer) {
	t.Helper()
	ctx := context.Background()
	repo := memory.New()
	for id, name := range map[int64]string{1: "Константин", 2: "Вася", 3: "Петя"} {
		if err := repo.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	answers := &[]domain.ReceiptAnswer{}
	s := New(repo).WithShareDebts(debt.New(repo, time.UTC)).WithAnswered(func(_ context.Context, answer domain.ReceiptAnswer) { *answers = append(*answers, answer) })
	in.Participants = []string{"Я"}
	d, err := s.Create(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, d.ID, 1, d.Revision, mode)
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"Вася", "Петя"} {
		if view, err = s.AddCollaborationParticipant(ctx, d.ID, 1, view.Revision, int64(i+2), name); err != nil {
			t.Fatal(err)
		}
	}
	if view, err = s.PublishCollaboration(ctx, d.ID, 1, view.Revision); err != nil {
		t.Fatal(err)
	}
	return s, repo, view, answers
}

func owed(t *testing.T, repo *memory.Repository, debtor int64) []domain.Debt {
	t.Helper()
	all, err := repo.ListDebts(context.Background(), domain.DebtFilter{UserID: debtor})
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.Debt
	for _, d := range all {
		if d.Status == domain.DebtConfirmed {
			out = append(out, d.ViewedBy(debtor))
		}
	}
	return out
}

func TestManualReceiptKeepsNamesAndDoesNotInviteOnCommit(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo).WithShareDebts(debt.New(repo, time.UTC))
	in := domain.ReceiptInput{Total: 3000, Participants: []string{"Я", "Имран"}, Shares: []domain.Money{1200, 1800}}
	d, err := s.Create(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, d.ID, 1, d.Revision, domain.ReceiptModeManual)
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.AddCollaborationParticipant(ctx, d.ID, 1, view.Revision, 2, "Володя")
	if err != nil || len(view.Input.Shares) != 3 || view.Input.Shares[1] != 1800 || view.Input.Participants[2] != "Володя" {
		t.Fatalf("add contact: %+v, %v", view, err)
	}
	if _, err := s.PublishCollaboration(ctx, d.ID, 1, view.Revision); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("publish manual receipt: %v", err)
	}
	in = view.Input
	in.Shares = []domain.Money{1000, 700, 1300}
	d, err = s.Update(ctx, d.ID, 1, view.Revision, in)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Commit(ctx, d.ID, 1, d.Revision)
	if err != nil || len(result.Debts) != 2 || result.Debts[1].Counterparty != "Володя" || result.Debts[1].Amount != 1300 || result.Debts[1].Status != domain.DebtPersonal {
		t.Fatalf("commit: %+v, %v", result, err)
	}
	people, err := s.Recipients(ctx, d.ID, 1)
	if err != nil || len(people) != 1 || people[0].Name != "Володя" || people[0].UserID != 2 {
		t.Fatalf("recipients: %+v, %v", people, err)
	}
	if _, err := s.Collaboration(ctx, d.ID, 2); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("guest opened manual receipt: %v", err)
	}
}

func TestFinishWithoutPendingPreservesAgreedShares(t *testing.T) {
	for _, tc := range []struct {
		mode       string
		in         domain.ReceiptInput
		guest, own domain.Money
	}{
		{mode: domain.ReceiptModeEqual, in: domain.ReceiptInput{Total: 1001}, guest: 334, own: 667},
		{mode: domain.ReceiptModeAmounts, in: domain.ReceiptInput{Total: 3000}, guest: 1100, own: 1900},
		{mode: domain.ReceiptModeItems, in: domain.ReceiptInput{Total: 3000,
			Items:   []domain.ReceiptItem{{ID: "a", Name: "Суп", Amount: 1000}, {ID: "b", Name: "Рыба", Amount: 2000}},
			Service: domain.ReceiptCharge{Method: domain.ChargeEqual, Amount: 301}, Tip: domain.ReceiptCharge{Method: domain.ChargeEqual, Amount: 302},
		}, guest: 1201, own: 2402},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			ctx := context.Background()
			s, repo, view, _ := sharedWithDebts(t, tc.mode, tc.in)
			id := view.ReceiptID
			if _, err := s.PreviewFinishWithoutPending(ctx, id, 2, view.Revision); !errors.Is(err, domain.ErrReceiptNotFound) {
				t.Fatalf("участник получил предпросмотр плательщика: %v", err)
			}
			if _, err := s.FinishWithoutPending(ctx, id, 3, view.Revision); !errors.Is(err, domain.ErrReceiptNotFound) {
				t.Fatalf("участник завершил чужой чек: %v", err)
			}
			before, err := s.PreviewFinishWithoutPending(ctx, id, 1, view.Revision)
			if err != nil || before.Amount != payableTotal(tc.in) {
				t.Fatalf("предпросмотр до ответов: %+v %v", before, err)
			}
			switch tc.mode {
			case domain.ReceiptModeEqual:
				_, err = s.RespondEqualCollaboration(ctx, id, 2, 1, true)
			case domain.ReceiptModeAmounts:
				_, err = s.SubmitCollaboration(ctx, id, 2, 1, nil, &tc.guest)
			case domain.ReceiptModeItems:
				_, err = s.SubmitCollaboration(ctx, id, 2, 1, []string{"a"}, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.FinishWithoutPending(ctx, id, 1, view.Revision); !errors.Is(err, domain.ErrReceiptStale) {
				t.Fatalf("принято устаревшее подтверждение: %v", err)
			}
			original := owed(t, repo, 2)
			if len(original) != 1 || original[0].Amount != tc.guest {
				t.Fatalf("согласованная доля: %+v", original)
			}
			view, err = s.Collaboration(ctx, id, 1)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := s.PreviewFinishWithoutPending(ctx, id, 1, view.Revision)
			if err != nil || preview.Amount != tc.own {
				t.Fatalf("доля плательщика в предпросмотре: %+v %v", preview, err)
			}
			owner := int64(1)
			if list, err := repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &owner}); err != nil || list.TotalCount != 0 {
				t.Fatalf("предпросмотр создал расход: %+v %v", list, err)
			}
			for range 2 {
				finished, err := s.FinishWithoutPending(ctx, id, 1, view.Revision)
				if err != nil || finished.State != domain.ReceiptStateCommitted || *finished.Participants[0].Amount != tc.own {
					t.Fatalf("завершение: %+v %v", finished, err)
				}
			}
			if guest := owed(t, repo, 2); len(guest) != 1 || guest[0].ID != original[0].ID || guest[0].Amount != tc.guest {
				t.Fatalf("согласованный долг изменился: %+v", guest)
			}
			if debts, err := repo.ListDebts(ctx, domain.DebtFilter{UserID: 1}); err != nil || len(debts) != 1 {
				t.Fatalf("появился лишний долг: %+v %v", debts, err)
			}
			if list, err := repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &owner}); err != nil || list.TotalCount != 1 || list.TotalAmount != tc.own {
				t.Fatalf("расход плательщика: %+v %v", list, err)
			}
			guest, err := s.Collaboration(ctx, id, 3)
			if err != nil || guest.Participants[guest.SelfSlot].Status != domain.ReceiptParticipantPending || *guest.Participants[guest.SelfSlot].Amount != 0 {
				t.Fatalf("доля участника без ответа: %+v %v", guest, err)
			}
			if _, err := s.SubmitCollaboration(ctx, id, 3, 1, nil, nil); !errors.Is(err, domain.ErrReceiptStale) {
				t.Fatalf("чек принял ответ после закрытия: %v", err)
			}
		})
	}
}

func TestAmountAnswersBecomeDebtsAtOnceAndReceiptClosesItself(t *testing.T) {
	ctx := context.Background()
	s, repo, view, answers := sharedWithDebts(t, "amounts", domain.ReceiptInput{Currency: "RUB", Total: 5000})
	amount := func(v domain.Money) *domain.Money { return &v }
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, nil, amount(1500)); err != nil {
		t.Fatal(err)
	}
	vasya := owed(t, repo, 2)
	if len(vasya) != 1 || vasya[0].Direction != domain.IOwe || vasya[0].Amount != 1500 || !strings.HasPrefix(vasya[0].Comment, "🧾 Чек №"+view.ReceiptID[26:]) {
		t.Fatalf("debt after first answer = %+v", vasya)
	}
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 2, nil, amount(1700)); err != nil {
		t.Fatal(err)
	}
	if again := owed(t, repo, 2); len(again) != 1 || again[0].ID != vasya[0].ID || again[0].Amount != 1700 {
		t.Fatalf("changed answer = %+v", again)
	}
	if len(*answers) != 0 {
		t.Fatalf("owner notified before everyone answered: %+v", *answers)
	}
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 3, 1, nil, amount(2000)); err != nil {
		t.Fatal(err)
	}
	if len(*answers) != 1 || (*answers)[0].Result == nil || (*answers)[0].Problem != "" || len((*answers)[0].Result.Debts) != 2 {
		t.Fatalf("completion = %+v", *answers)
	}
	result := (*answers)[0].Result
	if result.Expense == nil || result.Expense.Amount != 1300 {
		t.Fatalf("owner share = %+v; want the rest 13.00", result.Expense)
	}
	mine, err := repo.ListDebts(ctx, domain.DebtFilter{UserID: 1})
	if err != nil || len(mine) != 2 {
		t.Fatalf("owner debts = %+v, err = %v; want no duplicates", mine, err)
	}
	saved, err := s.Get(ctx, view.ReceiptID, 1)
	if err != nil || saved.Status != "committed" {
		t.Fatalf("receipt = %+v, err = %v", saved, err)
	}
	text, button := AnswerMessage((*answers)[0])
	if !strings.Contains(text, "долги записаны") || !strings.Contains(text, "Вася — 17 ₽") || !strings.Contains(text, "13 ₽") || button != "Открыть чек" {
		t.Fatalf("message = %q, %q", text, button)
	}
}

func TestAmountAnswersOverTotalAreReportedNotSaved(t *testing.T) {
	ctx := context.Background()
	s, repo, view, answers := sharedWithDebts(t, "amounts", domain.ReceiptInput{Currency: "RUB", Total: 3000})
	amount := func(v domain.Money) *domain.Money { return &v }
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, nil, amount(2000)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 3, 1, nil, amount(1500)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("inconsistent total was accepted: %v", err)
	}
	if len(*answers) != 0 || len(owed(t, repo, 2)) != 1 || len(owed(t, repo, 3)) != 0 {
		t.Fatalf("invalid share altered debts or triggered completion: %+v", *answers)
	}
	if saved, err := s.Get(ctx, view.ReceiptID, 1); err != nil || saved.Status != "draft" || saved.Collaboration.State != "collecting" {
		t.Fatalf("receipt changed despite mismatch: %+v, err = %v", saved, err)
	}
	view, err := s.SubmitCollaboration(ctx, view.ReceiptID, 3, 1, nil, amount(900))
	if err != nil || view.State != domain.ReceiptStateCommitted {
		t.Fatalf("corrected = %+v, err = %v", view, err)
	}
	if _, err := s.FinishCollaboration(ctx, view.ReceiptID, 1, view.Revision); err != nil {
		t.Fatal(err)
	}
	if len(owed(t, repo, 2)) != 1 || len(owed(t, repo, 3)) != 1 || *view.Participants[0].Amount != 100 {
		t.Fatalf("retry duplicated debts or lost payer remainder: %+v", view)
	}
}

func TestItemAnswersRecalculateSharedItemsAndPayerKeepsUnclaimed(t *testing.T) {
	ctx := context.Background()
	in := domain.ReceiptInput{Currency: "RUB", Total: 3500, Items: []domain.ReceiptItem{{ID: "a", Name: "Пицца", Amount: 1000}, {ID: "b", Name: "Стейк", Amount: 2000}, {ID: "c", Name: "Чай", Amount: 500}}}
	s, repo, view, answers := sharedWithDebts(t, "items", in)
	var changes []domain.ReceiptShareChange
	s.WithShareChanged(func(_ context.Context, change domain.ReceiptShareChange) { changes = append(changes, change) })
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, []string{"a", "b"}, nil); err != nil {
		t.Fatal(err)
	}
	if vasya := owed(t, repo, 2); len(vasya) != 1 || vasya[0].Amount != 3000 {
		t.Fatalf("Вася before sharing = %+v", vasya)
	}
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 3, 1, []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	if vasya, petya := owed(t, repo, 2), owed(t, repo, 3); len(vasya) != 1 || vasya[0].Amount != 2500 || len(petya) != 1 || petya[0].Amount != 500 {
		t.Fatalf("after sharing: Вася %+v, Петя %+v", vasya, petya)
	}
	if len(*answers) != 1 || (*answers)[0].Result == nil || (*answers)[0].Result.Expense == nil || (*answers)[0].Result.Expense.Amount != 500 {
		t.Fatalf("payer must keep the unclaimed tea: %+v", *answers)
	}
	want := domain.ReceiptShareChange{UserID: 2, ReceiptID: view.ReceiptID, Currency: "RUB", Previous: 3000, Current: 2500}
	if len(changes) != 1 || changes[0] != want {
		t.Fatalf("уведомления об изменении: %+v, ожидалось %+v", changes, want)
	}
}

func TestPreviewShareUsesCurrentAllocationWithoutWriting(t *testing.T) {
	ctx := context.Background()
	s, repo, view, _ := sharedWithDebts(t, domain.ReceiptModeItems, domain.ReceiptInput{Currency: "RUB", Total: 1000,
		Items:    []domain.ReceiptItem{{ID: "a", Name: "Пицца", Amount: 1000}},
		Service:  domain.ReceiptCharge{Amount: 200, Method: domain.ChargeProportional},
		Tip:      domain.ReceiptCharge{Amount: 300, Method: domain.ChargeProportional},
		Discount: domain.ReceiptDiscount{Amount: 100, Method: domain.ChargeProportional},
	})
	id, ids := view.ReceiptID, []string{"a"}
	if _, err := s.PreviewCollaborationShare(ctx, id, 99, 1, ids); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("предпросмотр доступен постороннему: %v", err)
	}
	for _, ids := range [][]string{{"absent"}, {"a", "a"}} {
		if _, err := s.PreviewCollaborationShare(ctx, id, 2, 1, ids); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("приняты неверные позиции: %v", err)
		}
	}
	preview, err := s.PreviewCollaborationShare(ctx, id, 2, 1, ids)
	if err != nil || preview.Amount != 1400 || len(owed(t, repo, 2)) != 0 {
		t.Fatalf("предпросмотр %+v, ошибка %v", preview, err)
	}
	if _, err := s.SubmitCollaboration(ctx, id, 3, 1, ids, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitPreviewedCollaboration(ctx, id, 2, 1, preview.Revision, ids); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("принят устаревший расчёт: %v", err)
	}
	preview, err = s.PreviewCollaborationShare(ctx, id, 2, 1, ids)
	if err != nil || preview.Amount != 700 {
		t.Fatalf("доля после ответа другого участника: %+v, %v", preview, err)
	}
	if _, err := s.SubmitPreviewedCollaboration(ctx, id, 2, 1, preview.Revision, ids); err != nil {
		t.Fatal(err)
	}
	if replay, err := s.SubmitPreviewedCollaboration(ctx, id, 2, 1, preview.Revision, ids); err != nil || replay.State != domain.ReceiptStateCommitted {
		t.Fatalf("повтор принятого ответа: %+v, %v", replay, err)
	}
	if debts := owed(t, repo, 2); len(debts) != 1 || debts[0].Amount != preview.Amount {
		t.Fatalf("записанный долг расходится с предпросмотром: %+v, %+v", debts, preview)
	}
}

func TestRecalculationShowsLockedDebtAndKeepsExpenseAmount(t *testing.T) {
	ctx := context.Background()
	s, repo, view, _ := sharedWithDebts(t, domain.ReceiptModeItems, domain.ReceiptInput{Currency: "RUB", Total: 1000,
		Items: []domain.ReceiptItem{{ID: "a", Name: "Пицца", Amount: 1000}},
	})
	id, ids := view.ReceiptID, []string{"a"}
	s.WithShareChanged(func(context.Context, domain.ReceiptShareChange) {
		t.Error("отправлено уведомление об изменении заблокированного долга")
	})
	if _, err := s.SubmitCollaboration(ctx, id, 2, 1, ids, nil); err != nil {
		t.Fatal(err)
	}
	saved, err := s.SaveCollaborationExpense(ctx, id, 2, domain.Cafes)
	if err != nil {
		t.Fatal(err)
	}
	participant := saved.Participants[saved.SelfSlot]
	debts := owed(t, repo, 2)
	if len(debts) != 1 {
		t.Fatalf("долги участника: %+v", debts)
	}
	if _, err := repo.AddDebtPayment(ctx, domain.CreateDebtPayment{DebtID: debts[0].ID, UserID: 1, Amount: 100, PaidAt: time.Now().UTC(), Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitCollaboration(ctx, id, 3, 1, ids, nil); err != nil {
		t.Fatal(err)
	}
	view, err = s.Collaboration(ctx, id, 2)
	if err != nil || !view.Participants[view.SelfSlot].ShareUpdateBlocked || *view.Participants[view.SelfSlot].Amount != 1000 {
		t.Fatalf("карточка не показала блокировку: %+v, %v", view, err)
	}
	user := int64(2)
	if exp, err := repo.GetExpense(ctx, participant.ExpenseID, &user); err != nil || exp.Amount != 1000 {
		t.Fatalf("связанный расход изменился: %+v, %v", exp, err)
	}
	if _, err := s.SaveCollaborationExpense(ctx, id, 2, domain.Cafes); !errors.Is(err, domain.ErrReceiptShareLocked) {
		t.Fatalf("заблокированную долю удалось записать расходом: %v", err)
	}
	owner, err := s.Collaboration(ctx, id, 1)
	if err != nil || !owner.Participants[participant.Slot].ShareUpdateBlocked || owner.State != domain.ReceiptStateCollecting {
		t.Fatalf("плательщик не увидел незавершённый чек с блокировкой: %+v, %v", owner, err)
	}
	if _, err := s.FinishCollaboration(ctx, id, 1, owner.Revision); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("чек завершился с расхождением сумм: %v", err)
	}
	other, err := s.Collaboration(ctx, id, 3)
	if err != nil || other.Participants[participant.Slot].ShareUpdateBlocked {
		t.Fatalf("причина блокировки открылась другому участнику: %+v, %v", other, err)
	}
}

func TestPayerNeedNotAnswerAndSmallOverpaymentIsAccepted(t *testing.T) {
	ctx := context.Background()
	s, repo, view, answers := sharedWithDebts(t, "amounts", domain.ReceiptInput{Currency: "RUB", Total: 5000})
	amount := func(v domain.Money) *domain.Money { return &v }
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, nil, amount(3000)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 3, 1, nil, amount(2100)); err != nil {
		t.Fatal(err)
	}
	if len(*answers) != 1 || (*answers)[0].Problem != "" || (*answers)[0].Result == nil || (*answers)[0].Result.Expense != nil || len((*answers)[0].Result.Debts) != 2 {
		t.Fatalf("answers = %+v; want saved without payer expense", *answers)
	}
	if saved, err := s.Get(ctx, view.ReceiptID, 1); err != nil || saved.Status != "committed" {
		t.Fatalf("receipt = %+v, err = %v", saved, err)
	}
	if len(owed(t, repo, 2)) != 1 || owed(t, repo, 3)[0].Amount != 2100 {
		t.Fatal("answers must stay as entered")
	}
}

func TestItemQuantityShowsInShareComment(t *testing.T) {
	ctx := context.Background()
	in := domain.ReceiptInput{Currency: "RUB", Total: 6000, Items: []domain.ReceiptItem{{ID: "a", Name: "Лахмаджун", Quantity: 4, Amount: 4800}, {ID: "b", Name: "Чай", Amount: 1200}}}
	s, repo, view, _ := sharedWithDebts(t, "items", in)
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	if vasya := owed(t, repo, 2); len(vasya) != 1 || !strings.Contains(vasya[0].Comment, "Лахмаджун ×4 48.00") {
		t.Fatalf("debt comment = %+v", vasya)
	}
}

func TestClosedReceiptsListOnlyShowsSavedReceiptsToTheirPeople(t *testing.T) {
	ctx := context.Background()
	s, _, view, _ := sharedWithDebts(t, "amounts", domain.ReceiptInput{Currency: "RUB", Total: 5000})
	amount := func(v domain.Money) *domain.Money { return &v }
	if closed, err := s.ListClosed(ctx, 1); err != nil || len(closed) != 0 {
		t.Fatalf("open receipt listed as closed: %+v, err = %v", closed, err)
	}
	for user, value := range map[int64]domain.Money{2: 2000, 3: 3000} {
		if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, user, 1, nil, amount(value)); err != nil {
			t.Fatal(err)
		}
	}
	for _, user := range []int64{1, 2, 3} {
		closed, err := s.ListClosed(ctx, user)
		if err != nil || len(closed) != 1 || closed[0].ReceiptID != view.ReceiptID || closed[0].State != "committed" || closed[0].Owner != (user == 1) {
			t.Fatalf("user %d closed = %+v, err = %v", user, closed, err)
		}
	}
	if closed, err := s.ListClosed(ctx, 99); err != nil || len(closed) != 0 {
		t.Fatalf("stranger sees %+v, err = %v", closed, err)
	}
	if open, err := s.ListCollaborations(ctx, 1); err != nil || len(open) != 0 {
		t.Fatalf("saved receipt still open: %+v, err = %v", open, err)
	}
}

func TestParticipantVoluntarilySavesShareAsPersonalExpenseWithoutDoubleCounting(t *testing.T) {
	ctx := context.Background()
	in := domain.ReceiptInput{
		Currency: "RUB",
		Total:    3500,
		Items: []domain.ReceiptItem{
			{ID: "a", Name: "Пицца", Amount: 1000},
			{ID: "b", Name: "Стейк", Amount: 2000},
			{ID: "c", Name: "Чай", Amount: 500},
		},
	}
	s, repo, view, _ := sharedWithDebts(t, "items", in)
	debts := debt.New(repo, time.UTC)
	vasyaID := int64(2)

	if _, err := s.SaveCollaborationExpense(ctx, view.ReceiptID, 1, domain.Cafes); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("owner should not use guest expense endpoint, err = %v", err)
	}
	if _, err := s.SaveCollaborationExpense(ctx, view.ReceiptID, vasyaID, domain.Cafes); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("guest before submit should be rejected, err = %v", err)
	}

	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, vasyaID, 1, []string{"a", "b"}, nil); err != nil {
		t.Fatal(err)
	}

	beforeBalance, err := debts.Balance(ctx, vasyaID, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if beforeBalance.IOwe != 3000 || beforeBalance.CashShift != 0 {
		t.Fatalf("before saving expense: balance = %+v, want IOwe=3000 CashShift=0", beforeBalance)
	}

	savedView, err := s.SaveCollaborationExpense(ctx, view.ReceiptID, vasyaID, domain.Cafes)
	if err != nil {
		t.Fatal(err)
	}
	expenseID := savedView.Participants[savedView.SelfSlot].ExpenseID
	if expenseID <= 0 {
		t.Fatalf("expected non-zero ExpenseID on self participant, got %+v", savedView.Participants[savedView.SelfSlot])
	}

	againView, err := s.SaveCollaborationExpense(ctx, view.ReceiptID, vasyaID, domain.Cafes)
	if err != nil {
		t.Fatal(err)
	}
	if againView.Participants[againView.SelfSlot].ExpenseID != expenseID {
		t.Fatalf("idempotent call changed ExpenseID: got %d, want %d", againView.Participants[againView.SelfSlot].ExpenseID, expenseID)
	}
	renamed, movedTo := "ужин с друзьями", time.Now().UTC().AddDate(0, 0, -5)
	if _, err := repo.UpdateExpense(ctx, expenseID, &vasyaID, domain.UpdateExpense{Comment: &renamed, SpentAt: &movedTo}); err != nil {
		t.Fatal(err)
	}
	editedView, err := s.SaveCollaborationExpense(ctx, view.ReceiptID, vasyaID, domain.Cafes)
	if err != nil {
		t.Fatal(err)
	}
	if editedView.Participants[editedView.SelfSlot].ExpenseID != expenseID {
		t.Fatalf("edited expense lost its receipt link: got %d, want %d", editedView.Participants[editedView.SelfSlot].ExpenseID, expenseID)
	}
	expenses, err := repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &vasyaID})
	if err != nil || len(expenses.Items) != 1 || expenses.Items[0].Amount != 3000 {
		t.Fatalf("vasya expenses after save = %+v, err = %v", expenses.Items, err)
	}

	afterSaveBalance, err := debts.Balance(ctx, vasyaID, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if afterSaveBalance.IOwe != 3000 || afterSaveBalance.CashShift != 3000 {
		t.Fatalf("after saving expense: balance = %+v, want IOwe=3000 CashShift=3000", afterSaveBalance)
	}
	if freeCashDelta := -expenses.TotalAmount + afterSaveBalance.CashShift; freeCashDelta != 0 {
		t.Fatalf("free cash changed before debt repayment: delta = %d, want 0", freeCashDelta)
	}
	if netWorthDelta := -expenses.TotalAmount + afterSaveBalance.CashShift - afterSaveBalance.IOwe; netWorthDelta != -3000 {
		t.Fatalf("net worth double-counted: delta = %d, want -3000", netWorthDelta)
	}

	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 3, 1, []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	expenses, err = repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &vasyaID})
	if err != nil || len(expenses.Items) != 1 || expenses.Items[0].Amount != 2500 {
		t.Fatalf("vasya expense after shared item recalculation = %+v, err = %v", expenses.Items, err)
	}
	afterCommitBalance, err := debts.Balance(ctx, vasyaID, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if afterCommitBalance.IOwe != 2500 || afterCommitBalance.CashShift != 2500 {
		t.Fatalf("after commit recalculation: balance = %+v, want IOwe=2500 CashShift=2500", afterCommitBalance)
	}

	vasyaDebts := owed(t, repo, vasyaID)
	if len(vasyaDebts) != 1 {
		t.Fatalf("vasya debts = %+v", vasyaDebts)
	}
	payment, err := repo.AddDebtPayment(ctx, domain.CreateDebtPayment{
		DebtID:    vasyaDebts[0].ID,
		UserID:    1,
		Amount:    2500,
		PaidAt:    time.Now().UTC(),
		Confirmed: true,
	})
	if err != nil || payment.ID == 0 {
		t.Fatalf("add confirmed repayment: payment=%+v, err=%v", payment, err)
	}

	afterRepayBalance, err := debts.Balance(ctx, vasyaID, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if afterRepayBalance.IOwe != 0 || afterRepayBalance.CashShift != 0 {
		t.Fatalf("after repayment: balance = %+v, want IOwe=0 CashShift=0", afterRepayBalance)
	}
	if freeCashDelta := -expenses.TotalAmount + afterRepayBalance.CashShift; freeCashDelta != -2500 {
		t.Fatalf("free cash after repayment subtracted twice: delta = %d, want -2500", freeCashDelta)
	}
	if netWorthDelta := -expenses.TotalAmount + afterRepayBalance.CashShift - afterRepayBalance.IOwe; netWorthDelta != -2500 {
		t.Fatalf("net worth after repayment subtracted twice: delta = %d, want -2500", netWorthDelta)
	}
}

func TestCancelSharedReceiptRemovesAnsweredSharesUnlessRepaid(t *testing.T) {
	ctx := context.Background()
	vasya := int64(2)
	in := domain.ReceiptInput{Currency: "RUB", Total: 3000, Items: []domain.ReceiptItem{{ID: "a", Name: "Пицца", Amount: 1500}, {ID: "b", Name: "Стейк", Amount: 1500}}}
	for _, repaid := range []bool{false, true} {
		s, repo, view, _ := sharedWithDebts(t, "items", in)
		if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, vasya, 1, []string{"a"}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SaveCollaborationExpense(ctx, view.ReceiptID, vasya, domain.Cafes); err != nil {
			t.Fatal(err)
		}
		debts := owed(t, repo, vasya)
		if len(debts) != 1 {
			t.Fatalf("debts before cancel = %+v", debts)
		}
		if repaid {
			if _, err := repo.AddDebtPayment(ctx, domain.CreateDebtPayment{DebtID: debts[0].ID, UserID: 1, Amount: 500, PaidAt: time.Now().UTC(), Confirmed: true}); err != nil {
				t.Fatal(err)
			}
		}
		current, err := s.Collaboration(ctx, view.ReceiptID, 1)
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.CancelCollaboration(ctx, view.ReceiptID, 1, current.Revision)
		expenses, listErr := repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &vasya})
		if listErr != nil {
			t.Fatal(listErr)
		}
		left := 0
		if repaid {
			left = 1
		}
		if repaid != errors.Is(err, domain.ErrValidation) || !repaid && err != nil || len(owed(t, repo, vasya)) != left || len(expenses.Items) != left {
			t.Fatalf("repaid=%v: cancel err %v, debts %+v, expenses %+v", repaid, err, owed(t, repo, vasya), expenses.Items)
		}
	}
}
