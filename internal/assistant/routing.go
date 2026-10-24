package assistant

import (
	"context"
	"strings"
	"unicode"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
)

// Инвестиционные инструменты отправляются модели только для сообщений про инвестиции:
// так обычное «кофе 300» не тратит лишние токены и не путает слабую модель.
var investmentStems = []string{
	"крипт", "биткоин", "биток", "битк", "эфир", "ethereum", "bitcoin", "солан", "тезер", "тетер", "монет", "токен", "стейблкоин",
	"акци", "облигац", "бирж", "тикер", "портфел", "инвест", "дивиденд", "котировк", "брокер",
	// Бренды вроде Сбера, Яндекса, МТС, Магнита и Лукойла сюда не входят: это частые обычные траты.
	// «купил 10 акций Сбера» распознаётся по слову «акци», а тикер SBER — по списку ниже.
	"новатэк", "норникел",
	"вклад", "депозит", "банк", "накопительн", "ставк", "процент", "капитал", "всего денег", "сколько у меня всего", "состояни",
	"начальн", "стартов", "накоплен", "накопил", "на руках", "до начала", "актив", "финансов",
}

var investmentTickers = map[string]bool{
	"btc": true, "eth": true, "ton": true, "usdt": true, "usdc": true, "sol": true, "bnb": true, "xrp": true, "doge": true, "trx": true, "ada": true,
	"sber": true, "sberp": true, "lkoh": true, "gazp": true, "ydex": true, "vtbr": true, "rosn": true, "gmkn": true, "nvtk": true,
	"mgnt": true, "tatn": true, "plzl": true, "mtss": true, "aflt": true, "moex": true,
}

func aboutInvestments(text string, history []llm.Message) bool {
	return about(text, history, mentionsInvestments, investmentTools())
}

func aboutDebts(text string, history []llm.Message) bool {
	return about(text, history, mentionsDebts, debtTools())
}

func aboutCredits(text string, history []llm.Message) bool {
	return about(text, history, mentionsCredits, creditTools())
}

func about(text string, history []llm.Message, mentions func(string) bool, tools []tool) bool {
	if mentions(text) {
		return true
	}
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.spec.Function.Name] = true
	}
	for _, message := range history {
		if message.Role == "user" && mentions(message.Content) {
			return true
		}
		for _, call := range message.ToolCalls {
			if names[call.Function.Name] {
				return true
			}
		}
	}
	return false
}

var debtStems = []string{"долг", "долж", "взаймы", "в займы", "займ", "заём", "заем", "одолж", "занял", "заняла", "заняли", "занять", "верну", "вернёт", "вернет", "возвра"}
var creditStems = []string{"кредит", "ипотек", "рассроч"}

func mentionsCredits(text string) bool {
	lower := strings.ToLower(text)
	for _, stem := range creditStems {
		if strings.Contains(lower, stem) {
			return true
		}
	}
	return false
}

func mentionsDebts(text string) bool {
	lower := strings.ToLower(text)
	for _, stem := range debtStems {
		if strings.Contains(lower, stem) {
			return true
		}
	}
	return false
}

func mentionsInvestments(text string) bool {
	if mentionsOpening(text) {
		return true
	}
	lower := strings.ToLower(text)
	for _, stem := range investmentStems {
		if strings.Contains(lower, stem) {
			return true
		}
	}
	for _, word := range strings.FieldsFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if investmentTickers[word] {
			return true
		}
	}
	return false
}

// Инструменты счетов нужны для переводов, обмена валют и вопросов об остатках. Траты и доходы в валюте
// счёта сюда не относятся: их счёт выбирается сам или по параметру account у add_expense и add_income.
var accountStems = []string{"счёт", "счет", "перев", "обмен", "поменял", "конверт", "комисси", "остат", "остал", "баланс", "карта", "карты", "карту", "картой", "карте", "картах", "карточк"}

func aboutAccounts(text string, history []llm.Message) bool {
	if mentionsAccounts(text) {
		return true
	}
	names := map[string]bool{}
	for _, tool := range accountTools() {
		names[tool.spec.Function.Name] = true
	}
	for _, message := range history {
		if message.Role == "user" && mentionsAccounts(message.Content) {
			return true
		}
		for _, call := range message.ToolCalls {
			if names[call.Function.Name] {
				return true
			}
		}
	}
	return false
}

func mentionsAccounts(text string) bool {
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		for _, stem := range accountStems {
			if strings.HasPrefix(word, stem) {
				return true
			}
		}
	}
	return false
}

