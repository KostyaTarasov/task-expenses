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
	// IncomeCorrection — разница при сверке остатка счёта: деньги пришли, но доход не записан.
	IncomeCorrection IncomeCategory = "корректировка остатка"
)

var IncomeCategories = []IncomeCategory{Salary, Freelance, BusinessIncome, Sales, Gift, Refund, Investment, Deposits, OtherIncome, IncomeCorrection}

const AssetProfit IncomeCategory = "прибыль от продажи активов"

func (c IncomeCategory) Valid() bool {
	for _, allowed := range IncomeCategories {
		if c == allowed {
			return true
		}
	}
	return false
}

type Income struct {
	Display       *OperationDisplay `json:"display,omitempty"`
	Source        *OperationSource  `json:"source,omitempty"`
	ID            int64             `json:"id"`
	UserID        int64             `json:"user_id"`
	Amount        Money             `json:"amount"`
	Category      IncomeCategory    `json:"category"`
	ReceivedAt    Date              `json:"received_at"`
	Comment       string            `json:"comment"`
	AccountID     *int64            `json:"account_id"`
	AccountAmount *Money            `json:"account_amount"`
	TransferID    *int64            `json:"transfer_id"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

type CreateIncome struct {
	Source *OperationSource

	UserID         int64
	Amount         Money
	Category       IncomeCategory
	ReceivedAt     time.Time
	Comment        string
	Currency       string
	AccountID      *int64
	AccountAmount  Money
	AllowDuplicate bool
}

type UpdateIncome struct {
	Source *OperationSource

	Amount        *Money
	Currency      string
	Category      *IncomeCategory
	ReceivedAt    *time.Time
	Comment       *string
	AccountID     *int64
	AccountAmount *Money
}

type IncomeFilter struct {
	DisplayCurrency string
	UserID          *int64
	Category        *IncomeCategory
	From            *time.Time
	To              *time.Time
	Query           string
	Order           string
	Limit           int
	Offset          int
}

type IncomeList struct {
	Display     *OperationListDisplay `json:"display,omitempty"`
	Items       []Income              `json:"items"`
	TotalCount  int                   `json:"total_count"`
	TotalAmount Money                 `json:"total_amount"`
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
