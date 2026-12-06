package quotes

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestFetchBatchesByProvider(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cg/search":
			_, _ = w.Write([]byte(`{"coins":[]}`))
		case "/cg/simple/price":
			requests.Add(1)
			if r.URL.Query().Get("ids") != "ethereum,stellar" {
				t.Errorf("ids = %q", r.URL.Query().Get("ids"))
			}
			_, _ = w.Write([]byte(`{"ethereum":{"usd":2420.02,"rub":200014},"stellar":{"usd":1.2e-05,"rub":0.001}}`))
		case "/iss/engines/stock/markets/shares/boards/TQBR/securities.json":
			requests.Add(1)
			_, _ = w.Write([]byte(`{"securities":{"columns":["SECID","PREVPRICE"],"data":[["LKOH",6051.5],["SBER",287.29]]},
				"marketdata":{"columns":["SECID","LAST","LCURRENTPRICE"],"data":[["LKOH",null,6042],["SBER",289.62,289.29]]}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := New(server.URL+"/cg", server.URL+"/iss", time.Second)
	prices, err := client.Fetch(context.Background(), []domain.Asset{
		{Type: domain.CryptoAsset, Ticker: "ETH"}, {Type: domain.CryptoAsset, Ticker: "XLM"},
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
		"ETH/USD": 242002000000, "ETH/RUB": 20001400000000, "XLM/USD": 1200, "XLM/RUB": 100000,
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

func TestRateFallsBackToLastPublishedDay(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archive/2024/12/15/daily_json.js", "/archive/2024/12/14/daily_json.js":
			http.NotFound(w, r)
		case "/archive/2024/12/13/daily_json.js":
			_, _ = w.Write([]byte(`{"Valute":{"USD":{"Nominal":1,"Value":102.7092},"AMD":{"Nominal":100,"Value":26.0123}}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := New(server.URL, server.URL, time.Second)
	client.cbrURL, client.cbrSpacing = server.URL, 0
	sunday := time.Date(2024, 12, 15, 0, 0, 0, 0, time.UTC)
	usd, err := client.Rate(context.Background(), "USD", sunday)
	if err != nil || usd != 10270920000 {
		t.Fatalf("USD = %d, %v", usd, err)
	}
	amd, err := client.Rate(context.Background(), "AMD", sunday)
	if err != nil || amd != 26012300 {
		t.Fatalf("AMD = %d, %v", amd, err)
	}
	if _, err := client.Rate(context.Background(), "XXX", sunday); err == nil {
		t.Fatal("unknown currency succeeded")
	}
}

func TestFetchAsksProvidersAtTheSameTime(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cg/search" {
			_, _ = w.Write([]byte(`{"coins":[]}`))
			return
		}
		time.Sleep(300 * time.Millisecond)
		switch r.URL.Path {
		case "/cg/simple/price":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			_, _ = w.Write([]byte(`{"securities":{"columns":["SECID","PREVPRICE"],"data":[["SBER",287.29]]},
				"marketdata":{"columns":["SECID","LAST","LCURRENTPRICE"],"data":[["SBER",289.62,289.29]]}}`))
		}
	}))
	defer server.Close()
	client := New(server.URL+"/cg", server.URL+"/iss", 5*time.Second)
	started := time.Now()
	prices, err := client.Fetch(context.Background(), []domain.Asset{{Type: domain.CryptoAsset, Ticker: "ETH"}, {Type: domain.StockAsset, Ticker: "SBER"}})
	if elapsed := time.Since(started); elapsed > 550*time.Millisecond {
		t.Fatalf("providers were asked one after another: %v", elapsed)
	}
	// Сбой CoinGecko не мешает ценам MOEX, а ошибка возвращается, как и раньше.
	if err == nil || len(prices) != 1 || prices[0].Ticker != "SBER" {
		t.Fatalf("prices = %+v, err = %v", prices, err)
	}
}

func TestFetchAsksSymbolsAndKnownIDsAtTheSameTime(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			_, _ = w.Write([]byte(`{"coins":[]}`))
			return
		}
		time.Sleep(300 * time.Millisecond)
		if r.URL.Query().Get("ids") != "" {
			_, _ = w.Write([]byte(`{"the-open-network":{"usd":1.5,"rub":125}}`))
			return
		}
		_, _ = w.Write([]byte(`{"shib":{"usd":79930,"rub":7400000}}`))
	}))
	defer server.Close()
	client := New(server.URL, server.URL, 5*time.Second)
	started := time.Now()
	prices, err := client.Fetch(context.Background(), []domain.Asset{{Type: domain.CryptoAsset, Ticker: "SHIB"}, {Type: domain.CryptoAsset, Ticker: "GRAM"}})
	if elapsed := time.Since(started); elapsed > 550*time.Millisecond {
		t.Fatalf("symbols and ids were asked one after another: %v", elapsed)
	}
	if err != nil || len(prices) != 4 {
		t.Fatalf("prices = %+v, err = %v", prices, err)
	}
}

