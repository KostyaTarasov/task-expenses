package domain

import "context"

type updateKey struct{}
type commitKey struct{}

func WithUpdateKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, updateKey{}, key)
}
func UpdateKey(ctx context.Context) string { key, _ := ctx.Value(updateKey{}).(string); return key }
func WithCommitCallbacks(ctx context.Context, callbacks *[]func() error) context.Context {
	return context.WithValue(ctx, commitKey{}, callbacks)
}
func AfterCommit(ctx context.Context, action func() error) error {
	if callbacks, ok := ctx.Value(commitKey{}).(*[]func() error); ok {
		*callbacks = append(*callbacks, action)
		return nil
	}
	return action()
}
