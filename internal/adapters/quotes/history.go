package quotes

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	DefaultBinanceURL = "https://data-api.binance.vision/api/v3"
	maxCoinGeckoDays  = 365
	coinGeckoPause    = 15 * time.Second
	binanceLimit      = 1000
	moexPage          = 100
)

var binanceSymbols = map[string]string{"GRAM": "TONUSDT", "TON": "TONUSDT"}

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
	return nil, errors.Join(fmt.Errorf("история Binance: %w", binanceErr), fmt.Errorf("история CoinGecko: %w", coinGeckoErr))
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
	c.historyMu.Lock()
	wait := coinGeckoPause - time.Since(c.lastCoinGecko)
	c.lastCoinGecko = time.Now().Add(max(wait, 0))
	c.historyMu.Unlock()
	if wait > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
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
	lastErr := errNoHistory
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

const (
	DefaultCBRDynamicURL = "https://www.cbr.ru/scripts/XML_dynamic.asp"
	DefaultCBRDailyURL   = "https://www.cbr.ru/scripts/XML_daily_eng.asp"
	cbrUSDCode           = "R01235"
	cbrUserAgent         = "exchange-rates-client/1.0"
	rateFallbackDays     = 120
)

func (c *Client) WithCBRDynamic(dynamicURL string) *Client {
	c.cbrDynamicURL = dynamicURL
	return c
}

func (c *Client) RateHistory(ctx context.Context, asset domain.Asset, from, to time.Time) ([]domain.DailyPrice, error) {
	if to.Before(from) {
		return nil, nil
	}
	rates, err := c.cbrDynamic(ctx, asset, from, to)
	if err == nil {
		return rates, nil
	}
	c.logger.Warn("ЦБ не отдал курсы за период, беру по одному дню", "error", err)
	for day := from; !day.After(to) && !day.After(from.AddDate(0, 0, rateFallbackDays-1)); day = day.AddDate(0, 0, 1) {
		rate, dayErr := c.Rate(ctx, asset.Ticker, day)
		if errors.Is(dayErr, errNoRates) {
			continue
		}
		if dayErr != nil {
			return rates, dayErr
		}
		rates = append(rates, dailyPrice(asset, domain.RUB, day, int64(rate)))
	}
	if to.After(from.AddDate(0, 0, rateFallbackDays-1)) {
		return rates, fmt.Errorf("ЦБ: курсы загружаются по %d дней за раз", rateFallbackDays)
	}
	return rates, nil
}

func (c *Client) RateRange(ctx context.Context, currency string, from, to time.Time) ([]domain.DailyPrice, error) {
	rates, err := c.cbrDynamic(ctx, domain.Asset{Type: domain.FXAsset, Ticker: currency}, from, to)
	if err != nil {
		return nil, fmt.Errorf("ЦБ: %w", err)
	}
	return rates, nil
}

func (c *Client) cbrDynamic(ctx context.Context, asset domain.Asset, from, to time.Time) ([]domain.DailyPrice, error) {
	if c.cbrDynamicURL == "" {
		return nil, errNoHistory
	}
	code, err := c.cbrCode(ctx, asset.Ticker)
	if err != nil {
		return nil, err
	}
	query := url.Values{"date_req1": {from.Format("02/01/2006")}, "date_req2": {to.Format("02/01/2006")}, "VAL_NM_RQ": {code}}
	var body struct {
		Records []struct {
			Date    string `xml:"Date,attr"`
			Nominal string `xml:"Nominal"`
			Value   string `xml:"Value"`
		} `xml:"Record"`
	}
	if err := c.getCBRXML(ctx, c.cbrDynamicURL+"?"+query.Encode(), &body); err != nil {
		return nil, err
	}
	rates := make([]domain.DailyPrice, 0, len(body.Records))
	for _, record := range body.Records {
		day, err := time.Parse("02.01.2006", record.Date)
		if err != nil {
			return nil, err
		}
		value, err := domain.ParseDecimal(record.Value)
		if err != nil {
			return nil, err
		}
		nominal, err := strconv.ParseInt(strings.TrimSpace(record.Nominal), 10, 64)
		if err != nil || nominal <= 0 {
			return nil, fmt.Errorf("некорректный номинал %q", record.Nominal)
		}
		rates = append(rates, dailyPrice(asset, domain.RUB, day, value/nominal))
	}
	return rates, nil
}

func (c *Client) cbrCode(ctx context.Context, currency string) (string, error) {
	if currency == string(domain.USD) {
		return cbrUSDCode, nil
	}
	var body struct {
		Valutes []struct {
			ID       string `xml:"ID,attr"`
			CharCode string `xml:"CharCode"`
		} `xml:"Valute"`
	}
	if err := c.getCBRXML(ctx, c.cbrDailyURL, &body); err != nil {
		return "", err
	}
	for _, valute := range body.Valutes {
		if valute.CharCode == currency {
			return valute.ID, nil
		}
	}
	return "", fmt.Errorf("валюта %s не найдена", currency)
}

func (c *Client) getCBRXML(ctx context.Context, endpoint string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", cbrUserAgent)
	response, err := c.client.Do(request)
	if err != nil {
		return err
	}
	defer c.closeResponseBody(ctx, response.Body)
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<16))
		return fmt.Errorf("HTTP %d", response.StatusCode)
	}
	decoder := xml.NewDecoder(io.LimitReader(response.Body, 1<<20))
	decoder.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	return decoder.Decode(target)
}
