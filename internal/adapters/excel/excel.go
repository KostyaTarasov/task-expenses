package excel

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/xuri/excelize/v2"
)

var months = []string{"Январь", "Февраль", "Март", "Апрель", "Май", "Июнь", "Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"}

type palette struct{ label, cell, total, font string }

var (
	expensePalette  = palette{label: "9FC5E8", cell: "CFE2F3", total: "3D85C6", font: "FFFFFF"}
	incomePalette   = palette{label: "B6D7A8", cell: "D9EAD3", total: "93C47D", font: "000000"}
	businessPalette = palette{label: "E06666", cell: "F4CCCC", total: "CC0000", font: "FFFFFF"}
	investedPalette = palette{label: "D9D9D9", cell: "F3F3F3", total: "B7B7B7", font: "000000"}
)

type line struct {
	label  string
	values map[int]domain.Money
}

func FileName(month string) string {
	return "budget-" + month + ".xlsx"
}

func MonthWorkbook(r domain.MonthReport) ([]byte, error) {
	f := excelize.NewFile()
	defer func() {
		if err := f.Close(); err != nil {
			slog.Warn("не удалось закрыть временные файлы Excel")
		}
	}()
	sheet := months[r.Month.Month()-1] + " " + fmt.Sprint(r.Month.Year())
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	b := builder{f: f, sheet: sheet, days: r.Days, totalColumn: column(r.Days + 2)}
	if err := b.header(); err != nil {
		return nil, err
	}

	var expenses []line
	for _, category := range domain.Categories {
		if category.Business() {
			continue
		}
		expenses = append(expenses, line{label: title(string(category)), values: r.Expenses[category]})
	}
	expenses = append(expenses, line{label: title(string(domain.AssetLoss)), values: r.Expenses[domain.AssetLoss]})
	expenseEnd, err := b.block(2, expenses, expensePalette)
	if err != nil {
		return nil, err
	}

	var incomes []line
	for _, category := range domain.IncomeCategories {
		values := r.Incomes[category]
		if category == domain.Deposits {
			values = merge(values, r.DepositInterest)
		}
		incomes = append(incomes, line{label: title(string(category)), values: values})
	}
	incomes = append(incomes, line{label: title(string(domain.AssetProfit)), values: r.Incomes[domain.AssetProfit]})
	incomeEnd, err := b.block(expenseEnd+3, incomes, incomePalette)
	if err != nil {
		return nil, err
	}

	var business []line
	for _, category := range domain.Categories {
		if category.Business() {
			business = append(business, line{label: title(string(category)), values: r.Expenses[category]})
		}
	}
	businessEnd, err := b.block(incomeEnd+1, business, businessPalette)
	if err != nil {
		return nil, err
	}

	investedEnd, err := b.block(businessEnd+3, []line{
		{label: "Вложено в акции, крипту и вклады (не входит в итог)", values: r.Invested},
		{label: "Возвращено с продаж и вкладов (не входит в итог)", values: r.Returned},
	}, investedPalette)
	if err != nil {
		return nil, err
	}

	net := total(incomes) - total(business)
	spent := total(expenses)
	summary := investedEnd + 3
	rows := []struct {
		label      string
		value      domain.Money
		fill, font string
	}{
		{"Чистый доход", net, "38761D", "FFFFFF"},
		{"Расходы", spent, "CC0000", "FFFFFF"},
		{"Итог за месяц", net - spent, "00FF00", "000000"},
	}
	for i, row := range rows {
		style, err := b.style(row.fill, row.font, true, "#,##0")
		if err != nil {
			return nil, err
		}
		if err := f.SetCellValue(sheet, fmt.Sprintf("A%d", summary+i), row.label); err != nil {
			return nil, err
		}
		if err := f.SetCellDefault(sheet, fmt.Sprintf("B%d", summary+i), row.value.String()); err != nil {
			return nil, err
		}
		if err := f.SetCellStyle(sheet, fmt.Sprintf("A%d", summary+i), fmt.Sprintf("B%d", summary+i), style); err != nil {
			return nil, err
		}
	}
	next := summary + len(rows) + 1
	if r.Warning != "" {
		if err := f.SetCellValue(sheet, fmt.Sprintf("A%d", next), "⚠️ "+r.Warning); err != nil {
			return nil, err
		}
		next += 2
	}
	values, err := b.chart(next, expenses)
	if err != nil {
		return nil, err
	}
	var x, y int64
	if len(values) > 0 {
		if x, y, err = b.picture(next, values); err != nil {
			return nil, err
		}
	}

	if err := f.SetPanes(sheet, &excelize.Panes{Freeze: true, XSplit: 1, YSplit: 1, TopLeftCell: "B2", ActivePane: "bottomRight"}); err != nil {
		return nil, err
	}
	if err := debtsSheet(f, r.Debts); err != nil {
		return nil, err
	}
	buffer, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return placePicture(buffer.Bytes(), x, y)
}

