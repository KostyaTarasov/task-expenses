package tsgen

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/KostyaTarasov/task-expenses/internal/transport/httpapi"
)

const Header = "// Сгенерировано командой make types из Go-моделей. Не редактировать вручную.\n"

type union struct {
	name   string
	typ    reflect.Type
	values []string
}

type object struct {
	name string
	typ  reflect.Type
}

func values[T ~string](list []T) []string {
	out := make([]string, 0, len(list))
	for _, value := range list {
		out = append(out, string(value))
	}
	return out
}

func typeOf[T any]() reflect.Type { return reflect.TypeFor[T]() }

var unions = []union{
	{"Category", typeOf[domain.Category](), values(domain.Categories)},
	{"IncomeCategory", typeOf[domain.IncomeCategory](), values(domain.IncomeCategories)},
	{"AssetType", typeOf[domain.AssetType](), values([]domain.AssetType{domain.CryptoAsset, domain.StockAsset})},
	{"AssetCurrency", typeOf[domain.Currency](), values([]domain.Currency{domain.RUB, domain.USD})},
	{"Payout", typeOf[domain.Payout](), values([]domain.Payout{domain.PayoutDaily, domain.PayoutMonthly, domain.PayoutQuarterly, domain.PayoutYearly, domain.PayoutAtEnd})},
	{"DepositEventKind", typeOf[domain.DepositEventKind](), values([]domain.DepositEventKind{domain.DepositTopUp, domain.DepositWithdrawal, domain.DepositRateChange, domain.DepositCorrection, domain.DepositCapitalize, domain.DepositPayOut})},
	{"DebtDirection", typeOf[domain.DebtDirection](), values([]domain.DebtDirection{domain.OwedToMe, domain.IOwe})},
	{"DebtStatus", typeOf[domain.DebtStatus](), values([]domain.DebtStatus{domain.DebtPersonal, domain.DebtPending, domain.DebtConfirmed, domain.DebtDeclined})},
	{"CreditPaymentStatus", typeOf[domain.CreditPaymentStatus](), values([]domain.CreditPaymentStatus{
		domain.CreditPaymentPending, domain.CreditPaymentSending, domain.CreditPaymentSent, domain.CreditPaymentPaid, domain.CreditPaymentFailed,
	})},
}

var objects = []object{
	{"CategoryLimitStatus", typeOf[domain.CategoryLimitStatus]()},
	{"CategoryLimitStatuses", typeOf[domain.CategoryLimitStatuses]()},
	{"ReportLimit", typeOf[domain.ReportLimit]()},
	{"OperationDisplay", typeOf[domain.OperationDisplay]()},
	{"OperationListDisplay", typeOf[domain.OperationListDisplay]()},
	{"OperationSource", typeOf[domain.OperationSource]()},
	{"User", typeOf[domain.User]()},
	{"Viewer", typeOf[domain.Viewer]()},
	{"FeedbackAttachment", typeOf[domain.FeedbackAttachment]()},
	{"Feedback", typeOf[domain.Feedback]()},
	{"FeedbackList", typeOf[domain.FeedbackList]()},
	{"ReceiptItem", typeOf[domain.ReceiptItem]()},
	{"ReceiptCharge", typeOf[domain.ReceiptCharge]()},
	{"ReceiptDiscount", typeOf[domain.ReceiptDiscount]()},
	{"ReceiptInput", typeOf[domain.ReceiptInput]()},
	{"ReceiptShare", typeOf[domain.ReceiptShare]()},
	{"ReceiptSharePreview", typeOf[domain.ReceiptSharePreview]()},
	{"ReceiptPreview", typeOf[domain.ReceiptPreview]()},
	{"ReceiptDebt", typeOf[domain.Debt]()},
	{"ReceiptResult", typeOf[domain.ReceiptResult]()},
	{"ReceiptDraft", typeOf[domain.ReceiptDraft]()},
	{"StatementDraftRow", typeOf[domain.StatementDraftRow]()},
	{"StatementDraft", typeOf[domain.StatementDraft]()},
	{"ReceiptParticipantView", typeOf[domain.ReceiptParticipantView]()},
	{"ReceiptCollaborationView", typeOf[domain.ReceiptCollaborationView]()},
	{"ReceiptInvitationResult", typeOf[domain.ReceiptInvitationResult]()},
	{"Expense", typeOf[domain.Expense]()},
	{"Income", typeOf[domain.Income]()},
	{"EditSessionResponse", typeOf[httpapi.EditSessionResponse]()},
	{"ExpenseList", typeOf[domain.ExpenseList]()},
	{"IncomeList", typeOf[domain.IncomeList]()},
	{"Summary", typeOf[domain.Summary]()},
	{"Holding", typeOf[domain.Holding]()},
	{"HoldingSale", typeOf[domain.HoldingSale]()},
	{"Position", typeOf[domain.Position]()},
	{"Portfolio", typeOf[domain.Portfolio]()},
	{"PortfolioPoint", typeOf[domain.PortfolioPoint]()},
	{"PortfolioHistory", typeOf[domain.PortfolioHistory]()},
	{"BudgetPoint", typeOf[domain.BudgetPoint]()},
	{"BudgetHistory", typeOf[domain.BudgetHistory]()},
	{"BudgetTotals", typeOf[domain.BudgetTotals]()},
	{"CategoryAmount", typeOf[domain.CategoryAmount]()},
	{"MonthTotals", typeOf[domain.MonthTotals]()},
	{"YearReport", typeOf[domain.YearReport]()},
	{"PlaceAmount", typeOf[domain.PlaceAmount]()},
	{"DateAmount", typeOf[domain.DateAmount]()},
	{"OperationsReport", typeOf[domain.OperationsReport]()},
	{"DepositEvent", typeOf[domain.DepositEvent]()},
	{"Deposit", typeOf[httpapi.DepositResponse]()},
	{"DepositReconciliation", typeOf[domain.DepositReconciliation]()},
	{"Opening", typeOf[domain.Opening]()},
	{"Budget", typeOf[domain.Budget]()},
	{"NetWorth", typeOf[domain.NetWorth]()},
	{"DebtPayment", typeOf[domain.DebtPayment]()},
	{"DebtSettlement", typeOf[httpapi.DebtSettlementResponse]()},
	{"DebtSettlementRequest", typeOf[domain.DebtSettlementRequest]()},
	{"DebtSettlementRequestResponse", typeOf[httpapi.DebtSettlementRequestResponse]()},
	{"Debt", typeOf[httpapi.DebtResponse]()},
	{"DebtList", typeOf[httpapi.DebtListResponse]()},
	{"Account", typeOf[domain.Account]()},
	{"AccountBalance", typeOf[domain.AccountBalance]()},
	{"AccountList", typeOf[domain.AccountList]()},
	{"InputCurrencyResponse", typeOf[httpapi.InputCurrencyResponse]()},
	{"Transfer", typeOf[domain.Transfer]()},
	{"TransferList", typeOf[domain.TransferList]()},
	{"TransferResult", typeOf[domain.TransferResult]()},
	{"Reconciliation", typeOf[domain.Reconciliation]()},
	{"Credit", typeOf[domain.Credit]()},
	{"CreditPayment", typeOf[domain.CreditPayment]()},
	{"CreditResponse", typeOf[httpapi.CreditResponse]()},
}

