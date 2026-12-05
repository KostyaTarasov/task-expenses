package assistant

import (
	"context"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type languageKey struct{}

// WithLanguage задаёт язык пользователя для промптов в этом контексте.
func WithLanguage(ctx context.Context, lang string) context.Context {
	return context.WithValue(ctx, languageKey{}, lang)
}

func languageFrom(ctx context.Context) string {
	lang, _ := ctx.Value(languageKey{}).(string)
	return lang
}

func promptLanguage(ctx context.Context) string {
	if lang := languageFrom(ctx); lang != "" {
		return lang
	}
	return domain.DefaultLanguage()
}

func (a *Agent) userLanguage(ctx context.Context, userID int64) string {
	if lang := languageFrom(ctx); lang != "" {
		return lang
	}
	if a.expenses == nil {
		return domain.DefaultLanguage()
	}
	lang, err := a.expenses.Language(ctx, userID)
	if err != nil || lang == "" {
		return domain.DefaultLanguage()
	}
	return lang
}

func isFalseClaimNudge(text string) bool {
	return text == falseClaimNudge.RU || text == falseClaimNudge.EN
}
