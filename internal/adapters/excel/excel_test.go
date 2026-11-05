package excel

import (
	"archive/zip"
	"bytes"
	"image/png"
	"io"
	"math"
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
	if share := cell("C" + itoa(structure+1)); !strings.HasPrefix(share, "0.54") {
		t.Fatalf("share of food = %q; want about 54%%", share)
	}
	if !bytes.Contains(drawing(t, file), []byte(`<a:off x="`)) || bytes.Contains(drawing(t, file), []byte(`<a:off x="0" y="0">`)) {
		t.Fatalf("picture must carry its sheet position for viewers that ignore the cell anchor: %s", drawing(t, file))
	}
	pictures, err := f.GetPictures(sheet, "E"+itoa(structure))
	if err != nil || len(pictures) != 1 || pictures[0].Extension != ".png" {
		t.Fatalf("pie picture = %d %v", len(pictures), err)
	}
	pie, err := png.Decode(bytes.NewReader(pictures[0].File))
	if err != nil {
		t.Fatal(err)
	}
	if pie.Bounds().Dx() != 960 || pie.Bounds().Dy() != 960 {
		t.Fatalf("pie size = %v", pie.Bounds())
	}
	if _, _, _, alpha := pie.At(530, 530).RGBA(); alpha == 0 {
		t.Fatal("pie picture has no colored center")
	}
	if _, _, _, alpha := pie.At(1, 1).RGBA(); alpha != 0 {
		t.Fatal("pie picture corner must stay transparent")
	}
}

func TestMonthWorkbookLabelsTopExpensesAndGroupsRest(t *testing.T) {
	file, err := MonthWorkbook(domain.MonthReport{
		Month: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		Days:  31,
		Expenses: map[domain.Category]map[int]domain.Money{
			domain.Food:      {1: 50000},
			domain.Transport: {1: 40000},
			domain.FastFood:  {1: 30000},
			domain.Cafes:     {1: 20000},
			domain.Health:    {1: 10000},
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
	rows, err := f.GetRows("Октябрь 2026", excelize.Options{RawCellValue: true})
	if err != nil {
		t.Fatal(err)
	}
	var structure int
	for i, row := range rows {
		if len(row) > 0 && row[0] == chartTitle {
			structure = i + 1
			break
		}
	}
	if structure == 0 {
		t.Fatal("no expense chart data")
	}
	for i, want := range []struct {
		label string
	}{
		{"Продукты"},
		{"Транспорт"},
		{"Фастфуд и перекусы"},
		{"Кафе и рестораны"},
		{"Здоровье и аптека"},
	} {
		row := structure + i + 1
		label, err := f.GetCellValue("Октябрь 2026", "A"+itoa(row), excelize.Options{RawCellValue: true})
		if err != nil {
			t.Fatal(err)
		}
		if label != want.label {
			t.Fatalf("category row %d = %q, want %q", i, label, want.label)
		}
	}
	pictures, err := f.GetPictures("Октябрь 2026", "E"+itoa(structure))
	if err != nil || len(pictures) != 1 || pictures[0].Extension != ".png" {
		t.Fatalf("pie picture = %d %v", len(pictures), err)
	}
}

func TestPieValuesKeepThreeLargestAndAggregateTheRest(t *testing.T) {
	values := pieValues([]line{
		{values: map[int]domain.Money{1: 50000}},
		{values: map[int]domain.Money{1: 40000}},
		{values: map[int]domain.Money{1: 30000}},
		{values: map[int]domain.Money{1: 20000}},
		{values: map[int]domain.Money{1: 10000}},
	})
	want := []domain.Money{50000, 40000, 30000, 30000}
	if len(values) != len(want) {
		t.Fatalf("pie values = %v, want %v", values, want)
	}
	for i := range want {
		if values[i] != want[i] {
			t.Fatalf("pie value %d = %d, want %d", i, values[i], want[i])
		}
	}
}

func TestPiePNGDrawsLeaderLinesOutsideTheCircle(t *testing.T) {
	img, err := piePNG([]domain.Money{50000, 30000, 20000}, []line{{}, {}, {}}, 960)
	if err != nil {
		t.Fatal(err)
	}
	pie, err := png.Decode(bytes.NewReader(img))
	if err != nil {
		t.Fatal(err)
	}
	var outside int
	for y := 0; y < pie.Bounds().Dy(); y++ {
		for x := 0; x < pie.Bounds().Dx(); x++ {
			if math.Hypot(float64(x-480), float64(y-480)) <= 340 {
				continue
			}
			_, _, _, alpha := pie.At(x, y).RGBA()
			if alpha > 0 {
				outside++
			}
		}
	}
	if outside == 0 {
		t.Fatal("pie labels and leader lines are missing")
	}
}

func drawing(t *testing.T, file []byte) []byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range archive.File {
		if entry.Name == "xl/drawings/drawing1.xml" {
			reader, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			content, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			return content
		}
	}
	t.Fatal("no drawing")
	return nil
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