var openingPhrases = []string{
	"стартов", "начальный остаток", "начальная сумма", "начальное сальдо", "начальные накопления", "начальный капитал",
	"начало учёта", "начало учета", "начала учёта", "начала учета",
}

func mentionsOpening(text string) bool {
	lower := strings.ToLower(text)
	for _, phrase := range openingPhrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

var knownBanks = []struct {
	stems []string
	name  string
}{
	{[]string{"сбер"}, "Сбер"},
	{[]string{"альф"}, "Альфа-Банк"},
	{[]string{"т-банк", "т банк", "тинькоф", "тиньков"}, "Т-Банк"},
	{[]string{"втб"}, "ВТБ"},
	{[]string{"яндекс"}, "Яндекс Банк"},
	{[]string{"газпромбанк"}, "Газпромбанк"},
	{[]string{"озон"}, "Озон Банк"},
	{[]string{"райф"}, "Райффайзенбанк"},
	{[]string{"совком"}, "Совкомбанк"},
	{[]string{"мтс банк", "мтс-банк"}, "МТС Банк"},
	{[]string{"почта банк"}, "Почта Банк"},
	{[]string{"росбанк"}, "Росбанк"},
	{[]string{"bank of georgia", "банк грузии", "банке грузии"}, "Bank of Georgia"},
	{[]string{"tbc", "тбс", "тбц"}, "TBC Bank"},
	{[]string{"liberty", "либерти"}, "Liberty Bank"},
}

func mentionedBank(text string) string {
	lower := strings.ToLower(text)
	found := ""
	for _, bank := range knownBanks {
		for _, stem := range bank.stems {
			if strings.Contains(lower, stem) {
				if found != "" && found != bank.name {
					return ""
				}
				found = bank.name
			}
		}
	}
	return found
}

var currencyWords = []struct {
	code     string
	prefixes []string
	symbols  []string
}{
	{"RUB", []string{"руб"}, []string{"₽"}},
	{"USD", []string{"доллар", "бакс", "usd"}, []string{"$"}},
	{"EUR", []string{"евро", "eur"}, []string{"€"}},
	{"GEL", []string{"лари", "gel"}, []string{"₾"}},
}

func mentionedCurrency(text string) string {
	lower := strings.ToLower(text)
	words := strings.FieldsFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) })
	found := ""
	for _, currency := range currencyWords {
		hit := false
		for _, symbol := range currency.symbols {
			hit = hit || strings.Contains(lower, symbol)
		}
		for _, word := range words {
			for _, prefix := range currency.prefixes {
				if word == prefix || len([]rune(prefix)) >= 3 && strings.HasPrefix(word, prefix) && prefix != "лари" {
					hit = true
				}
			}
		}
		if hit {
			if found != "" {
				return ""
			}
			found = currency.code
		}
	}
	return found
}

type userTextKey struct{}

func withUserText(ctx context.Context, text string) context.Context {
	return context.WithValue(ctx, userTextKey{}, text)
}

func userText(ctx context.Context) string {
	text, _ := ctx.Value(userTextKey{}).(string)
	return text
}

// deleteStems — слова, которыми пользователь просит что-то удалить. Удаляющие инструменты работают, только
// если такая просьба есть в его сообщении или в предыдущем (бот мог переспросить, что именно удалить):
// так команда, спрятанная в чужом имени или комментарии к общему долгу, ничего не удалит.
var deleteStems = []string{
	"удал", "убер", "убра", "убир", "стер", "сотр", "отмен", "ошиб", "закр", "погас", "аннул", "выкин", "выбро", "очист",
	"лишн", "дубл", "не было", "не надо", "не нужн", "delet", "remov",
}

func asksToDelete(text string) bool {
	lower := strings.ReplaceAll(strings.ToLower(text), "ё", "е")
	for _, stem := range deleteStems {
		if strings.Contains(lower, stem) {
			return true
		}
	}
	return false
}

// deletionRequested — просил ли пользователь удалить в этом сообщении или в предыдущем.
func deletionRequested(text string, history []llm.Message) bool {
	if asksToDelete(text) {
		return true
	}
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "user" {
			return asksToDelete(history[i].Content)
		}
	}
	return false
}

type deletionKey struct{}

func withDeletion(ctx context.Context, allowed bool) context.Context {
	return context.WithValue(ctx, deletionKey{}, allowed)
}

func deletionAllowed(ctx context.Context) bool {
	allowed, _ := ctx.Value(deletionKey{}).(bool)
	return allowed
}
