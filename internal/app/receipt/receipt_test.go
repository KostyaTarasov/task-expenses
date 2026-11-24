package receipt

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func itemInput() domain.ReceiptInput {
	return domain.ReceiptInput{Currency: "RUB", Total: 3000, Participants: []string{"Я", "Вася"}, Items: []domain.ReceiptItem{{ID: "1", Name: "Суп", Amount: 1000}, {ID: "2", Name: "Рыба", Amount: 2000}}, Allocations: map[string][]int{"1": {0}, "2": {1}}}
}

func TestNewReceiptDefaultsToEqualAdjustments(t *testing.T) {
	for _, tc := range []struct {
		name, method, discount string
		want                   []domain.Money
	}{
		{"equal by default", "", "3", []domain.Money{1150, 2150}},
		{"explicit proportional", domain.ChargeProportional, "3", []domain.Money{1100, 2200}},
		{"equal discount limited by item share", "", "25", []domain.Money{300, 800}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var adjustments domain.ReceiptInput
			body := `{"service":{"amount":"3","method":"` + tc.method + `"},"tip":{"amount":"3","method":"` + tc.method + `"},"discount":{"amount":` + tc.discount + `,"method":"` + tc.method + `"}}`
			if err := json.Unmarshal([]byte(body), &adjustments); err != nil {
				t.Fatal(err)
			}
			in := itemInput()
			in.Service, in.Tip, in.Discount = adjustments.Service, adjustments.Tip, adjustments.Discount
			draft, err := New(memory.New()).Create(context.Background(), 1, in)
			if err != nil {
				t.Fatal(err)
			}
			method := tc.method
			if method == "" {
				method = domain.ChargeEqual
			}
			if draft.Input.Service.Method != method || draft.Input.Tip.Method != method || draft.Input.Discount.Method != method {
				t.Fatalf("adjustments have unexpected methods: %+v", draft.Input)
			}
			preview, err := Calculate(draft.Input)
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range tc.want {
				if preview.Shares[i].Amount != want {
					t.Fatalf("shares=%+v, want %v", preview.Shares, tc.want)
				}
			}
		})
	}
}

func TestReceiptFeesDiscountAndRounding(t *testing.T) {
	in := itemInput()
	in.Service = domain.ReceiptCharge{Amount: 300, Included: true, Method: "proportional"}
	in.Discount = domain.ReceiptDiscount{Amount: 300, Included: true}
	in.Tip = domain.ReceiptCharge{Amount: 300, Method: "equal"}
	preview, err := Calculate(in)
	if err != nil || preview.Total != 3300 || preview.Shares[0].Amount != 1150 || preview.Shares[1].Amount != 2150 {
		t.Fatalf("preview=%+v err=%v", preview, err)
	}
	if !strings.Contains(preview.Shares[0].Comment, "Суп") || !strings.Contains(preview.Shares[0].Comment, "чаевые") || !strings.Contains(preview.Shares[0].Comment, "скидка") {
		t.Fatalf("comment=%q", preview.Shares[0].Comment)
	}
	in.Tip = domain.ReceiptCharge{Amount: 300, Method: "custom", Custom: []domain.Money{0, 300}}
	preview, err = Calculate(in)
	if err != nil || preview.Shares[0].Amount != 1000 || preview.Shares[1].Amount != 2300 {
		t.Fatalf("custom=%+v err=%v", preview, err)
	}
	in.Shares = []domain.Money{0, 3300}
	preview, err = Calculate(in)
	if err != nil || preview.Shares[0].Amount != 0 || preview.Total != 3300 {
		t.Fatalf("manual=%+v err=%v", preview, err)
	}
	for n := 1; n <= 10; n++ {
		for amount := domain.Money(1); amount <= 99; amount++ {
			weights := make([]domain.Money, n)
			for i := range weights {
				weights[i] = domain.Money(i + 1)
			}
			values := apportion(amount, weights)
			var sum domain.Money
			for _, v := range values {
				sum += v
			}
			if sum != amount {
				t.Fatalf("rounding n%d amount%d sum%d", n, amount, sum)
			}
		}
	}
	large := apportion(MaxAmount, []domain.Money{MaxAmount - 1, 1})
	if large[0] != MaxAmount-1 || large[1] != 1 {
		t.Fatalf("large allocation=%v", large)
	}
}

