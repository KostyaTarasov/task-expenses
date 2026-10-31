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

type CategoryTotal struct {
	Month    time.Time
	Income   bool
	Category string
	Amount   Money
}

type CategoryAmount struct {
	Category string `json:"category"`
	Amount   Money  `json:"amount"`
}

type MonthTotals struct {
	Month    Date             `json:"month"`
	Income   Money            `json:"income"`
	Expense  Money            `json:"expense"`
	Saved    Money            `json:"saved"`
	Incomes  []CategoryAmount `json:"incomes"`
	Expenses []CategoryAmount `json:"expenses"`
}

type YearReport struct {
	Year     int              `json:"year"`
	Income   Money            `json:"income"`
	Expense  Money            `json:"expense"`
	Saved    Money            `json:"saved"`
	Incomes  []CategoryAmount `json:"incomes"`
	Expenses []CategoryAmount `json:"expenses"`
	Months   []MonthTotals    `json:"months"`
}