func TestFetchAsksRenamedCoinsByID(t *testing.T) {
	for _, c := range []struct {
		name, ids, search string
		want              domain.Price
	}{
		{"первый известный id без цены — берётся следующий", `{"the-open-network":{},"toncoin":{"usd":1.23,"rub":99.4}}`, "", 123000000},
		{"ни один известный id не ответил — поиск", `{}`, `{"coins":[{"id":"gram-new","name":"Gram","symbol":"GRAM","market_cap_rank":26}]}`, 125000000},
	} {
		t.Run(c.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				query := r.URL.Query()
				switch {
				case r.URL.Path == "/search" && query.Get("query") == "GRAM":
					_, _ = w.Write([]byte(c.search))
				case r.URL.Path == "/search":
					_, _ = w.Write([]byte(`{"coins":[]}`))
				case query.Get("ids") == "bitcoin,the-open-network,toncoin,gram":
					coins := `{"bitcoin":{"usd":79930,"rub":6458513}}`
					if c.ids != "{}" {
						coins = coins[:len(coins)-1] + "," + c.ids[1:]
					}
					_, _ = w.Write([]byte(coins))
				case query.Get("ids") == "gram-new":
					_, _ = w.Write([]byte(`{"gram-new":{"usd":1.25,"rub":101}}`))
				default:
					t.Errorf("unexpected request %s?%s", r.URL.Path, r.URL.RawQuery)
					_, _ = w.Write([]byte(`{}`))
				}
			}))
			defer server.Close()
			prices, err := New(server.URL, server.URL, time.Second).Fetch(context.Background(), []domain.Asset{
				{Type: domain.CryptoAsset, Ticker: "BTC"}, {Type: domain.CryptoAsset, Ticker: "GRAM"},
			})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]domain.Price{}
			for _, price := range prices {
				got[price.Ticker+"/"+string(price.Currency)] = price.Price
			}
			if got["GRAM/USD"] != c.want || got["BTC/USD"] != 7993000000000 || len(got) != 4 {
				t.Fatalf("prices = %v", got)
			}
		})
	}
}

func TestFetchFindsUnknownCoinsBySearchOnce(t *testing.T) {
	var searches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		switch {
		case r.URL.Path == "/search":
			searches.Add(1)
			switch query.Get("query") {
			case "NEWCOIN":
				_, _ = w.Write([]byte(`{"coins":[{"id":"newcoin-scam","name":"Fake","symbol":"NEWCOIN","market_cap_rank":null},` +
					`{"id":"newcoin","name":"New Coin","symbol":"newcoin","market_cap_rank":150},{"id":"other","name":"Other","symbol":"NC","market_cap_rank":3}]}`))
			default:
				_, _ = w.Write([]byte(`{"coins":[{"id":"something","name":"Something","symbol":"SMTH","market_cap_rank":10}]}`))
			}
		case query.Get("symbols") != "":
			_, _ = w.Write([]byte(`{}`))
		case query.Get("ids") == "bitcoin":
			_, _ = w.Write([]byte(`{"bitcoin":{"usd":79930,"rub":6458513}}`))
		case query.Get("ids") == "bitcoin,newcoin":
			_, _ = w.Write([]byte(`{"bitcoin":{"usd":79930,"rub":6458513},"newcoin":{"usd":2.5,"rub":202}}`))
		case query.Get("ids") == "newcoin":
			_, _ = w.Write([]byte(`{"newcoin":{"usd":2.5,"rub":202}}`))
		default:
			t.Errorf("unexpected request %s?%s", r.URL.Path, r.URL.RawQuery)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer server.Close()
	var logs strings.Builder
	client := New(server.URL, server.URL, time.Second).WithLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	assets := []domain.Asset{{Type: domain.CryptoAsset, Ticker: "BTC"}, {Type: domain.CryptoAsset, Ticker: "NEWCOIN"}, {Type: domain.CryptoAsset, Ticker: "NOPE"}}
	for range 2 {
		prices, err := client.Fetch(context.Background(), assets)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]domain.Price{}
		for _, price := range prices {
			got[price.Ticker+"/"+string(price.Currency)] = price.Price
		}
		if got["NEWCOIN/USD"] != 250000000 || got["BTC/USD"] != 7993000000000 || len(got) != 4 {
			t.Fatalf("prices = %v", got)
		}
	}
	if searches.Load() != 2 {
		t.Fatalf("searches = %d; want one per ticker without a price, remembered afterwards", searches.Load())
	}
	for _, part := range []string{`msg="монета найдена поиском CoinGecko" ticker=NEWCOIN coin_id=newcoin market_cap_rank=150`, `msg="монета не найдена поиском CoinGecko" ticker=NOPE`, `msg="этапы CoinGecko" symbols_ms=`, `search_ms=`, `msg="загрузка котировок" crypto_ms=`} {
		if !strings.Contains(logs.String(), part) {
			t.Errorf("log has no %q:\n%s", part, logs.String())
		}
	}
}