const (
	pieColumn   = 5
	emuPerPixel = 9525
	emuPerPoint = 12700
)

func (b builder) picture(row int, values []float64) (int64, int64, error) {
	picture, err := piePNG(values, pieSize)
	if err != nil {
		return 0, 0, err
	}
	cell, err := excelize.CoordinatesToCellName(pieColumn, row)
	if err != nil {
		return 0, 0, err
	}
	if err := b.f.AddPictureFromBytes(b.sheet, cell, &excelize.Picture{
		Extension: ".png", File: picture,
		Format: &excelize.GraphicOptions{ScaleX: 0.5, ScaleY: 0.5, Positioning: "oneCell"},
	}); err != nil {
		return 0, 0, err
	}
	var x, y int64
	for column := 1; column < pieColumn; column++ {
		name, err := excelize.ColumnNumberToName(column)
		if err != nil {
			return 0, 0, err
		}
		width, err := b.f.GetColWidth(b.sheet, name)
		if err != nil {
			return 0, 0, err
		}
		x += int64(width*7+5) * emuPerPixel
	}
	for r := 1; r < row; r++ {
		height, err := b.f.GetRowHeight(b.sheet, r)
		if err != nil {
			return 0, 0, err
		}
		y += int64(height * emuPerPoint)
	}
	return x, y, nil
}

