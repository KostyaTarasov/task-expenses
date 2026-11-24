package receipt

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func Calculate(in domain.ReceiptInput) (domain.ReceiptPreview, error) {
	if err := normalize(&in, time.Now()); err != nil {
		return domain.ReceiptPreview{}, err
	}
	if in.NeedsReview {
		return domain.ReceiptPreview{}, invalid("проверь распознанные данные чека и подтверди проверку")
	}
	if in.Total <= 0 {
		return domain.ReceiptPreview{}, invalid("укажи итог чека")
	}
	payable := payableTotal(in)
	if payable <= 0 || payable > MaxAmount {
		return domain.ReceiptPreview{}, invalid("итог к оплате должен быть положительным и допустимым")
	}
	result := domain.ReceiptPreview{Total: payable, Shares: make([]domain.ReceiptShare, len(in.Participants))}
	for i, name := range in.Participants {
		result.Shares[i].Name = name
	}
	if in.Shares != nil {
		var sum domain.Money
		for i, amount := range in.Shares {
			sum += amount
			result.Shares[i].Amount = amount
			result.Shares[i].Comment = domain.ReceiptShareComment
		}
		if sum != payable {
			return domain.ReceiptPreview{}, invalid(fmt.Sprintf("сумма долей %s не совпадает с итогом к оплате %s", sum, payable))
		}
		return result, nil
	}
	if len(in.Items) == 0 {
		return domain.ReceiptPreview{}, invalid("добавь позиции или укажи итоговые доли вручную")
	}
	base, parts, gross, err := itemShares(in)
	if err != nil {
		return domain.ReceiptPreview{}, err
	}
	printed := gross
	for _, charge := range []domain.ReceiptCharge{in.Service, in.Tip} {
		if charge.Included {
			printed += charge.Amount
		}
	}
	if in.Discount.Included {
		printed -= in.Discount.Amount
	}
	if printed != in.Total {
		return domain.ReceiptPreview{}, invalid(fmt.Sprintf("позиции со включёнными сборами и скидкой дают %s, а итог чека %s: проверь суммы и отметки «уже включено»", printed, in.Total))
	}
	if in.Discount.Amount > gross {
		return domain.ReceiptPreview{}, invalid("скидка больше суммы блюд")
	}
	reductions := discountShares(in.Discount, base)
	for i, amount := range base {
		result.Shares[i].Amount = amount - reductions[i]
	}
	for _, entry := range []struct {
		name   string
		charge domain.ReceiptCharge
	}{{"сервис", in.Service}, {"чаевые", in.Tip}} {
		values, err := chargeShares(entry.charge, base)
		if err != nil {
			return domain.ReceiptPreview{}, err
		}
		for i, value := range values {
			result.Shares[i].Amount += value
			if value > 0 {
				parts[i] = append(parts[i], fmt.Sprintf("%s +%s", entry.name, value))
			}
		}
	}
	var sum domain.Money
	for i := range result.Shares {
		sum += result.Shares[i].Amount
		result.Shares[i].Comment = shareComment(parts[i], reductions[i])
	}
	if sum != payable {
		return domain.ReceiptPreview{}, invalid("итог распределения не совпал с оплатой")
	}
	return result, nil
}

func itemShares(in domain.ReceiptInput) ([]domain.Money, [][]string, domain.Money, error) {
	base := make([]domain.Money, len(in.Participants))
	parts := make([][]string, len(in.Participants))
	var gross domain.Money
	for _, item := range in.Items {
		if item.Name == "" || item.Amount <= 0 {
			return nil, nil, 0, invalid("укажи название и сумму каждой позиции")
		}
		owners := in.Allocations[item.ID]
		if len(owners) == 0 {
			return nil, nil, 0, invalid("выбери участников для позиции «" + item.Name + "»")
		}
		weights := make([]domain.Money, len(base))
		for _, index := range owners {
			weights[index] = 1
		}
		values := apportion(item.Amount, weights)
		gross += item.Amount
		for i, value := range values {
			base[i] += value
			if value > 0 {
				parts[i] = append(parts[i], fmt.Sprintf("%s %s", item.Label(), value))
			}
		}
	}
	return base, parts, gross, nil
}

func discountShares(discount domain.ReceiptDiscount, base []domain.Money) []domain.Money {
	if discount.Method != domain.ChargeEqual || discount.Amount == 0 {
		return apportion(discount.Amount, base)
	}
	values := make([]domain.Money, len(base))
	weights := make([]domain.Money, len(base))
	for left := discount.Amount; left > 0; {
		for i, amount := range base {
			if values[i] < amount {
				weights[i] = 1
			} else {
				weights[i] = 0
			}
		}
		for i, share := range apportion(left, weights) {
			reduction := min(share, base[i]-values[i])
			values[i] += reduction
			left -= reduction
		}
	}
	return values
}

func chargeShares(charge domain.ReceiptCharge, base []domain.Money) ([]domain.Money, error) {
	values := make([]domain.Money, len(base))
	if charge.Amount <= 0 {
		return values, nil
	}
	switch charge.Method {
	case domain.ChargePayer:
		values[0] = charge.Amount
	case domain.ChargeEqual:
		weights := make([]domain.Money, len(base))
		for i := range weights {
			weights[i] = 1
		}
		values = apportion(charge.Amount, weights)
	case domain.ChargeProportional:
		values = apportion(charge.Amount, base)
	case domain.ChargeCustom:
		if len(charge.Custom) != len(base) {
			return nil, invalid("укажи долю сбора каждому участнику")
		}
		var sum domain.Money
		for i, value := range charge.Custom {
			values[i] = value
			sum += value
		}
		if sum != charge.Amount {
			return nil, invalid("сумма индивидуальных долей сбора не совпадает со сбором")
		}
	}
	return values, nil
}

func shareComment(parts []string, reduction domain.Money) string {
	if reduction > 0 {
		parts = append(parts, "скидка −"+reduction.String())
	}
	text := strings.Join(parts, "; ")
	runes := []rune(text)
	if len(runes) > 420 {
		text = string(runes[:417]) + "…"
	}
	return domain.ReceiptItemsCommentPrefix + text
}

func apportion(amount domain.Money, weights []domain.Money) []domain.Money {
	values := make([]domain.Money, len(weights))
	var total domain.Money
	for _, weight := range weights {
		total += weight
	}
	if amount == 0 || total == 0 {
		return values
	}
	type remainder struct {
		index int
		value int64
	}
	remainders := make([]remainder, 0, len(weights))
	left := amount
	divisor := big.NewInt(int64(total))
	for i, weight := range weights {
		if weight == 0 {
			continue
		}
		product := new(big.Int).Mul(big.NewInt(int64(amount)), big.NewInt(int64(weight)))
		q, r := new(big.Int), new(big.Int)
		q.QuoRem(product, divisor, r)
		values[i] = domain.Money(q.Int64())
		left -= values[i]
		remainders = append(remainders, remainder{i, r.Int64()})
	}
	sort.Slice(remainders, func(i, j int) bool {
		if remainders[i].value == remainders[j].value {
			return remainders[i].index < remainders[j].index
		}
		return remainders[i].value > remainders[j].value
	})
	for i := domain.Money(0); i < left; i++ {
		values[remainders[int(i)%len(remainders)].index]++
	}
	return values
}