func TestSearchBackoffDoublesAndCaps(t *testing.T) {
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second, 32 * time.Second}
	for failures, expected := range want {
		if got := searchBackoff(failures + 1); got != expected {
			t.Fatalf("searchBackoff(%d) = %v; want %v", failures+1, got, expected)
		}
	}
}

func TestCoinGeckoSimplePriceRetries429Once(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"eth":{"usd":1,"rub":80}}`))
	}))
	defer server.Close()
	client := New(server.URL, server.URL, time.Second)
	body, err := client.simplePrice(context.Background(), "symbols", []string{"eth"})
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatalf("requests = %d; want one retry", requests.Load())
	}
	if body["eth"]["usd"].String() != "1" || body["eth"]["rub"].String() != "80" {
		t.Fatalf("body = %v", body)
	}
}

func TestCoinGeckoSimplePrice429RetryLimit(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	client := New(server.URL, server.URL, time.Second)
	_, err := client.simplePrice(context.Background(), "symbols", []string{"eth"})
	if err == nil {
		t.Fatal("persistent 429 succeeded")
	}
	if requests.Load() != maxCoinGecko429Retries+1 {
		t.Fatalf("requests = %d; want %d", requests.Load(), maxCoinGecko429Retries+1)
	}
}

func TestFetchKeepsPricesWhenSearchFails(t *testing.T) {
	var searches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			searches.Add(1)
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.URL.Query().Get("ids") == "bitcoin" {
			_, _ = w.Write([]byte(`{"bitcoin":{"usd":79930,"rub":6458513}}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	client := New(server.URL, server.URL, time.Second)
	assets := []domain.Asset{{Type: domain.CryptoAsset, Ticker: "BTC"}, {Type: domain.CryptoAsset, Ticker: "NEWCOIN"}}
	for range 2 {
		prices, err := client.Fetch(context.Background(), assets)
		if err != nil || len(prices) != 2 {
			t.Fatalf("prices = %v, err = %v", prices, err)
		}
	}
	if searches.Load() != 1 {
		t.Fatalf("searches = %d; want the failed search remembered for a few minutes", searches.Load())
	}
}

