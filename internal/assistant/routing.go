package assistant

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// Инвестиционные инструменты отправляются модели только для сообщений про инвестиции:
// так обычное «кофе 300» не тратит лишние токены и не путает слабую модель.
var assetStems = []string{
	"крипт", "биткоин", "биток", "битк", "эфир", "ethereum", "bitcoin", "солан", "тезер", "тетер", "монет", "токен", "стейблкоин",
	"акци", "облигац", "бирж", "тикер", "портфел", "дивиденд", "котировк", "брокер",
	// Бренды вроде Сбера, Яндекса, МТС, Магнита и Лукойла сюда не входят: это частые обычные траты.
	// «купил 10 акций Сбера» распознаётся по слову «акци», а тикер SBER — по списку ниже.
	"новатэк", "норникел", "актив",
}

var depositStems = []string{"вклад", "депозит", "банк", "накопительн", "ставк", "процент"}

var bothInvestmentStems = []string{
	"инвест", "капитал", "всего денег", "сколько у меня всего", "состояни",
	"начальн", "стартов", "накоплен", "накопил", "на руках", "до начала", "финансов",
}

var investmentTickers = map[string]bool{
	"btc": true, "eth": true, "ton": true, "usdt": true, "usdc": true, "sol": true, "bnb": true, "xrp": true, "doge": true, "trx": true, "ada": true,
	"ltc": true, "avax": true, "sui": true, "apt": true, "pepe": true, "shib": true, "bch": true, "xlm": true,
	"nvdax": true, "tslax": true, "aaplx": true, "msftx": true, "googlx": true, "amznx": true, "metax": true, "spyx": true, "qqqx": true,
	"coinx": true, "mstrx": true, "nflxx": true, "avgox": true, "pltrx": true, "hoodx": true, "crclx": true, "gldx": true, "antx": true,
	"sber": true, "sberp": true, "lkoh": true, "gazp": true, "ydex": true, "vtbr": true, "rosn": true, "gmkn": true, "nvtk": true,
	"mgnt": true, "tatn": true, "plzl": true, "mtss": true, "aflt": true, "moex": true,
}

var fractionalTickerLot = regexp.MustCompile(`(?:^|[^\p{L}\p{N}])\d+[.,]\d{3,8}\s+([A-Z][A-Za-z0-9]{1,14})(?:$|[^\p{L}\p{N}])`)

var fiatTickerExclusions = map[string]bool{
	"RUB": true, "RUR": true, "USD": true, "EUR": true, "GEL": true, "KZT": true, "AMD": true,
	"TRY": true, "CNY": true, "AED": true, "THB": true, "GBP": true, "CHF": true, "JPY": true,
	"BYN": true, "RSD": true, "UZS": true, "KGS": true, "AZN": true, "CAD": true, "AUD": true,
	"PLN": true, "CZK": true, "ILS": true, "INR": true, "KRW": true, "HKD": true, "SGD": true,
}

func aboutInvestments(text string, history []llm.Message) bool {
	return aboutDeposits(text, history) || aboutAssets(text, history)
}

func aboutDeposits(text string, history []llm.Message) bool {
	return about(text, history, mentionsDeposits, depositTools())
}

