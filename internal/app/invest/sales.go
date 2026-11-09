package invest

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type saleRepository interface {
	CreateHoldingSale(context.Context, domain.CreateHoldingSale) (domain.HoldingSale, error)
	ListHoldingSales(context.Context, *int64) ([]domain.HoldingSale, error)
	DeleteHoldingSale(context.Context, int64, *int64) (domain.HoldingSale, error)
}

type positionKey struct {
	userID   int64
	asset    domain.Asset
	currency domain.Currency
}

func lotKey(lot domain.Holding) positionKey {
	return positionKey{lot.UserID, domain.Asset{Type: lot.AssetType, Ticker: lot.Ticker}, lot.CostCurrency}
}

func saleKey(sale domain.HoldingSale) positionKey {
	return positionKey{sale.UserID, domain.Asset{Type: sale.AssetType, Ticker: sale.Ticker}, sale.Currency}
}

func (s *Service) listSales(ctx context.Context, userID *int64) ([]domain.HoldingSale, error) {
	repo, ok := s.repo.(saleRepository)
	if !ok {
		return nil, nil
	}
	return repo.ListHoldingSales(ctx, userID)
}

const decimalOne = 100_000_000

func calendarDay(t time.Time) string { return t.Format("2006-01-02") }

func mulDiv(value, num, den int64) int64 {
	if den == 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(value), big.NewInt(num))
	return n.Quo(n, big.NewInt(den)).Int64()
}

type saleResult struct {
	quantity domain.Quantity
	cost     domain.Money
	realized domain.Money
	sales    []domain.HoldingSale
	err      error
}

func applySales(lots []domain.Holding, sales []domain.HoldingSale) saleResult {
	lots = append([]domain.Holding{}, lots...)
	sort.SliceStable(lots, func(i, j int) bool {
		if calendarDay(lots[i].BoughtAt.Time) != calendarDay(lots[j].BoughtAt.Time) {
			return calendarDay(lots[i].BoughtAt.Time) < calendarDay(lots[j].BoughtAt.Time)
		}
		return lots[i].ID < lots[j].ID
	})
	sales = append([]domain.HoldingSale{}, sales...)
	sort.SliceStable(sales, func(i, j int) bool {
		if calendarDay(sales[i].SoldAt.Time) != calendarDay(sales[j].SoldAt.Time) {
			return calendarDay(sales[i].SoldAt.Time) < calendarDay(sales[j].SoldAt.Time)
		}
		return sales[i].ID < sales[j].ID
	})
	var result saleResult
	next := 0
	for i := range sales {
		sale := &sales[i]
		for next < len(lots) && calendarDay(lots[next].BoughtAt.Time) <= calendarDay(sale.SoldAt.Time) {
			result.quantity += lots[next].Quantity
			result.cost += lots[next].Cost
			next++
		}
		if sale.Quantity > result.quantity && result.err == nil {
			result.err = fmt.Errorf("%w: на %s было только %s %s, а продано %s", domain.ErrValidation, sale.SoldAt.Format(domain.DateLayout), result.quantity, sale.Ticker, sale.Quantity)
		}
		sale.Basis = result.cost
		if sale.Quantity < result.quantity {
			sale.Basis = domain.Money(mulDiv(int64(result.cost), int64(sale.Quantity), int64(result.quantity)))
		}
		sale.Profit = sale.Proceeds - sale.Basis
		result.realized += sale.Profit
		result.cost -= sale.Basis
		result.quantity -= min(sale.Quantity, result.quantity)
	}
	for ; next < len(lots); next++ {
		result.quantity += lots[next].Quantity
		result.cost += lots[next].Cost
	}
	result.sales = sales
	return result
}

func checkSales(lots []domain.Holding, sales []domain.HoldingSale) error {
	byKey := map[positionKey][]domain.Holding{}
	for _, lot := range lots {
		byKey[lotKey(lot)] = append(byKey[lotKey(lot)], lot)
	}
	sold := map[positionKey][]domain.HoldingSale{}
	for _, sale := range sales {
		sold[saleKey(sale)] = append(sold[saleKey(sale)], sale)
	}
	for key, group := range sold {
		if err := applySales(byKey[key], group).err; err != nil {
			return fmt.Errorf("%w; сначала удали лишнюю продажу", err)
		}
	}
	return nil
}

func (s *Service) checkLotChange(ctx context.Context, id int64, scope *int64, change func(*domain.Holding) bool) error {
	holdings, err := s.repo.ListHoldings(ctx, scope)
	if err != nil {
		return err
	}
	owner := int64(0)
	for _, holding := range holdings {
		if holding.ID == id {
			owner = holding.UserID
		}
	}
	if owner == 0 {
		return nil
	}
	sales, err := s.listSales(ctx, &owner)
	if err != nil || len(sales) == 0 {
		return err
	}
	var lots []domain.Holding
	for _, holding := range holdings {
		if holding.UserID != owner {
			continue
		}
		if holding.ID == id && !change(&holding) {
			continue
		}
		lots = append(lots, holding)
	}
	return checkSales(lots, sales)
}

