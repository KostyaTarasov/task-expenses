package assistant

import "context"

type chosenAccountKey struct{}

func WithChosenAccount(ctx context.Context, accountID int64) context.Context {
	return context.WithValue(ctx, chosenAccountKey{}, accountID)
}

func chosenAccountFrom(ctx context.Context) *int64 {
	accountID, ok := ctx.Value(chosenAccountKey{}).(int64)
	if !ok {
		return nil
	}
	return &accountID
}

func (a *Agent) chosenAccount(ctx context.Context, userID int64, currency string) (*int64, error) {
	chosenID := chosenAccountFrom(ctx)
	if chosenID == nil {
		return nil, nil
	}
	account, err := a.expenses.Account(ctx, userID, chosenID)
	if err != nil {
		return nil, err
	}
	if currency != "" && account.Currency != currency {
		return nil, nil
	}
	return chosenID, nil
}
