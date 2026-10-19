package quotes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestFetchBatchesByProvider(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/cg/simple/price":
			if r.URL.Query().Get("symbols") != "eth,shib" {
				t.Errorf("symbols = %q", r.URL.Query().Get("symbols"))
			}
			_, _ = w.Write([]byte(`{"eth":{"usd":2420.02,"rub":200014},"shib":{"usd":1.2e-05,"rub":0.001}}`))
		case "/iss/engines/stock/markets/shares/boards/TQBR/securities.json":
			_, _ = w.Write([]byte(`{"securities":{"columns":["SECID","PREVPRICE"],"data":[["LKOH",6051.5],["SBER",287.29]]},
				"marketdata":{"columns":["SECID","LAST","LCURRENTPRICE"],"data":[["LKOH",null,6042],["SBER",289.62,289.29]]}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := New(server.URL+"/cg", server.URL+"/iss", time.Second)
	prices, err := client.Fetch(context.Background(), []domain.Asset{
		{Type: domain.CryptoAsset, Ticker: "ETH"}, {Type: domain.CryptoAsset, Ticker: "SHIB"},
		{Type: domain.StockAsset, Ticker: "SBER"}, {Type: domain.StockAsset, Ticker: "LKOH"}, {Type: domain.StockAsset, Ticker: "NOPE"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatalf("requests = %d; want one per provider", requests.Load())
	}
	got := map[string]domain.Price{}
	for _, price := range prices {
		got[price.Ticker+"/"+string(price.Currency)] = price.Price
	}
	want := map[string]domain.Price{
		"ETH/USD": 242002000000, "ETH/RUB": 20001400000000, "SHIB/USD": 1200, "SHIB/RUB": 100000,
		"SBER/RUB": 28962000000, "LKOH/RUB": 604200000000,
	}
	if len(got) != len(want) {
		t.Fatalf("prices = %v", got)
	}
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("%s = %d; want %d", key, got[key], value)
		}
	}
}