func (s *Service) SellHolding(ctx context.Context, in domain.CreateHoldingSale) (domain.HoldingSale, error) {
	repo, ok := s.repo.(saleRepository)
	if !ok {
		return domain.HoldingSale{}, fmt.Errorf("%w: продажи недоступны", domain.ErrValidation)
	}
	today := s.today()
	if err := s.validateSale(&in, today); err != nil {
		return domain.HoldingSale{}, err
	}
	holdings, err := s.repo.ListHoldings(ctx, &in.UserID)
	if err != nil {
		return domain.HoldingSale{}, err
	}
	sales, err := repo.ListHoldingSales(ctx, &in.UserID)
	if err != nil {
		return domain.HoldingSale{}, err
	}
	key, err := salePosition(holdings, in)
	if err != nil {
		return domain.HoldingSale{}, err
	}
	in.AssetType = key.asset.Type
	held := heldAt(holdings, sales, key, in.SoldAt)
	if held <= 0 {
		return domain.HoldingSale{}, fmt.Errorf("%w: на %s %s в портфеле нет — продавать нечего", domain.ErrValidation, in.SoldAt.Format(domain.DateLayout), in.Ticker)
	}
	if in.Share > 0 {
		in.Quantity = domain.Quantity(mulDiv(int64(held), int64(in.Share), decimalOne))
	}
	if err := s.fillSaleAmounts(ctx, &in, key, today); err != nil {
		return domain.HoldingSale{}, err
	}
	if in.Quantity <= 0 {
		return domain.HoldingSale{}, fmt.Errorf("%w: количество проданного должно быть больше нуля", domain.ErrValidation)
	}
	if fee := in.FeeRate.Of(in.Proceeds); fee > 0 {
		in.Proceeds -= fee
		in.Comment = budget.WithNote(in.Comment, fmt.Sprintf("за вычетом комиссии %s: %s %s", in.FeeRate, fee, in.Currency))
	}
	if in.Quantity > held {
		return domain.HoldingSale{}, fmt.Errorf("%w: на %s было только %s %s, а продано %s", domain.ErrValidation, in.SoldAt.Format(domain.DateLayout), held, in.Ticker, in.Quantity)
	}
	if !in.AllowDuplicate {
		if err := s.duplicateSale(sales, key, in); err != nil {
			return domain.HoldingSale{}, err
		}
	}
	candidate := domain.HoldingSale{UserID: in.UserID, AssetType: in.AssetType, Ticker: in.Ticker, Quantity: in.Quantity, Proceeds: in.Proceeds, Currency: in.Currency, SoldAt: domain.Date{Time: in.SoldAt}, ID: 1 << 62}
	if err := checkSales(holdings, append(append([]domain.HoldingSale{}, sales...), candidate)); err != nil {
		return domain.HoldingSale{}, err
	}
	openings, err := s.openings(ctx, &in.UserID)
	if err != nil {
		return domain.HoldingSale{}, err
	}
	if in.AccountID == nil && openings[in.UserID].Before(in.SoldAt) {
		in.AccountID = nil
	} else if in.AccountID, err = s.pickAccount(ctx, in.UserID, in.AccountID, string(in.Currency)); err != nil {
		return domain.HoldingSale{}, err
	}
	return repo.CreateHoldingSale(ctx, in)
}

