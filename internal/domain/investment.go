package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"time"
)

var (
	ErrHoldingNotFound = errors.New("актив не найден")
	ErrDepositNotFound = errors.New("вклад не найден")
	ErrSaleNotFound    = errors.New("продажа не найдена")
)

// DecimalScale — масштаб количества и цены: 1 единица = 1e-8 (как сатоши).
const DecimalScale = 8

const decimalFactor = 100_000_000

type AssetType string

const (
	CryptoAsset AssetType = "crypto"
	StockAsset  AssetType = "stock"
	FXAsset     AssetType = "fx"
)

func (t AssetType) Valid() bool { return t == CryptoAsset || t == StockAsset }

type Currency string

const (
	RUB Currency = "RUB"
	USD Currency = "USD"
)

func (c Currency) Valid() bool { return c == RUB || c == USD }

// Quantity — количество актива в единицах 1e-8.
type Quantity int64

func (q Quantity) String() string               { return formatDecimal(int64(q)) }
func (q Quantity) MarshalJSON() ([]byte, error) { return []byte(q.String()), nil }

// Price — цена одной единицы актива в единицах 1e-8 валюты.
type Price int64

func (p Price) String() string               { return formatDecimal(int64(p)) }
func (p Price) MarshalJSON() ([]byte, error) { return []byte(p.String()), nil }

func (p *Price) UnmarshalJSON(raw []byte) error {
	value, err := ParseDecimal(strings.Trim(strings.TrimSpace(string(raw)), "\""))
	if err != nil {
		return err
	}
	*p = Price(value)
	return nil
}
func (q *Quantity) UnmarshalJSON(raw []byte) error {
	value, err := ParseDecimal(strings.Trim(strings.TrimSpace(string(raw)), "\""))
	if err != nil {
		return err
	}
	*q = Quantity(value)
	return nil
}

func ParseQuantityJSON(raw json.RawMessage) (Quantity, error) {
	value, err := ParseDecimal(strings.Trim(strings.TrimSpace(string(raw)), "\""))
	if err != nil {
		return 0, fmt.Errorf("%w: некорректное количество", ErrValidation)
	}
	if value <= 0 {
		return 0, fmt.Errorf("%w: количество должно быть больше нуля", ErrValidation)
	}
	return Quantity(value), nil
}

// ParseRateJSON переводит годовую ставку в процентах (16.5) в базисные пункты (1650).
func ParseSignedMoneyJSON(raw json.RawMessage) (Money, error) {
	s := strings.TrimSpace(strings.Trim(strings.TrimSpace(string(raw)), "\""))
	sign := Money(1)
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "−") {
		sign = -1
		s = strings.TrimLeft(s, "-−")
	}
	s = strings.TrimPrefix(s, "+")
	if strings.Trim(s, "0., ") == "" {
		return 0, nil
	}
	value, err := ParseMoney(s)
	if err != nil {
		return 0, err
	}
	return sign * value, nil
}

func ParseRateJSON(raw json.RawMessage) (int, error) {
	value, err := ParseDecimal(strings.TrimSuffix(strings.Trim(strings.TrimSpace(string(raw)), "\""), "%"))
	if err != nil || value <= 0 || value/1_000_000 > 100000 {
		return 0, fmt.Errorf("%w: ставка должна быть от 0.01%% до 1000%%", ErrValidation)
	}
	return int(value / 1_000_000), nil
}

// ParseDecimal переводит десятичную строку (в том числе 1.2e-05) в целое с масштабом 1e-8 без float.
func ParseDecimal(input string) (int64, error) {
	s := strings.ReplaceAll(strings.TrimSpace(input), ",", ".")
	if s == "" || strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%w: некорректное число", ErrValidation)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, fmt.Errorf("%w: некорректное число", ErrValidation)
	}
	r.Mul(r, new(big.Rat).SetInt64(decimalFactor))
	n := new(big.Int).Quo(r.Num(), r.Denom())
	if !n.IsInt64() {
		return 0, fmt.Errorf("%w: число слишком велико", ErrValidation)
	}
	return n.Int64(), nil
}

type FeeRate int64

const maxFeeRate FeeRate = 10 * decimalFactor

