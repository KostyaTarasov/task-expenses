// Package quotes получает котировки из бесплатных API без ключей:
// крипта — CoinGecko (сразу в USD и RUB), акции — Московская биржа (ISS, режим TQBR).
// Все тикеры одного типа запрашиваются одним HTTP-запросом.
package quotes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	DefaultCoinGeckoURL = "https://api.coingecko.com/api/v3"
	DefaultMOEXURL      = "https://iss.moex.com/iss"
	DefaultCBRURL       = "https://www.cbr-xml-daily.ru"
	batchSize           = 50
)

type Client struct {
	coinGeckoURL string
	moexURL      string
	cbrURL       string
	client       *http.Client
	logger       *slog.Logger

	// coins — id монет CoinGecko, найденные поиском для тикеров, которых нет в ответе по тикеру; пустой id —
	// поиск ничего не нашёл. Найденное помнится coinSearchTTL, чтобы не искать при каждом открытии портфеля.
	coinsMu sync.Mutex
	coins   map[string]foundCoin
}

type foundCoin struct {
	id    string
	until time.Time
}

// coinSearchTTL — сколько помнить результат поиска монеты; maxCoinSearches — сколько тикеров искать за раз:
// бесплатный CoinGecko ограничивает частоту запросов.
const (
	coinSearchTTL   = 24 * time.Hour
	maxCoinSearches = 5
)

