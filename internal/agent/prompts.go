package agent

import (
	"embed"
	"strings"
	"text/template"
)

//go:embed prompts/*.tmpl
var promptFiles embed.FS

var (
	prompts              = template.Must(template.ParseFS(promptFiles, "prompts/*.tmpl"))
	investmentsPrompt    = mustRender("investments.tmpl")
	falseClaimNudge      = mustRender("false_claim.tmpl")
	duplicateInstruction = mustRender("duplicate.tmpl")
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