func ParseFeePercent(input string) (FeeRate, error) {
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(input), "%"))
	if text == "" {
		return 0, nil
	}
	value, err := ParseDecimal(text)
	if err != nil || !FeeRate(value).Valid() {
		return 0, fmt.Errorf("%w: комиссия должна быть от 0 до 10%%", ErrValidation)
	}
	return FeeRate(value), nil
}

func (r FeeRate) Valid() bool { return r >= 0 && r <= maxFeeRate }

func (r FeeRate) Of(amount Money) Money {
	product := new(big.Int).Mul(big.NewInt(int64(amount)), big.NewInt(int64(r)))
	divisor := big.NewInt(100 * decimalFactor)
	product.Add(product, new(big.Int).Quo(divisor, big.NewInt(2)))
	return Money(product.Quo(product, divisor).Int64())
}

func (r FeeRate) String() string { return strings.ReplaceAll(formatDecimal(int64(r)), ".", ",") + "%" }

func formatDecimal(value int64) string {
	sign := ""
	if value < 0 {
		sign, value = "-", -value
	}
	frac := strings.TrimRight(fmt.Sprintf("%08d", value%decimalFactor), "0")
	if frac == "" {
		return fmt.Sprintf("%s%d", sign, value/decimalFactor)
	}
	return fmt.Sprintf("%s%d.%s", sign, value/decimalFactor, frac)
}

// Value возвращает стоимость количества по цене в копейках/центах с округлением до ближайшего.
func Value(q Quantity, p Price) Money {
	product := new(big.Int).Mul(big.NewInt(int64(q)), big.NewInt(int64(p)))
	divisor := big.NewInt(decimalFactor * decimalFactor / 100)
	product.Add(product, new(big.Int).Quo(divisor, big.NewInt(2)))
	product.Quo(product, divisor)
	if !product.IsInt64() {
		return Money(math.MaxInt64)
	}
	return Money(product.Int64())
}

// QuantityFor возвращает количество, которое можно купить на сумму по цене.
func QuantityFor(cost Money, p Price) Quantity {
	if p <= 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(int64(cost)), big.NewInt(decimalFactor*decimalFactor/100))
	n.Quo(n, big.NewInt(int64(p)))
	if !n.IsInt64() {
		return 0
	}
	return Quantity(n.Int64())
}

// Convert пересчитывает сумму между валютами по ценам одного актива в обеих валютах.
func Convert(amount Money, from, to Price) Money {
	if from <= 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(int64(amount)), big.NewInt(int64(to)))
	n.Add(n, big.NewInt(int64(from)/2))
	n.Quo(n, big.NewInt(int64(from)))
	if !n.IsInt64() {
		return Money(math.MaxInt64)
	}
	return Money(n.Int64())
}

type DailyPrice struct {
	Asset
	Currency Currency
	Day      Date
	Price    Price
}

type DailyPriceRange struct {
	Asset
	Currency    Currency
	First, Last Date
}

func UnitPrice(amount Money, quantity Quantity) Price {
	if amount <= 0 || quantity <= 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(int64(amount)), big.NewInt(decimalFactor*decimalFactor/100))
	n.Add(n, big.NewInt(int64(quantity)/2))
	n.Quo(n, big.NewInt(int64(quantity)))
	if !n.IsInt64() {
		return 0
	}
	return Price(n.Int64())
}

type PortfolioHistory struct {
	TradePrices   map[string]Price `json:"trade_prices,omitempty"`
	CoinMarketCap bool             `json:"coinmarketcap,omitempty"`
	Currency      Currency         `json:"currency"`
	Points        []PortfolioPoint `json:"points"`
	Warning       string           `json:"warning,omitempty"`
}

type PortfolioPoint struct {
	Date     Date  `json:"date"`
	Value    Money `json:"value"`
	Invested Money `json:"invested"`
	Price    Price `json:"price,omitempty"`
	Realized Money `json:"realized"`
	Sold     Money `json:"sold"`
}

type BudgetHistory struct {
	Currency string        `json:"currency"`
	Points   []BudgetPoint `json:"points"`
}

type BudgetPoint struct {
	Date    Date  `json:"date"`
	Income  Money `json:"income"`
	Expense Money `json:"expense"`
	Saved   Money `json:"saved"`
}