func aboutAssets(text string, history []llm.Message) bool {
	return about(text, history, mentionsAssets, assetTools())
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

var debtStems = []string{"долг", "долж", "взаймы", "в займы", "займ", "заём", "заем", "одолж", "занял", "заняла", "заняли", "занять", "верну", "вернёт", "вернет", "возвра", "отдал", "кинул",
	// Деление счёта: доли остальных записываются долгами.
	"на двоих", "на троих", "на четверых", "на пятерых", "на шестерых", "на семерых", "на восьмерых", "на девятерых", "на десятерых",
	"пополам", "поровну", "подели", "раздели", "скинулись", "скинуться", "на всех", "на компанию", "на человек"}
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

var splitPeople = regexp.MustCompile(`на\s+\d+\s*(?:-?(?:х|ых|ерых)(?:$|[^а-яё])|человек|чел(?:$|[^а-яё])|персон|людей|друз)|(?:^|[^а-яё])в(?:двоём|двоем|троём|троем|четвером|пятером|шестером|семером|восьмером|девятером|десятером)(?:$|[^а-яё])`)

func mentionsDebts(text string) bool {
	lower := strings.ToLower(text)
	if splitPeople.MatchString(lower) {
		return true
	}
	for _, stem := range debtStems {
		if strings.Contains(lower, stem) {
			return true
		}
	}
	return false
}

func mentionsInvestments(text string) bool {
	return mentionsDeposits(text) || mentionsAssets(text)
}

func mentionsDeposits(text string) bool {
	return mentionsOpening(text) || containsStem(text, depositStems) || containsStem(text, bothInvestmentStems)
}

func mentionsAssets(text string) bool {
	if mentionsOpening(text) || containsStem(text, assetStems) || containsStem(text, bothInvestmentStems) {
		return true
	}
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if investmentTickers[word] {
			return true
		}
	}
	for _, match := range fractionalTickerLot.FindAllStringSubmatch(text, -1) {
		if !fiatTickerExclusions[strings.ToUpper(match[1])] {
			return true
		}
	}
	return false
}

func containsStem(text string, stems []string) bool {
	lower := strings.ToLower(text)
	for _, stem := range stems {
		if strings.Contains(lower, stem) {
			return true
		}
	}
	return false
}

var accountStems = []string{"счёт", "счет", "основн", "перев", "обмен", "поменял", "конверт", "комисси", "остат", "остал", "баланс", "карта", "карты", "карту", "картой", "карте", "картах", "карточк"}

var accountBalanceStatement = regexp.MustCompile(`(?:^|[^\p{L}])(?:у\s+меня\s+(?:(?:сейчас|теперь)\s+)?на\s+|у\s+меня\s+(?:сейчас|теперь|наличными)\s+[-−]?\d|на\s+[\p{L}\p{N} "'«»._-]+\s+(?:у\s+меня|сейчас|теперь)\s+[-−]?\d)`)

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
	lower := strings.ToLower(text)
	if accountBalanceStatement.MatchString(lower) {
		return true
	}
	for _, word := range strings.FieldsFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) }) {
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
	{"RUB", []string{"руб", "р", "rub", "rur"}, []string{"₽"}},
	{"USD", []string{"доллар", "бакс", "usd", "usdt", "юсдт", "тезер"}, []string{"$"}},
	{"EUR", []string{"евро", "eur"}, []string{"€"}},
	{"GEL", []string{"лари", "ларях", "ларих", "gel"}, []string{"₾"}},
	{"KZT", []string{"тенге", "kzt"}, []string{"₸"}},
	{"AMD", []string{"драм", "драма", "драмы", "драмов", "драмах", "amd"}, []string{"֏"}},
	{"TRY", []string{"лира", "лиры", "лирах", "лир", "try"}, []string{"₺"}},
	{"CNY", []string{"юань", "юаня", "юаней", "cny"}, nil},
	{"AED", []string{"дирхам", "дирхама", "дирхамов", "aed"}, nil},
	{"THB", []string{"бат", "бата", "батов", "thb"}, []string{"฿"}},
	{"GBP", []string{"фунт", "фунта", "фунтов", "gbp"}, []string{"£"}},
	{"CHF", []string{"франк", "франка", "франков", "chf"}, nil},
}

func mentionedCurrency(text string) string {
	found, _ := currencyInText(text)
	return found
}

func mixedCurrencies(text string) bool {
	_, mixed := currencyInText(text)
	return mixed
}

func currencyInText(text string) (string, bool) {
	words := currencyTokens(text)
	found := ""
	for _, currency := range currencyWords {
		if currencyMentioned(text, words, currency.code) {
			if found != "" {
				return "", true
			}
			found = currency.code
		}
	}
	return found, false
}

func currencyTokens(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
}

