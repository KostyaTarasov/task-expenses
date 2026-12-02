package assistant

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var (
	writeClaim   = regexp.MustCompile(`(^|[^а-яё])(не\s+)?(записал|записан|запомнил|уч[её]л|сохранил|сохран[её]н|добавил|добавлен|зафиксировал|зафиксирован|удалил|удал[её]н|изменил|измен[её]н|обновил|обновл[её]н)`)
	writePromise = regexp.MustCompile(`(^|[^а-яё])(не\s+)?(запишу|запомню|учту|сохраню|добавлю|зафиксирую|внесу)`)
)

func claimsWrite(text string) bool {
	lower := strings.ToLower(text)
	patterns := []*regexp.Regexp{writeClaim}
	if !strings.Contains(lower, "?") {
		patterns = append(patterns, writePromise)
	}
	for _, pattern := range patterns {
		for _, match := range pattern.FindAllStringSubmatch(lower, -1) {
			if match[2] == "" {
				return true
			}
		}
	}
	return false
}

func claimsWriteCount(text string) int {
	count := 0
	for _, match := range writeClaim.FindAllStringSubmatch(strings.ToLower(text), -1) {
		if match[2] == "" {
			count++
		}
	}
	return count
}

var gluedSentence = regexp.MustCompile(`[.!?…][А-ЯЁA-Z]`)

func withoutRepeats(text string) string {
	var parts []string
	start := 0
	for _, match := range gluedSentence.FindAllStringIndex(text, -1) {
		_, size := utf8.DecodeLastRuneInString(text[:match[1]])
		parts = append(parts, text[start:match[1]-size])
		start = match[1] - size
	}
	if len(parts) == 0 {
		return text
	}
	parts = append(parts, text[start:])
	kept := parts[:1]
	for _, part := range parts[1:] {
		if !similarSentence(kept[len(kept)-1], part) {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " ")
}

func similarSentence(a, b string) bool {
	normalize := func(text string) string {
		return strings.Trim(strings.ToLower(strings.Join(strings.Fields(text), " ")), " .!?…")
	}
	return normalize(a) != "" && normalize(a) == normalize(b)
}

var reasoningRun = regexp.MustCompile(`[A-Za-z][a-z']+(?:\s+[A-Za-z]?[a-z']+){3,}`)

var reasoningLead = regexp.MustCompile(`\b(?:Wait|Hmm|Actually|Let me|Let's|We need|We should|Need to|I need|I should|Okay|Ok)\b[,.!:]?\s[^А-Яа-яЁё]*`)

func withoutReasoning(reply string) (string, bool) {
	runs := append(reasoningRun.FindAllStringIndex(reply, -1), reasoningLead.FindAllStringIndex(reply, -1)...)
	if len(runs) == 0 {
		return reply, false
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i][1] < runs[j][1] })
	first := runs[0][0]
	for _, run := range runs {
		first = min(first, run[0])
	}
	runs[0][0] = first
	trim := func(text string) string {
		return strings.Trim(text, " \t\n\"'.,:;«»")
	}
	hasCyrillic := func(text string) bool {
		return strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) })
	}
	if tail := trim(reply[runs[len(runs)-1][1]:]); hasCyrillic(tail) {
		return tail, true
	}
	if head := trim(reply[:runs[0][0]]); hasCyrillic(head) {
		return head, true
	}
	return "", true
}

var selfDisclosure = func() *regexp.Regexp {
	names := `(?:nemotron|nvidia|chatgpt|gpt|openai|qwen|alibaba|gemma|gemini|google|llama|meta|mistral|mixtral|deepseek|claude|anthropic|groq|grok|openrouter|kimi|moonshot|glm|немотрон|нвидиа|квен|джемма|гемма|джемини|лама|мистрал|дипсик|клод|антропик|гигачат)(?:[^\p{L}]|$)`
	intro := `(?:^|[^\p{L}])(?:я\s*[—–-]|я,?\s+(?:являюсь|это)|работаю\s+на|на\s+базе|основан\p{L}*\s+на|построен\p{L}*\s+на|меня\s+(?:зовут|созда\p{L}*|разработа\p{L}*|обучи\p{L}*)|я\s+(?:созда|разработа|обуче)\p{L}*|моя\s+модель)`
	return regexp.MustCompile(`(?i)языков\p{L}*\s+модел|language\s+model|\bllm\b|системн\p{L}*\s+(?:промпт|инструкц)|system\s+prompt|` +
		intro + `(?:\s+\p{L}+){0,3}?\s+` + names + `|(?:^|[^\p{L}])я,?\s+` + names)
}()

