package telegram

import "context"

type photoRunResult struct {
	text      string
	expenses  []int64
	incomes   []int64
	editToken string
}

type photoRunResultKey struct{}

func withPhotoRunResult(ctx context.Context) (context.Context, *photoRunResult) {
	result := &photoRunResult{}
	return context.WithValue(ctx, photoRunResultKey{}, result), result
}

func photoRunResultFrom(ctx context.Context) *photoRunResult {
	result, _ := ctx.Value(photoRunResultKey{}).(*photoRunResult)
	return result
}
