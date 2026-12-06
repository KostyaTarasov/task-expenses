package invest

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type investmentPhotoRepository interface {
	Atomic(context.Context, func(context.Context) error) error
	GetInvestmentPhotoDraft(context.Context, string, int64, bool) (domain.InvestmentPhotoDraft, error)
	CompleteInvestmentPhotoDraft(context.Context, string, int64) error
	DeleteInvestmentPhotoDraft(context.Context, string, int64) error
}

type photoAccounts interface {
	PhotoAccountCandidates(context.Context, int64, string) ([]domain.Account, error)
}

func (s *Service) photoReviewPorts(id string, owner int64) (investmentPhotoRepository, photoAccounts, error) {
	repo, ok := s.repo.(investmentPhotoRepository)
	accounts, hasAccounts := s.accounts.(photoAccounts)
	if !ok || !hasAccounts || len(id) != 32 || owner <= 0 {
		return nil, nil, domain.ErrReceiptNotFound
	}
	if _, err := hex.DecodeString(id); err != nil {
		return nil, nil, domain.ErrReceiptNotFound
	}
	return repo, accounts, nil
}

func (s *Service) InvestmentPhotoReview(ctx context.Context, id string, owner int64) (domain.InvestmentPhotoDraft, []domain.Account, error) {
	repo, accounts, err := s.photoReviewPorts(id, owner)
	if err != nil {
		return domain.InvestmentPhotoDraft{}, nil, err
	}
	draft, err := repo.GetInvestmentPhotoDraft(ctx, id, owner, false)
	if err != nil || draft.Saved {
		return draft, nil, err
	}
	if draft.Date == "" {
		draft.Date = s.today().Format(domain.DateLayout)
	}
	candidates, err := accounts.PhotoAccountCandidates(ctx, owner, draft.AccountCurrency)
	return draft, candidates, err
}

func (s *Service) DeleteInvestmentPhoto(ctx context.Context, id string, owner int64) error {
	repo, _, err := s.photoReviewPorts(id, owner)
	if err != nil {
		return err
	}
	return repo.DeleteInvestmentPhotoDraft(ctx, id, owner)
}

func (s *Service) ConfirmInvestmentPhoto(ctx context.Context, id string, owner int64, fields domain.InvestmentPhotoFields) error {
	repo, accounts, err := s.photoReviewPorts(id, owner)
	if err != nil {
		return err
	}
	for range 3 {
		err = repo.Atomic(ctx, func(tx context.Context) error {
			draft, err := repo.GetInvestmentPhotoDraft(tx, id, owner, true)
			if err != nil || draft.Saved {
				return err
			}
			candidates, err := accounts.PhotoAccountCandidates(tx, owner, draft.AccountCurrency)
			if err != nil {
				return err
			}
			account, err := investmentReviewAccount(candidates, fields.AccountID, draft.AccountCurrency)
			if err != nil {
				return err
			}
			quantity, qtyErr := domain.ParseDecimal(fields.Quantity)
			amount, moneyErr := domain.ParseMoney(fields.Amount)
			if draft.Kind == "buy" && draft.Amount == "0.00" && fields.Amount == "0.00" {
				moneyErr = nil
			}
			date, dateErr := time.ParseInLocation(domain.DateLayout, fields.Date, s.location)
			if qtyErr != nil || quantity <= 0 || moneyErr != nil || dateErr != nil || len(fields.Comment) > 1000 || len(fields.Ticker) > 15 {
				return fmt.Errorf("%w: проверьте тикер, количество, сумму и дату", domain.ErrValidation)
			}
			switch draft.Kind {
			case "buy":
				_, err = s.CreateHoldingOfGuessedType(tx, domain.CreateHolding{UserID: owner, Ticker: fields.Ticker, Quantity: domain.Quantity(quantity), Cost: amount, CostCurrency: draft.Currency, BoughtAt: date, Comment: fields.Comment, AccountID: account})
			case "sell":
				_, err = s.SellHolding(tx, domain.CreateHoldingSale{UserID: owner, Ticker: fields.Ticker, Quantity: domain.Quantity(quantity), Proceeds: amount, Currency: draft.Currency, SoldAt: date, Comment: fields.Comment, AccountID: account})
			default:
				return domain.ErrReceiptNotFound
			}
			if err != nil {
				return err
			}
			return repo.CompleteInvestmentPhotoDraft(tx, id, owner)
		})
		var conflict interface{ SQLState() string }
		if !errors.As(err, &conflict) || conflict.SQLState() != "40001" || ctx.Err() != nil {
			return err
		}
	}
	return err
}

func investmentReviewAccount(candidates []domain.Account, selected *int64, currency string) (*int64, error) {
	if selected != nil {
		if slices.ContainsFunc(candidates, func(account domain.Account) bool { return account.ID == *selected }) {
			return selected, nil
		}
	} else if len(candidates) <= 1 {
		id := int64(0)
		if len(candidates) == 1 {
			id = candidates[0].ID
		}
		return &id, nil
	}
	return nil, fmt.Errorf("%w: выберите счёт в %s", domain.ErrValidation, currency)
}
