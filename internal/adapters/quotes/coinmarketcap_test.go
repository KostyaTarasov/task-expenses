package quotes

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestMarketCapBatchUsesExactIDsAndOneCurrency(t *testing.T) {
	var calls atomic.Int32
	stamp := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/simple/price" {
			t.Errorf("path: %s", r.URL.Path)
		}
		calls.Add(1)
		if r.Header.Get("X-CMC_PRO_API_KEY") != "fixture" || r.URL.Query().Get("id") != "1,25220,42885" || r.URL.Query().Get("convert") != "USD" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		_, _ = fmt.Fprintf(w, `{"status":{"error_code":"0"},"data":[{"id":1,"quotes":[{"symbol":"USD","price":5,"last_updated":%q}]},{"id":25220,"quotes":[{"symbol":"USD","price":0.01,"last_updated":%q}]},{"id":42885,"quotes":[{"symbol":"USD","price":3,"last_updated":%q}]}]}`, stamp.Format(time.RFC3339), stamp.Format(time.RFC3339), stamp.Format(time.RFC3339))
	}))
	defer server.Close()
	client := New(server.URL, server.URL, time.Second).WithCoinMarketCap(server.URL, "fixture")
	client.cmc.rate = 100_0000_0000
	client.cmc.rateUntil = time.Now().Add(time.Hour)
	prices, err := client.Fetch(context.Background(), []domain.Asset{
		{Type: domain.CryptoAsset, Ticker: "BTC"},
		{Type: domain.CryptoAsset, Ticker: "BITCOIN"},
		{Type: domain.CryptoAsset, Ticker: "ANTX"},
	})
	if err != nil || calls.Load() != 1 || len(prices) != 6 {
		t.Fatalf("prices=%v calls=%d err=%v", prices, calls.Load(), err)
	}
	for _, price := range prices {
		if !price.UpdatedAt.Equal(stamp) {
			t.Errorf("время провайдера потеряно: %v", price)
		}
		if price.Ticker == "BITCOIN" && price.Currency == domain.RUB && price.Price != 1_0000_0000 {
			t.Errorf("неверная цена Ethereum-токена: %v", price)
		}
	}
}

func TestMarketCapHistoryCachesWithoutAnotherRequest(t *testing.T) {
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -2)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v3/cryptocurrency/quotes/historical" || r.URL.Query().Get("id") != "1,25220" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		_, _ = fmt.Fprintf(w, `{"data":{"1":{"quotes":[{"timestamp":%q,"quote":{"USD":{"price":5}}}]},"25220":{"quotes":[{"timestamp":%q,"quote":{"USD":{"price":0.01}}}]}}}`, day.Format(time.RFC3339), day.Format(time.RFC3339))
	}))
	defer server.Close()
	client := New(server.URL, server.URL, time.Second).WithCoinMarketCap(server.URL, "fixture")
	assets := []domain.Asset{{Type: domain.CryptoAsset, Ticker: "BTC"}, {Type: domain.CryptoAsset, Ticker: "BITCOIN"}}
	for range 2 {
		prices, err := client.MarketCapHistory(context.Background(), assets, day, day.AddDate(0, 0, 1))
		if err != nil || len(prices) != 2 || prices[1].Ticker != "BITCOIN" || prices[1].Price != 1_000_000 {
			t.Fatalf("prices=%v err=%v", prices, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestMarketCapPausesAfter429WithoutTryingOldProvider(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	client := New(server.URL, server.URL, time.Second).WithCoinMarketCap(server.URL, "fixture")
	for range 2 {
		_, err := client.Fetch(context.Background(), []domain.Asset{{Type: domain.CryptoAsset, Ticker: "BTC"}})
		if err == nil {
			t.Fatal("ошибка 429 скрыта")
		}
	}
	if requests.Load() != 1 {
		t.Fatalf("requests=%d", requests.Load())
	}
}
