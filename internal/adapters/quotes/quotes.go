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
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	DefaultCoinGeckoURL      = "https://api.coingecko.com/api/v3"
	DefaultMOEXURL           = "https://" + moexISSHost + "/iss"
	DefaultCBRURL            = "https://www.cbr-xml-daily.ru"
	batchSize                = 50
	cbrMinInterval           = 2 * time.Second
	maxCoinGecko429Retries   = 1
	maxCoinGecko429RetryWait = 2 * time.Second
	coinGecko429FallbackWait = time.Second
)

type Client struct {
	coinGeckoURL  string
	moexURL       string
	cbrURL        string
	binanceURL    string
	cbrDynamicURL string
	cbrDailyURL   string
	client        *http.Client
	moexClient    *http.Client
	logger        *slog.Logger

	coinsMu sync.Mutex
	coins   map[string]foundCoin

	historyMu     sync.Mutex
	lastCoinGecko time.Time

	cbrTurn    chan struct{}
	cbrNext    time.Time
	cbrSpacing time.Duration
}

type foundCoin struct {
	id       string
	until    time.Time
	failures int
}

const (
	coinSearchTTL   = 24 * time.Hour
	maxCoinSearches = 5
)

func searchBackoff(failures int) time.Duration {
	return time.Second << min(max(failures-1, 0), 5)
}

func New(coinGeckoURL, moexURL string, timeout time.Duration) *Client {
	return &Client{
		coinGeckoURL:  strings.TrimRight(coinGeckoURL, "/"),
		moexURL:       strings.TrimRight(moexURL, "/"),
		cbrURL:        DefaultCBRURL,
		binanceURL:    DefaultBinanceURL,
		cbrDynamicURL: DefaultCBRDynamicURL,
		cbrDailyURL:   DefaultCBRDailyURL,
		client:        &http.Client{Timeout: timeout},
		moexClient:    newMOEXClient(timeout),
		coins:         map[string]foundCoin{},
		logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		cbrTurn:       make(chan struct{}, 1),
		cbrSpacing:    cbrMinInterval,
	}
}

// WithLogger пишет в лог, какие монеты найдены поиском: по нему видно, если поиск выбрал не ту монету.
func (c *Client) WithLogger(logger *slog.Logger) *Client {
	c.logger = logger
	return c
}

// Fetch возвращает найденные цены; отсутствующие тикеры просто не попадают в результат.
func (c *Client) Fetch(ctx context.Context, assets []domain.Asset) ([]domain.AssetPrice, error) {
	started := time.Now()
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
	var cryptoDuration, stockDuration time.Duration
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		start := time.Now()
		defer func() { cryptoDuration = time.Since(start) }()
		for _, batch := range chunks(crypto) {
			found, err := c.fetchCrypto(ctx, batch, false)
			cryptoPrices = append(cryptoPrices, found...)
			if err != nil {
				cryptoErrs = append(cryptoErrs, fmt.Errorf("CoinGecko: %w", err))
			}
		}
	}()
	go func() {
		defer wg.Done()
		start := time.Now()
		defer func() { stockDuration = time.Since(start) }()
		for _, batch := range chunks(stocks) {
			found, err := c.fetchStocks(ctx, batch)
			stockPrices = append(stockPrices, found...)
			if err != nil {
				stockErrs = append(stockErrs, fmt.Errorf("MOEX: %w", err))
			}
		}
	}()
	wg.Wait()
	c.logger.Info("загрузка котировок", "crypto_ms", cryptoDuration.Milliseconds(), "stocks_ms", stockDuration.Milliseconds(), "crypto_assets", len(crypto), "stock_assets", len(stocks), "total_ms", time.Since(started).Milliseconds())
	return append(cryptoPrices, stockPrices...), errors.Join(append(cryptoErrs, stockErrs...)...)
}

func (c *Client) Resolve(ctx context.Context, asset domain.Asset) ([]domain.AssetPrice, error) {
	if asset.Type != domain.CryptoAsset {
		return c.fetchStocks(ctx, []string{asset.Ticker})
	}
	return c.fetchCrypto(ctx, []string{asset.Ticker}, true)
}

// coinGeckoIDs — монеты, у которых по тикеру CoinGecko отдаёт не ту монету или ничего, и возможные id в порядке
// проверки: берётся первый, по которому пришла цена. GRAM — новое имя Toncoin, а по тикеру TON нашлась бы другая
// монета; в API у Toncoin id the-open-network, а toncoin и gram — на случай переименования.
var coinGeckoIDs = map[string][]string{
	"GRAM": {"the-open-network", "toncoin", "gram"},
	"TON":  {"the-open-network", "toncoin", "gram"},
	"ANTX": {"anthropic-xstock"},
}