func TestResolveKeepsSymbolPricesWhenFoundIDFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			_, _ = w.Write([]byte(`{"coins":[{"id":"newcoin","symbol":"newcoin"}]}`))
			return
		}
		if r.URL.Query().Get("ids") != "" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"newcoin":{"usd":1,"rub":80}}`))
	}))
	defer server.Close()
	prices, err := New(server.URL, server.URL, time.Second).Resolve(context.Background(), domain.Asset{Type: domain.CryptoAsset, Ticker: "NEWCOIN"})
	if err != nil || len(prices) != 2 {
		t.Fatalf("prices = %v, err = %v; want symbol prices without a warning", prices, err)
	}
	got := map[domain.Currency]domain.Price{}
	for _, price := range prices {
		got[price.Currency] = price.Price
	}
	if got[domain.USD] != 100_000_000 || got[domain.RUB] != 8_000_000_000 {
		t.Fatalf("prices = %v; want USD 1 and RUB 80", got)
	}
}

func TestFetchKnowsANTxByCoinID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ids") != "anthropic-xstock" {
			t.Errorf("unexpected request %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"anthropic-xstock":{"usd":91.55,"rub":7504.69}}`))
	}))
	defer server.Close()
	prices, err := New(server.URL, server.URL, time.Second).Fetch(context.Background(), []domain.Asset{
		{Type: domain.CryptoAsset, Ticker: "ANTX"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]domain.Price{}
	for _, price := range prices {
		got[price.Ticker+"/"+string(price.Currency)] = price.Price
	}
	if len(got) != 2 || got["ANTX/USD"] != 9155000000 || got["ANTX/RUB"] != 750469000000 {
		t.Fatalf("prices = %v; want the price of anthropic-xstock", got)
	}
}

func TestFetchPrefersSearchedCoinWhenSymbolCollides(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		switch {
		case r.URL.Path == "/search" && query.Get("query") == "NEWTOK":
			_, _ = w.Write([]byte(`{"coins":[{"id":"newtok-real","name":"New Token","symbol":"NEWTOK","market_cap_rank":null}]}`))
		case query.Get("symbols") == "newtok":
			_, _ = w.Write([]byte(`{"newtok":{"usd":0.0000104,"rub":0.00085}}`))
		case query.Get("ids") == "newtok-real":
			_, _ = w.Write([]byte(`{"newtok-real":{"usd":50,"rub":4000}}`))
		default:
			t.Errorf("unexpected request %s?%s", r.URL.Path, r.URL.RawQuery)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer server.Close()
	client := New(server.URL, server.URL, time.Second)
	prices, err := client.Resolve(context.Background(), domain.Asset{Type: domain.CryptoAsset, Ticker: "NEWTOK"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]domain.Price{}
	for _, price := range prices {
		got[price.Ticker+"/"+string(price.Currency)] = price.Price
	}
	if len(got) != 2 || got["NEWTOK/USD"] != 5000000000 || got["NEWTOK/RUB"] != 400000000000 {
		t.Fatalf("prices = %v; want the coin found by search, not by symbol", got)
	}
	prices, err = client.Fetch(context.Background(), []domain.Asset{{Type: domain.CryptoAsset, Ticker: "NEWTOK"}})
	if err != nil {
		t.Fatal(err)
	}
	got = map[string]domain.Price{}
	for _, price := range prices {
		got[price.Ticker+"/"+string(price.Currency)] = price.Price
	}
	if len(got) != 2 || got["NEWTOK/USD"] != 5000000000 || got["NEWTOK/RUB"] != 400000000000 {
		t.Fatalf("prices after resolve = %v; want the cached coin id", got)
	}
}

func TestEthereumBitcoinDoesNotFallBackToAmbiguousSymbol(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/simple/price" || r.URL.Query().Get("ids") != "harrypotterobamasonic10inu-eth" {
			t.Errorf("unexpected fallback: %s", r.URL)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	prices, err := New(server.URL, server.URL, time.Second).Resolve(context.Background(), domain.Asset{Type: domain.CryptoAsset, Ticker: "BITCOIN"})
	if err != nil || len(prices) != 0 || requests.Load() != 1 {
		t.Fatalf("prices = %v, requests = %d, err = %v", prices, requests.Load(), err)
	}
}

func BenchmarkFetchCryptoBatch(b *testing.B) {
	current := coinGeckoIDs
	legacy := map[string][]string{"GRAM": {"the-open-network", "toncoin", "gram"}, "ANTX": {"anthropic-xstock"}}
	assets := []domain.Asset{
		{Type: domain.CryptoAsset, Ticker: "BTC"},
		{Type: domain.CryptoAsset, Ticker: "BITCOIN"},
		{Type: domain.CryptoAsset, Ticker: "GRAM"},
		{Type: domain.CryptoAsset, Ticker: "ANTX"},
	}
	for _, mode := range []struct {
		name string
		ids  map[string][]string
	}{{"old_parallel", legacy}, {"one_packet", current}} {
		b.Run(mode.name, func(b *testing.B) {
			coinGeckoIDs = mode.ids
			defer func() { coinGeckoIDs = current }()
			var calls atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				time.Sleep(35 * time.Millisecond)
				if r.URL.Path != "/simple/price" {
					b.Errorf("unexpected endpoint: %s", r.URL)
				}
				if r.URL.Query().Get("symbols") != "" {
					_, _ = w.Write([]byte(`{"btc":{"usd":1,"rub":80},"bitcoin":{"usd":0.01,"rub":0.8}}`))
					return
				}
				_, _ = w.Write([]byte(`{"bitcoin":{"usd":1,"rub":80},"harrypotterobamasonic10inu-eth":{"usd":0.01,"rub":0.8},"the-open-network":{"usd":1.5,"rub":120},"anthropic-xstock":{"usd":125,"rub":10000}}`))
			}))
			defer server.Close()
			client := New(server.URL, server.URL, time.Second)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				p, err := client.Fetch(context.Background(), assets)
				if err != nil || len(p) != 8 {
					b.Fatalf("prices = %v, err = %v", p, err)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(calls.Load())/float64(b.N), "requests/op")
		})
	}
}
