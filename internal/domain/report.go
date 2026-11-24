package domain

import "time"

type MonthReport struct {
	Month           time.Time
	Days            int
	Expenses        map[Category]map[int]Money
	Incomes         map[IncomeCategory]map[int]Money
	Invested        map[int]Money
	Returned        map[int]Money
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

type MonthlyHighlights struct {
	Month       Date
	Income      Money
	Expense     Money
	TopCategory CategoryAmount
	TopShare    int
	PeakDay     DateAmount
}

type OperationTotal struct {
	Date     time.Time
	Category string
	Comment  string
	Amount   Money
}

type OperationFilter struct {
	SummaryFilter
	Category string
	Query    string
}

type OperationDetail struct {
	OperationTotal
	ID              int64
	Source          *OperationSource
	AccountAmount   *Money
	AccountCurrency string
}

type OperationDisplay struct {
	Amount           Money  `json:"amount"`
	OriginalAmount   Money  `json:"original_amount"`
	OriginalCurrency string `json:"original_currency"`
}

type OperationListDisplay struct {
	Currency string       `json:"currency"`
	Total    Money        `json:"total"`
	Days     []DateAmount `json:"days"`
}

type CategoryLimit struct {
	UserID   int64
	Category Category
	Amount   Money
	Currency string
}

type ReportLimit struct {
	Category string `json:"category"`
	Amount   Money  `json:"amount"`
	Currency string `json:"currency"`
	Spent    Money  `json:"spent"`
	SpentRUB Money  `json:"spent_rub"`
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
	Currency   string           `json:"currency"`
	Currencies []string         `json:"currencies"`
	RubAmount  Money            `json:"rub_amount"`
	Total      Money            `json:"total"`
	Amount     Money            `json:"amount"`
	Categories []CategoryAmount `json:"categories"`
	Places     []PlaceAmount    `json:"places"`
	Limits     []ReportLimit    `json:"limits"`
	Step       string           `json:"step"`
	Series     []DateAmount     `json:"series"`
}

type BudgetTotals struct {
	Currency      string `json:"currency"`
	IncomeAmount  Money  `json:"income_amount"`
	ExpenseAmount Money  `json:"expense_amount"`
	Saved         Money  `json:"saved"`
}

type YearReport struct {
	Currency string           `json:"currency"`
	Year     int              `json:"year"`
	Income   Money            `json:"income"`
	Expense  Money            `json:"expense"`
	Saved    Money            `json:"saved"`
	Incomes  []CategoryAmount `json:"incomes"`
	Expenses []CategoryAmount `json:"expenses"`
	Months   []MonthTotals    `json:"months"`
}

type EntryReminderRecipient struct {
	UserID int64
	Zone   string
	SentOn time.Time
}

type WeeklyDigest struct {
	UserID             int64
	From               Date
	To                 Date
	Spent              Money
	ExpenseCount       int
	DailyAverage       Money
	PrevWeekSpent      Money
	TopCategory        Category
	TopAmount          Money
	Categories         []CategoryAmount
	SubscriptionsSpent Money
	SubscriptionsCount int
	ActionKind         string
	ActionReceiptID    string
	ActionText         string
	Enabled            bool
	Zone               string
	Currency           string
}
