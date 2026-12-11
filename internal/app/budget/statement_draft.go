package budget

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const maxReviewRows = 200

type statementDraftRepository interface {
	SaveStatementDraft(context.Context, int64, domain.StatementDraft) (string, error)
	GetStatementDraft(context.Context, string, int64, bool) (domain.StatementDraft, error)
	CompleteStatementDraft(context.Context, string, int64) error
}

func (s *Service) SaveStatementDraft(ctx context.Context, owner int64, draft domain.StatementDraft) (string, error) {
	repo, ok := s.repo.(statementDraftRepository)
	if !ok || owner <= 0 || draft.Saved {
		return "", domain.ErrUnauthorized
	}
	if len(draft.Rows) == 0 || len(draft.Rows) > maxReviewRows {
		return "", fmt.Errorf("%w: нет операций или слишком много строк", domain.ErrValidation)
	}
	for i := range draft.Rows {
		row := &draft.Rows[i]
		_, err := s.validateStatementRow(*row)
		if err != nil {
			return "", fmt.Errorf("операция %d: %w", i+1, err)
		}
		if row.AccountID == nil {
			accounts, err := s.PhotoAccountCandidates(ctx, owner, row.Currency)
			if err != nil {
				return "", err
			}
			if len(accounts) == 1 && accounts[0].ID != 0 {
				row.AccountID = &accounts[0].ID
			}
		}
	}
	return repo.SaveStatementDraft(ctx, owner, draft)
}

func (s *Service) GetStatementDraft(ctx context.Context, token string, owner int64) (domain.StatementDraft, error) {
	repo, ok := s.repo.(statementDraftRepository)
	if !ok || owner <= 0 || !isDraftToken(token) {
		return domain.StatementDraft{}, domain.ErrReceiptNotFound
	}
	return repo.GetStatementDraft(ctx, token, owner, false)
}

func (s *Service) ConfirmStatementDraft(ctx context.Context, token string, owner int64, rows []domain.StatementDraftRow, excluded []int) error {
	repo, ok := s.repo.(statementDraftRepository)
	if !ok || !s.Transactional() || owner <= 0 || !isDraftToken(token) {
		return domain.ErrReceiptNotFound
	}
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		err = s.confirmStatementDraft(ctx, repo, token, owner, rows, excluded)
		var conflict interface{ SQLState() string }
		if !errors.As(err, &conflict) || conflict.SQLState() != "40001" || ctx.Err() != nil {
			return err
		}
	}
	return err
}

func (s *Service) confirmStatementDraft(ctx context.Context, repo statementDraftRepository, token string, owner int64, rows []domain.StatementDraftRow, excluded []int) error {
	return s.Atomic(ctx, func(tx context.Context) error {
		draft, err := repo.GetStatementDraft(tx, token, owner, true)
		if err != nil || draft.Saved {
			return err
		}
		if len(rows) < 1 || len(rows)+len(excluded) != len(draft.Rows) || len(draft.Rows) > maxReviewRows {
			return fmt.Errorf("%w: состав выписки изменился", domain.ErrValidation)
		}
		omitted := make([]bool, len(draft.Rows))
		for _, index := range excluded {
			if index < 0 || index >= len(omitted) || omitted[index] {
				return fmt.Errorf("%w: неверная строка для исключения", domain.ErrValidation)
			}
			omitted[index] = true
		}
		next := 0
		for i, original := range draft.Rows {
			if omitted[i] {
				continue
			}
			row := rows[next]
			next++
			if row.Kind != original.Kind {
				return fmt.Errorf("%w: тип операции изменился", domain.ErrValidation)
			}
			date, err := s.validateStatementRow(row)
			if err == nil {
				err = s.writeStatementDraftRow(tx, owner, row, date)
			}
			if err != nil {
				return fmt.Errorf("операция %d: %w", i+1, err)
			}
		}
		return repo.CompleteStatementDraft(tx, token, owner)
	})
}

func (s *Service) validateStatementRow(row domain.StatementDraftRow) (time.Time, error) {
	if !row.Amount.Valid() || !ValidCurrency(row.Currency) || len(row.Comment) > 1000 {
		return time.Time{}, fmt.Errorf("%w: проверьте сумму, валюту и комментарий", domain.ErrValidation)
	}
	if row.AccountID != nil && *row.AccountID < 0 {
		return time.Time{}, fmt.Errorf("%w: проверьте счёт", domain.ErrValidation)
	}
	switch row.Kind {
	case "expense":
		if !domain.Category(row.Category).Valid() {
			return time.Time{}, fmt.Errorf("%w: неверная категория расхода", domain.ErrValidation)
		}
	case "income":
		if !domain.IncomeCategory(row.Category).Valid() {
			return time.Time{}, fmt.Errorf("%w: неверная категория дохода", domain.ErrValidation)
		}
	default:
		return time.Time{}, fmt.Errorf("%w: неверный тип операции", domain.ErrValidation)
	}
	date, err := s.ParseDate(row.Date)
	if err != nil || row.Date != date.Format("2006-01-02") {
		return time.Time{}, fmt.Errorf("%w: проверьте дату", domain.ErrValidation)
	}
	return date, nil
}

func (s *Service) writeStatementDraftRow(ctx context.Context, owner int64, row domain.StatementDraftRow, date time.Time) error {
	accounts, err := s.PhotoAccountCandidates(ctx, owner, row.Currency)
	if err != nil {
		return err
	}
	if row.AccountID == nil && len(accounts) > 1 || row.AccountID != nil && (row.Currency == "RUB" || len(accounts) > 1) && !slices.ContainsFunc(accounts, func(account domain.Account) bool { return account.ID == *row.AccountID }) {
		return fmt.Errorf("%w: выберите счёт в %s", domain.ErrValidation, row.Currency)
	}
	if len(accounts) == 1 && row.AccountID == nil && accounts[0].ID != 0 {
		row.AccountID = &accounts[0].ID
	}
	switch row.Kind {
	case "expense":
		_, err := s.Create(ctx, domain.CreateExpense{UserID: owner, Amount: row.Amount, Currency: row.Currency, Category: domain.Category(row.Category), SpentAt: date, Comment: row.Comment, AccountID: row.AccountID, AllowDuplicate: true})
		return err
	case "income":
		_, err := s.CreateIncome(ctx, domain.CreateIncome{UserID: owner, Amount: row.Amount, Currency: row.Currency, Category: domain.IncomeCategory(row.Category), ReceivedAt: date, Comment: row.Comment, AccountID: row.AccountID, AllowDuplicate: true})
		return err
	}
	return errors.New("invalid statement row")
}

func isDraftToken(token string) bool {
	return len(token) == 32 && strings.IndexFunc(token, func(c rune) bool {
		return (c < '0' || c > '9') && (c < 'a' || c > 'f')
	}) == -1
}
