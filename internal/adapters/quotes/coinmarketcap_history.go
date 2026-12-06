package quotes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type cmcHistory struct {
	from, to, until time.Time
	points          []cmcHistoryPoint
}

type cmcHistoryPoint struct {
	day   time.Time
	price int64
}

func (c *Client) MarketCapHistory(ctx context.Context, assets []domain.Asset, from, to time.Time) ([]domain.DailyPrice, error) {
	if c.cmc == nil || len(assets) == 0 {
		return nil, nil
	}
	now := time.Now().UTC()
	from = maxTime(from, now.Truncate(24*time.Hour).AddDate(0, 0, -364))
	to = minTime(to, now.Truncate(24*time.Hour).AddDate(0, 0, -1))
	if to.Before(from) {
		return nil, nil
	}
	var tickers []string
	for _, asset := range assets {
		tickers = append(tickers, asset.Ticker)
	}
	ids, err := c.cmc.lookup(ctx, tickers)
	if err != nil || len(ids) == 0 {
		return nil, err
	}

	select {
	case c.cmc.historyTurn <- struct{}{}:
		defer func() { <-c.cmc.historyTurn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	missing := map[string]int{}
	for id, cached := range c.cmc.history {
		if !cached.until.After(now) {
			delete(c.cmc.history, id)
		}
	}
	for ticker, id := range ids {
		cached, ok := c.cmc.history[id]
		if !ok || from.Before(cached.from) || to.After(cached.to) {
			missing[ticker] = id
		}
	}
	for _, batch := range chunks(strings.Split(cmcQueryIDs(missing), ",")) {
		if len(missing) == 0 {
			break
		}
		cutoff := 24*time.Hour - time.Second
		query := url.Values{
			"id": {strings.Join(batch, ",")}, "convert": {"USD"}, "interval": {"24h"},
			"time_start": {from.Add(-time.Second).Format(time.RFC3339)}, "time_end": {to.Add(cutoff).Format(time.RFC3339)},
		}
		var body map[string]struct {
			Quotes []struct {
				Timestamp time.Time `json:"timestamp"`
				Quote     map[string]struct {
					Price json.Number `json:"price"`
				} `json:"quote"`
			} `json:"quotes"`
		}
		if err := c.cmc.get(ctx, "/v3/cryptocurrency/quotes/historical", query, &body); err != nil {
			return nil, err
		}
		for _, key := range batch {
			id, err := strconv.Atoi(key)
			if err != nil {
				return nil, fmt.Errorf("CoinMarketCap: некорректный ID истории: %w", err)
			}
			cached := cmcHistory{from: from, to: to, until: now.Add(12 * time.Hour)}
			for _, snapshot := range body[key].Quotes {
				day := snapshot.Timestamp.UTC().Truncate(24 * time.Hour)
				value, err := domain.ParseDecimal(snapshot.Quote["USD"].Price.String())
				if err == nil && value > 0 && !day.Before(from) && !day.After(to) {
					cached.points = append(cached.points, cmcHistoryPoint{day: day, price: value})
				}
			}
			slices.SortFunc(cached.points, func(a, b cmcHistoryPoint) int { return a.day.Compare(b.day) })
			c.cmc.history[id] = cached
		}
	}
	var prices []domain.DailyPrice
	for _, asset := range assets {
		for _, point := range c.cmc.history[ids[asset.Ticker]].points {
			if !point.day.Before(from) && !point.day.After(to) {
				prices = append(prices, dailyPrice(asset, domain.USD, point.day, point.price))
			}
		}
	}
	return prices, nil
}

func maxTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

func minTime(a, b time.Time) time.Time {
	if a.After(b) {
		return b
	}
	return a
}
