package excel

import (
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/xuri/excelize/v2"
)

const debtsSheetName = "Долги"

var debtStatuses = map[domain.DebtStatus]string{
	domain.DebtPersonal:  "только у тебя",
	domain.DebtPending:   "ждёт подтверждения",
	domain.DebtConfirmed: "подтверждён",
	domain.DebtDeclined:  "отклонён",
}

func debtsSheet(f *excelize.File, debts []domain.Debt) error {
	if len(debts) == 0 {
		return nil
	}
	if _, err := f.NewSheet(debtsSheetName); err != nil {
		return err
	}
	b := builder{f: f, sheet: debtsSheetName}
	headerStyle, err := b.style("D9D9D9", "000000", true, "")
	if err != nil {
		return err
	}
	headers := []string{"С кем", "Кто кому", "Валюта", "Сумма", "Вернули", "Остаток", "Остаток в рублях", "Дата", "Срок", "Статус", "Комментарий"}
	for i, title := range headers {
		if err := f.SetCellValue(debtsSheetName, fmt.Sprintf("%s1", column(i+1)), title); err != nil {
			return err
		}
	}
	if err := f.SetCellStyle(debtsSheetName, "A1", fmt.Sprintf("%s1", column(len(headers))), headerStyle); err != nil {
		return err
	}
	for i, d := range debts {
		row := i + 2
		direction := "мой долг"
		if d.Direction == domain.OwedToMe {
			direction = "мне должны"
		}
		due := ""
		if d.DueAt != nil {
			due = d.DueAt.String()
		}
		name := d.Counterparty
		if d.Account != "" && d.Account != d.Counterparty {
			name += " (" + d.Account + ")"
		}
		texts := map[int]string{1: name, 2: direction, 3: d.Currency, 8: d.LentAt.String(), 9: due, 10: debtStatuses[d.Status], 11: d.Comment}
		for col, value := range texts {
			if err := f.SetCellValue(debtsSheetName, fmt.Sprintf("%s%d", column(col), row), value); err != nil {
				return err
			}
		}
		amounts := map[int]domain.Money{4: d.Amount, 5: d.Repaid, 6: d.Remaining}
		if d.RemainingRUB != nil {
			amounts[7] = *d.RemainingRUB
		}
		for col, value := range amounts {
			if err := f.SetCellDefault(debtsSheetName, fmt.Sprintf("%s%d", column(col), row), value.String()); err != nil {
				return err
			}
		}
	}
	if err := f.SetColWidth(debtsSheetName, "A", "A", 28); err != nil {
		return err
	}
	return f.SetColWidth(debtsSheetName, "B", column(len(headers)), 16)
}
