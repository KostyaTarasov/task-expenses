package assistant

import (
	"embed"
	"strings"
	"text/template"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

//go:embed prompts/*.tmpl
var promptFiles embed.FS

var (
	prompts                 = template.Must(template.ParseFS(promptFiles, "prompts/*.tmpl"))
	investmentsPrompt       = newPrompt("investments.tmpl")
	depositsPrompt          = newPrompt("deposits.tmpl")
	assetsPrompt            = newPrompt("assets.tmpl")
	debtsPrompt             = newPrompt("debts.tmpl")
	creditsPrompt           = newPrompt("credits.tmpl")
	accountsPrompt          = newPrompt("accounts.tmpl")
	falseClaimNudge         = newPrompt("false_claim.tmpl")
	duplicateInstruction    = newPrompt("duplicate.tmpl")
	deleteSharedInstruction = newPrompt("confirm_delete.tmpl")
	photoPrompt             = newPrompt("photo.tmpl")
)

type promptPair struct{ RU, EN string }

func (p promptPair) For(lang string) string {
	if lang == domain.LanguageEnglish {
		return p.EN
	}
	return p.RU
}

func newPrompt(name string) promptPair {
	return promptPair{
		RU: mustRender(domain.LanguageRussian, name),
		EN: mustRender(domain.LanguageEnglish, name),
	}
}

func promptName(lang, name string) string {
	if lang == domain.LanguageEnglish {
		return strings.TrimSuffix(name, ".tmpl") + ".en.tmpl"
	}
	return name
}

func render(lang, name string, data any) (string, error) {
	var out strings.Builder
	if err := prompts.ExecuteTemplate(&out, promptName(lang, name), data); err != nil {
		return "", err
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func mustRender(lang, name string) string {
	text, err := render(lang, name, nil)
	if err != nil {
		panic(err)
	}
	return text
}

func systemPrompt(now time.Time, location *time.Location, inputCurrency, lang string) (string, error) {
	return render(lang, "system.tmpl", struct {
		Date, Weekday, Location, Categories, IncomeCategories, InputCurrency string
	}{
		Date:             now.Format("2006-01-02"),
		Weekday:          weekday(now.Weekday(), lang),
		Location:         location.String(),
		Categories:       joinCategories(domain.Categories),
		IncomeCategories: joinCategories(domain.IncomeCategories),
		InputCurrency:    inputCurrency,
	})
}

func joinCategories[T ~string](categories []T) string {
	names := make([]string, 0, len(categories))
	for _, category := range categories {
		names = append(names, string(category))
	}
	return strings.Join(names, ", ")
}

func weekday(w time.Weekday, lang string) string {
	if lang == domain.LanguageEnglish {
		return []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}[w]
	}
	return []string{"воскресенье", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота"}[w]
}