func TestReceiptUsesPayersExpenseCategory(t *testing.T) {
	for _, tc := range []struct{ category, want domain.Category }{{domain.Food, domain.Food}, {"", domain.Other}, {"unknown", ""}} {
		t.Run(string(tc.category), func(t *testing.T) {
			ctx := context.Background()
			s := New(memory.New())
			in := itemInput()
			in.Category, in.Place = tc.category, "  Магазин   у дома  "
			draft, err := s.Create(ctx, 1, in)
			if tc.want == "" {
				if !errors.Is(err, domain.ErrValidation) {
					t.Fatalf("неизвестная категория принята: %v", err)
				}
				return
			}
			if err != nil || draft.Input.Place != "Магазин у дома" {
				t.Fatalf("неверный черновик: %+v %v", draft, err)
			}
			result, err := s.Commit(ctx, draft.ID, 1, draft.Revision)
			if err != nil || result.Expense == nil || result.Expense.Category != tc.want {
				t.Fatalf("неверная категория расхода: %+v %v", result.Expense, err)
			}
		})
	}
}
func TestReceiptRejectsUnreviewedIncompleteOrInconsistentInput(t *testing.T) {
	for name, change := range map[string]func(*domain.ReceiptInput){
		"not_reviewed":       func(in *domain.ReceiptInput) { in.NeedsReview = true },
		"unassigned":         func(in *domain.ReceiptInput) { delete(in.Allocations, "2") },
		"total_mismatch":     func(in *domain.ReceiptInput) { in.Total = 2999 },
		"duplicate_owner":    func(in *domain.ReceiptInput) { in.Allocations["1"] = []int{0, 0} },
		"unknown_owner":      func(in *domain.ReceiptInput) { in.Allocations["1"] = []int{2} },
		"discount_too_large": func(in *domain.ReceiptInput) { in.Discount.Amount = 3001 },
		"manual_mismatch":    func(in *domain.ReceiptInput) { in.Shares = []domain.Money{100, 200} },
		"bad_custom_fee": func(in *domain.ReceiptInput) {
			in.Tip = domain.ReceiptCharge{Amount: 100, Method: "custom", Custom: []domain.Money{50, 49}}
		},
		"negative": func(in *domain.ReceiptInput) { in.Items[0].Amount = -1 },
	} {
		t.Run(name, func(t *testing.T) {
			in := itemInput()
			change(&in)
			if _, err := Calculate(in); !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}
func TestReceiptDeleteOnlyEditableDraft(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *Service, domain.ReceiptDraft) (int64, int64)
		want    error
	}{
		{"draft", func(_ *testing.T, _ *Service, d domain.ReceiptDraft) (int64, int64) { return 1, d.Revision }, nil},
		{"other user", func(_ *testing.T, _ *Service, d domain.ReceiptDraft) (int64, int64) { return 2, d.Revision }, domain.ErrReceiptNotFound},
		{"stale revision", func(_ *testing.T, _ *Service, d domain.ReceiptDraft) (int64, int64) { return 1, d.Revision + 1 }, domain.ErrReceiptStale},
		{"committed", func(t *testing.T, s *Service, d domain.ReceiptDraft) (int64, int64) {
			if _, err := s.Commit(ctx, d.ID, 1, d.Revision); err != nil {
				t.Fatal(err)
			}
			return 1, d.Revision
		}, domain.ErrReceiptStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(memory.New())
			draft, err := s.Create(ctx, 1, itemInput())
			if err != nil {
				t.Fatal(err)
			}
			userID, revision := tc.prepare(t, s, draft)
			if err = s.Delete(ctx, draft.ID, userID, revision); !errors.Is(err, tc.want) {
				t.Fatalf("delete err=%v want=%v", err, tc.want)
			}
			if tc.want == nil {
				if _, err = s.Get(ctx, draft.ID, 1); !errors.Is(err, domain.ErrReceiptNotFound) {
					t.Fatalf("deleted receipt still readable: %v", err)
				}
			}
		})
	}
}
func TestReceiptDraftOwnershipRevisionTTLAndConcurrentCommit(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo)
	now := time.Now()
	s.now = func() time.Time { return now }
	draft, err := s.Create(ctx, 1, itemInput())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, draft.ID, 2); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("other user can read: %v", err)
	}
	in := draft.Input
	in.Items[0].Name = "Борщ"
	updated, err := s.Update(ctx, draft.ID, 1, 1, in)
	if err != nil || updated.Revision != 2 {
		t.Fatalf("updated=%+v err=%v", updated, err)
	}
	if _, err = s.Update(ctx, draft.ID, 1, 1, in); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("stale update=%v", err)
	}
	if _, err = s.Commit(ctx, draft.ID, 2, 2); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("other user can commit: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.Commit(ctx, draft.ID, 1, 2)
			if err != nil || result.Expense == nil || result.Expense.Amount != 1000 || len(result.Debts) != 1 || result.Debts[0].Amount != 2000 {
				t.Errorf("commit=%+v err=%v", result, err)
			}
		}()
	}
	wg.Wait()
	expenses, err := repo.ListExpenses(ctx, domain.ExpenseFilter{})
	if err != nil || expenses.TotalCount != 1 {
		t.Fatalf("duplicate expenses=%+v err=%v", expenses, err)
	}
	debts, err := repo.ListDebts(ctx, domain.DebtFilter{UserID: 1})
	if err != nil || len(debts) != 1 || debts[0].Status != domain.DebtPersonal {
		t.Fatalf("duplicate debts=%+v err=%v", debts, err)
	}
	committed, err := s.Get(ctx, draft.ID, 1)
	if err != nil || committed.Result == nil || committed.Result.Expense.Amount != 1000 || committed.Result.Debts[0].Amount != 2000 {
		t.Fatalf("persisted result=%+v err=%v", committed, err)
	}
	expired, err := s.Create(ctx, 1, domain.ReceiptInput{})
	if err != nil {
		t.Fatal(err)
	}
	now = expired.CreatedAt.Add(72*time.Hour - time.Second)
	if _, err = s.Get(ctx, expired.ID, 1); err != nil {
		t.Fatalf("черновик недоступен до истечения срока: %v", err)
	}
	now = now.Add(time.Second)
	if _, err = s.Get(ctx, expired.ID, 1); !errors.Is(err, domain.ErrReceiptExpired) {
		t.Fatalf("expired=%v", err)
	}
}

