package assistant

import (
	"strings"
	"testing"
)

func TestDoneListSwapsCategoryNewlineAndGroupsByDate(t *testing.T) {
	done := []string{
		"записан расход 1.15 ₾ (36.56 ₽)\nSPAR - «продукты» (по курсу ЦБ 31.7893) за 2026-12-01",
		"записан доход 100.00 ₽\nПодарок - «прочее» за 2026-12-01",
		"записан расход 50.00 ₽\nМетро - «транспорт» за 2026-11-28",
	}
	reply := doneList(replyStatementSaved, done)
	if !strings.Contains(reply, "за 2026-12-01:") || !strings.Contains(reply, "за 2026-11-28:") {
		t.Fatalf("нет группировки по дате: %q", reply)
	}
	if strings.Count(reply, "за 2026-12-01:") != 1 {
		t.Fatalf("дата не одна группа: %q", reply)
	}
	if !strings.Contains(reply, "SPAR - «продукты»") || strings.Contains(reply, "«продукты» — SPAR") {
		t.Fatalf("категория/комментарий не переставлены: %q", reply)
	}
	i := strings.Index(reply, "✅ записан расход 1.15")
	if i < 0 || !strings.Contains(reply[i:], "\nSPAR") {
		t.Fatalf("комментарий не со следующей строки: %q", reply)
	}
	if strings.Index(reply, "за 2026-11-28:") > strings.Index(reply, "за 2026-12-01:") {
		t.Fatalf("группы не по возрастанию даты: %q", reply)
	}
	if !strings.Contains(reply, "\n\nза 2026-12-01:") || !strings.Contains(reply, "\n\nза 2026-11-28:") {
		t.Fatalf("между группами нет пустой строки: %q", reply)
	}
}