func currencyMentioned(text string, words []string, code string) bool {
	if code == "" {
		return false
	}
	for _, currency := range currencyWords {
		if currency.code == code {
			for _, symbol := range currency.symbols {
				if strings.Contains(text, symbol) {
					return true
				}
			}
			for _, word := range words {
				for _, prefix := range currency.prefixes {
					if word == prefix || (prefix == "руб" || prefix == "доллар" || prefix == "бакс") && strings.HasPrefix(word, prefix) {
						return true
					}
				}
			}
			return false
		}
	}
	for _, word := range words {
		if strings.EqualFold(word, code) {
			return true
		}
	}
	return false
}

type userTextKey struct{}

func withUserText(ctx context.Context, text string) context.Context {
	return context.WithValue(ctx, userTextKey{}, text)
}

func userText(ctx context.Context) string {
	text, _ := ctx.Value(userTextKey{}).(string)
	return text
}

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

var correctionStems = []string{"не тот", "не того", "не на тот", "не с того", "не туда", "нужно было", "надо было", "перепут"}

func asksToCorrect(text string) bool {
	lower := strings.ReplaceAll(strings.ToLower(text), "ё", "е")
	for _, stem := range correctionStems {
		if strings.Contains(lower, stem) {
			return true
		}
	}
	return false
}

func deletionRequested(text string, _ []llm.Message) bool {
	own := ownWords(text)
	return asksToDelete(own) && !cancelsDeletion(own)
}

type deletionKey struct{}

func withDeletion(ctx context.Context, allowed bool) context.Context {
	return context.WithValue(ctx, deletionKey{}, allowed)
}

func deletionAllowed(ctx context.Context) bool {
	allowed, _ := ctx.Value(deletionKey{}).(bool)
	return allowed
}

// statedDirection — кто кому должен по словам пользователя: «Вася мне должен» — owed_to_me, «я должен Пете» — i_owe.
// Модель иногда путает направление, особенно повторяя add_debt после уточнения («Новый», «тот же»),
// поэтому явная фраза пользователя важнее её выбора. Если в тексте есть оба направления, ничего не решаем.
func statedDirection(text string) (domain.DebtDirection, bool) {
	words := strings.FieldsFunc(strings.ReplaceAll(strings.ToLower(text), "ё", "е"), func(r rune) bool { return !unicode.IsLetter(r) })
	word := func(i int) string {
		if i < 0 || i >= len(words) {
			return ""
		}
		return words[i]
	}
	owed, owe := false, false
	for i, w := range words {
		next := word(i + 1)
		switch {
		case strings.HasPrefix(w, "долж") && !strings.HasPrefix(w, "должник"):
			owed = owed || word(i-1) == "мне" || next == "мне"
			owe = owe || word(i-1) == "я" || next == "я"
		case strings.HasPrefix(w, "задолжал"):
			if next == "мне" {
				owed = true
			} else {
				owe = true
			}
		case w == "взаймы" || w == "долг" && word(i-1) == "в":
			// «дал Васе в долг», «взял взаймы у брата»: глагол стоит за несколько слов до «в долг».
			for j := i - 1; j >= max(0, i-4); j-- {
				switch words[j] {
				case "дал", "дала", "дали":
					owed = true
				case "взял", "взяла", "взяли":
					owe = true
				}
			}
		case w == "занял" || w == "заняла" || w == "заняли":
			owe = owe || next == "у"
		case strings.HasPrefix(w, "одолжил"):
			if next == "у" {
				owe = true
			} else {
				owed = true
			}
		}
	}
	switch {
	case owed && !owe:
		return domain.OwedToMe, true
	case owe && !owed:
		return domain.IOwe, true
	}
	return "", false
}

// debtDirectionStated — направление из этого сообщения, а если в нём нет суммы (ответ на уточнение) — из предыдущего.
func debtDirectionStated(text string, history []llm.Message) (domain.DebtDirection, bool) {
	if direction, ok := statedDirection(text); ok || strings.ContainsAny(text, "0123456789") {
		return direction, ok
	}
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "user" {
			return statedDirection(history[i].Content)
		}
	}
	return "", false
}

