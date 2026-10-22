package domain

import "time"

type MonthReport struct {
	Month           time.Time
	Days            int
	Expenses        map[Category]map[int]Money
	Incomes         map[IncomeCategory]map[int]Money
	Invested        map[int]Money
	DepositInterest map[int]Money
	Debts           []Debt
	Warning         string
}
