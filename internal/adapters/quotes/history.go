package quotes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	DefaultBinanceURL = "https://data-api.binance.vision/api/v3"
	maxCoinGeckoDays  = 365
	binanceLimit      = 1000
	moexPage          = 100
)

var binanceSymbols = map[string]string{"GRAM": "TONUSDT", "TON": "TONUSDT", "BITCOIN": "BTCUSDT"}

var errNoHistory = errors.New("история цен не найдена")

func (c *Client) WithBinance(binanceURL string) *Client {
	c.binanceURL = binanceURL
	return c
}

func (c *Client) History(ctx context.Context, asset domain.Asset, from, to time.Time) ([]domain.DailyPrice, error) {
	if to.Before(from) {
		return nil, nil
	}
	if asset.Type == domain.StockAsset {
		return c.moexHistory(ctx, asset, from, to)
	}
	prices, binanceErr := c.binanceHistory(ctx, asset, from, to)
	if binanceErr == nil && len(prices) > 0 {
		return prices, nil
	}
	prices, coinGeckoErr := c.coinGeckoHistory(ctx, asset, from, to)
	if coinGeckoErr == nil {
		return prices, nil
	}
	return nil, errors.Join(fmt.Errorf("Binance: %w", binanceErr), fmt.Errorf("CoinGecko: %w", coinGeckoErr))
}

func (c *Client) binanceHistory(ctx context.Context, asset domain.Asset, from, to time.Time) ([]domain.DailyPrice, error) {
	if c.binanceURL == "" {
		return nil, errNoHistory
	}
	symbol := binanceSymbols[asset.Ticker]
	if symbol == "" {
		symbol = asset.Ticker + "USDT"
	}
	var prices []domain.DailyPrice
	start := from
	for !start.After(to) {
		query := url.Values{"symbol": {symbol}, "interval": {"1d"}, "limit": {strconv.Itoa(binanceLimit)},
			"startTime": {strconv.FormatInt(start.UnixMilli(), 10)}, "endTime": {strconv.FormatInt(to.Add(24*time.Hour-time.Millisecond).UnixMilli(), 10)}}
		var rows [][]json.RawMessage
		if err := c.get(ctx, c.binanceURL+"/klines?"+query.Encode(), &rows); err != nil {
			return prices, err
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			var opened json.Number
			var closed string
			if len(row) < 5 || json.Unmarshal(row[0], &opened) != nil || json.Unmarshal(row[4], &closed) != nil {
				return prices, fmt.Errorf("неожиданный ответ")
			}
			ms, err := opened.Int64()
			if err != nil {
				return prices, err
			}
			value, err := domain.ParseDecimal(closed)
			if err != nil {
				return prices, err
			}
			day := time.UnixMilli(ms).UTC()
			prices = append(prices, dailyPrice(asset, domain.USD, day, value))
			start = day.Add(24 * time.Hour)
		}
		if len(rows) < binanceLimit {
			break
		}
	}
	return prices, nil
}

func (c *Client) coinGeckoHistory(ctx context.Context, asset domain.Asset, from, to time.Time) ([]domain.DailyPrice, error) {
	ids := c.coinIDs(asset.Ticker)
	if len(ids) == 0 {
		id, err := c.searchCoin(ctx, asset.Ticker)
		if err != nil {
			return nil, err
		}
		if id == "" {
			return nil, errNoHistory
		}
		ids = []string{id}
	}
	days := min(maxCoinGeckoDays, int(time.Since(from).Hours()/24)+1)
	var lastErr error = errNoHistory
	for _, id := range ids {
		var body struct {
			Prices [][]json.Number `json:"prices"`
		}
		query := url.Values{"vs_currency": {"usd"}, "days": {strconv.Itoa(days)}, "interval": {"daily"}}
		if err := c.get(ctx, c.coinGeckoURL+"/coins/"+url.PathEscape(id)+"/market_chart?"+query.Encode(), &body); err != nil {
			lastErr = err
			continue
		}
		byDay := map[string]domain.DailyPrice{}
		var order []string
		for _, point := range body.Prices {
			if len(point) < 2 {
				continue
			}
			ms, err := point[0].Int64()
			if err != nil {
				continue
			}
			value, err := domain.ParseDecimal(point[1].String())
			if err != nil {
				continue
			}
			day := time.UnixMilli(ms).UTC()
			if day.Before(from) || day.After(to.Add(24*time.Hour-time.Millisecond)) {
				continue
			}
			key := day.Format(domain.DateLayout)
			if _, seen := byDay[key]; !seen {
				order = append(order, key)
			}
			byDay[key] = dailyPrice(asset, domain.USD, day, value)
		}
		prices := make([]domain.DailyPrice, 0, len(order))
		for _, key := range order {
			prices = append(prices, byDay[key])
		}
		return prices, nil
	}
	return nil, lastErr
}

func (c *Client) moexHistory(ctx context.Context, asset domain.Asset, from, to time.Time) ([]domain.DailyPrice, error) {
	var prices []domain.DailyPrice
	for start := 0; ; start += moexPage {
		query := url.Values{"from": {from.Format(domain.DateLayout)}, "till": {to.Format(domain.DateLayout)}, "start": {strconv.Itoa(start)},
			"iss.meta": {"off"}, "iss.only": {"history"}, "history.columns": {"TRADEDATE,CLOSE"}}
		var body struct {
			History struct {
				Data [][]json.RawMessage `json:"data"`
			} `json:"history"`
		}
		endpoint := c.moexURL + "/history/engines/stock/markets/shares/boards/TQBR/securities/" + url.PathEscape(asset.Ticker) + ".json?" + query.Encode()
		if err := c.get(ctx, endpoint, &body); err != nil {
			return prices, err
		}
		for _, row := range body.History.Data {
			var date string
			var closed *json.Number
			if len(row) < 2 || json.Unmarshal(row[0], &date) != nil || json.Unmarshal(row[1], &closed) != nil || closed == nil {
				continue
			}
			day, err := time.Parse(domain.DateLayout, date)
			if err != nil {
				continue
			}
			value, err := domain.ParseDecimal(closed.String())
			if err != nil {
				continue
			}
			prices = append(prices, dailyPrice(asset, domain.RUB, day, value))
		}
		if len(body.History.Data) < moexPage {
			return prices, nil
		}
	}
}

func dailyPrice(asset domain.Asset, currency domain.Currency, day time.Time, value int64) domain.DailyPrice {
	return domain.DailyPrice{Asset: asset, Currency: currency, Day: domain.Date{Time: time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)}, Price: domain.Price(value)}
}