func placePicture(file []byte, x, y int64) ([]byte, error) {
	if x == 0 && y == 0 {
		return file, nil
	}
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, entry := range archive.File {
		reader, err := entry.Open()
		if err != nil {
			return nil, err
		}
		content, err := io.ReadAll(reader)
		if closeErr := reader.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(entry.Name, "xl/drawings/drawing") {
			content = bytes.Replace(content, []byte(`<a:off x="0" y="0">`), []byte(fmt.Sprintf(`<a:off x="%d" y="%d">`, x, y)), 1)
		}
		target, err := writer.Create(entry.Name)
		if err != nil {
			return nil, err
		}
		if _, err := target.Write(content); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type builder struct {
	f           *excelize.File
	sheet       string
	days        int
	totalColumn string
}

func (b builder) style(fill, font string, bold bool, format string) (int, error) {
	border := []excelize.Border{
		{Type: "left", Color: "BFBFBF", Style: 1},
		{Type: "right", Color: "BFBFBF", Style: 1},
		{Type: "top", Color: "BFBFBF", Style: 1},
		{Type: "bottom", Color: "BFBFBF", Style: 1},
	}
	style := &excelize.Style{
		Border: border,
		Fill:   excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{fill}},
		Font:   &excelize.Font{Bold: bold, Color: font},
	}
	if format != "" {
		style.CustomNumFmt = &format
	}
	return b.f.NewStyle(style)
}

func (b builder) header() error {
	style, err := b.style("D9D9D9", "000000", true, "")
	if err != nil {
		return err
	}
	for day := 1; day <= b.days; day++ {
		if err := b.f.SetCellInt(b.sheet, fmt.Sprintf("%s1", column(day+1)), int64(day)); err != nil {
			return err
		}
	}
	if err := b.f.SetCellValue(b.sheet, "A1", b.sheet); err != nil {
		return err
	}
	if err := b.f.SetCellValue(b.sheet, b.totalColumn+"1", "ИТОГ"); err != nil {
		return err
	}
	if err := b.f.SetCellStyle(b.sheet, "A1", b.totalColumn+"1", style); err != nil {
		return err
	}
	if err := b.f.SetColWidth(b.sheet, "A", "A", 30); err != nil {
		return err
	}
	if err := b.f.SetColWidth(b.sheet, "B", column(b.days+1), 7); err != nil {
		return err
	}
	return b.f.SetColWidth(b.sheet, b.totalColumn, b.totalColumn, 12)
}

func (b builder) block(start int, lines []line, colors palette) (int, error) {
	label, err := b.style(colors.label, "000000", true, "")
	if err != nil {
		return 0, err
	}
	cell, err := b.style(colors.cell, "000000", false, "#,##0")
	if err != nil {
		return 0, err
	}
	total, err := b.style(colors.total, colors.font, true, "#,##0")
	if err != nil {
		return 0, err
	}
	end := start + len(lines) - 1
	for i, l := range lines {
		row := start + i
		if err := b.f.SetCellValue(b.sheet, fmt.Sprintf("A%d", row), l.label); err != nil {
			return 0, err
		}
		for day, amount := range l.values {
			if amount == 0 || day < 1 || day > b.days {
				continue
			}
			if err := b.f.SetCellDefault(b.sheet, fmt.Sprintf("%s%d", column(day+1), row), amount.String()); err != nil {
				return 0, err
			}
		}
		if err := b.f.SetCellDefault(b.sheet, fmt.Sprintf("%s%d", b.totalColumn, row), sum(l.values).String()); err != nil {
			return 0, err
		}
	}
	if err := b.f.SetCellStyle(b.sheet, fmt.Sprintf("A%d", start), fmt.Sprintf("A%d", end), label); err != nil {
		return 0, err
	}
	if err := b.f.SetCellStyle(b.sheet, fmt.Sprintf("B%d", start), fmt.Sprintf("%s%d", column(b.days+1), end), cell); err != nil {
		return 0, err
	}
	if err := b.f.SetCellStyle(b.sheet, fmt.Sprintf("%s%d", b.totalColumn, start), fmt.Sprintf("%s%d", b.totalColumn, end), total); err != nil {
		return 0, err
	}
	return end, nil
}

const chartTitle = "Структура расходов"

func (b builder) chart(start int, expenses []line) ([]float64, error) {
	heading, err := b.style("D9D9D9", "000000", true, "")
	if err != nil {
		return nil, err
	}
	for column, text := range []string{chartTitle, "Сумма", "Доля"} {
		if err := b.f.SetCellValue(b.sheet, fmt.Sprintf("%c%d", 'A'+column, start), text); err != nil {
			return nil, err
		}
	}
	if err := b.f.SetCellStyle(b.sheet, fmt.Sprintf("A%d", start), fmt.Sprintf("C%d", start), heading); err != nil {
		return nil, err
	}
	var slices []line
	var spent domain.Money
	for _, l := range expenses {
		if sum(l.values) > 0 {
			slices = append(slices, l)
			spent += sum(l.values)
		}
	}
	if len(slices) == 0 {
		return nil, b.f.SetCellValue(b.sheet, fmt.Sprintf("A%d", start+1), "Расходов за месяц нет")
	}
	sort.SliceStable(slices, func(i, j int) bool { return sum(slices[i].values) > sum(slices[j].values) })
	values := make([]float64, len(slices))
	for i, l := range slices {
		row := start + 1 + i
		color := pieColors[i%len(pieColors)]
		marker, err := b.style(color, contrastFont(color), true, "")
		if err != nil {
			return nil, err
		}
		amount, err := b.style("FFFFFF", "000000", false, "#,##0")
		if err != nil {
			return nil, err
		}
		share, err := b.style("FFFFFF", "000000", false, "0.0%")
		if err != nil {
			return nil, err
		}
		values[i] = float64(sum(l.values))
		if err := b.f.SetCellValue(b.sheet, fmt.Sprintf("A%d", row), l.label); err != nil {
			return nil, err
		}
		if err := b.f.SetCellDefault(b.sheet, fmt.Sprintf("B%d", row), sum(l.values).String()); err != nil {
			return nil, err
		}
		if err := b.f.SetCellValue(b.sheet, fmt.Sprintf("C%d", row), float64(sum(l.values))/float64(spent)); err != nil {
			return nil, err
		}
		for cell, style := range map[string]int{"A": marker, "B": amount, "C": share} {
			if err := b.f.SetCellStyle(b.sheet, fmt.Sprintf("%s%d", cell, row), fmt.Sprintf("%s%d", cell, row), style); err != nil {
				return nil, err
			}
		}
	}
	return values, nil
}

func column(number int) string {
	name, _ := excelize.ColumnNumberToName(number)
	return name
}

func title(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + text[size:]
}

func merge(a, b map[int]domain.Money) map[int]domain.Money {
	out := map[int]domain.Money{}
	for day, amount := range a {
		out[day] += amount
	}
	for day, amount := range b {
		out[day] += amount
	}
	return out
}

func total(lines []line) domain.Money {
	var amount domain.Money
	for _, l := range lines {
		amount += sum(l.values)
	}
	return amount
}

func sum(values map[int]domain.Money) domain.Money {
	var total domain.Money
	for _, amount := range values {
		total += amount
	}
	return total
}