type debtDirectionKey struct{}

func withDebtDirection(ctx context.Context, direction domain.DebtDirection) context.Context {
	return context.WithValue(ctx, debtDirectionKey{}, direction)
}

func debtDirection(ctx context.Context) (domain.DebtDirection, bool) {
	direction, ok := ctx.Value(debtDirectionKey{}).(domain.DebtDirection)
	return direction, ok
}

func currencyStated(text string, history []llm.Message) string {
	if currency, correction := currencyFollowup(text); correction && currency != "" {
		return currency
	}
	if currency := mentionedCurrency(text); currency != "" || strings.ContainsAny(text, "0123456789") || !pendingTopicQuestion(history) {
		return currency
	}
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "user" {
			return mentionedCurrency(history[i].Content)
		}
	}
	return ""
}

type currencyKey struct{}

func withCurrency(ctx context.Context, currency string) context.Context {
	return context.WithValue(ctx, currencyKey{}, currency)
}

func statedCurrency(ctx context.Context) string {
	currency, _ := ctx.Value(currencyKey{}).(string)
	return currency
}

// recentUserText — это сообщение пользователя и предыдущее: ответ «да» относится к тому, что он написал до него.
func recentUserText(text string, history []llm.Message) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "user" {
			return history[i].Content + "\n" + text
		}
	}
	return text
}

type recentTextKey struct{}

func withRecentText(ctx context.Context, text string) context.Context {
	return context.WithValue(ctx, recentTextKey{}, text)
}

func recentText(ctx context.Context) string {
	text, _ := ctx.Value(recentTextKey{}).(string)
	return text
}

func mentionsName(text string, names ...string) bool {
	words := strings.FieldsFunc(translit(text), func(r rune) bool { return !unicode.IsLetter(r) })
	for _, name := range names {
		for _, part := range strings.Fields(strings.ReplaceAll(strings.ToLower(name), "ё", "е")) {
			runes := []rune(part)
			if len(runes) < 3 {
				continue
			}
			stem := string(runes[:min(len(runes), 4)])
			if len(runes) <= 4 {
				stem = string(runes[:3])
			}
			stem = translit(stem)
			for _, word := range words {
				if strings.HasPrefix(word, stem) {
					return true
				}
			}
		}
	}
	return false
}

var cyrillicToLatin = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i", 'й': "y",
	'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f",
	'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}

