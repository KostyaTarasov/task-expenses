package excel

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/xuri/excelize/v2"
)

func TestMonthWorkbookMatchesBudgetLayout(t *testing.T) {
	file, err := MonthWorkbook(domain.MonthReport{
		Month: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		Days:  31,
		Expenses: map[domain.Category]map[int]domain.Money{
			domain.Food:        {1: 3300, 2: 114200},
			domain.Transport:   {2: 100000},
			domain.BusinessAds: {5: 181800},
		},
		Incomes:         map[domain.IncomeCategory]map[int]domain.Money{domain.Freelance: {2: 300000}},
		Invested:        map[int]domain.Money{5: 100000},
		DepositInterest: map[int]domain.Money{10: 50000},
	})
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	const sheet = "Октябрь 2026"
	if sheets := f.GetSheetList(); len(sheets) != 1 || sheets[0] != sheet {
		t.Fatalf("sheets = %v", sheets)
	}
	raw := excelize.Options{RawCellValue: true}
	cell := func(ref string) string {
		value, err := f.GetCellValue(sheet, ref, raw)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	if cell("B1") != "1" || cell("AF1") != "31" || cell("AG1") != "ИТОГ" || cell("A1") != sheet || cell("A2") != "Продукты" || cell("C2") != "1142.00" {
		t.Fatalf("header or first row: %q %q %q %q %q", cell("B1"), cell("AF1"), cell("AG1"), cell("A2"), cell("C2"))
	}
	rows := map[string]int{}
	all, err := f.GetRows(sheet, raw)
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range all {
		if len(row) > 0 && rows[row[0]] == 0 {
			rows[row[0]] = i + 1
		}
	}
	for _, label := range []string{"Инвестиции и вклады", "Подработка", "Проценты по вкладам", "Бизнес: реклама и услуги", "Жильё и ЖКХ"} {
		if rows[label] == 0 {
			t.Fatalf("no row %q", label)
		}
	}
	cases := map[string]string{
		"Продукты":               "1175.00",
		"Чистый доход":           "1682.00",
		"Расходы полностью":      "3175.00",
		"Расходы без инвестиций": "2175.00",
		"Итог за месяц":          "-1493.00",
	}
	for label, want := range cases {
		row := rows[label]
		if row == 0 {
			t.Fatalf("no row %q", label)
		}
		ref := "B" + itoa(row)
		if label == "Продукты" {
			ref = "AG" + itoa(row)
		}
		if got := cell(ref); got != want {
			t.Fatalf("%s = %s; want %s", label, got, want)
		}
	}
	if formula, err := f.GetCellFormula(sheet, "AG2"); err != nil || formula != "" {
		t.Fatalf("totals must be plain numbers for previews without recalculation: %q %v", formula, err)
	}
	structure := rows["Структура расходов"]
	if cell("A"+itoa(structure+1)) != "Продукты" || cell("A"+itoa(structure+2)) != "Транспорт" || cell("A"+itoa(structure+3)) != "" {
		t.Fatalf("chart data: %q %q %q", cell("A"+itoa(structure+1)), cell("A"+itoa(structure+2)), cell("A"+itoa(structure+3)))
	}
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	var chart string
	for _, entry := range archive.File {
		if entry.Name == "xl/charts/chart1.xml" {
			reader, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			content, err := io.ReadAll(reader)
			reader.Close()
			if err != nil {
				t.Fatal(err)
			}
			chart = string(content)
		}
	}
	if !strings.Contains(chart, "<pieChart>") || strings.Contains(chart, "view3D") || strings.Contains(chart, "<f>Расходы</f>") {
		t.Fatalf("pie chart must be flat with a cell reference as its name: %.300s", chart)
	}
	if !strings.Contains(chart, `<pt idx="0"><v>Продукты</v></pt>`) || !strings.Contains(chart, `<numCache><formatCode>General</formatCode><ptCount val="2"></ptCount><pt idx="0"><v>1175.00</v></pt>`) || !strings.Contains(chart, `<v>Структура расходов</v>`) {
		t.Fatalf("pie chart must carry cached labels and values for viewers that do not recalculate: %s", chart)
	}
}

func itoa(n int) string {
	name, _ := excelize.CoordinatesToCellName(1, n)
	return name[1:]
}

func TestMonthWorkbookAddsDebtsSheet(t *testing.T) {
	due := domain.Date{Time: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)}
	rub := domain.Money(1035000)
	file, err := MonthWorkbook(domain.MonthReport{
		Month: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		Days:  31,
		Debts: []domain.Debt{
			{Direction: domain.OwedToMe, Status: domain.DebtConfirmed, Counterparty: "Вася", Account: "Петя", Currency: "GEL", Amount: 50000, Repaid: 20000, Remaining: 30000, RemainingRUB: &rub, LentAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}, DueAt: &due},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if sheets := f.GetSheetList(); len(sheets) != 2 || sheets[1] != "Долги" {
		t.Fatalf("sheets = %v", sheets)
	}
	raw := excelize.Options{RawCellValue: true}
	for ref, want := range map[string]string{"A1": "С кем", "A2": "Вася (Петя)", "B2": "мне должны", "C2": "GEL", "D2": "500.00", "E2": "200.00", "F2": "300.00", "G2": "10350.00", "H2": "2026-10-01", "I2": "2026-11-15", "J2": "подтверждён"} {
		got, err := f.GetCellValue("Долги", ref, raw)
		if err != nil || got != want {
			t.Fatalf("%s = %q, want %q (err %v)", ref, got, want, err)
		}
	}
}
