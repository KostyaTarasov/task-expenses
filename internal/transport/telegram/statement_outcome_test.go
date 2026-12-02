package telegram

import (
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/assistant"
)

func TestStatementOutcome(t *testing.T) {
	if got := statementOutcome("Сохранённые операции из выписки:\n✅ ..."); got != "ready" {
		t.Fatalf("полный итог -> %q", got)
	}
	if got := statementOutcome("Из этого сообщения записана только часть операций.\n✅ ..."); got != "partial" {
		t.Fatalf("частичный итог -> %q", got)
	}
}

func TestStatementPartialFromAssistant(t *testing.T) {
	if !assistant.StatementPartial("Из этого сообщения записана только часть операций.") {
		t.Fatal("частичный не распознан")
	}
}
