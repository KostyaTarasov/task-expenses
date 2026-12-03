package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	ErrNotFound       = errors.New("расход не найден")
	ErrIncomeNotFound = errors.New("доход не найден")
	ErrValidation     = errors.New("ошибка проверки данных")
	ErrDuplicate      = errors.New("такая же запись только что добавлена")
	ErrUnauthorized   = errors.New("требуется вход")
	ErrForbidden      = errors.New("нет доступа")
)

type Category string

const (
	Food           Category = "продукты"
	Transport      Category = "транспорт"
	FastFood       Category = "фастфуд и перекусы"
	Cafes          Category = "кафе и рестораны"
	Health         Category = "здоровье и аптека"
	Personal       Category = "личное"
	Entertainment  Category = "развлечения"
	Cigarettes     Category = "сигареты"
	Beauty         Category = "красота и уход"
	Telecom        Category = "связь и интернет"
	Subscriptions  Category = "подписки"
	Gifts          Category = "подарки"
	Clothes        Category = "одежда и обувь"
	Other          Category = "прочее и непредвиденное"
	Housing        Category = "жильё и ЖКХ"
	Shopping       Category = "покупки и хотелки"
	Taxes          Category = "налоги"
	Electronics    Category = "техника"
	Travel         Category = "путешествия"
	Car            Category = "автомобиль"
	BusinessGoods  Category = "бизнес: закупка"
	BusinessAds    Category = "бизнес: реклама и услуги"
	TransferFees   Category = "комиссии переводов"
	CreditCategory Category = "кредиты"
	// BalanceCorrection — разница при сверке остатка счёта: деньги ушли, но трата не записана.
	BalanceCorrection Category = "корректировка остатка"
)

var Categories = []Category{
	Food, Transport, FastFood, Cafes, Health, Personal, Entertainment, Cigarettes, Beauty, Telecom, Subscriptions, Gifts, Clothes,
	Other, Housing, Shopping, Taxes, Electronics, Travel, Car, BusinessGoods, BusinessAds, TransferFees,
	CreditCategory, BalanceCorrection,
}

func (c Category) Business() bool { return c == BusinessGoods || c == BusinessAds }

const AssetLoss Category = "убыток от продажи активов"

func (c Category) Valid() bool {
	for _, allowed := range Categories {
		if c == allowed {
			return true
		}
	}
	return false
}

type Money int64

func (m Money) Valid() bool { return m > 0 }
func (m Money) String() string {
	sign := ""
	value := int64(m)
	if value < 0 {
		sign, value = "-", -value
	}
	return fmt.Sprintf("%s%d.%02d", sign, value/100, value%100)
}
func (m Money) MarshalJSON() ([]byte, error) { return []byte(m.String()), nil }
func (m *Money) UnmarshalJSON(raw []byte) error {
	value, err := ParseSignedMoneyJSON(raw)
	if err != nil {
		return err
	}
	*m = value
	return nil
}

