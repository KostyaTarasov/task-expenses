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

type OperationTotal struct {
	Date     time.Time
	Category string
	Comment  string
	Amount   Money
}

type CategoryLimit struct {
	UserID   int64
	Category Category
	Amount   Money
}

type PlaceAmount struct {
	Place  string `json:"place"`
	Amount Money  `json:"amount"`
}

type DateAmount struct {
	Date   Date  `json:"date"`
	Amount Money `json:"amount"`
}

type OperationsReport struct {
	Total      Money            `json:"total"`
	Amount     Money            `json:"amount"`
	Categories []CategoryAmount `json:"categories"`
	Places     []PlaceAmount    `json:"places"`
	Limits     []CategoryAmount `json:"limits"`
	Step       string           `json:"step"`
	Series     []DateAmount     `json:"series"`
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