func New(coinGeckoURL, moexURL string, timeout time.Duration) *Client {
	return &Client{
		coinGeckoURL: strings.TrimRight(coinGeckoURL, "/"),
		moexURL:      strings.TrimRight(moexURL, "/"),
		cbrURL:       DefaultCBRURL,
		client:       &http.Client{Timeout: timeout},
		coins:        map[string]foundCoin{},
		logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// WithLogger пишет в лог, какие монеты найдены поиском: по нему видно, если поиск выбрал не ту монету.
func (c *Client) WithLogger(logger *slog.Logger) *Client {
	c.logger = logger
	return c
}

// Fetch возвращает найденные цены; отсутствующие тикеры просто не попадают в результат.
func (c *Client) Fetch(ctx context.Context, assets []domain.Asset) ([]domain.AssetPrice, error) {
	var crypto, stocks []string
	for _, asset := range assets {
		switch asset.Type {
		case domain.CryptoAsset:
			crypto = append(crypto, asset.Ticker)
		case domain.StockAsset:
			stocks = append(stocks, asset.Ticker)
		}
	}
	// Провайдеры разные и друг от друга не зависят, поэтому спрашиваем их одновременно: ждём самого
	// медленного, а не сумму. Внутри провайдера пачки идут по очереди, как и раньше.
	var cryptoPrices, stockPrices []domain.AssetPrice
	var cryptoErrs, stockErrs []error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for _, batch := range chunks(crypto) {
			found, err := c.fetchCrypto(ctx, batch)
			cryptoPrices = append(cryptoPrices, found...)
			if err != nil {
				cryptoErrs = append(cryptoErrs, fmt.Errorf("CoinGecko: %w", err))
			}
		}
	}()
	go func() {
		defer wg.Done()
		for _, batch := range chunks(stocks) {
			found, err := c.fetchStocks(ctx, batch)
			stockPrices = append(stockPrices, found...)
			if err != nil {
				stockErrs = append(stockErrs, fmt.Errorf("MOEX: %w", err))
			}
		}
	}()
	wg.Wait()
	return append(cryptoPrices, stockPrices...), errors.Join(append(cryptoErrs, stockErrs...)...)
}

// coinGeckoIDs — переименованные монеты, у которых по тикеру CoinGecko отдаёт не ту монету или ничего:
// GRAM — новое имя Toncoin, а по тикеру TON нашлась бы другая монета.
var coinGeckoIDs = map[string]string{"GRAM": "toncoin", "TON": "toncoin"}

// fetchCrypto спрашивает цены по тикерам, а тикеры, которых в ответе нет, ищет поиском CoinGecko и спрашивает
// по найденному id: так находятся переименованные и малоизвестные монеты, которых нет в списке выше.
func (c *Client) fetchCrypto(ctx context.Context, tickers []string) ([]domain.AssetPrice, error) {
	bySymbol, byID := map[string]string{}, map[string]string{}
	var symbols, ids []string
	for _, ticker := range tickers {
		if id := c.coinID(ticker); id != "" {
			if _, ok := byID[id]; !ok {
				ids = append(ids, id)
			}
			byID[id] = ticker
			continue
		}
		key := strings.ToLower(ticker)
		bySymbol[key] = ticker
		symbols = append(symbols, key)
	}
	prices, err := c.fetchCoinGecko(ctx, "symbols", symbols, bySymbol)
	if err != nil {
		return prices, err
	}
	priced := map[string]bool{}
	for _, price := range prices {
		priced[price.Ticker] = true
	}
	searches := 0
	for _, key := range symbols {
		ticker := bySymbol[key]
		if priced[ticker] || searches == maxCoinSearches || c.searched(ticker) {
			continue
		}
		searches++
		id, err := c.searchCoin(ctx, ticker)
		if err != nil {
			// Цены по тикерам уже есть; без поиска этот тикер просто останется без цены до следующего раза.
			c.logger.Warn("поиск монеты в CoinGecko не ответил", "ticker", ticker, "error", err)
			break
		}
		if id != "" {
			if _, ok := byID[id]; !ok {
				ids = append(ids, id)
			}
			byID[id] = ticker
		}
	}
	found, err := c.fetchCoinGecko(ctx, "ids", ids, byID)
	return append(prices, found...), err
}

// coinID — id монеты из списка переименований или из прошлого поиска.
func (c *Client) coinID(ticker string) string {
	if id, ok := coinGeckoIDs[ticker]; ok {
		return id
	}
	c.coinsMu.Lock()
	defer c.coinsMu.Unlock()
	if coin, ok := c.coins[ticker]; ok && time.Now().Before(coin.until) {
		return coin.id
	}
	return ""
}

// searched — искали ли тикер недавно и ничего не нашли.
func (c *Client) searched(ticker string) bool {
	c.coinsMu.Lock()
	defer c.coinsMu.Unlock()
	coin, ok := c.coins[ticker]
	return ok && coin.id == "" && time.Now().Before(coin.until)
}

// searchCoin ищет монету по тикеру: подходит только точное совпадение тикера (или, если его нет, названия),
// из подходящих — самая крупная по капитализации, а без рейтинга у всех — первая в выдаче.
func (c *Client) searchCoin(ctx context.Context, ticker string) (string, error) {
	var body struct {
		Coins []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Symbol string `json:"symbol"`
			Rank   *int   `json:"market_cap_rank"`
		} `json:"coins"`
	}
	if err := c.get(ctx, c.coinGeckoURL+"/search?"+url.Values{"query": {ticker}}.Encode(), &body); err != nil {
		return "", err
	}
	best, bestRank := "", 0
	for _, field := range []func(name, symbol string) string{
		func(_, symbol string) string { return symbol },
		func(name, _ string) string { return name },
	} {
		for _, coin := range body.Coins {
			if !strings.EqualFold(field(coin.Name, coin.Symbol), ticker) {
				continue
			}
			switch {
			case best == "":
				best = coin.ID
				if coin.Rank != nil {
					bestRank = *coin.Rank
				}
			case coin.Rank != nil && (bestRank == 0 || *coin.Rank < bestRank):
				best, bestRank = coin.ID, *coin.Rank
			}
		}
		if best != "" {
			break
		}
	}
	c.coinsMu.Lock()
	c.coins[ticker] = foundCoin{id: best, until: time.Now().Add(coinSearchTTL)}
	c.coinsMu.Unlock()
	if best == "" {
		c.logger.Warn("монета не найдена поиском CoinGecko", "ticker", ticker)
	} else {
		c.logger.Info("монета найдена поиском CoinGecko", "ticker", ticker, "coin_id", best, "market_cap_rank", bestRank)
	}
	return best, nil
}

// fetchCoinGecko спрашивает цены по тикерам (param=symbols) или по id монет (param=ids); ticker — какой тикер
// приложения стоит за каждым ключом ответа.
func (c *Client) fetchCoinGecko(ctx context.Context, param string, keys []string, ticker map[string]string) ([]domain.AssetPrice, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	query := url.Values{}
	query.Set(param, strings.Join(keys, ","))
	query.Set("vs_currencies", "usd,rub")
	var body map[string]map[string]json.Number
	if err := c.get(ctx, c.coinGeckoURL+"/simple/price?"+query.Encode(), &body); err != nil {
		return nil, err
	}
	now := time.Now()
	var prices []domain.AssetPrice
	for _, key := range keys {
		quote, ok := body[key]
		if !ok {
			continue
		}
		for field, currency := range map[string]domain.Currency{"usd": domain.USD, "rub": domain.RUB} {
			raw, ok := quote[field]
			if !ok {
				continue
			}
			value, err := domain.ParseDecimal(raw.String())
			if err != nil {
				return prices, fmt.Errorf("цена %s: %w", ticker[key], err)
			}
			prices = append(prices, domain.AssetPrice{Asset: domain.Asset{Type: domain.CryptoAsset, Ticker: ticker[key]}, Currency: currency, Price: domain.Price(value), UpdatedAt: now})
		}
	}
	return prices, nil
}

