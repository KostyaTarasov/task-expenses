package invest

import (
	"context"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// accountFlows копит движение денег по дополнительным счетам от покупок, вкладов и долгов. Каждая
// сумма в рублях — та же, что идёт в свободные деньги, поэтому основной счёт (свободные деньги минус
// остальные счета) остаётся точным, а деньги просто переезжают на нужный счёт.
type accountFlows struct {
	s        *Service
	currency map[int64]string
	amount   map[int64]domain.Money
	booked   map[int64]domain.Money
	warning  string
}

func (s *Service) newAccountFlows(accounts []domain.AccountBalance) *accountFlows {
	f := &accountFlows{s: s, currency: map[int64]string{}, amount: map[int64]domain.Money{}, booked: map[int64]domain.Money{}}
	for _, account := range accounts {
		f.currency[account.ID] = account.Currency
	}
	return f
}

// add зачисляет на счёт (плюс) или списывает с него (минус) сумму операции: amount — в валюте операции,
// rub — те же деньги в рублях, как они учтены в свободных деньгах, date — дата курса для пересчёта
// в валюту счёта. Без счёта или курса деньги остаются на основном; без f движение не копится.
func (f *accountFlows) add(ctx context.Context, accountID *int64, amount domain.Money, currency string, rub domain.Money, date time.Time) {
	if f == nil || accountID == nil || amount == 0 && rub == 0 {
		return
	}
	accountCurrency, ok := f.currency[*accountID]
	if !ok {
		return
	}
	value := amount
	if accountCurrency != currency {
		value, ok = f.s.fromRubles(ctx, rub, accountCurrency, date)
		if !ok {
			f.warning = "Для части операций по валютным счетам нет курса, они учтены на основном счёте"
			return
		}
	}
	f.amount[*accountID] += value
	f.booked[*accountID] += rub
}

// apply возвращает счета с учётом накопленного движения и пересчитанной стоимостью на сегодня.
func (f *accountFlows) apply(ctx context.Context, accounts []domain.AccountBalance, today time.Time) []domain.AccountBalance {
	out := make([]domain.AccountBalance, len(accounts))
	for i, account := range accounts {
		if amount, ok := f.amount[account.ID]; ok {
			account.Balance += amount
			account.BookedRUB += f.booked[account.ID]
			account.ValueRUB = nil
			if value, ok := f.s.rubles(ctx, account.Balance, account.Currency, today); ok {
				account.ValueRUB = &value
			}
		}
		out[i] = account
	}
	return out
}

// fromRubles переводит рубли в валюту по курсу ЦБ на дату.
func (s *Service) fromRubles(ctx context.Context, rub domain.Money, currency string, date time.Time) (domain.Money, bool) {
	if currency == "RUB" {
		return rub, true
	}
	if s.rates == nil {
		return 0, false
	}
	rate, err := s.rates.Rate(ctx, currency, date)
	if err != nil {
		return 0, false
	}
	return domain.ConvertBack(rub, rate), true
}