func Generate() (string, error) {
	var out strings.Builder
	out.WriteString(Header)
	for _, u := range unions {
		quoted := make([]string, 0, len(u.values))
		for _, value := range u.values {
			quoted = append(quoted, "'"+value+"'")
		}
		fmt.Fprintf(&out, "export type %s = %s\n", u.name, strings.Join(quoted, " | "))
	}
	for _, o := range objects {
		fields, err := structFields(o.typ)
		if err != nil {
			return "", fmt.Errorf("%s: %w", o.name, err)
		}
		fmt.Fprintf(&out, "export type %s = {\n%s}\n", o.name, fields)
	}
	return out.String(), nil
}

func structFields(t reflect.Type) (string, error) {
	var out strings.Builder
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, options, _ := strings.Cut(tag, ",")
		if field.Anonymous && name == "" && field.Type.Kind() == reflect.Struct {
			inner, err := structFields(field.Type)
			if err != nil {
				return "", err
			}
			out.WriteString(inner)
			continue
		}
		if name == "" {
			return "", fmt.Errorf("поле %s без json-тега", field.Name)
		}
		ts, err := tsType(field.Type)
		if err != nil {
			return "", fmt.Errorf("%s: %w", field.Name, err)
		}
		optional := ""
		if strings.Contains(options, "omitempty") {
			optional = "?"
		}
		fmt.Fprintf(&out, "  %s%s: %s\n", name, optional, ts)
	}
	return out.String(), nil
}

func tsType(t reflect.Type) (string, error) {
	switch t {
	case typeOf[domain.Date](), typeOf[time.Time]():
		return "string", nil
	}
	for _, u := range unions {
		if t == u.typ {
			return u.name, nil
		}
	}
	for _, o := range objects {
		if t == o.typ {
			return o.name, nil
		}
	}
	switch t.Kind() {
	case reflect.Pointer:
		inner, err := tsType(t.Elem())
		return inner + " | null", err
	case reflect.Slice:
		inner, err := tsType(t.Elem())
		if strings.Contains(inner, "|") {
			inner = "(" + inner + ")"
		}
		return inner + "[]", err
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return "", fmt.Errorf("неподдерживаемый ключ словаря %s", t.Key())
		}
		inner, err := tsType(t.Elem())
		return "Record<string, " + inner + ">", err
	case reflect.String:
		return "string", nil
	case reflect.Bool:
		return "boolean", nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return "number", nil
	}
	return "", fmt.Errorf("неизвестный тип %s", t)
}