type issTable struct {
	Columns []string `json:"columns"`
	Data    [][]any  `json:"data"`
}

func (t issTable) values(column string) map[string]string {
	index, secid := -1, -1
	for i, name := range t.Columns {
		switch name {
		case column:
			index = i
		case "SECID":
			secid = i
		}
	}
	result := map[string]string{}
	if index < 0 || secid < 0 {
		return result
	}
	for _, row := range t.Data {
		if len(row) <= index || len(row) <= secid {
			continue
		}
		ticker, _ := row[secid].(string)
		if number, ok := row[index].(json.Number); ok && ticker != "" && number.String() != "0" {
			result[ticker] = number.String()
		}
	}
	return result
}

func (c *Client) fetchStocks(ctx context.Context, tickers []string) ([]domain.AssetPrice, error) {
	query := url.Values{}
	query.Set("securities", strings.Join(tickers, ","))
	query.Set("iss.meta", "off")
	query.Set("iss.only", "securities,marketdata")
	query.Set("securities.columns", "SECID,PREVPRICE")
	query.Set("marketdata.columns", "SECID,LAST,LCURRENTPRICE")
	var body struct {
		Securities issTable `json:"securities"`
		Marketdata issTable `json:"marketdata"`
	}
	if err := c.get(ctx, c.moexURL+"/engines/stock/markets/shares/boards/TQBR/securities.json?"+query.Encode(), &body); err != nil {
		return nil, err
	}
	// Вне торговой сессии LAST пуст — берём текущую оценку или цену закрытия.
	sources := []map[string]string{body.Marketdata.values("LAST"), body.Marketdata.values("LCURRENTPRICE"), body.Securities.values("PREVPRICE")}
	now := time.Now()
	var prices []domain.AssetPrice
	for _, ticker := range tickers {
		for _, source := range sources {
			raw, ok := source[ticker]
			if !ok {
				continue
			}
			value, err := domain.ParseDecimal(raw)
			if err != nil {
				return prices, fmt.Errorf("цена %s: %w", ticker, err)
			}
			prices = append(prices, domain.AssetPrice{Asset: domain.Asset{Type: domain.StockAsset, Ticker: ticker}, Currency: domain.RUB, Price: domain.Price(value), UpdatedAt: now})
			break
		}
	}
	return prices, nil
}

var errNoRates = errors.New("курсы на эту дату не опубликованы")

func (c *Client) Rate(ctx context.Context, currency string, date time.Time) (domain.Price, error) {
	for back := 0; back < 10; back++ {
		day := date.AddDate(0, 0, -back)
		var body struct {
			Valute map[string]struct {
				Nominal json.Number `json:"Nominal"`
				Value   json.Number `json:"Value"`
			} `json:"Valute"`
		}
		err := c.get(ctx, c.cbrURL+day.Format("/archive/2006/01/02/daily_json.js"), &body)
		if errors.Is(err, errNoRates) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("ЦБ: %w", err)
		}
		valute, ok := body.Valute[currency]
		if !ok {
			return 0, fmt.Errorf("ЦБ: валюта %s не найдена", currency)
		}
		value, err := domain.ParseDecimal(valute.Value.String())
		if err != nil {
			return 0, fmt.Errorf("ЦБ: курс %s: %w", currency, err)
		}
		nominal, err := valute.Nominal.Int64()
		if err != nil || nominal <= 0 {
			return 0, fmt.Errorf("ЦБ: некорректный номинал %s", currency)
		}
		return domain.Price(value / nominal), nil
	}
	return 0, fmt.Errorf("ЦБ: %w", errNoRates)
}

func (c *Client) get(ctx context.Context, endpoint string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound && strings.Contains(endpoint, "/archive/") {
		return errNoRates
	}
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<16))
		return fmt.Errorf("HTTP %d", response.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func chunks(items []string) [][]string {
	var result [][]string
	for len(items) > 0 {
		n := min(batchSize, len(items))
		result = append(result, items[:n])
		items = items[n:]
	}
	return result
}
