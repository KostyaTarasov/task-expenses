package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxDebtComment — наибольшая длина комментария долга в символах.
const MaxDebtComment = 500

var (
	ErrDebtNotFound          = errors.New("долг не найден")
	ErrPaymentNotFound       = errors.New("возврат долга не найден")
	ErrInviteNotFound        = errors.New("приглашение не найдено или уже неактуально")
	ErrDebtOverpaid          = errors.New("возврат больше остатка долга")
	ErrDebtBelowRepaid       = errors.New("сумма долга меньше уже возвращённого")
	ErrAlreadyInvited        = errors.New("запрос этому человеку уже отправлен и ждёт ответа")
	ErrInviteRecipientLocked = fmt.Errorf("%w: получатель уже выбран — сначала отмени текущее приглашение в разделе «Долги»", ErrValidation)
	ErrUnreachable           = errors.New("пользователь недоступен в Telegram")
	ErrSettlementNotFound    = errors.New("предложение изменить долги не найдено или уже обработано")
	ErrSettlementPending     = errors.New("по этим долгам уже ждёт ответа другое предложение")
	ErrSettlementStale       = errors.New("долги изменились после отправки предложения; предложи заново")
	ErrSavedButUndelivered   = errors.New("действие сохранено, но уведомление не доставлено")
	ErrDebtChanged           = fmt.Errorf("%w: долг изменился — открой его ещё раз, проверь условия и повтори действие", ErrValidation)
)

type DebtDirection string

const (
	OwedToMe DebtDirection = "owed_to_me"
	IOwe     DebtDirection = "i_owe"
)

func (d DebtDirection) Valid() bool { return d == OwedToMe || d == IOwe }

type DebtStatus string

const (
	DebtPersonal  DebtStatus = "personal"
	DebtPending   DebtStatus = "pending"
	DebtConfirmed DebtStatus = "confirmed"
	DebtDeclined  DebtStatus = "rejected"
)

func DebtParties(userID int64, direction DebtDirection) (creditor, debtor *int64) {
	if direction == IOwe {
		return nil, &userID
	}
	return &userID, nil
}