type fixedRate struct{}

func (fixedRate) Rate(context.Context, string, time.Time) (domain.Price, error) {
	return 2_000_000_000, nil
}
func TestReceiptNativeDebtsAndRubleExpense(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New()).WithRates(fixedRate{})
	in := itemInput()
	in.Currency = "GEL"
	draft, err := s.Create(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Commit(ctx, draft.ID, 1, 1)
	if err != nil || result.Expense.Amount != 20000 || result.Debts[0].Amount != 2000 || result.Debts[0].Currency != "GEL" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
func TestReceiptZeroOwnShareDoesNotCreateExpense(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo)
	in := itemInput()
	in.Shares = []domain.Money{0, 3000}
	draft, err := s.Create(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Commit(ctx, draft.ID, 1, 1)
	if err != nil || result.Expense != nil || len(result.Debts) != 1 || result.Debts[0].Amount != 3000 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
func TestReceiptDecimalJSONUsesMoneyNotIntegerKopecks(t *testing.T) {
	var in domain.ReceiptInput
	if err := json.Unmarshal([]byte(`{"total":"1.25","items":[{"id":"a","name":"Суп","amount":1.25}],"participants":["Я"],"shares":["1.25"],"service":{"amount":"0"}}`), &in); err != nil || in.Total != 125 || in.Items[0].Amount != 125 || in.Shares[0] != 125 {
		t.Fatalf("input=%+v err=%v", in, err)
	}
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var again domain.ReceiptInput
	if err = json.Unmarshal(data, &again); err != nil || again.Total != 125 {
		t.Fatalf("roundtrip=%+v err=%v", again, err)
	}
}

func TestReceiptOriginalNameSurvivesSaveAndJSON(t *testing.T) {
	in := itemInput()
	in.Items[0].OriginalName = "  ქათმის   სუპი  "
	draft, err := New(memory.New()).Create(context.Background(), 1, in)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(draft.Input)
	if err != nil {
		t.Fatal(err)
	}
	var again domain.ReceiptInput
	if err := json.Unmarshal(data, &again); err != nil {
		t.Fatal(err)
	}
	if again.Items[0].OriginalName != "ქათმის სუპი" || again.Items[0].Name != "Суп" || again.Items[0].Amount != 1000 {
		t.Fatalf("item=%+v", again.Items[0])
	}
	in.Items[0].OriginalName = string([]byte{'x', 0})
	if _, err := New(memory.New()).Create(context.Background(), 1, in); err == nil {
		t.Fatal("accepted invalid original name")
	}
}

func TestReceiptUsesApplicationTimezoneAtMidnight(t *testing.T) {
	location, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}
	s := New(memory.New()).WithLocation(location)
	s.now = func() time.Time { return time.Date(2026, 10, 27, 22, 30, 0, 0, time.UTC) }
	draft, err := s.Create(context.Background(), 1, domain.ReceiptInput{})
	if err != nil || draft.Input.Date.String() != "2026-10-28" {
		t.Fatalf("date=%s err=%v", draft.Input.Date.String(), err)
	}
}

func TestReceiptRejectsOversizedBilingualDraftBeforeStorage(t *testing.T) {
	in := itemInput()
	in.Items = nil
	in.Allocations = nil
	for i := 0; i < 60; i++ {
		in.Items = append(in.Items, domain.ReceiptItem{ID: strings.Repeat("x", i+1), Name: strings.Repeat("🍲", 120), OriginalName: strings.Repeat("🥘", 120), Amount: 100})
	}
	if _, err := New(memory.New()).Create(context.Background(), 1, in); !errors.Is(err, domain.ErrValidation) || !strings.Contains(err.Error(), "слишком большой чек") {
		t.Fatalf("oversized receipt: %v", err)
	}
}
func TestReceiptZeroOwnShareStillRequiresValidForeignCurrencyRate(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo)
	in := itemInput()
	in.Currency = "XYZ"
	in.Shares = []domain.Money{0, 3000}
	draft, err := s.Create(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Commit(ctx, draft.ID, 1, 1); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown currency=%v", err)
	}
	debts, err := repo.ListDebts(ctx, domain.DebtFilter{UserID: 1})
	if err != nil || len(debts) != 0 {
		t.Fatalf("partial write=%+v err=%v", debts, err)
	}
}

func TestEmptyDraftsDoNotConsumeCreationQuota(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New())
	now := time.Now()
	s.now = func() time.Time { return now }
	for i := 0; i < 20; i++ {
		if _, err := s.Create(ctx, 1, domain.ReceiptInput{}); err != nil {
			t.Fatalf("empty draft %d: %v", i, err)
		}
	}
	now = now.Add(2 * time.Hour)
	if _, err := s.Create(ctx, 1, itemInput()); err != nil {
		t.Fatalf("non-empty draft after 20 empty ones: %v", err)
	}
}
func TestReceiptDraftCreationQuotaIsAtomic(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New())
	var wg sync.WaitGroup
	created := make(chan bool, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Create(ctx, 1, domain.ReceiptInput{})
			if err == nil {
				created <- true
			} else if !errors.Is(err, domain.ErrReceiptLimit) {
				t.Errorf("quota=%v", err)
			}
		}()
	}
	wg.Wait()
	close(created)
	if len(created) != 20 {
		t.Fatalf("quota created=%d", len(created))
	}
	if _, err := s.Create(ctx, 2, domain.ReceiptInput{}); err != nil {
		t.Fatalf("another user=%v", err)
	}
}
