package assistant

import (
	"strings"
	"testing"
)

func TestParseInvestmentPhotoAllocationWithWrappedJSON(t *testing.T) {
	raw := "Результат:\n```json\n{\"kind\":\"buy\",\"status\":\"filled\",\"received\":\"+0,10157018 ANTx\",\"paid\":\"8,42 $\",\"date\":\"2026-11-19\"}\n```"
	got := parseInvestmentPhoto(raw)
	if got.Kind != "buy" || got.Status != "filled" || got.Received != "0,10157018 ANTx" ||
		got.Paid != "8,42 $" || got.Date != "2026-11-19" {
		t.Fatalf("photo = %+v", got)
	}
}

func TestInvestmentPhotoPromptExplainsRussianAllocationScreen(t *testing.T) {
	for _, field := range []string{
		"«19 ноября 2026 г. в 21:09» → «2026-11-19»",
		"«Стоимость на сегодня» (например, «9,67 $»)",
		`{"kind":"buy","status":"filled","received":"0,10157018 ANTx","paid":"8,42 $","date":"2026-11-19"}`,
	} {
		if !strings.Contains(readInvestmentPhotoPrompt, field) {
			t.Fatalf("investment photo prompt lacks %q", field)
		}
	}
}