func ParseMoney(input string) (Money, error) {
	s := strings.TrimSpace(strings.ToLower(input))
	s = strings.TrimSuffix(s, "₽")
	for _, suffix := range []string{"рублей", "рубля", "руб", "р."} {
		s = strings.TrimSpace(strings.TrimSuffix(s, suffix))
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	multiplier := int64(1)
	if strings.HasSuffix(s, "к") || strings.HasSuffix(s, "k") {
		multiplier = 1000
		s = strings.TrimSuffix(strings.TrimSuffix(s, "к"), "k")
	}
	if strings.Count(s, ",") > 0 && strings.Count(s, ".") > 0 {
		s = strings.ReplaceAll(s, ",", "")
	} else {
		s = strings.ReplaceAll(s, ",", ".")
	}
	if strings.Count(s, ".") > 1 || s == "" {
		return 0, fmt.Errorf("%w: некорректная сумма", ErrValidation)
	}
	// ParseInt принимает знак, поэтому «-0,50» превращалось в 0,50: знак и прочие символы отсекаются здесь.
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%w: сумма должна быть положительной", ErrValidation)
	}
	if strings.Trim(s, "0123456789.") != "" {
		return 0, fmt.Errorf("%w: некорректная сумма", ErrValidation)
	}
	parts := strings.SplitN(s, ".", 2)
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole < 0 {
		return 0, fmt.Errorf("%w: сумма должна быть положительной", ErrValidation)
	}
	frac := ""
	if len(parts) == 2 {
		frac = parts[1]
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("%w: сумма может содержать не более двух знаков после запятой", ErrValidation)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	kopecks := int64(0)
	if frac != "" {
		kopecks, err = strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%w: некорректная сумма", ErrValidation)
		}
	}
	if whole > math.MaxInt64/100 || whole*100 > math.MaxInt64-kopecks || whole*100+kopecks > math.MaxInt64/multiplier {
		return 0, fmt.Errorf("%w: сумма слишком велика", ErrValidation)
	}
	amount := Money((whole*100 + kopecks) * multiplier)
	if !amount.Valid() {
		return 0, fmt.Errorf("%w: сумма должна быть больше нуля", ErrValidation)
	}
	return amount, nil
}

func ParseMoneyJSON(raw json.RawMessage) (Money, error) {
	s := strings.Trim(strings.TrimSpace(string(raw)), "\"")
	return ParseMoney(s)
}

func ParseMoneyOrZeroJSON(raw json.RawMessage) (Money, error) {
	s := strings.Trim(strings.TrimSpace(string(raw)), "\"")
	if strings.Trim(s, "0., ₽") == "" {
		return 0, nil
	}
	return ParseMoney(s)
}

type User struct {
	TelegramID int64     `json:"telegram_id"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"created_at"`
}

type OperationSource struct {
	Amount   Money  `json:"amount"`
	Currency string `json:"currency"`
	Rate     Price  `json:"rate"`
	Date     Date   `json:"date"`
}

type Expense struct {
	Display       *OperationDisplay `json:"display,omitempty"`
	Source        *OperationSource  `json:"source,omitempty"`
	ID            int64             `json:"id"`
	UserID        int64             `json:"user_id"`
	Amount        Money             `json:"amount"`
	Category      Category          `json:"category"`
	SpentAt       Date              `json:"spent_at"`
	Comment       string            `json:"comment"`
	AccountID     *int64            `json:"account_id"`
	AccountAmount *Money            `json:"account_amount"`
	TransferID    *int64            `json:"transfer_id"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

// CreateExpense: AccountID nil — счёт выбирается сам (единственный счёт в валюте суммы, иначе основной),
// 0 — основной счёт. AccountAmount заполняет сервис.
type CreateExpense struct {
	Source *OperationSource

	UserID         int64
	Amount         Money
	Category       Category
	SpentAt        time.Time
	Comment        string
	Currency       string
	AccountID      *int64
	AccountAmount  Money
	AllowDuplicate bool
}

// UpdateExpense: AccountID 0 — перенести на основной счёт. AccountAmount заполняет сервис.
type UpdateExpense struct {
	Source *OperationSource

	Amount        *Money
	Currency      string
	Category      *Category
	SpentAt       *time.Time
	Comment       *string
	AccountID     *int64
	AccountAmount *Money
}

type ExpenseFilter struct {
	DisplayCurrency string
	UserID          *int64
	Category        *Category
	From            *time.Time
	To              *time.Time
	Query           string
	Order           string
	Limit           int
	Offset          int
}

type ExpenseList struct {
	Display     *OperationListDisplay `json:"display,omitempty"`
	Items       []Expense             `json:"items"`
	TotalCount  int                   `json:"total_count"`
	TotalAmount Money                 `json:"total_amount"`
}

type Viewer struct {
	UserID   int64  `json:"user_id"`
	Admin    bool   `json:"admin"`
	Language string `json:"language"`
}