func translit(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		if latin, ok := cyrillicToLatin[r]; ok {
			b.WriteString(latin)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var allRepaidWords = []string{"все", "весь", "вся", "полностью", "рассчитал", "расплатил", "не должен", "не должна", "не должны"}

func saysAllRepaid(text string) bool {
	lower := " " + strings.Join(strings.FieldsFunc(strings.ReplaceAll(strings.ToLower(text), "ё", "е"), func(r rune) bool { return !unicode.IsLetter(r) }), " ") + " "
	for _, partial := range []string{" не все ", " не весь ", " не вся ", " не полностью "} {
		if strings.Contains(lower, partial) {
			return false
		}
	}
	for _, word := range allRepaidWords {
		if strings.Contains(lower, " "+word+" ") || strings.HasSuffix(word, "л") && strings.Contains(lower, " "+word) {
			return true
		}
	}
	return false
}

var (
	clauseBreak  = regexp.MustCompile(`[,.;!?…]+(\s|$)|\n`)
	statedNumber = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s?([кk]?)(\p{L}*)`)
)

// statedRepayment — сумма, которую пользователь назвал рядом с именем человека: «а Косте вернул 50».
// Решает последнее сообщение, где человек назван; если в текущем его нет, но есть числа или «всё», это может быть
// поправка или ответ на уточнение, и проверять нечего. Несколько разных чисел, другая валюта или «всё» рядом
// с именем («Самвелу вернул все 2 долга») — суммы нет.
func statedRepayment(current, recent, currency string, names ...string) (domain.Money, bool) {
	messages := []string{current}
	if previous, ok := strings.CutSuffix(recent, "\n"+current); ok {
		messages = append(messages, previous)
	}
	for _, message := range messages {
		if !mentionsName(message, names...) {
			if statedNumber.MatchString(message) || mentionsWhole(message) {
				return 0, false
			}
			continue
		}
		var amounts []domain.Money
		for _, clause := range splitClauses(message) {
			if !mentionsName(clause, names...) {
				continue
			}
			if code := mentionedCurrency(clause); code != "" && code != currency || mentionsWhole(clause) {
				return 0, false
			}
			amounts = appendAmounts(amounts, clause)
		}
		if len(amounts) == 1 {
			return amounts[0], true
		}
		return 0, false
	}
	return 0, false
}

func appendAmounts(amounts []domain.Money, clause string) []domain.Money {
	for _, match := range statedNumber.FindAllStringSubmatch(clause, -1) {
		text := match[1]
		if match[2] != "" && match[3] == "" {
			text += "к"
		}
		if amount, err := domain.ParseMoney(text); err == nil && !slices.Contains(amounts, amount) {
			amounts = append(amounts, amount)
		}
	}
	return amounts
}

// splitClauses делит сообщение на части по знакам препинания и по союзам «а», «и», «но», «потом», «затем», если
// до союза уже названа своя сумма или «всё»: «Косте вернул 50 лари а Самвелу всё» — две части, и 50 относится
// только к Косте. «Косте и Самвелу по 50» не делится: сумма общая. Союз перед числом, «ещё» или «по»
// («50 и 30 лари», «50 и ещё 30») часть тоже не разрывает.
func splitClauses(message string) []string {
	var clauses []string
	for _, part := range clauseBreak.Split(message, -1) {
		words := strings.Fields(part)
		start := 0
		for i := 1; i < len(words)-1; i++ {
			if !clauseJoiners[strings.ToLower(words[i])] || continuesClause(words[i+1]) {
				continue
			}
			left := strings.Join(words[start:i], " ")
			if !statedNumber.MatchString(left) && !mentionsWhole(left) {
				continue
			}
			clauses = append(clauses, left)
			start = i + 1
		}
		clauses = append(clauses, strings.Join(words[start:], " "))
	}
	return clauses
}

var clauseJoiners = map[string]bool{"а": true, "и": true, "но": true, "потом": true, "затем": true}

func continuesClause(next string) bool {
	switch lower := strings.ToLower(next); lower {
	case "ещё", "еще", "по":
		return true
	default:
		return unicode.IsDigit([]rune(lower)[0])
	}
}

// mentionsWhole — сказано ли, что вернули всё: «всё», «весь долг», «полностью».
func mentionsWhole(text string) bool {
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch word {
		case "всё", "все", "весь", "всю", "полностью", "целиком":
			return true
		}
	}
	return false
}

func routingHistory(text string, history []llm.Message) []llm.Message {
	if len(history) == 0 {
		return history
	}
	if pendingTopicQuestion(history) {
		return history
	}
	lower := strings.ToLower(strings.TrimSpace(ownWords(text)))
	if !strings.ContainsFunc(lower, unicode.IsDigit) {
		return history
	}
	for _, stem := range []string{"исправ", "поправ", "последн", "вместо", "не ", "валют", "это было", "тот же", "ту же", "ранее", "вчерашн"} {
		if strings.Contains(lower, stem) {
			return history
		}
	}
	for _, prefix := range []string{"кофе ", "такси ", "продукты ", "аптека ", "бензин ", "кино ", "зарплата ", "премия ", "купил ", "купила ", "потратил ", "потратила ", "запиши ", "добавь ", "мне должен ", "мне должна ", "мне должны "} {
		if strings.HasPrefix(lower, prefix) {
			return nil
		}
	}
	return history
}

func pendingTopicQuestion(history []llm.Message) bool {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "assistant" && history[i].Content != "" {
			last := strings.ToLower(history[i].Content)
			return strings.Contains(last, "?") || strings.Contains(last, "уточни") || strings.Contains(last, "подтверди")
		}
	}
	return false
}