func disclosesSelf(reply string) bool {
	return selfDisclosure.MatchString(reply)
}

func looksBroken(reply string) bool {
	lower := strings.ToLower(reply)
	for _, marker := range []string{"извин", "ошибк", "не удалось", "не получилось", "возник", "...?", "…?", "??"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

var internalNamePattern = func() *regexp.Regexp {
	names := make([]string, 0, len(internalNames))
	for name := range internalNames {
		names = append(names, regexp.QuoteMeta(name))
	}
	sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
	return regexp.MustCompile("`?\\b(" + strings.Join(names, "|") + ")\\b`?")
}()

// amountPattern ловит суммы с копейками вроде «163 78,63» или «4317,52»: модель сама
// расставляет пробелы между разрядами и ошибается.
var amountPattern = regexp.MustCompile(`\d+(?:[ \x{00a0}\x{202f}]\d+)*,\d{2}\b`)

func fixAmounts(text string) string {
	return amountPattern.ReplaceAllStringFunc(text, func(match string) string {
		whole, kopecks, _ := strings.Cut(match, ",")
		digits := strings.Map(func(r rune) rune {
			if unicode.IsDigit(r) {
				return r
			}
			return -1
		}, whole)
		var groups []string
		for len(digits) > 3 {
			groups = append([]string{digits[len(digits)-3:]}, groups...)
			digits = digits[:len(digits)-3]
		}
		return strings.Join(append([]string{digits}, groups...), " ") + "," + kopecks
	})
}

func humanize(text string) string {
	text = internalNamePattern.ReplaceAllStringFunc(text, func(match string) string {
		return internalNames[strings.Trim(match, "`")]
	})
	return recordedPattern.ReplaceAllString(text, "Записано:\n")
}

var recordedPattern = regexp.MustCompile(`Записано:\s*`)

func completedWrites(calls []llm.ToolCall, results []llm.Message) []string {
	var done []string
	for i, call := range calls {
		action, ok := writeTools[call.Function.Name]
		if !ok {
			continue
		}
		var result map[string]any
		decoder := json.NewDecoder(strings.NewReader(results[i].Content))
		decoder.UseNumber()
		if decoder.Decode(&result) != nil || result["error"] != nil || result["skipped"] == true || result["needs_confirmation"] == true || result["needs_currency"] == true || result["needs_direction"] == true || result["needs_balance_choice"] == true {
			continue
		}
		if call.Function.Name == "add_transfer" {
			var transfer recordedTransfer
			if json.Unmarshal([]byte(results[i].Content), &transfer) == nil && transfer.Transfer.ID > 0 {
				done = append(done, transferResultText(transfer))
			}
			continue
		}
		if warning, ok := result["warning"].(string); ok && result["saved"] == true {
			done = append(done, warning)
			continue
		}
		records := []map[string]any{result}
		if items, ok := result["items"].([]any); ok {
			records = records[:0]
			for _, item := range items {
				if record, ok := item.(map[string]any); ok && record["error"] == nil {
					records = append(records, record)
				}
			}
		}
		for _, record := range records {
			for _, key := range []string{"expense", "income", "holding", "deposit", "payment", "debt"} {
				if nested, ok := record[key].(map[string]any); ok {
					record = nested
				}
			}
			description := action
			if call.Function.Name == "add_debt" {
				switch record["status"] {
				case string(domain.DebtPending):
					description = "ждёт подтверждения отдельный долг"
				case string(domain.DebtPersonal):
					description = "подготовлен отдельный долг для отправки"
				}
			}
			done = append(done, describeWrite(description, record))
		}
	}
	return done
}

func successfulDebtIDs(calls []llm.ToolCall, results []llm.Message) []int64 {
	var ids []int64
	for i, call := range calls {
		if call.Function.Name == "split_bill" && i < len(results) {
			var result struct {
				Error string `json:"error"`
				Debts []struct {
					ID int64 `json:"id"`
				} `json:"debts"`
			}
			if json.Unmarshal([]byte(results[i].Content), &result) == nil && result.Error == "" {
				for _, d := range result.Debts {
					if d.ID > 0 {
						ids = append(ids, d.ID)
					}
				}
			}
			continue
		}
		if call.Function.Name != "add_debt" || i >= len(results) {
			continue
		}
		var result struct {
			ID                int64             `json:"id"`
			Status            domain.DebtStatus `json:"status"`
			Error             string            `json:"error"`
			SettlementRequest json.RawMessage   `json:"settlement_request"`
		}
		if err := json.Unmarshal([]byte(results[i].Content), &result); err != nil ||
			result.Error != "" || result.ID <= 0 || result.Status == domain.DebtPending || len(result.SettlementRequest) > 0 && string(result.SettlementRequest) != "null" {
			continue
		}
		ids = append(ids, result.ID)
	}
	return ids
}

var currencySign = map[string]string{"RUB": "₽", "GEL": "₾", "USD": "$", "EUR": "€"}

func describeWrite(action string, record map[string]any) string {
	text := func(key string) string {
		if value, ok := record[key]; ok && value != nil {
			return fmt.Sprint(value)
		}
		return ""
	}
	day := func(key string) string {
		if value := text(key); len(value) >= 10 {
			return value[:10]
		}
		return ""
	}
	unit := "₽"
	if currency := text("currency"); currency != "" && currency != "RUB" {
		unit = currency
	}
	var parts []string
	switch {
	case text("ticker") != "":
		parts = append(parts, text("ticker"), text("quantity"))
		if date := day("bought_at"); date != "" {
			parts = append(parts, "от "+date)
		}
	case text("principal") != "":
		parts = append(parts, text("principal")+" ₽")
	case text("counterparty") != "":
		parts = append(parts, text("amount")+" "+unit, "«"+text("counterparty")+"»")
	case text("cash") != "":
		parts = append(parts, text("cash")+" ₽")
		if date := day("started_at"); date != "" {
			parts = append(parts, "на "+date)
		}
	case text("amount") != "":
		amount := text("amount") + " " + unit
		if source, ok := record["source"].(map[string]any); ok {
			if sign := currencySign[fmt.Sprint(source["currency"])]; sign != "" && sign != "₽" && source["amount"] != nil {
				amount = fmt.Sprint(source["amount"]) + " " + sign + " (" + amount + ")"
			}
		}
		parts = append(parts, amount)
		category := text("category")
		comment := text("comment")
		rateNote := budget.RateNote(comment)
		comment, _, _ = budget.SplitRateNote(comment)
		if source, ok := record["source"].(map[string]any); ok {
			currency, rate := fmt.Sprint(source["currency"]), source["rate"]
			if currency != "" && currency != "RUB" && rate != nil {
				rateNote = "по курсу ЦБ " + fmt.Sprint(rate)
			}
		}
		var spentOn string
		for _, key := range []string{"spent_at", "received_at"} {
			if d := day(key); d != "" {
				spentOn = d
				break
			}
		}
		if action == "записан расход" || action == "записан доход" {
			line := strings.TrimSpace(action + " " + amount)
			var second string
			if comment != "" {
				second = comment
			}
			if category != "" {
				if second != "" {
					second += " - "
				}
				second += "«" + category + "»"
			}
			if rateNote != "" {
				second = strings.TrimSpace(second + " (" + rateNote + ")")
			}
			if second != "" {
				line += "\n" + second
			}
			if spentOn != "" {
				line += " за " + spentOn
			}
			return strings.TrimSpace(line)
		}
		if rateNote != "" {
			if comment == "" {
				comment = rateNote
			} else {
				comment += " (" + rateNote + ")"
			}
		}
		if category != "" {
			parts = append(parts, "«"+category+"»")
			if comment != "" {
				parts = append(parts, "— "+comment)
			}
		}
		if spentOn != "" {
			parts = append(parts, "за "+spentOn)
		}
	}
	return strings.TrimSpace(action + " " + strings.Join(parts, " "))
}

func toolTrace(calls []llm.ToolCall, results []llm.Message) ([]string, [][2]string) {
	names := make([]string, 0, len(calls))
	var failures [][2]string
	for i, call := range calls {
		names = append(names, call.Function.Name)
		var result struct {
			Error string `json:"error"`
			Items []struct {
				Error string `json:"error"`
			} `json:"items"`
		}
		if json.Unmarshal([]byte(results[i].Content), &result) != nil {
			continue
		}
		if result.Error != "" {
			failures = append(failures, [2]string{call.Function.Name, result.Error})
		}
		for _, item := range result.Items {
			if item.Error != "" {
				failures = append(failures, [2]string{call.Function.Name, item.Error})
			}
		}
	}
	return names, failures
}

var (
	bracketedID = regexp.MustCompile(`\s*\(\s*(?i:id)\s*[:№#=]?\s*\d+\s*\)`)
	inlineID    = regexp.MustCompile(`[ \t]*,?[ \t]*\b(?i:id)\s*[:№#=]?\s*\d+\.?`)
)

func withoutIDs(text string) string {
	return inlineID.ReplaceAllString(bracketedID.ReplaceAllString(text, ""), "")
}
