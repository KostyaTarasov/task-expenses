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