func ConvertPrice(price, rate Price) Price {
	return Price(ConvertAt(Money(price), rate))
}

func ConvertAt(amount Money, rate Price) Money {
	return divideRounded(new(big.Int).Mul(big.NewInt(int64(amount)), big.NewInt(int64(rate))), decimalFactor)
}

func divideRounded(n *big.Int, divisor int64) Money {
	half := big.NewInt(divisor / 2)
	if n.Sign() < 0 {
		n.Sub(n, half)
	} else {
		n.Add(n, half)
	}
	n.Quo(n, big.NewInt(divisor))
	switch {
	case n.IsInt64():
		return Money(n.Int64())
	case n.Sign() < 0:
		return Money(math.MinInt64)
	default:
		return Money(math.MaxInt64)
	}
}

type Holding struct {
	ID           int64     `json:"id"`
	UserID       int64     `json:"user_id"`
	AssetType    AssetType `json:"asset_type"`
	Ticker       string    `json:"ticker"`
	Quantity     Quantity  `json:"quantity"`
	Cost         Money     `json:"cost"`
	CostCurrency Currency  `json:"cost_currency"`
	BoughtAt     Date      `json:"bought_at"`
	PreStart     bool      `json:"pre_start"`
	Comment      string    `json:"comment"`
	AccountID    *int64    `json:"account_id"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type CreateHolding struct {
	UserID         int64
	AssetType      AssetType
	Ticker         string
	Quantity       Quantity
	Cost           Money
	CostCurrency   Currency
	BoughtAt       time.Time
	Comment        string
	AllowDuplicate bool
	CurrentValue   Money
	Profit         Money
	DateUnknown    bool
	PreStart       bool
	FeeRate        FeeRate
	// AccountID — счёт, с которого заплачено: nil — выбрать по валюте покупки, 0 — основной.
	AccountID *int64
}

// UpdateHolding: AccountID 0 — перенести на основной счёт.
type UpdateHolding struct {
	Quantity     *Quantity
	Cost         *Money
	CostCurrency *Currency
	BoughtAt     *time.Time
	Comment      *string
	AccountID    *int64
}

type HoldingSale struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	AssetType AssetType `json:"asset_type"`
	Ticker    string    `json:"ticker"`
	Quantity  Quantity  `json:"quantity"`
	Proceeds  Money     `json:"proceeds"`
	Currency  Currency  `json:"currency"`
	SoldAt    Date      `json:"sold_at"`
	Comment   string    `json:"comment"`
	AccountID *int64    `json:"account_id"`
	CreatedAt time.Time `json:"created_at"`
	Basis     Money     `json:"basis"`
	Profit    Money     `json:"profit"`
}

type CreateHoldingSale struct {
	UserID         int64
	AssetType      AssetType
	Ticker         string
	Quantity       Quantity
	Share          Quantity
	Proceeds       Money
	Currency       Currency
	SoldAt         time.Time
	Comment        string
	AllowDuplicate bool
	AccountID      *int64
	FeeRate        FeeRate
}

// HoldingReconciliation — итог сверки количества актива: сколько было и сколько стало по всем покупкам.
type HoldingReconciliation struct {
	AssetType AssetType `json:"asset_type"`
	Ticker    string    `json:"ticker"`
	Before    Quantity  `json:"before"`
	After     Quantity  `json:"after"`
	Lots      int       `json:"lots"`
}

type Asset struct {
	Type   AssetType
	Ticker string
}

type AssetPrice struct {
	Asset
	Currency  Currency
	Price     Price
	UpdatedAt time.Time
}

type Position struct {
	UserID         int64         `json:"user_id"`
	AssetType      AssetType     `json:"asset_type"`
	Ticker         string        `json:"ticker"`
	Quantity       Quantity      `json:"quantity"`
	Cost           Money         `json:"cost"`
	CostCurrency   Currency      `json:"cost_currency"`
	CostRUB        *Money        `json:"cost_rub"`
	Price          *Price        `json:"price"`
	PriceRUB       *Price        `json:"price_rub"`
	Value          *Money        `json:"value"`
	Profit         *Money        `json:"profit"`
	ValueRUB       *Money        `json:"value_rub"`
	PriceUpdatedAt *time.Time    `json:"price_updated_at"`
	Lots           []Holding     `json:"lots"`
	Sales          []HoldingSale `json:"sales"`
	Realized       Money         `json:"realized"`
}

type Portfolio struct {
	CoinMarketCap bool       `json:"coinmarketcap,omitempty"`
	Positions     []Position `json:"positions"`
	Closed        []Position `json:"closed"`
	TotalValueRUB Money      `json:"total_value_rub"`
	Warning       string     `json:"warning,omitempty"`
	StalePrices   bool       `json:"stale_prices,omitempty"`
}

func (p Portfolio) All() []Position {
	return append(append([]Position{}, p.Positions...), p.Closed...)
}

// Opening — деньги на руках к началу учёта. Вклады и активы с датой раньше StartedAt
// считаются уже имевшимися: их стоимость входит в капитал, но из свободных денег не вычитается.
type Opening struct {
	UserID    int64  `json:"user_id"`
	Cash      Money  `json:"cash"`
	StartedAt Date   `json:"started_at"`
	Currency  string `json:"-"`
	// Set — стартовые накопления уже указывали; иначе началом учёта считается дата первого сообщения боту.
	Set bool `json:"-"`
}

// Before сообщает, что дата раньше начала учёта.
func (o Opening) Before(date time.Time) bool {
	return date.Format("2006-01-02") < o.StartedAt.Format("2006-01-02")
}

type Budget struct {
	IncomeAmount       Money         `json:"income_amount"`
	ExpenseAmount      Money         `json:"expense_amount"`
	Saved              Money         `json:"saved"`
	InvestedInAssets   Money         `json:"invested_in_assets"`
	InvestedInCrypto   Money         `json:"invested_in_crypto"`
	InvestedInStocks   Money         `json:"invested_in_stocks"`
	InvestedInDeposits Money         `json:"invested_in_deposits"`
	DepositReturned    Money         `json:"deposit_returned"`
	DepositPaidOut     Money         `json:"deposit_paid_out"`
	AssetsSold         Money         `json:"assets_sold"`
	AssetsResult       Money         `json:"assets_result"`
	FreeCash           Money         `json:"free_cash"`
	HasCrypto          bool          `json:"has_crypto"`
	HasStocks          bool          `json:"has_stocks"`
	HasDeposits        bool          `json:"has_deposits"`
	Warning            string        `json:"warning,omitempty"`
	Moves              []CapitalMove `json:"-"`
}

type CapitalMoveKind string

const (
	MoveStocks   CapitalMoveKind = "stocks"
	MoveCrypto   CapitalMoveKind = "crypto"
	MoveSold     CapitalMoveKind = "sold"
	MoveDeposit  CapitalMoveKind = "deposit"
	MoveInterest CapitalMoveKind = "interest"
	MoveReturned CapitalMoveKind = "returned"
	MoveProfit   CapitalMoveKind = "profit"
	MoveLoss     CapitalMoveKind = "loss"
)

type CapitalMove struct {
	Date             time.Time
	Kind             CapitalMoveKind
	Amount           Money
	OriginalAmount   Money
	OriginalCurrency Currency
	Title            string
}

type NetWorth struct {
	CoinMarketCap      bool   `json:"coinmarketcap,omitempty"`
	OpeningCash        Money  `json:"opening_cash"`
	IncomeAmount       Money  `json:"income_amount"`
	ExpenseAmount      Money  `json:"expense_amount"`
	InvestedInAssets   Money  `json:"invested_in_assets"`
	InvestedInDeposits Money  `json:"invested_in_deposits"`
	DepositReturned    Money  `json:"deposit_returned"`
	DepositPaidOut     Money  `json:"deposit_paid_out"`
	AssetsSold         Money  `json:"assets_sold"`
	Revaluation        Money  `json:"revaluation"`
	FreeCash           Money  `json:"free_cash"`
	AssetsValue        Money  `json:"assets_value"`
	CryptoValue        Money  `json:"crypto_value"`
	StocksValue        Money  `json:"stocks_value"`
	DepositsValue      Money  `json:"deposits_value"`
	DebtsCashShift     Money  `json:"debts_cash_shift"`
	DebtsOwedToMe      Money  `json:"debts_owed_to_me"`
	DebtsIOwe          Money  `json:"debts_i_owe"`
	Total              Money  `json:"total"`
	Warning            string `json:"warning,omitempty"`
	StalePrices        bool   `json:"stale_prices,omitempty"`
}

type Payout string

const (
	PayoutDaily     Payout = "daily"
	PayoutMonthly   Payout = "monthly"
	PayoutQuarterly Payout = "quarterly"
	PayoutYearly    Payout = "yearly"
	PayoutAtEnd     Payout = "end"
)

func (p Payout) Valid() bool {
	return p == PayoutDaily || p == PayoutMonthly || p == PayoutQuarterly || p == PayoutYearly || p == PayoutAtEnd
}

type Deposit struct {
	ID             int64          `json:"id"`
	UserID         int64          `json:"user_id"`
	Bank           string         `json:"bank"`
	Principal      Money          `json:"principal"`
	Currency       string         `json:"currency"`
	RateBP         int            `json:"rate_bp"`
	OpenedAt       Date           `json:"opened_at"`
	TermMonths     *int           `json:"term_months"`
	TermDays       *int           `json:"term_days"`
	Payout         Payout         `json:"payout"`
	Capitalization bool           `json:"capitalization"`
	PreStart       bool           `json:"pre_start"`
	ClosedAt       *Date          `json:"closed_at,omitempty"`
	Comment        string         `json:"comment"`
	AccountID      *int64         `json:"account_id"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	Events         []DepositEvent `json:"events"`
	RemindedOn     *Date          `json:"-"`
	Snoozed        bool           `json:"-"`
}

