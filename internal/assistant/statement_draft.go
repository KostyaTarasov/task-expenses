package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (a *Agent) PrepareStatement(ctx context.Context, owner int64, text string, notify func(time.Duration)) (domain.StatementDraft, error) {
	if notify == nil {
		notify = func(time.Duration) {}
	}
	release, _ := a.userLock(owner)
	defer release()
	for attempt := 0; attempt < 2; attempt++ {
		rows, err := a.extractStatement(ctx, owner, text, attempt == 1, notify)
		if err != nil {
			if attempt == 0 && errors.Is(err, ErrStatementResponse) && hasReadableStatementLine(text) {
				continue
			}
			return domain.StatementDraft{}, err
		}
		draft, err := a.statementDraft(ctx, owner, rows)
		if err != nil || len(draft.Rows) > 0 {
			return draft, err
		}
		suspicious := len(rows.Operations) > 0 || (len(rows.Skipped) == 0 && hasReadableStatementLine(text))
		if !suspicious {
			return draft, nil
		}
	}
	return domain.StatementDraft{}, ErrStatementResponse
}

var statementAmountPattern = regexp.MustCompile(`[0-9]+[.,][0-9]{1,2}([^0-9]|$)`)

func hasReadableStatementLine(text string) bool {
	for _, line := range statementLines(text) {
		line = strings.ToLower(line)
		if !statementAmountPattern.MatchString(line) {
			continue
		}
		for _, direction := range []string{"списан", "поступлен", "debit", "credit"} {
			if strings.Contains(line, direction) {
				return true
			}
		}
	}
	return false
}

func (a *Agent) statementDraft(ctx context.Context, owner int64, rows statementRowsArgs) (domain.StatementDraft, error) {
	draft := domain.StatementDraft{Skipped: len(rows.Skipped) + OCRFailed(ctx)}
	var skipInterest *bool
	for _, op := range rows.Operations {
		row, ok := a.statementDraftRow(ctx, owner, op)
		if !ok {
			draft.Skipped++
			continue
		}
		if row.Kind == "income" && domain.IncomeCategory(row.Category) == domain.Deposits && a.investments != nil {
			if skipInterest == nil {
				deposits, err := a.investments.ListDeposits(ctx, &owner)
				if err != nil {
					return domain.StatementDraft{}, err
				}
				tracked := len(deposits) > 0
				skipInterest = &tracked
			}
			if *skipInterest {
				draft.Skipped++
				continue
			}
		}
		draft.Rows = append(draft.Rows, row)
	}
	return draft, nil
}

func (a *Agent) statementDraftRow(ctx context.Context, owner int64, op statementOperation) (domain.StatementDraftRow, bool) {
	var raw json.RawMessage
	var dateInput *string
	var row domain.StatementDraftRow
	switch op.Tool {
	case "add_expense":
		var in addArgs
		if json.Unmarshal(op.Args, &in) != nil || !in.Category.Valid() {
			return row, false
		}
		row.Kind, row.Currency, row.Category, row.Comment = "expense", in.Currency, string(statementExpenseCategory(in.Category, in.Comment)), in.Comment
		raw, dateInput = in.Amount, in.SpentAt
	case "add_income":
		var in addIncomeArgs
		if json.Unmarshal(op.Args, &in) != nil || !in.Category.Valid() {
			return row, false
		}
		row.Kind, row.Currency, row.Category, row.Comment = "income", in.Currency, string(in.Category), in.Comment
		raw, dateInput = in.Amount, in.ReceivedAt
	default:
		return row, false
	}
	amount, err := domain.ParseMoneyJSON(raw)
	if err != nil || !amount.Valid() {
		return row, false
	}
	date, err := parseToolDate(dateInput, a.expenses)
	if err != nil {
		return row, false
	}
	row.Currency = strings.ToUpper(strings.TrimSpace(row.Currency))
	if row.Currency == "" {
		row.Currency = "RUB"
	}
	if date.IsZero() {
		date = a.now().In(a.location)
	}
	account, err := a.chosenAccount(ctx, owner, row.Currency)
	if err != nil {
		return row, false
	}
	row.Amount, row.Date, row.AccountID = amount, date.Format("2006-01-02"), account
	return row, true
}

func statementExpenseCategory(category domain.Category, comment string) domain.Category {
	merchant := strings.Join(strings.Fields(strings.ReplaceAll(strings.ToLower(comment), "/", " ")), " ")
	if (merchant == "apple.com bill" && category == domain.Electronics) ||
		(merchant == "cloudflare" && category == domain.Telecom) {
		return domain.Subscriptions
	}
	return category
}