type Debt struct {
	ID                   int64                  `json:"id"`
	CreatedBy            int64                  `json:"-"`
	CreatorName          string                 `json:"-"`
	PartnerName          string                 `json:"-"`
	PartnerLabel         string                 `json:"-"`
	SettlementID         *int64                 `json:"-"`
	AnonymizedSettlement bool                   `json:"-"`
	SettlementRequest    *DebtSettlementRequest `json:"settlement_request,omitempty"`
	InviteeName          string                 `json:"-"`
	CreditorID           *int64                 `json:"-"`
	DebtorID             *int64                 `json:"-"`
	CreditorAccountID    *int64                 `json:"-"`
	DebtorAccountID      *int64                 `json:"-"`
	ReceiptExpenseID     int64                  `json:"-"`
	// MoneyAccountID — счёт смотрящей стороны, через который прошли деньги долга и возвратов; nil — основной.
	MoneyAccountID  *int64           `json:"money_account_id"`
	DebtorPaidFor   bool             `json:"-"`
	InviteeID       *int64           `json:"-"`
	InviteUntil     *time.Time       `json:"-"`
	InviteExpired   bool             `json:"-"`
	Status          DebtStatus       `json:"status"`
	Direction       DebtDirection    `json:"direction"`
	Counterparty    string           `json:"counterparty"`
	Account         string           `json:"account,omitempty"`
	Currency        string           `json:"currency"`
	Amount          Money            `json:"amount"`
	Repaid          Money            `json:"repaid"`
	Unconfirmed     Money            `json:"awaiting_confirmation"`
	Remaining       Money            `json:"remaining"`
	RemainingRUB    *Money           `json:"remaining_rub,omitempty"`
	RUBEstimateDate *Date            `json:"rub_estimate_date,omitempty"`
	LentAt          Date             `json:"lent_at"`
	DueAt           *Date            `json:"due_at"`
	Comment         string           `json:"comment"`
	Payments        []DebtPayment    `json:"payments"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
	PayTo           []PaymentDetails `json:"-"`
	Anonymized      bool             `json:"anonymized,omitempty"`
}

type PaymentDetails struct {
	ID     int64
	Bank   string
	Number string
}

func (d Debt) ViewedBy(userID int64) Debt {
	d.Anonymized = d.HasDeletedParty()
	creatorLent := d.CreditorID != nil && *d.CreditorID == d.CreatedBy
	d.Direction = IOwe
	if creatorLent == (userID == d.CreatedBy) {
		d.Direction = OwedToMe
	}
	d.MoneyAccountID = d.SideAccount(userID)
	d.Account = ""
	if userID == d.CreatedBy {
		d.Account = d.InviteeName
		if d.Status == DebtConfirmed {
			d.Account = d.PartnerName
		}
	} else if d.PartnerLabel != "" {
		d.Counterparty, d.Account = d.PartnerLabel, d.CreatorName
	} else if d.CreatorName != "" {
		d.Counterparty = d.CreatorName
	}
	if d.Payments == nil {
		d.Payments = []DebtPayment{}
	}
	d.Repaid, d.Unconfirmed = 0, 0
	for i, payment := range d.Payments {
		d.Payments[i].Currency = d.Currency
		if payment.Confirmed {
			d.Repaid += payment.Amount
		} else {
			d.Unconfirmed += payment.Amount
		}
	}
	d.Remaining = d.Amount - d.Repaid
	return d
}

// Awaiting — долг отправлен второй стороне и ждёт её подтверждения; до подтверждения он не входит в долги и суммы.
func (d Debt) Awaiting(now time.Time) bool {
	return d.Status == DebtPending || d.Status == DebtPersonal && d.InviteUntil != nil && now.Before(*d.InviteUntil)
}

func (d Debt) Creditor(userID int64) bool { return d.CreditorID != nil && *d.CreditorID == userID }

func (d Debt) HasDeletedParty() bool {
	return d.Status == DebtConfirmed && (d.CreditorID == nil) != (d.DebtorID == nil)
}

func (d Debt) FromSettlement() bool { return d.SettlementID != nil || d.AnonymizedSettlement }

// SideAccount — счёт стороны пользователя; у личного долга создатель — единственная сторона.
func (d Debt) SideAccount(userID int64) *int64 {
	switch {
	case d.Creditor(userID):
		return d.CreditorAccountID
	case d.Debtor(userID):
		return d.DebtorAccountID
	}
	return nil
}

func (d Debt) Debtor(userID int64) bool { return d.DebtorID != nil && *d.DebtorID == userID }

func (d Debt) Other(userID int64) int64 {
	switch {
	case d.Creditor(userID) && d.DebtorID != nil:
		return *d.DebtorID
	case d.Debtor(userID) && d.CreditorID != nil:
		return *d.CreditorID
	}
	return 0
}

type DebtPayment struct {
	ID                   int64     `json:"id"`
	DebtID               int64     `json:"debt_id"`
	SettlementID         *int64    `json:"-"`
	AnonymizedSettlement bool      `json:"-"`
	CreatedBy            int64     `json:"-"`
	Amount               Money     `json:"amount"`
	Currency             string    `json:"currency"`
	Confirmed            bool      `json:"confirmed"`
	PaidAt               Date      `json:"paid_at"`
	Comment              string    `json:"comment"`
	CreatedAt            time.Time `json:"created_at"`
}

func (p DebtPayment) FromSettlement() bool { return p.SettlementID != nil || p.AnonymizedSettlement }

type CreateDebt struct {
	UserID         int64
	Direction      DebtDirection
	Counterparty   string
	Amount         Money
	Currency       string
	LentAt         time.Time
	DueAt          *time.Time
	Comment        string
	AllowDuplicate bool
	// AccountID — счёт, через который прошли деньги: nil — выбрать по валюте долга, 0 — основной.
	AccountID *int64
}

type UpdateDebt struct {
	Expected         *Debt
	CancelInvite     bool
	Counterparty     *string
	PartnerLabel     *string
	Amount           *Money
	Currency         string
	LentAt           *time.Time
	DueAt            *time.Time
	Comment          *string
	AccountID        *int64
	ReceiptExpenseID int64
	Status           DebtStatus
}

type CreateDebtPayment struct {
	UserID         int64
	DebtID         int64
	Amount         Money
	Currency       string
	PaidAt         time.Time
	Comment        string
	Confirmed      bool
	AllowDuplicate bool
	// Status — как в UpdateDebt: возврат записывается, только пока у долга этот статус.
	Status DebtStatus
}

type DebtInvite struct {
	Expected  *Debt
	InviteeID *int64
	Hash      string
	ExpiresAt time.Time
	Fresh     bool
}

type DebtPartner struct {
	UserID int64
	Name   string
	Label  string
	LastAt time.Time
}

type InviteEvent string

const (
	InviteSent     InviteEvent = "sent"
	InviteRejected InviteEvent = "rejected"
	InviteReminded InviteEvent = "reminded"
)

type InviteEventFilter struct {
	CreatorID int64
	InviteeID *int64
	Event     InviteEvent
	Since     time.Time
}

type DebtFilter struct {
	UserID         int64
	IncludeClosed  bool
	IncludeSettled bool
}

type DebtList struct {
	Items              []Debt                  `json:"items"`
	Invites            []Debt                  `json:"invites"`
	Outgoing           []Debt                  `json:"outgoing"`
	Unsent             []Debt                  `json:"unsent"`
	Settlements        []DebtSettlement        `json:"settlements"`
	SettlementRequests []DebtSettlementRequest `json:"settlement_requests"`
	OwedToMe           Money                   `json:"owed_to_me_rub"`
	IOwe               Money                   `json:"i_owe_rub"`
	Warning            string                  `json:"warning,omitempty"`
}

type DebtSettlement struct {
	Counterparty string `json:"counterparty"`
	OwedToMeRUB  Money  `json:"owed_to_me_rub"`
	IOweRUB      Money  `json:"i_owe_rub"`
	NetRUB       Money  `json:"net_rub"`
	CanPropose   bool   `json:"can_propose"`
	AnchorDebtID int64  `json:"-"`
	OtherUserID  int64  `json:"-"`
}

type DebtSettlementItem struct {
	DebtID            int64 `json:"-"`
	RemainingSnapshot Money `json:"-"`
	OffsetAmount      Money `json:"-"`
}

const (
	SettlementNet      = "net"
	SettlementBalance  = "balance"
	SettlementIncrease = "increase"
)

type DebtSettlementRequest struct {
	ID                  int64                `json:"id"`
	Kind                string               `json:"kind"`
	Counterparty        string               `json:"counterparty"`
	NetRUB              Money                `json:"net_rub"`
	AdditionalAmount    Money                `json:"additional_amount,omitempty"`
	AdditionalDirection DebtDirection        `json:"additional_direction,omitempty"`
	Currency            string               `json:"currency,omitempty"`
	ResidualAmount      Money                `json:"residual_amount,omitempty"`
	ResidualCurrency    string               `json:"residual_currency,omitempty"`
	ResidualDirection   DebtDirection        `json:"residual_direction,omitempty"`
	DebtCount           int                  `json:"debt_count"`
	Incoming            bool                 `json:"incoming"`
	Status              string               `json:"status"`
	RateDate            Date                 `json:"rate_date"`
	CreatedAt           time.Time            `json:"created_at"`
	CreatorID           int64                `json:"-"`
	CounterpartyID      int64                `json:"-"`
	CreatorName         string               `json:"-"`
	CounterpartyName    string               `json:"-"`
	TargetDebtID        int64                `json:"-"`
	DebtAmountSnapshot  Money                `json:"-"`
	Comment             string               `json:"comment,omitempty"`
	Items               []DebtSettlementItem `json:"-"`
	// Debts — объединяемые долги глазами получателя предложения: по ним в сообщении видно, что именно объединится.
	Debts []Debt `json:"-"`
}

func (r DebtSettlementRequest) Residual() (creditor, debtor int64, amount Money, currency string, ok bool) {
	ok = r.Kind == SettlementBalance && r.ResidualAmount != 0 ||
		r.Kind == SettlementNet && (r.ResidualCurrency != "" && r.ResidualAmount != 0 || r.ResidualCurrency == "" && r.NetRUB != 0)
	if !ok {
		return 0, 0, 0, "", false
	}
	creditor, debtor, amount, currency = r.CreatorID, r.CounterpartyID, r.NetRUB, "RUB"
	if r.Kind == SettlementBalance || r.ResidualCurrency != "" {
		amount, currency = r.ResidualAmount, r.ResidualCurrency
		if r.ResidualDirection == IOwe {
			creditor, debtor = debtor, creditor
		}
	} else if amount < 0 {
		creditor, debtor, amount = debtor, creditor, -amount
	}
	return creditor, debtor, amount, currency, true
}

func (r DebtSettlementRequest) ViewedBy(userID int64) DebtSettlementRequest {
	r.Incoming = userID == r.CounterpartyID
	if r.Incoming {
		r.Counterparty, r.NetRUB = r.CreatorName, -r.NetRUB
		switch r.AdditionalDirection {
		case OwedToMe:
			r.AdditionalDirection = IOwe
		case IOwe:
			r.AdditionalDirection = OwedToMe
		}
		switch r.ResidualDirection {
		case OwedToMe:
			r.ResidualDirection = IOwe
		case IOwe:
			r.ResidualDirection = OwedToMe
		}
	} else {
		r.Counterparty = r.CounterpartyName
	}
	return r
}

// DebtBalance: Flows — движение денег по долгам пользователя с начала учёта, по одному на долг;
// их сумма в рублях равна CashShift.
type DebtBalance struct {
	OwedToMe  Money
	IOwe      Money
	CashShift Money
	Flows     []DebtFlow
	Warning   string
}

// DebtFlow — сколько денег пришло (плюс) или ушло (минус) по долгу через счёт AccountID (nil — основной):
// Amount в валюте долга, RUB — по курсу ЦБ на сегодня, как в CashShift.
type DebtFlow struct {
	AccountID *int64
	Amount    Money
	Currency  string
	RUB       Money
}

type DebtEventKind string

const (
	DebtInvited        DebtEventKind = "invited"
	DebtAccepted       DebtEventKind = "accepted"
	DebtRejected       DebtEventKind = "rejected"
	DebtChanged        DebtEventKind = "changed"
	DebtForgiven       DebtEventKind = "forgiven"
	PaymentAdded       DebtEventKind = "payment_added"
	PaymentProposed    DebtEventKind = "payment_proposed"
	PaymentConfirmed   DebtEventKind = "payment_confirmed"
	PaymentRejected    DebtEventKind = "payment_rejected"
	PaymentRemoved     DebtEventKind = "payment_removed"
	DebtDue            DebtEventKind = "due"
	DebtOverdue        DebtEventKind = "overdue"
	SettlementProposed DebtEventKind = "settlement_proposed"
	SettlementAccepted DebtEventKind = "settlement_accepted"
	SettlementRejected DebtEventKind = "settlement_rejected"
)

type DebtEvent struct {
	Kind                DebtEventKind
	Debt                Debt
	Payment             *DebtPayment
	Settlement          *DebtSettlementRequest
	NeedsPaymentDetails bool
	// Parts — один возврат сразу по нескольким долгам: по событию на долг, человеку уходит одно сообщение.
	Parts []DebtEvent
}

// RepayAll — возврат человеку сразу по нескольким долгам: сумма гасит его долги от старых к новым.
// DebtID — любой из этих долгов, по нему находится человек; Amount 0 — весь остаток.
type RepayAll struct {
	UserID         int64
	DebtID         int64
	Amount         Money
	Currency       string
	PaidAt         time.Time
	Comment        string
	AllowDuplicate bool
}

type RepayAllResult struct {
	Counterparty         string        `json:"counterparty"`
	Amount               Money         `json:"amount"`
	Currency             string        `json:"currency"`
	Left                 Money         `json:"left"`
	AwaitingConfirmation bool          `json:"awaiting_confirmation"`
	Payments             []DebtPayment `json:"payments"`
	Debts                []Debt        `json:"debts"`
}

// AppendComment дописывает к комментарию долга заметку о добавке: «за чизкейк; + 9 ₾ за такси». Каждая
// добавка — отдельные деньги, поэтому одинаковые заметки не склеиваются; результат не длиннее MaxDebtComment.
func AppendComment(current, note string) string {
	current, note = strings.TrimSpace(current), strings.TrimSpace(note)
	if note == "" {
		return current
	}
	if current == "" {
		return note
	}
	merged := []rune(current + "; " + note)
	if len(merged) > MaxDebtComment {
		return current
	}
	return string(merged)
}

// SettlementResidualComment — начало пометки долга, оставшегося после объединения встречных долгов.
const SettlementResidualComment = "🧮 объединено из нескольких долгов"

var moneySigns = map[string]string{"RUB": "₽", "USD": "$", "EUR": "€", "GEL": "₾"}

// MoneyText — сумма для людей: «22,31 ₾», «9 ₾», «1 500 ₽».
func MoneyText(m Money, currency string) string {
	value := int64(m)
	minus := ""
	if value < 0 {
		minus, value = "−", -value
	}
	digits := strconv.FormatInt(value/100, 10)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + " " + digits[i:]
	}
	if value%100 != 0 {
		digits += fmt.Sprintf(",%02d", value%100)
	}
	sign := moneySigns[currency]
	if sign == "" {
		sign = currency
	}
	return minus + digits + " " + sign
}

// SettlementPart — часть объединяемых долгов. Plus — долг в ту же сторону, что итог, иначе он вычитается.
type SettlementPart struct {
	Amount   Money
	Currency string
	Comment  string
	Plus     bool
}

// SettlementComment — пометка объединённого долга с его составом:
// «🧮 объединено: 22,31 ₾ + 16,25 ₾ за чизкейк − 5,33 ₾ за такси до квиза». Длинный состав обрезается.
func SettlementComment(parts []SettlementPart) string {
	sort.SliceStable(parts, func(i, j int) bool { return parts[i].Plus && !parts[j].Plus })
	text := "🧮 объединено:"
	for i, part := range parts {
		amount := MoneyText(part.Amount, part.Currency)
		item, short := amount, amount
		comment := strings.TrimSpace(part.Comment)
		if strings.HasPrefix(comment, "🧮") {
			short += " (объединённый)"
			item = short
			if inner := strings.TrimSpace(strings.TrimPrefix(comment, "🧮 объединено:")); inner != "" && !strings.HasPrefix(inner, "🧮") {
				item = amount + " (" + inner + ")"
			}
		} else if comment != "" {
			item += " " + comment
			short = item
		}
		prefix := " "
		switch {
		case !part.Plus:
			prefix = " − "
		case i > 0:
			prefix = " + "
		}
		if len([]rune(text+prefix+item)) > MaxDebtComment-20 {
			item = short
		}
		if len([]rune(text+prefix+item)) > MaxDebtComment-20 {
			return flatSettlementComment(text + fmt.Sprintf(" … и ещё %d", len(parts)-i))
		}
		text += prefix + item
	}
	if len(parts) == 0 {
		return SettlementResidualComment
	}
	return flatSettlementComment(text)
}

func flatSettlementComment(text string) string {
	flat := SettlementCommentLines(text)
	if flat == "" {
		return text
	}
	return "🧮 объединено: " + strings.TrimPrefix(strings.ReplaceAll(flat, "\n", " "), "+ ")
}

var settlementAmount = regexp.MustCompile(`^−?[0-9][0-9 ]*(,[0-9]{2})? [^ ]+$`)

func SettlementCommentLines(comment string) string {
	const prefix = "🧮 объединено:"
	if !strings.HasPrefix(comment, prefix) {
		return comment
	}
	lines := settlementTerms([]rune(strings.TrimSpace(strings.TrimPrefix(comment, prefix))), true)
	return strings.Join(lines, "\n")
}

func settlementTerms(body []rune, positive bool) []string {
	lines := []string{}
	start, depth, sign := 0, 0, positive
	emit := func(end int, s bool) {
		term := strings.TrimSpace(string(body[start:end]))
		if strings.HasPrefix(term, "− ") {
			s = !s
		}
		term = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(term, "− "), "+ "))
		if inner, ok := settlementInner(term); ok {
			if nested := settlementTerms([]rune(inner), s); len(nested) > 0 {
				lines = append(lines, nested...)
				return
			}
		}
		mark := "− "
		if s {
			mark = "+ "
		}
		lines = append(lines, mark+term)
	}
	for i, char := range body {
		switch char {
		case '(':
			depth++
		case ')':
			depth--
		case '+', '−':
			if depth == 0 && i > start && body[i-1] == ' ' && i+1 < len(body) && body[i+1] == ' ' {
				emit(i-1, sign)
				sign = positive == (char == '+')
				start = i + 2
			}
		}
	}
	emit(len(body), sign)
	return lines
}

func settlementInner(term string) (string, bool) {
	open := strings.Index(term, " (")
	if open < 0 || !strings.HasSuffix(term, ")") || !settlementAmount.MatchString(term[:open]) {
		return "", false
	}
	inner := strings.TrimSpace(term[open+2 : len(term)-1])
	if inner == "" || strings.HasPrefix(inner, "🧮") || (!strings.Contains(inner, " + ") && !strings.Contains(inner, " − ")) {
		return "", false
	}
	return inner, true
}

// IncreaseNote — что дописать к комментарию долга при добавке: «+ 9 ₾ долг за ресторан».
func IncreaseNote(amount Money, currency, comment string) string {
	note := "+ " + MoneyText(amount, currency)
	if comment = strings.TrimSpace(comment); comment != "" {
		note += " " + comment
	}
	return note
}

// MaxSplitPeople — на сколько человек самое большее делится один счёт: каждому, кроме плательщика, уходит запрос.
const MaxSplitPeople = 10

const splitPlaceholderPrefix = "Участник "

// SplitPlaceholder — имя доли, пока её не отправили человеку: после отправки долг называется по нему.
func SplitPlaceholder(n int) string { return splitPlaceholderPrefix + strconv.Itoa(n) }

func IsSplitPlaceholder(name string) bool {
	n, err := strconv.Atoi(strings.TrimPrefix(name, splitPlaceholderPrefix))
	return strings.HasPrefix(name, splitPlaceholderPrefix) && err == nil && n > 0
}

func SplitBill(total, shared Money, people int, extra []Money) ([]Money, Money, error) {
	if len(extra) > 0 && len(extra) != people-1 {
		return nil, 0, fmt.Errorf("%w: личных сумм %d, а участников кроме тебя %d — передай по одной на каждого", ErrValidation, len(extra), people-1)
	}
	var personal Money
	for _, e := range extra {
		if e < 0 {
			return nil, 0, fmt.Errorf("%w: личная сумма участника не может быть отрицательной", ErrValidation)
		}
		personal += e
	}
	if shared == 0 {
		shared = total - personal
	}
	if !total.Valid() || shared < 0 || personal+shared > total {
		return nil, 0, fmt.Errorf("%w: личные суммы и общая часть вместе больше чека", ErrValidation)
	}
	share, _, err := SplitShares(shared, people)
	if err != nil {
		return nil, 0, err
	}
	others := make([]Money, people-1)
	own := total
	for i := range others {
		others[i] = share
		if len(extra) > 0 {
			others[i] += extra[i]
		}
		own -= others[i]
	}
	if !own.Valid() {
		return nil, 0, fmt.Errorf("%w: на твою долю ничего не остаётся — запиши это обычными долгами", ErrValidation)
	}
	return others, own, nil
}

func SplitShares(total Money, people int) (share, own Money, err error) {
	if people < 2 || people > MaxSplitPeople {
		return 0, 0, fmt.Errorf("%w: счёт можно поделить на 2–%d человек вместе с тобой", ErrValidation, MaxSplitPeople)
	}
	n := Money(people)
	share = (2*total + n) / (2 * n)
	own = total - share*(n-1)
	if !total.Valid() || !share.Valid() || !own.Valid() {
		return 0, 0, fmt.Errorf("%w: сумма слишком мала, чтобы поделить её на %d", ErrValidation, people)
	}
	return share, own, nil
}

func SameDebtInviteState(current, expected Debt) bool {
	sameID := func(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	sameDue := current.DueAt == nil && expected.DueAt == nil || current.DueAt != nil && expected.DueAt != nil && current.DueAt.Equal(expected.DueAt.Time)
	return current.ID == expected.ID && current.CreatedBy == expected.CreatedBy && current.Status == expected.Status && current.UpdatedAt.Equal(expected.UpdatedAt) && current.Amount == expected.Amount && current.Currency == expected.Currency && current.Counterparty == expected.Counterparty && current.Comment == expected.Comment && current.LentAt.Equal(expected.LentAt.Time) && sameDue && sameID(current.InviteeID, expected.InviteeID) && sameID(current.CreditorID, expected.CreditorID) && sameID(current.DebtorID, expected.DebtorID) && sameID(current.CreditorAccountID, expected.CreditorAccountID) && sameID(current.DebtorAccountID, expected.DebtorAccountID) && slices.EqualFunc(current.Payments, expected.Payments, func(a, b DebtPayment) bool {
		return a.ID == b.ID && a.Amount == b.Amount && a.Confirmed == b.Confirmed && a.Comment == b.Comment && a.PaidAt.Equal(b.PaidAt.Time)
	})
}
