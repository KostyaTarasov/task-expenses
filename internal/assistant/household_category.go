package assistant

import (
	"context"
	"regexp"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var (
	householdItem  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:туалетн[\p{L}]*\s+бумаг[\p{L}]*|бумажн[\p{L}]*\s+полотен[\p{L}]*|губк[\p{L}]*\s+для\s+посуд[\p{L}]*|стиральн[\p{L}]*\s+порош[\p{L}]*|бытов[\p{L}]*\s+хими[\p{L}]*|средств[\p{L}]*\s+для\s+мытья\s+посуд[\p{L}]*|(?:чистящ|моющ)[\p{L}]*\s+средств[\p{L}]*)(?:$|[^\p{L}])`)
	utilityGasItem = regexp.MustCompile(`(?i)(?:^|[^\p{L}])газ(?:а|у|ом|е)?(?:$|[^\p{L}])`)
	householdTerms = []string{"жкх", "коммунал", "водоснабж", "аренд", "квартплат", "квитанц"}
	carGasTerms    = []string{"авто", "машин", "заправ", "азс", "агзс", "топлив", "пропан", "метан", "баллон", "бензин", "дизел", "парков", "ремонт"}
	telecomTerms   = []string{
		"связь", "интернет",
		"мтс", "mts", "мегафон", "megafon", "билайн", "beeline", "vimpelcom", "tele2", "теле2", "yota", "йота",
		"т-мобайл", "т мобайл", "тинькофф мобайл", "т мобайл", "сбермобайл", "sbermobile",
		"ростелеком", "rostelecom", "дом.ру", "домру", "дом.ru", "dom.ru", "акадо", "akado", "энфорта", "enforta",
		"geocell", "джиоселл", "джиосел", "джиоселл", "геоселл", "магти", "magti", "магтиком", "magticom", "magti com",
		"cellfie", "селфи", "целфи", "silknet", "силкнет", "citycom", "ситиком", "kvartal", "квартал", "caucasus online",
	}
)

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

func hasAnyCategoryTerm(own, comment string, terms []string) bool {
	for _, text := range []string{own, strings.ToLower(comment)} {
		for _, term := range terms {
			if strings.Contains(text, term) {
				return true
			}
		}
	}
	return false
}

func householdCategory(ctx context.Context, category domain.Category, comment string) domain.Category {
	own := strings.ToLower(ownWords(userText(ctx)))
	if own == "" || explicitCategoryInText(ctx) {
		return category
	}
	if category != domain.Telecom && hasAnyCategoryTerm(own, comment, telecomTerms) {
		return domain.Telecom
	}
	if (category == domain.Car || category == domain.Other) &&
		utilityGasItem.MatchString(own) &&
		(utilityGasItem.MatchString(comment) || strings.TrimSpace(comment) == "") &&
		!hasAnyCategoryTerm(own, comment, carGasTerms) {
		return domain.Housing
	}
	if (category != domain.Housing && category != domain.Shopping && category != domain.Other) ||
		!householdItem.MatchString(comment) ||
		!householdItem.MatchString(own) ||
		hasAnyCategoryTerm(own, comment, householdTerms) {
		return category
	}
	return domain.Food
}
