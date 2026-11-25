package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestManualReceiptOpensAfterOneDebtIsDeleted(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	debts := debt.New(store, time.UTC)
	service := receipt.New(store).WithShareDebts(debts)
	authService := auth.New(&memoryTokens{}, nil)
	h := NewWithReceipts(budget.New(store, time.UTC), nil, debts, slog.New(slog.NewTextHandler(io.Discard, nil)), authService, "family_bot", nil, nil, service)
	owner := loginAs(t, h, authService, 1)
	draft, err := service.Create(ctx, 1, domain.ReceiptInput{Total: 3000})
	if err != nil {
		t.Fatal(err)
	}
	view, err := service.StartCollaboration(ctx, draft.ID, 1, draft.Revision, domain.ReceiptModeManual)
	if err != nil {
		t.Fatal(err)
	}
	view, err = service.AddCollaborationContacts(ctx, draft.ID, 1, view.Revision, []receipt.Contact{{UserID: 2, Name: "Анна"}, {UserID: 3, Name: "Борис"}})
	if err != nil {
		t.Fatal(err)
	}
	in := view.Input
	in.Shares = []domain.Money{1000, 1000, 1000}
	draft, err = service.Update(ctx, draft.ID, 1, view.Revision, in)
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Commit(ctx, draft.ID, 1, draft.Revision)
	if err != nil || len(result.Debts) != 2 {
		t.Fatalf("commit: %+v, %v", result, err)
	}
	if _, err := debts.Delete(ctx, result.Debts[0].ID, 1); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/receipts/"+draft.ID+"/collaboration", nil)
	authorize(r, owner)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("receipt after debt deletion: %d %s", w.Code, w.Body)
	}
	if err := decodeCollaborationTestView(w.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if len(view.Participants) != 3 || view.Participants[1].Status != domain.ReceiptParticipantRemoved || view.Participants[2].Status != domain.ReceiptParticipantPending {
		t.Fatalf("participants after debt deletion: %+v", view.Participants)
	}
}