type CreateDeposit struct {
	UserID         int64
	Bank           string
	Principal      Money
	RateBP         int
	OpenedAt       time.Time
	TermMonths     *int
	TermDays       *int
	Payout         Payout
	Capitalization bool
	Comment        string
	AllowDuplicate bool
	PreStart       bool
	OpenedUnknown  bool
	Currency       string
	MaturityAt     *time.Time
	AccountID      *int64
}

type UpdateDeposit struct {
	Bank           *string
	Principal      *Money
	RateBP         *int
	OpenedAt       *time.Time
	TermMonths     *int
	TermDays       *int
	MaturityAt     *time.Time
	Payout         *Payout
	Capitalization *bool
	PreStart       *bool
	Comment        *string
	Currency       string
	AccountID      *int64
}

type ProlongDeposit struct {
	RateBP         int
	TermMonths     *int
	TermDays       *int
	Payout         *Payout
	Capitalization *bool
}

func (o Opening) Owned(preStart bool, date time.Time) bool {
	return preStart || o.Before(date)
}

type DepositState struct {
	Balance             Money  `json:"balance"`
	PaidInterest        Money  `json:"paid_interest"`
	AccruedInterest     Money  `json:"accrued_interest"`
	NextPayoutAt        *Date  `json:"next_payout_at"`
	MaturityAt          *Date  `json:"maturity_at"`
	ExpectedInterest    *Money `json:"expected_interest"`
	Matured             bool   `json:"matured"`
	Deposited           Money  `json:"deposited"`
	RateBP              int    `json:"rate_bp"`
	capitalizedInterest Money
}

