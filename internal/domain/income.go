package domain

import "time"

type IncomeCategory string

const (
	Salary         IncomeCategory = "зарплата и премии"
	Freelance      IncomeCategory = "подработка"
	BusinessIncome IncomeCategory = "доход от бизнеса"
	Sales          IncomeCategory = "продажа вещей"
	Gift           IncomeCategory = "подарки и помощь"
	Refund         IncomeCategory = "кэшбэк и возвраты"
	Investment     IncomeCategory = "доход от инвестиций"
	Deposits       IncomeCategory = "проценты по вкладам"
	OtherIncome    IncomeCategory = "прочее"
)

var IncomeCategories = []IncomeCategory{Salary, Freelance, BusinessIncome, Sales, Gift, Refund, Investment, Deposits, OtherIncome}

func (c IncomeCategory) Valid() bool {
	for _, allowed := range IncomeCategories {
		if c == allowed {
			return true
		}
	}
	return false
}

type Income struct {
	ID         int64          `json:"id"`
	UserID     int64          `json:"user_id"`
	Amount     Money          `json:"amount"`
	Category   IncomeCategory `json:"category"`
	ReceivedAt Date           `json:"received_at"`
	Comment    string         `json:"comment"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

type CreateIncome struct {
	UserID         int64
	Amount         Money
	Category       IncomeCategory
	ReceivedAt     time.Time
	Comment        string
	Currency       string
	AllowDuplicate bool
}

type UpdateIncome struct {
	Amount     *Money
	Currency   string
	Category   *IncomeCategory
	ReceivedAt *time.Time
	Comment    *string
}

type IncomeFilter struct {
	UserID   *int64
	Category *IncomeCategory
	From     *time.Time
	To       *time.Time
	Query    string
	Order    string
	Limit    int
	Offset   int
}

type IncomeList struct {
	Items       []Income `json:"items"`
	TotalCount  int      `json:"total_count"`
	TotalAmount Money    `json:"total_amount"`
}

type SummaryFilter struct {
	UserID *int64
	From   *time.Time
	To     *time.Time
}

type Summary struct {
	IncomeAmount  Money `json:"income_amount"`
	ExpenseAmount Money `json:"expense_amount"`
	Balance       Money `json:"balance"`
}
