package assistant

import (
	"context"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
)

type photoIntentKey struct{}

func WithPhotoIntent(ctx context.Context, intent string) context.Context {
	switch intent {
	case "expense", "income", "statement", "debt":
		return context.WithValue(ctx, photoIntentKey{}, intent)
	}
	return ctx
}

func statementMode(ctx context.Context) bool {
	intent, _ := ctx.Value(photoIntentKey{}).(string)
	return intent == "statement"
}

func IsStatement(ctx context.Context) bool { return statementMode(ctx) }

func StatementPartial(answer string) bool {
	return strings.Contains(answer, "записана только часть операций")
}

type ocrFailedKey struct{}

func WithOCRFailed(ctx context.Context, n int) context.Context {
	return context.WithValue(ctx, ocrFailedKey{}, n)
}

func OCRFailed(ctx context.Context) int {
	n, _ := ctx.Value(ocrFailedKey{}).(int)
	return n
}

func photoToolAllowed(ctx context.Context, name string) bool {
	intent, _ := ctx.Value(photoIntentKey{}).(string)
	if intent == "" {
		return true
	}
	if strings.HasPrefix(name, "list_") || strings.HasPrefix(name, "get_") {
		return true
	}
	switch intent {
	case "expense":
		return name == "add_expense"
	case "income":
		return name == "add_income"
	case "statement":
		return name == "add_expense" || name == "add_income"
	case "debt":
		return name == "add_debt"
	}
	return false
}

func photoTools(ctx context.Context, tools []llm.Tool) []llm.Tool {
	filtered := make([]llm.Tool, 0, len(tools))
	for _, tool := range tools {
		if photoToolAllowed(ctx, tool.Function.Name) {
			filtered = append(filtered, tool)
		}
	}
	return filtered
}

func photoTopics(ctx context.Context, regular topics) topics {
	intent, _ := ctx.Value(photoIntentKey{}).(string)
	switch intent {
	case "expense", "income", "statement":
		return topics{}
	case "debt":
		return topics{debts: true}
	}
	return regular
}