type DepositView struct {
	Deposit
	State    DepositState `json:"state"`
	ValueRUB *Money       `json:"value_rub"`
}

// CurrentRateBP — ставка сейчас с учётом смен ставки; без рассчитанного состояния — ставка при открытии.
func (v DepositView) CurrentRateBP() int {
	if v.State.RateBP > 0 {
		return v.State.RateBP
	}
	return v.RateBP
}

func (d Deposit) periodMonths() int {
	switch d.Payout {
	case PayoutQuarterly:
		return 3
	case PayoutYearly:
		return 12
	case PayoutAtEnd:
		if d.TermMonths != nil {
			return *d.TermMonths
		}
	}
	return 1
}

func (d Deposit) MaturityAt() *time.Time {
	if d.TermDays != nil {
		date := d.OpenedAt.AddDate(0, 0, *d.TermDays)
		return &date
	}
	if d.TermMonths == nil {
		return nil
	}
	date := AddMonths(d.OpenedAt.Time, *d.TermMonths)
	return &date
}

func (d Deposit) StateAt(asOf time.Time) DepositState {
	if d.ClosedAt != nil && asOf.After(d.ClosedAt.Time) {
		asOf = d.ClosedAt.Time
	}
	asOf = time.Date(asOf.Year(), asOf.Month(), asOf.Day(), 0, 0, 0, 0, d.OpenedAt.Location())
	state := d.walk(asOf, nil)
	if maturity := d.MaturityAt(); maturity != nil {
		final := d.walk(*maturity, nil)
		expected := final.capitalizedInterest + final.PaidInterest
		state.ExpectedInterest = &expected
		state.MaturityAt = &Date{*maturity}
	}
	return state
}

