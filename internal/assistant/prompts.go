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
	investmentsPrompt       = mustRender("investments.tmpl")
	depositsPrompt          = mustRender("deposits.tmpl")
	assetsPrompt            = mustRender("assets.tmpl")
	debtsPrompt             = mustRender("debts.tmpl")
	creditsPrompt           = mustRender("credits.tmpl")
	accountsPrompt          = mustRender("accounts.tmpl")
	falseClaimNudge         = mustRender("false_claim.tmpl")
	statementWriteNudge     = mustRender("statement_write_nudge.tmpl")
	duplicateInstruction    = mustRender("duplicate.tmpl")
	deleteSharedInstruction = mustRender("confirm_delete.tmpl")
	photoPrompt             = mustRender("photo.tmpl")
	readPhotoPrompt         = mustRender("read_photo.tmpl")
	readBankStatementPrompt = mustRender("read_bank_statement.tmpl")
	speechPrompt            = mustRender("speech.tmpl")
)

func render(name string, data any) (string, error) {
	var out strings.Builder
	if err := prompts.ExecuteTemplate(&out, name, data); err != nil {
		return "", err
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func mustRender(name string) string {
	text, err := render(name, nil)
	if err != nil {
		panic(err)
	}
	return text
}

func systemPrompt(now time.Time, location *time.Location, inputCurrency string) (string, error) {
	return render("system.tmpl", struct {
		Date, Weekday, Location, Categories, IncomeCategories, InputCurrency string
	}{
		Date:             now.Format("2006-01-02"),
		Weekday:          russianWeekday(now.Weekday()),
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

func russianWeekday(w time.Weekday) string {
	return []string{"воскресенье", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота"}[w]
}
