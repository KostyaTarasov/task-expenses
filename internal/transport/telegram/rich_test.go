package telegram

import "testing"

func TestRichReportTurnsLabelValueLinesIntoTables(t *testing.T) {
	text := "<b>Сегодня:</b>\n💰 Получено: 0 ₽\n💸 Потрачено: −120 ₽\n\n<b>За октябрь:</b>\n🐷 Накоплено: 5 ₽ (1%)\n\n<pre>Сегодня\n−120  хлеб\n\nВчера\n+5  кэшбэк</pre>"
	want := `<p><b>Сегодня:</b></p><table striped><tr><td>💰 Получено</td><td align="right">0 ₽</td></tr><tr><td>💸 Потрачено</td><td align="right">−120 ₽</td></tr></table>` +
		`<p><b>За октябрь:</b></p><table striped><tr><td>🐷 Накоплено</td><td align="right">5 ₽ (1%)</td></tr></table>` +
		"<pre>Сегодня\n−120  хлеб\n\nВчера\n+5  кэшбэк</pre>"
	if got := richReport(text); got != want {
		t.Fatalf("richReport =\n%s\nwant\n%s", got, want)
	}
}