func (d Deposit) Payoff(at time.Time) Money {
	return d.payoff(at, d.Payout == PayoutAtEnd)
}

func (d Deposit) ClosingPayout(at time.Time) Money {
	return d.payoff(at, true)
}

func (d Deposit) payoff(at time.Time, includePayout bool) Money {
	state := d.StateAt(at)
	total := state.Balance + state.AccruedInterest
	if includePayout {
		for _, payout := range d.PaidPayouts(at) {
			if payout.Day.Format(DateLayout) == at.Format(DateLayout) {
				total += payout.Amount
			}
		}
	}
	return total
}

func (d Deposit) sortedEvents() []DepositEvent {
	events := append([]DepositEvent(nil), d.Events...)
	sort.SliceStable(events, func(i, j int) bool {
		if !events[i].HappenedAt.Equal(events[j].HappenedAt.Time) {
			return events[i].HappenedAt.Before(events[j].HappenedAt.Time)
		}
		return events[i].ID < events[j].ID
	})
	return events
}

func (d Deposit) PaidPayouts(asOf time.Time) []DepositPayout {
	if d.ClosedAt != nil && asOf.After(d.ClosedAt.Time) {
		asOf = d.ClosedAt.Time
	}
	asOf = time.Date(asOf.Year(), asOf.Month(), asOf.Day(), 0, 0, 0, 0, d.OpenedAt.Location())
	var payouts []DepositPayout
	d.walk(asOf, func(day time.Time, amount Money) {
		payouts = append(payouts, DepositPayout{Day: day, Amount: amount})
	})
	return payouts
}

type DepositPayout struct {
	Day    time.Time
	Amount Money
}

func (d Deposit) walk(asOf time.Time, paid func(time.Time, Money)) DepositState {
	state := DepositState{Balance: d.Principal, Deposited: d.Principal}
	rate := d.RateBP
	capitalize := d.Capitalization
	events := d.sortedEvents()
	next := 0
	apply := func(e DepositEvent) {
		switch e.Kind {
		case DepositTopUp:
			state.Balance += e.Amount
			state.Deposited += e.Amount
		case DepositWithdrawal:
			state.Balance -= e.Amount
			state.Deposited -= e.Amount
		case DepositCorrection:
			state.Balance += e.Amount
		case DepositRateChange:
			rate = e.RateBP
		case DepositCapitalize:
			capitalize = true
		case DepositPayOut:
			capitalize = false
		}
	}
	maturity := d.MaturityAt()
	start := d.OpenedAt.Time
	for k := 1; ; k++ {
		end := AddMonths(d.OpenedAt.Time, k*d.periodMonths())
		if d.Payout == PayoutAtEnd && maturity != nil {
			end = *maturity
		}
		if d.Payout == PayoutDaily {
			end = d.OpenedAt.AddDate(0, 0, k)
		}
		if maturity != nil && end.After(*maturity) {
			end = *maturity
		}
		stop := end.After(asOf)
		until := end
		if stop {
			until = asOf
		}
		pending := new(big.Rat)
		point := start
		for next < len(events) && events[next].HappenedAt.Before(until) {
			at := events[next].HappenedAt.Time
			if at.Before(point) {
				at = point
			}
			pending.Add(pending, interestRat(state.Balance, rate, point, at))
			apply(events[next])
			point = at
			next++
		}
		pending.Add(pending, interestRat(state.Balance, rate, point, until))
		earned := ratMoney(pending)
		if stop {
			for next < len(events) && !events[next].HappenedAt.After(asOf) {
				apply(events[next])
				next++
			}
			state.AccruedInterest = earned
			state.NextPayoutAt = &Date{end}
			state.RateBP = rate
			return state
		}
		if capitalize {
			state.Balance += earned
			state.capitalizedInterest += earned
		} else {
			state.PaidInterest += earned
			if paid != nil && earned != 0 {
				paid(end, earned)
			}
		}
		if maturity != nil && !end.Before(*maturity) {
			for next < len(events) && events[next].HappenedAt.Equal(end) {
				apply(events[next])
				next++
			}
			state.Matured = true
			state.RateBP = rate
			return state
		}
		start = end
	}
}