func (c *Client) fetchCrypto(ctx context.Context, tickers []string, thorough bool) ([]domain.AssetPrice, error) {
	started := time.Now()
	var symbolsDuration, knownDuration, searchDuration, foundDuration time.Duration
	if len(tickers) > 0 {
		defer func() {
			c.logger.Info("этапы CoinGecko", "symbols_ms", symbolsDuration.Milliseconds(), "known_ids_ms", knownDuration.Milliseconds(), "search_ms", searchDuration.Milliseconds(), "found_ids_ms", foundDuration.Milliseconds(), "total_ms", time.Since(started).Milliseconds(), "assets", len(tickers))
		}()
	}
	bySymbol := map[string]string{}
	var symbols []string
	var lookups []coinLookup
	for _, ticker := range tickers {
		if ids := c.coinIDs(ticker); len(ids) > 0 {
			lookups = append(lookups, coinLookup{ticker: ticker, ids: ids})
			continue
		}
		key := strings.ToLower(ticker)
		bySymbol[key] = ticker
		symbols = append(symbols, key)
	}
	var found []domain.AssetPrice
	var foundErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		start := time.Now()
		found, foundErr = c.fetchByIDs(ctx, lookups)
		knownDuration = time.Since(start)
	}()
	stageStarted := time.Now()
	prices, err := c.fetchCoinGecko(ctx, "symbols", symbols, bySymbol)
	symbolsDuration = time.Since(stageStarted)
	wg.Wait()
	prices = append(prices, found...)
	joinedErr := errors.Join(err, foundErr)
	if len(prices) == 0 && joinedErr != nil {
		return prices, joinedErr
	}
	if joinedErr != nil {
		c.logger.Warn("часть цен CoinGecko не загружена", "error", joinedErr)
	}
	knownPriced := map[string]bool{}
	for _, price := range found {
		knownPriced[price.Ticker] = true
	}
	priced := map[string]bool{}
	for _, price := range prices {
		priced[price.Ticker] = true
	}
	lookups = lookups[:0]
	stageStarted = time.Now()
	for _, ticker := range tickers {
		if !thorough && priced[ticker] {
			continue
		}
		if knownPriced[ticker] || len(lookups) == maxCoinSearches || c.searched(ticker) {
			continue
		}
		id, err := c.searchCoin(ctx, ticker)
		if err != nil {
			c.logger.Warn("поиск монеты в CoinGecko не ответил", "ticker", ticker, "error", err)
			break
		}
		if id != "" {
			lookups = append(lookups, coinLookup{ticker: ticker, ids: []string{id}})
		}
	}
	searchDuration = time.Since(stageStarted)
	stageStarted = time.Now()
	found, err = c.fetchByIDs(ctx, lookups)
	foundDuration = time.Since(stageStarted)
	if err != nil {
		c.logger.Warn("цены по найденным id CoinGecko не загружены", "error", err)
	}
	return replacePrices(prices, found), nil
}

// replacePrices заменяет цены по символу ценами, найденными поиском по id монеты.
func replacePrices(prices, found []domain.AssetPrice) []domain.AssetPrice {
	if len(found) == 0 {
		return prices
	}
	byAsset := map[domain.Asset]bool{}
	for _, price := range found {
		byAsset[price.Asset] = true
	}
	result := make([]domain.AssetPrice, 0, len(prices)+len(found))
	for _, price := range prices {
		if !byAsset[price.Asset] {
			result = append(result, price)
		}
	}
	return append(result, found...)
}

// coinLookup — тикер и id монеты CoinGecko, которые могут за ним стоять, в порядке предпочтения.
type coinLookup struct {
	ticker string
	ids    []string
}

