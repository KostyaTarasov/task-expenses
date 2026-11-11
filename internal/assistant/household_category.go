package assistant

import (
	"context"
	"regexp"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var householdItem = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:туалетн[\p{L}]*\s+бумаг[\p{L}]*|бумажн[\p{L}]*\s+полотен[\p{L}]*|губк[\p{L}]*\s+для\s+посуд[\p{L}]*|стиральн[\p{L}]*\s+порош[\p{L}]*|бытов[\p{L}]*\s+хими[\p{L}]*|средств[\p{L}]*\s+для\s+мытья\s+посуд[\p{L}]*|(?:чистящ|моющ)[\p{L}]*\s+средств[\p{L}]*)(?:$|[^\p{L}])`)

func explicitCategoryInText(ctx context.Context) bool {
	own := strings.ToLower(ownWords(userText(ctx)))
	if own == "" {
		return false
	}
	for _, explicit := range domain.Categories {
		if strings.Contains(own, string(explicit)) {
			return true
		}
	}
	return false
}

func householdCategory(ctx context.Context, category domain.Category, comment string) domain.Category {
	if (category != domain.Housing && category != domain.Shopping && category != domain.Other) || !householdItem.MatchString(comment) {
		return category
	}
	own := strings.ToLower(ownWords(userText(ctx)))
	if own == "" || !householdItem.MatchString(own) || explicitCategoryInText(ctx) {
		return category
	}
	for _, text := range []string{own, strings.ToLower(comment)} {
		for _, term := range []string{"жкх", "коммунал", "водоснабж", "аренд", "квартплат", "квитанц"} {
			if strings.Contains(text, term) {
				return category
			}
		}
	}
	return domain.Food
}