func (s *Service) validateSale(in *domain.CreateHoldingSale, today time.Time) error {
	if in.UserID <= 0 {
		return fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	in.Ticker = strings.ToUpper(strings.TrimSpace(in.Ticker))
	if !tickerPattern.MatchString(in.Ticker) {
		return fmt.Errorf("%w: некорректный тикер", domain.ErrValidation)
	}
	if !in.FeeRate.Valid() {
		return fmt.Errorf("%w: комиссия должна быть от 0 до 10%%", domain.ErrValidation)
	}
	if in.AssetType != "" && !in.AssetType.Valid() {
		return fmt.Errorf("%w: тип актива должен быть crypto или stock", domain.ErrValidation)
	}
	if in.Currency != "" && !in.Currency.Valid() {
		return fmt.Errorf("%w: валюта продажи должна быть RUB или USD", domain.ErrValidation)
	}
	if in.Quantity < 0 || in.Proceeds < 0 || in.Share < 0 || in.Share > domain.Quantity(decimalOne) {
		return fmt.Errorf("%w: количество, доля и сумма продажи не могут быть отрицательными, доля — не больше 1", domain.ErrValidation)
	}
	if in.Quantity > 0 && in.Share > 0 {
		return fmt.Errorf("%w: укажи либо количество, либо долю проданного", domain.ErrValidation)
	}
	if in.SoldAt.IsZero() {
		in.SoldAt = today
	}
	if !budget.ValidDate(in.SoldAt) {
		return fmt.Errorf("%w: дата продажи должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.SoldAt = budget.DateOnly(in.SoldAt, s.location)
	if in.SoldAt.After(today) {
		return fmt.Errorf("%w: дата продажи не может быть в будущем", domain.ErrValidation)
	}
	return nil
}

func salePosition(holdings []domain.Holding, in domain.CreateHoldingSale) (positionKey, error) {
	var keys []positionKey
	seen := map[positionKey]bool{}
	for _, holding := range holdings {
		key := lotKey(holding)
		if holding.Ticker == in.Ticker && (in.AssetType == "" || holding.AssetType == in.AssetType) && !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return positionKey{}, fmt.Errorf("%w: актива %s нет в портфеле — сначала запиши его покупку", domain.ErrValidation, in.Ticker)
	}
	if len(keys) == 1 {
		return keys[0], nil
	}
	var matched []positionKey
	for _, candidate := range keys {
		if candidate.currency == in.Currency {
			matched = append(matched, candidate)
		}
	}
	if len(matched) != 1 {
		return positionKey{}, fmt.Errorf("%w: %s куплен в разных валютах или это и монета, и акция; укажи валюту и тип актива продажи", domain.ErrValidation, in.Ticker)
	}
	return matched[0], nil
}

func heldAt(holdings []domain.Holding, sales []domain.HoldingSale, key positionKey, date time.Time) domain.Quantity {
	var lotsAtDate []domain.Holding
	for _, holding := range holdings {
		if lotKey(holding) == key && calendarDay(holding.BoughtAt.Time) <= calendarDay(date) {
			lotsAtDate = append(lotsAtDate, holding)
		}
	}
	var salesAtDate []domain.HoldingSale
	for _, sale := range sales {
		if saleKey(sale) == key && calendarDay(sale.SoldAt.Time) <= calendarDay(date) {
			salesAtDate = append(salesAtDate, sale)
		}
	}
	return applySales(lotsAtDate, salesAtDate).quantity
}

func (s *Service) fillSaleAmounts(ctx context.Context, in *domain.CreateHoldingSale, key positionKey, today time.Time) error {
	if in.Currency != "" && in.Currency != key.currency && in.Proceeds > 0 {
		rub, ok := s.rubles(ctx, in.Proceeds, string(in.Currency), in.SoldAt)
		converted, back := s.fromRubles(ctx, rub, string(key.currency), in.SoldAt)
		if !ok || !back {
			return fmt.Errorf("%w: нет курса ЦБ на %s, укажи сумму продажи в %s", domain.ErrValidation, in.SoldAt.Format(domain.DateLayout), key.currency)
		}
		in.Comment = budget.WithNote(in.Comment, fmt.Sprintf("продано за %s %s", in.Proceeds, in.Currency))
		in.Proceeds = converted
	}
	in.Currency = key.currency
	if in.Quantity != 0 && in.Proceeds != 0 {
		return nil
	}
	if !in.SoldAt.Equal(today) {
		return fmt.Errorf("%w: для прошлой продажи укажи и количество, и полученную сумму", domain.ErrValidation)
	}
	if in.Quantity == 0 && in.Proceeds == 0 {
		return fmt.Errorf("%w: укажи, сколько продано или сколько за это получено", domain.ErrValidation)
	}
	price, err := s.currentPrice(ctx, key.asset, key.currency)
	if err != nil {
		return err
	}
	if in.Quantity == 0 {
		in.Quantity = domain.QuantityFor(in.Proceeds, price)
	}
	if in.Proceeds == 0 {
		in.Proceeds = domain.Value(in.Quantity, price)
	}
	return nil
}

func (s *Service) duplicateSale(sales []domain.HoldingSale, key positionKey, in domain.CreateHoldingSale) error {
	for _, sale := range sales {
		if saleKey(sale) == key && calendarDay(sale.SoldAt.Time) == calendarDay(in.SoldAt) && sale.Quantity == in.Quantity && s.now().Sub(sale.CreatedAt) < budget.DuplicateWindow {
			return fmt.Errorf("%w: продажа %s %s за %s", domain.ErrDuplicate, sale.Ticker, sale.Quantity, sale.SoldAt.Format(domain.DateLayout))
		}
	}
	return nil
}

func (s *Service) DeleteHoldingSale(ctx context.Context, id int64, userID *int64) (domain.HoldingSale, error) {
	if id <= 0 {
		return domain.HoldingSale{}, fmt.Errorf("%w: некорректный ID продажи", domain.ErrValidation)
	}
	repo, ok := s.repo.(saleRepository)
	if !ok {
		return domain.HoldingSale{}, domain.ErrSaleNotFound
	}
	return repo.DeleteHoldingSale(ctx, id, userID)
}

func (s *Service) amountRUB(ctx context.Context, position domain.Position, amount domain.Money, currency domain.Currency, date domain.Date) *domain.Money {
	if currency != domain.RUB && s.rates != nil {
		if rate, err := s.rates.Rate(ctx, string(currency), date.Time); err == nil {
			converted := domain.ConvertAt(amount, rate)
			return &converted
		}
	}
	return costRUB(position, amount)
}

func lotKeys(lots []domain.Holding) []positionKey {
	keys := make([]positionKey, 0, len(lots))
	for _, lot := range lots {
		keys = append(keys, lotKey(lot))
	}
	return keys
}

func saleKeys(sales []domain.HoldingSale) []positionKey {
	keys := make([]positionKey, 0, len(sales))
	for _, sale := range sales {
		keys = append(keys, saleKey(sale))
	}
	return keys
}