// interestRat — проценты на сумму за дни [from, to): за дни каждого года делится на число дней в нём.
func interestRat(balance Money, rateBP int, from, to time.Time) *big.Rat {
	total := new(big.Rat)
	for from.Before(to) {
		yearEnd := time.Date(from.Year()+1, 1, 1, 0, 0, 0, 0, from.Location())
		segment := to
		if yearEnd.Before(to) {
			segment = yearEnd
		}
		yearDays := int64(365)
		if days(time.Date(from.Year(), 1, 1, 0, 0, 0, 0, time.UTC), time.Date(from.Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)) == 366 {
			yearDays = 366
		}
		n := new(big.Int).Mul(big.NewInt(int64(balance)), big.NewInt(int64(rateBP)))
		n.Mul(n, big.NewInt(int64(days(from, segment))))
		total.Add(total, new(big.Rat).SetFrac(n, big.NewInt(10000*yearDays)))
		from = segment
	}
	return total
}

// ratMoney отбрасывает доли копейки, как и прежний расчёт по периодам.
func ratMoney(r *big.Rat) Money {
	return Money(new(big.Int).Quo(r.Num(), r.Denom()).Int64())
}

func days(from, to time.Time) int {
	a := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	b := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a) / (24 * time.Hour))
}

func MonthsBetween(from, to time.Time) (int, bool) {
	months := (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
	return months, months > 0 && AddMonths(from, months).Format("2006-01-02") == to.Format("2006-01-02")
}

// AddMonths прибавляет месяцы, не перескакивая в следующий месяц: 31 января + 1 месяц = 28/29 февраля.
func AddMonths(t time.Time, months int) time.Time {
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location()).AddDate(0, months, 0)
	last := first.AddDate(0, 1, -1).Day()
	day := t.Day()
	if day > last {
		day = last
	}
	return time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, t.Location())
}

type DepositEventKind string

const (
	DepositTopUp      DepositEventKind = "topup"
	DepositWithdrawal DepositEventKind = "withdrawal"
	DepositRateChange DepositEventKind = "rate"
	DepositCorrection DepositEventKind = "correction"
	DepositCapitalize DepositEventKind = "capitalize"
	DepositPayOut     DepositEventKind = "pay_out"
)

func (k DepositEventKind) Valid() bool {
	return k == DepositTopUp || k == DepositWithdrawal || k == DepositRateChange || k == DepositCorrection || k == DepositCapitalize || k == DepositPayOut
}

// DepositEvent — операция по вкладу: пополнение и снятие (Amount > 0) двигают деньги между вкладом и счётом,
// смена ставки (RateBP) действует с даты, корректировка (Amount со знаком) подгоняет остаток под банк
// и деньги на счетах не трогает.
type DepositEvent struct {
	ID         int64            `json:"id"`
	DepositID  int64            `json:"deposit_id"`
	Kind       DepositEventKind `json:"kind"`
	Amount     Money            `json:"amount"`
	RateBP     int              `json:"rate_bp"`
	HappenedAt Date             `json:"happened_at"`
	CreatedAt  time.Time        `json:"created_at"`
}

type CreateDepositEvent struct {
	UserID     int64
	DepositID  int64
	RequestKey string
	Kind       DepositEventKind
	Amount     Money
	RateBP     int
	HappenedAt time.Time
}

// DepositReconciliation — сверка остатка вклада с банком: Difference записана корректировкой вклада.
type DepositReconciliation struct {
	DepositID  int64  `json:"deposit_id"`
	Bank       string `json:"bank"`
	Currency   string `json:"currency"`
	Before     Money  `json:"before"`
	After      Money  `json:"after"`
	Difference Money  `json:"difference"`
}
