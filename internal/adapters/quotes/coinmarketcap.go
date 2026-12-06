package quotes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const DefaultCoinMarketCapURL = "https://pro-api.coinmarketcap.com"

var cmcIDs = map[string]int{
	"AAPLX": 36994, "ANTX": 42885, "BITCOIN": 25220, "BTC": 1, "ETH": 1027,
	"GRAM": 11419, "TON": 11419, "MRVLX": 37050, "NVDAX": 36992, "SOL": 5426,
	"TSLAX": 37004, "XAUT": 5176, "XLM": 512,
}

type coinMarketCap struct {
	endpoint, key string
	http          *http.Client
	mu            sync.Mutex
	ids           map[string]cmcID
	rate          domain.Price
	rateUntil     time.Time
	retryAt       time.Time
	historyTurn   chan struct{}
	history       map[int]cmcHistory
}

type cmcID struct {
	id    int
	until time.Time
}

func (c *Client) WithCoinMarketCap(endpoint, key string) *Client {
	if key != "" {
		client := *c.client
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		c.cmc = &coinMarketCap{endpoint: strings.TrimRight(endpoint, "/"), key: key, http: &client, ids: map[string]cmcID{}, historyTurn: make(chan struct{}, 1), history: map[int]cmcHistory{}}
	}
	return c
}

func (c *Client) UsesCoinMarketCap() bool { return c.cmc != nil }

func (c *coinMarketCap) get(ctx context.Context, path string, query url.Values, data any) error {
	c.mu.Lock()
	waiting := time.Now().Before(c.retryAt)
	c.mu.Unlock()
	if waiting {
		return fmt.Errorf("CoinMarketCap: пауза после ограничения запросов")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+path+"?"+query.Encode(), nil)
	if err != nil {
		return fmt.Errorf("CoinMarketCap: создание запроса: %w", err)
	}
	req.Header.Set("X-CMC_PRO_API_KEY", c.key)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("CoinMarketCap: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		pause := 15 * time.Minute
		if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 && seconds <= 86400 {
			pause = max(pause, time.Duration(seconds)*time.Second)
		}
		c.mu.Lock()
		c.retryAt = time.Now().Add(pause)
		c.mu.Unlock()
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("CoinMarketCap: HTTP %d", resp.StatusCode)
	}
	body := struct {
		Data   any `json:"data"`
		Status struct {
			ErrorCode json.RawMessage `json:"error_code"`
		} `json:"status"`
	}{Data: data}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return fmt.Errorf("CoinMarketCap: чтение ответа: %w", err)
	}
	if code := strings.Trim(string(body.Status.ErrorCode), "\""); code != "" && code != "0" {
		return fmt.Errorf("CoinMarketCap: API вернул ошибку")
	}
	return nil
}

func (c *coinMarketCap) lookup(ctx context.Context, tickers []string) (map[string]int, error) {
	result := make(map[string]int, len(tickers))
	var unresolved []string
	c.mu.Lock()
	for _, ticker := range tickers {
		if id, ok := cmcIDs[ticker]; ok {
			result[ticker] = id
		} else if cached := c.ids[ticker]; cached.until.After(time.Now()) {
			if cached.id > 0 {
				result[ticker] = cached.id
			}
		} else {
			unresolved = append(unresolved, ticker)
		}
	}
	c.mu.Unlock()
	if len(unresolved) == 0 {
		return result, nil
	}
	var rows []struct {
		ID     int    `json:"id"`
		Symbol string `json:"symbol"`
	}
	if err := c.get(ctx, "/v1/cryptocurrency/map", url.Values{"symbol": {strings.Join(unresolved, ",")}, "listing_status": {"active"}}, &rows); err != nil {
		return result, err
	}
	matches := map[string]int{}
	for _, row := range rows {
		if previous := matches[row.Symbol]; previous != 0 && previous != row.ID {
			matches[row.Symbol] = -1
		} else {
			matches[row.Symbol] = row.ID
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ticker := range unresolved {
		id := matches[ticker]
		c.ids[ticker] = cmcID{id, time.Now().Add(24 * time.Hour)}
		if id > 0 {
			result[ticker] = id
		}
	}
	return result, nil
}

func cmcQueryIDs(ids map[string]int) string {
	values := make([]int, 0, len(ids))
	for _, id := range ids {
		values = append(values, id)
	}
	slices.Sort(values)
	parts := make([]string, 0, len(values))
	for _, id := range slices.Compact(values) {
		parts = append(parts, strconv.Itoa(id))
	}
	return strings.Join(parts, ",")
}

func (c *Client) marketCapPrices(ctx context.Context, tickers []string) ([]domain.AssetPrice, error) {
	if len(tickers) == 0 {
		return nil, nil
	}
	ids, lookupErr := c.cmc.lookup(ctx, tickers)
	if len(ids) == 0 {
		return nil, lookupErr
	}
	var rows []struct {
		ID     int `json:"id"`
		Quotes []struct {
			Symbol    string      `json:"symbol"`
			Price     json.Number `json:"price"`
			UpdatedAt time.Time   `json:"last_updated"`
		} `json:"quotes"`
	}
	query := url.Values{"id": {cmcQueryIDs(ids)}, "convert": {"USD"}, "include_last_updated": {"true"}}
	if err := c.cmc.get(ctx, "/v2/simple/price", query, &rows); err != nil {
		return nil, errors.Join(lookupErr, err)
	}
	now := time.Now()
	byID := make(map[int]domain.AssetPrice, len(rows))
	for _, row := range rows {
		for _, quote := range row.Quotes {
			price, err := domain.ParseDecimal(quote.Price.String())
			if quote.Symbol != "USD" || err != nil || price <= 0 || quote.UpdatedAt.IsZero() || quote.UpdatedAt.After(now.Add(time.Minute)) {
				continue
			}
			byID[row.ID] = domain.AssetPrice{Currency: domain.USD, Price: domain.Price(price), UpdatedAt: quote.UpdatedAt}
		}
	}
	if len(byID) == 0 {
		return nil, errors.Join(lookupErr, fmt.Errorf("CoinMarketCap: нет актуальных котировок USD"))
	}
	rate, rateErr := c.marketCapUSDRate(ctx, now)
	var prices []domain.AssetPrice
	for _, ticker := range tickers {
		price, ok := byID[ids[ticker]]
		if !ok {
			continue
		}
		price.Asset = domain.Asset{Type: domain.CryptoAsset, Ticker: ticker}
		prices = append(prices, price)
		if rate > 0 {
			price.Currency, price.Price = domain.RUB, domain.ConvertPrice(price.Price, rate)
			prices = append(prices, price)
		}
	}
	return prices, errors.Join(lookupErr, rateErr)
}

func (c *Client) marketCapUSDRate(ctx context.Context, now time.Time) (domain.Price, error) {
	c.cmc.mu.Lock()
	rate, until := c.cmc.rate, c.cmc.rateUntil
	c.cmc.mu.Unlock()
	if now.Before(until) {
		return rate, nil
	}
	rate, err := c.Rate(ctx, string(domain.USD), now)
	if err != nil {
		return 0, err
	}
	if rate <= 0 {
		return 0, errNoRates
	}
	c.cmc.mu.Lock()
	c.cmc.rate, c.cmc.rateUntil = rate, now.Add(time.Hour)
	c.cmc.mu.Unlock()
	return rate, nil
}