// fetchByIDs спрашивает цены одним запросом по всем id и для каждого тикера берёт первый id, по которому пришла цена.
func (c *Client) fetchByIDs(ctx context.Context, lookups []coinLookup) ([]domain.AssetPrice, error) {
	var ids []string
	seen := map[string]bool{}
	for _, lookup := range lookups {
		for _, id := range lookup.ids {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	body, err := c.simplePrice(ctx, "ids", ids)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var prices []domain.AssetPrice
	for _, lookup := range lookups {
		for _, id := range lookup.ids {
			if quote := body[id]; len(quote) > 0 {
				found, err := quotePrices(lookup.ticker, quote, now)
				if err != nil {
					return prices, err
				}
				prices = append(prices, found...)
				if len(lookup.ids) > 1 {
					c.logger.Info("цена монеты взята по известному id CoinGecko", "ticker", lookup.ticker, "coin_id", id)
				}
				break
			}
		}
	}
	return prices, nil
}

// coinIDs — возможные id монеты: из списка переименований и из прошлого поиска.
func (c *Client) coinIDs(ticker string) []string {
	ids := append([]string(nil), coinGeckoIDs[ticker]...)
	c.coinsMu.Lock()
	defer c.coinsMu.Unlock()
	if coin, ok := c.coins[ticker]; ok && coin.id != "" && time.Now().Before(coin.until) && !slices.Contains(ids, coin.id) {
		ids = append(ids, coin.id)
	}
	return ids
}

// searched — искали ли тикер недавно и ничего не нашли.
func (c *Client) searched(ticker string) bool {
	c.coinsMu.Lock()
	defer c.coinsMu.Unlock()
	coin, ok := c.coins[ticker]
	return ok && coin.id == "" && time.Now().Before(coin.until)
}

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
		if ctx.Err() == nil {
			c.coinsMu.Lock()
			previous := c.coins[ticker]
			attempt := min(previous.failures+1, 6)
			c.coins[ticker] = foundCoin{until: time.Now().Add(searchBackoff(attempt)), failures: attempt}
			c.coinsMu.Unlock()
		}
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
	body, err := c.simplePrice(ctx, param, keys)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var prices []domain.AssetPrice
	for _, key := range keys {
		if quote, ok := body[key]; ok {
			found, err := quotePrices(ticker[key], quote, now)
			if err != nil {
				return prices, err
			}
			prices = append(prices, found...)
		}
	}
	return prices, nil
}

func (c *Client) simplePrice(ctx context.Context, param string, keys []string) (map[string]map[string]json.Number, error) {
	query := url.Values{}
	query.Set(param, strings.Join(keys, ","))
	query.Set("vs_currencies", "usd,rub")
	var body map[string]map[string]json.Number
	err := c.get(ctx, c.coinGeckoURL+"/simple/price?"+query.Encode(), &body)
	return body, err
}

func quotePrices(ticker string, quote map[string]json.Number, now time.Time) ([]domain.AssetPrice, error) {
	var prices []domain.AssetPrice
	for field, currency := range map[string]domain.Currency{"usd": domain.USD, "rub": domain.RUB} {
		raw, ok := quote[field]
		if !ok {
			continue
		}
		value, err := domain.ParseDecimal(raw.String())
		if err != nil {
			return prices, fmt.Errorf("цена %s: %w", ticker, err)
		}
		prices = append(prices, domain.AssetPrice{Asset: domain.Asset{Type: domain.CryptoAsset, Ticker: ticker}, Currency: currency, Price: domain.Price(value), UpdatedAt: now})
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
		if err := c.waitCBRTurn(ctx); err != nil {
			return 0, err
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

func (c *Client) waitCBRTurn(ctx context.Context) error {
	select {
	case c.cbrTurn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.cbrTurn }()
	timer := time.NewTimer(time.Until(c.cbrNext))
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return ctx.Err()
	}
	c.cbrNext = time.Now().Add(c.cbrSpacing)
	return nil
}

func (c *Client) get(ctx context.Context, endpoint string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	client := c.client
	if request.URL.Scheme == "https" && request.URL.Host == moexISSHost {
		client = c.moexClient
		if client == nil {
			return errors.New("MOEX: не удалось прочитать корневой сертификат НУЦ")
		}
	}
	var response *http.Response
	for attempt := 0; ; attempt++ {
		response, err = client.Do(request)
		if err != nil {
			return err
		}
		if response.StatusCode != http.StatusTooManyRequests || attempt >= maxCoinGecko429Retries || !isCoinGeckoSimplePrice(request) {
			break
		}
		wait, ok := coinGecko429RetryWait(response.Header.Get("Retry-After"), time.Now(), attempt)
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<16))
		c.closeResponseBody(ctx, response.Body)
		if !ok {
			break
		}
		if err := sleepCoinGecko429(ctx, wait); err != nil {
			return err
		}
	}
	defer c.closeResponseBody(ctx, response.Body)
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

func isCoinGeckoSimplePrice(request *http.Request) bool {
	return strings.HasSuffix(request.URL.Path, "/simple/price")
}

func coinGecko429RetryWait(header string, now time.Time, attempt int) (time.Duration, bool) {
	wait := coinGecko429FallbackWait << attempt
	if header = strings.TrimSpace(header); header != "" {
		if seconds, err := strconv.Atoi(header); err == nil {
			if seconds > int(maxCoinGecko429RetryWait.Seconds()) {
				return 0, false
			}
			wait = time.Duration(max(seconds, 0)) * time.Second
		} else if at, err := http.ParseTime(header); err == nil {
			wait = at.Sub(now)
		}
	}
	if wait < 0 {
		wait = 0
	}
	if wait > maxCoinGecko429RetryWait {
		return 0, false
	}
	return wait, true
}

func sleepCoinGecko429(ctx context.Context, wait time.Duration) error {
	if wait == 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *Client) closeResponseBody(ctx context.Context, body io.ReadCloser) {
	if err := body.Close(); err != nil {
		c.logger.WarnContext(ctx, "не удалось закрыть ответ поставщика котировок")
	}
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
