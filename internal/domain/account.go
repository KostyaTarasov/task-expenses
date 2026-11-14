package domain

import (
	"errors"
	"math"
	"math/big"
	"time"
)

var (
	ErrAccountNotFound  = errors.New("счёт не найден")
	ErrTransferNotFound = errors.New("перевод не найден")
)

// MainAccountName — основной рублёвый счёт есть у каждого пользователя и в таблице счетов не хранится:
// на нём учитываются операции без счёта, а его остаток — свободные деньги за вычетом остальных счетов.
const MainAccountName = "Основной"

// Account — счёт пользователя. ID 0 — основной рублёвый счёт. Стартовый остаток по умолчанию
// перенесён с основного счёта (эти деньги уже есть в учёте); OpeningUntracked — новые деньги,
// которые прибавляются к стартовым накоплениям.
type Account struct {
	ID               int64     `json:"id"`
	UserID           int64     `json:"user_id"`
	Name             string    `json:"name"`
	Currency         string    `json:"currency"`
	OpeningBalance   Money     `json:"opening_balance"`
	OpeningRUB       Money     `json:"-"`
	OpeningUntracked bool      `json:"opening_untracked"`
	OpenedAt         Date      `json:"opened_at"`
	Archived         bool      `json:"archived"`
	CreatedAt        time.Time `json:"created_at"`
	SavingsTarget    *Money    `json:"savings_target,omitempty"`
}

func (a Account) Main() bool { return a.ID == 0 }

func MainAccount(userID int64) Account {
	return Account{UserID: userID, Name: MainAccountName, Currency: "RUB"}
}

type CreateAccount struct {
	UserID           int64
	Name             string
	Currency         string
	OpeningBalance   Money
	OpeningRUB       Money
	OpeningUntracked bool
	OpenedAt         time.Time
}

type UpdateAccount struct {
	Name             *string
	OpeningBalance   *Money
	OpeningRUB       *Money
	OpeningUntracked *bool
	OpenedAt         *time.Time
	Archived         *bool
}

type InputCurrency struct {
	Code      string
	AccountID *int64
	Pending   bool
}

// AccountTotals — счёт с суммами операций в валюте счёта и в рублях по курсу ЦБ на день каждой операции.
type AccountTotals struct {
	Account
	Incomes         Money
	IncomesRUB      Money
	Expenses        Money
	ExpensesRUB     Money
	TransfersIn     Money
	TransfersInRUB  Money
	TransfersOut    Money
	TransfersOutRUB Money
}

// Balance — остаток в валюте счёта.
func (t AccountTotals) Balance() Money {
	return t.OpeningBalance + t.Incomes - t.Expenses + t.TransfersIn - t.TransfersOut
}

// BookedRUB — остаток в рублях по курсу ЦБ на день каждой операции: столько счёт весит в свободных
// деньгах без переоценки.
func (t AccountTotals) BookedRUB() Money {
	return t.OpeningRUB + t.IncomesRUB - t.ExpensesRUB + t.TransfersInRUB - t.TransfersOutRUB
}

// AccountBalance — остаток счёта: Balance в валюте счёта, BookedRUB — в рублях по курсу на дни операций,
// ValueRUB — по курсу ЦБ на сегодня (nil, если курса нет).
type AccountBalance struct {
	Account
	Balance   Money  `json:"balance"`
	BookedRUB Money  `json:"booked_rub"`
	ValueRUB  *Money `json:"value_rub"`
}

type AccountList struct {
	Items    []AccountBalance `json:"items"`
	TotalRUB Money            `json:"total_rub"`
	Warning  string           `json:"warning,omitempty"`
}