func TestCollaborativeReceiptAPIIsolatesParticipantsAndCreatesOnlyReviewedWrites(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	service := receipt.New(store)
	authService := auth.New(&memoryTokens{}, map[int64]struct{}{99: {}})
	h := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), authService, "family_bot", nil, nil, service, WithReceiptInvitationSender(
		func(ctx context.Context, id string, userID, _ int64) (domain.ReceiptInvitationResult, error) {
			if userID != 1 {
				t.Fatal("unauthorized invitation reached the sender")
			}
			view, err := service.Collaboration(ctx, id, userID)
			return domain.ReceiptInvitationResult{View: view, Failed: 1, ForwardingMessageSent: true}, err
		}))
	owner := loginAs(t, h, authService, 1)
	member := loginAs(t, h, authService, 2)
	stranger := loginAs(t, h, authService, 99)
	request := func(method, path, body string, session *string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if session != nil {
			authorize(r, session)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	create := func() (string, domain.ReceiptCollaborationView) {
		t.Helper()
		in := domain.ReceiptInput{Currency: "RUB", Total: 3000, Participants: []string{"Я"}, Items: []domain.ReceiptItem{{ID: "a", Name: "Суп", Amount: 1000}, {ID: "b", Name: "Рыба", Amount: 2000}}}
		d, err := service.Create(ctx, 1, in)
		if err != nil {
			t.Fatal(err)
		}
		path := "/api/receipts/" + d.ID
		w := request("POST", path+"/collaboration/start", `{"revision":1,"mode":"items"}`, owner)
		if w.Code != 200 {
			t.Fatalf("start=%d %s", w.Code, w.Body.String())
		}
		var v domain.ReceiptCollaborationView
		if err = decodeCollaborationTestView(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		v, err = service.AddCollaborationParticipant(ctx, d.ID, 1, v.Revision, 2, "Вася")
		if err != nil {
			t.Fatal(err)
		}
		v, err = service.PublishCollaboration(ctx, d.ID, 1, v.Revision)
		if err != nil {
			t.Fatal(err)
		}
		return path, v
	}
	path, v := create()
	otherPath, other := create()
	if w := request("POST", path+"/collaboration/invitations", fmt.Sprintf(`{"revision":%d}`, v.Revision), owner); w.Code != http.StatusBadRequest {
		t.Fatalf("unconfirmed send: %d %s", w.Code, w.Body.String())
	}
	if w := request("POST", path+"/collaboration/invitations", fmt.Sprintf(`{"revision":%d,"confirmed":true}`, v.Revision), owner); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"sent":0,"failed":1,"forwarding_message_sent":true`) {
		t.Fatalf("send result: %d %s", w.Code, w.Body.String())
	}

	for _, session := range []*string{nil, stranger} {
		w := request("GET", path+"/collaboration", "", session)
		if w.Code != 401 && w.Code != 404 {
			t.Fatalf("unauthorized view=%d %s", w.Code, w.Body.String())
		}
	}
	for _, op := range []struct{ method, suffix, body string }{
		{"GET", "", ""},
		{"PUT", "", `{"revision":1,"input":{}}`},
		{"POST", "/commit", `{"revision":1,"reviewed":true}`},
		{"POST", "/collaboration/finish", fmt.Sprintf(`{"revision":%d}`, v.Revision)},
		{"POST", "/collaboration/finish/preview", fmt.Sprintf(`{"revision":%d}`, v.Revision)},
		{"POST", "/collaboration/finish", fmt.Sprintf(`{"revision":%d,"without_pending":true}`, v.Revision)},
		{"POST", "/collaboration/invitations", fmt.Sprintf(`{"revision":%d,"confirmed":true}`, v.Revision)},
		{"POST", "/collaboration/cancel", fmt.Sprintf(`{"revision":%d}`, v.Revision)},
	} {
		w := request(op.method, path+op.suffix, op.body, member)
		if w.Code != 404 {
			t.Fatalf("participant %s %s=%d %s", op.method, op.suffix, w.Code, w.Body.String())
		}
	}
	w := request("GET", path+"/collaboration", "", member)
	if w.Code != 200 {
		t.Fatalf("member view=%d %s", w.Code, w.Body.String())
	}
	for _, private := range []string{`"user_id"`, `"account_id"`, `"result"`, `"request_id"`} {
		if strings.Contains(w.Body.String(), private) {
			t.Fatalf("private field %s in %s", private, w.Body.String())
		}
	}
	var mine domain.ReceiptCollaborationView
	if err := decodeCollaborationTestView(w.Body.Bytes(), &mine); err != nil {
		t.Fatal(err)
	}
	previewBody := fmt.Sprintf(`{"version":%d,"item_ids":["b"]}`, mine.SelfVersion)
	w = request("POST", path+"/collaboration/preview", previewBody, stranger)
	if w.Code != http.StatusNotFound {
		t.Fatalf("предпросмотр открыт постороннему: %d %s", w.Code, w.Body.String())
	}
	w = request("POST", path+"/collaboration/preview", previewBody, member)
	var preview domain.ReceiptSharePreview
	if err := json.Unmarshal(w.Body.Bytes(), &preview); w.Code != http.StatusOK || err != nil || preview.Amount != 2000 || preview.Revision != mine.Revision {
		t.Fatalf("предпросмотр=%d %s %v", w.Code, w.Body.String(), err)
	}
	w = request("POST", path+"/collaboration/submit", fmt.Sprintf(`{"version":%d,"revision":%d,"item_ids":["b"]}`, mine.SelfVersion, preview.Revision), member)
	if w.Code != 200 {
		t.Fatalf("submit=%d %s", w.Code, w.Body.String())
	}
	if w = request("GET", otherPath+"/collaboration", "", member); w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"pending"`) {
		t.Fatalf("other receipt affected=%d %s", w.Code, w.Body.String())
	}
	w = request("GET", path+"/collaboration", "", owner)
	if err := decodeCollaborationTestView(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	w = request("POST", path+"/collaboration/submit", fmt.Sprintf(`{"version":%d,"item_ids":["a"]}`, v.SelfVersion), owner)
	if w.Code != 200 {
		t.Fatalf("owner selection=%d %s", w.Code, w.Body.String())
	}
	if err := decodeCollaborationTestView(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	w = request("POST", path+"/commit", fmt.Sprintf(`{"revision":%d,"reviewed":true}`, v.Revision), owner)
	if w.Code == 200 {
		t.Fatal("commit during collection succeeded")
	}
	w = request("POST", path+"/collaboration/finish", fmt.Sprintf(`{"revision":%d}`, v.Revision), owner)
	if w.Code != 200 {
		t.Fatalf("finish=%d %s", w.Code, w.Body.String())
	}
	if err := decodeCollaborationTestView(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"revision":%d,"reviewed":true}`, v.Revision)
	w = request("POST", path+"/commit", body, owner)
	if w.Code != 200 {
		t.Fatalf("commit=%d %s", w.Code, w.Body.String())
	}
	var result domain.ReceiptResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Expense == nil || result.Expense.Amount != 1000 || len(result.Debts) != 1 || result.Debts[0].Amount != 2000 || result.Debts[0].Status != domain.DebtPersonal {
		t.Fatalf("wrong effects: %+v", result)
	}
	first := w.Body.String()
	if w = request("POST", path+"/commit", body, owner); w.Code != 200 || w.Body.String() != first {
		t.Fatalf("duplicate commit=%d %s", w.Code, w.Body.String())
	}
	w = request("POST", otherPath+"/collaboration/finish/preview", fmt.Sprintf(`{"revision":%d}`, other.Revision), owner)
	var share domain.ReceiptShare
	if err := json.Unmarshal(w.Body.Bytes(), &share); w.Code != 200 || err != nil || share.Amount != 3000 {
		t.Fatalf("предпросмотр=%d %s %v", w.Code, w.Body.String(), err)
	}
	w = request("POST", otherPath+"/collaboration/finish", fmt.Sprintf(`{"revision":%d,"without_pending":true}`, other.Revision), owner)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"committed"`) {
		t.Fatalf("завершение без ответов=%d %s", w.Code, w.Body.String())
	}
}

func decodeCollaborationTestView(data []byte, view *domain.ReceiptCollaborationView) error {
	var raw struct {
		*domain.ReceiptCollaborationView
		Total json.RawMessage `json:"total"`
	}
	raw.ReceiptCollaborationView = view
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	total, err := domain.ParseMoneyOrZeroJSON(raw.Total)
	if err != nil {
		return err
	}
	view.Total = total
	return nil
}

func TestPrepareReceiptContactsUsesSessionAndReceiptPath(t *testing.T) {
	store := memory.New()
	login := auth.New(&memoryTokens{}, nil)
	calls := 0
	const receiptID = "0123456789abcdef0123456789abcdef"
	prepare := func(ctx context.Context, id string, owner int64) (string, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || id != receiptID || owner != 42 {
			t.Fatalf("подготовка: чек %q, владелец %d, таймаут %v", id, owner, ok)
		}
		return "prepared-contacts", nil
	}
	handler := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), login, "", nil, nil, receipt.New(store), WithReceiptContactPreparer(prepare))
	session := loginAs(t, handler, login, 42)
	for _, status := range []int{http.StatusUnauthorized, http.StatusOK} {
		req := httptest.NewRequest(http.MethodPost, "/api/receipts/"+receiptID+"/collaboration/contacts", nil)
		if status == http.StatusOK {
			authorize(req, session)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status || status == http.StatusOK && strings.TrimSpace(w.Body.String()) != `"prepared-contacts"` {
			t.Fatalf("подготовка: код %d, ответ %s", w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("запросов на подготовку: %d", calls)
	}
}

type recentReceiptStore struct {
	*memory.Repository
}

func (r recentReceiptStore) ListDebtPartners(_ context.Context, owner int64) ([]domain.DebtPartner, error) {
	if owner != 42 {
		return nil, nil
	}
	return []domain.DebtPartner{{UserID: 7, Name: "Анна"}, {UserID: 8, Name: "Борис"}}, nil
}

func TestReceiptRecentContactsRequireOwnerAndKnownPartner(t *testing.T) {
	ctx := context.Background()
	repo := recentReceiptStore{memory.New()}
	login := auth.New(&memoryTokens{}, nil)
	service := receipt.New(repo)
	handler := NewWithReceipts(budget.New(repo, time.UTC), nil, debt.New(repo, time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil)), login, "", nil, nil, service)
	session := loginAs(t, handler, login, 42)
	outsider := loginAs(t, handler, login, 43)
	draft, err := service.Create(ctx, 42, domain.ReceiptInput{Total: 3000})
	if err != nil {
		t.Fatal(err)
	}
	view, err := service.StartCollaboration(ctx, draft.ID, 42, draft.Revision, domain.ReceiptModeEqual)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/receipts/" + draft.ID + "/collaboration/contacts"
	for _, test := range []struct {
		method  string
		session *string
		body    string
		status  int
	}{
		{http.MethodGet, outsider, "", http.StatusNotFound},
		{http.MethodPatch, session, fmt.Sprintf(`{"revision":%d,"recent":[7,99]}`, view.Revision), http.StatusNotFound},
		{http.MethodPatch, session, fmt.Sprintf(`{"revision":%d,"recent":[7,8]}`, view.Revision), http.StatusOK},
		{http.MethodGet, session, "", http.StatusOK},
	} {
		req := httptest.NewRequest(test.method, path, strings.NewReader(test.body))
		authorize(req, test.session)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != test.status {
			t.Fatalf("%s: got %d, want %d, %s", test.method, w.Code, test.status, w.Body.String())
		}
		if test.method == http.MethodGet && test.status == http.StatusOK && (!strings.Contains(w.Body.String(), `"id":7,"name":"Анна","slot":1`) || !strings.Contains(w.Body.String(), `"id":8,"name":"Борис","slot":2`)) {
			t.Fatalf("selected contacts: %s", w.Body.String())
		}
	}
}

func TestReceiptModeChangeIsScopedToDraftOwner(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	service := receipt.New(store)
	login := auth.New(&memoryTokens{}, nil)
	handler := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), login, "", nil, nil, service)
	owner := loginAs(t, handler, login, 1)
	guest := loginAs(t, handler, login, 2)
	draft, err := service.Create(ctx, 1, domain.ReceiptInput{Total: 3000})
	if err != nil {
		t.Fatal(err)
	}
	view, err := service.StartCollaboration(ctx, draft.ID, 1, draft.Revision, domain.ReceiptModeEqual)
	if err != nil {
		t.Fatal(err)
	}
	view, err = service.AddCollaborationParticipant(ctx, draft.ID, 1, view.Revision, 2, "Анна")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		session *string
		status  int
	}{{guest, http.StatusNotFound}, {owner, http.StatusOK}, {owner, http.StatusConflict}} {
		body := fmt.Sprintf(`{"revision":%d,"mode":"amounts","input":{"total":"31.50","currency":"RUB"}}`, view.Revision)
		req := httptest.NewRequest(http.MethodPatch, "/api/receipts/"+draft.ID+"/collaboration", strings.NewReader(body))
		authorize(req, test.session)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != test.status {
			t.Fatalf("got %d, want %d: %s", w.Code, test.status, w.Body.String())
		}
		if w.Code == http.StatusOK {
			var changed domain.ReceiptCollaborationView
			if err := decodeCollaborationTestView(w.Body.Bytes(), &changed); err != nil || changed.Mode != domain.ReceiptModeAmounts ||
				changed.Input.Total != 3150 || len(changed.Participants) != 2 || changed.Participants[1].Name != "Анна" {
				t.Fatalf("changed: %+v, %v", changed, err)
			}
		}
	}
}