// Transfer — перевод между счетами: со счёта списано Amount + Fee, на счёт пришло Received.
// FromRUB и ToRUB — обе стороны по курсу ЦБ на день перевода; Loss = FromRUB − ToRUB записана расходом
// «комиссии переводов» (или доходом, если обмен вышел выгоднее курса ЦБ).
type Transfer struct {
	ID            int64     `json:"id"`
	UserID        int64     `json:"user_id"`
	FromAccountID *int64    `json:"from_account_id"`
	FromName      string    `json:"from_name"`
	FromCurrency  string    `json:"from_currency"`
	ToAccountID   *int64    `json:"to_account_id"`
	ToName        string    `json:"to_name"`
	ToCurrency    string    `json:"to_currency"`
	Amount        Money     `json:"amount"`
	Fee           Money     `json:"fee"`
	Received      Money     `json:"received"`
	Rate          *Price    `json:"rate"`
	FromRUB       Money     `json:"from_rub"`
	ToRUB         Money     `json:"to_rub"`
	Loss          Money     `json:"loss"`
	MadeAt        Date      `json:"made_at"`
	Comment       string    `json:"comment"`
	CreatedAt     time.Time `json:"created_at"`
}

// CreateTransfer: счёт 0 — основной. Received 0 — посчитать из Amount по курсу обмена Rate;
// для счетов в одной валюте без Received пришло столько же, сколько отправлено.
type CreateTransfer struct {
	IdempotencyKey string
	UserID         int64
	FromAccountID  int64
	ToAccountID    int64
	Amount         Money
	Fee            Money
	Received       Money
	Rate           Price
	MadeAt         time.Time
	Comment        string
}

// NewTransfer — проверенный перевод вместе с расходом или доходом на курсовую разницу.
type NewTransfer struct {
	RequestHash string
	CreateTransfer
	FromRUB Money
	ToRUB   Money
	Expense *CreateExpense
	Income  *CreateIncome
}

type TransferResult struct {
	Transfer Transfer `json:"transfer"`
	Expense  *Expense `json:"expense"`
	Income   *Income  `json:"income"`
}

type TransferFilter struct {
	UserID *int64
	Limit  int
	Offset int
}

type TransferList struct {
	Items      []Transfer `json:"items"`
	TotalCount int        `json:"total_count"`
}

// ConvertBack переводит рубли в валюту по курсу (рублей за единицу) с округлением до ближайшего.
func ConvertBack(amount Money, rate Price) Money {
	if rate <= 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(int64(amount)), big.NewInt(decimalFactor))
	n.Add(n, big.NewInt(int64(rate)/2))
	n.Quo(n, big.NewInt(int64(rate)))
	if !n.IsInt64() {
		return Money(math.MaxInt64)
	}
	return Money(n.Int64())
}

// Closer сообщает, что a ближе к target, чем b, в разах: max(a,t)/min(a,t) < max(b,t)/min(b,t).
func Closer(a, b, target Money) bool {
	if target <= 0 || a <= 0 {
		return false
	}
	if b <= 0 {
		return true
	}
	ratio := func(x Money) (*big.Int, *big.Int) {
		if x > target {
			return big.NewInt(int64(x)), big.NewInt(int64(target))
		}
		return big.NewInt(int64(target)), big.NewInt(int64(x))
	}
	aNum, aDen := ratio(a)
	bNum, bDen := ratio(b)
	return new(big.Int).Mul(aNum, bDen).Cmp(new(big.Int).Mul(bNum, aDen)) < 0
}

// ReconcileAccount — сверка остатка: Account — счёт с расчётным остатком, Actual — фактический остаток
// в валюте счёта. FixOpening — разница была ошибкой стартового остатка, а не неучтёнными тратами или доходами.
type ReconcileAccount struct {
	UserID     int64
	Account    AccountBalance
	Actual     Money
	FixOpening bool
}

// Reconciliation — итог сверки: разница записана расходом или доходом «корректировка остатка»
// либо исправлен стартовый остаток счёта.
type Reconciliation struct {
	AccountID    int64    `json:"account_id"`
	Name         string   `json:"name"`
	Currency     string   `json:"currency"`
	Before       Money    `json:"before"`
	After        Money    `json:"after"`
	Difference   Money    `json:"difference"`
	Expense      *Expense `json:"expense"`
	Income       *Income  `json:"income"`
	OpeningFixed bool     `json:"opening_fixed"`
}
