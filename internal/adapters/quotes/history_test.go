package quotes

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestHistoryUsesBinanceAndFallsBackToCoinGeckoAndReadsMOEXPages(t *testing.T) {
	day := func(s string) time.Time {
		parsed, err := time.Parse(domain.DateLayout, s)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/klines") && r.URL.Query().Get("symbol") == "BTCUSDT":
			start := day("2024-12-12").UnixMilli()
			writeQuoteResponse(t, w, fmt.Sprintf(`[[%d,"1","2","0.5","100000.5","9"],[%d,"1","2","0.5","101000.25","9"]]`, start, start+86400000))
		case strings.HasSuffix(r.URL.Path, "/klines"):
			w.WriteHeader(http.StatusBadRequest)
			writeQuoteResponse(t, w, `{"code":-1121,"msg":"Invalid symbol."}`)
		case r.URL.Path == "/search":
			writeQuoteResponse(t, w, `{"coins":[{"id":"tesla-xstock","name":"Tesla xStock","symbol":"TSLAX","market_cap_rank":900}]}`)
		case r.URL.Path == "/coins/tesla-xstock/market_chart":
			writeQuoteResponse(t, w, fmt.Sprintf(`{"prices":[[%d,410.1],[%d,412.2],[%d,413.3]]}`, day("2026-10-23").UnixMilli(), day("2026-10-24").UnixMilli(), day("2026-10-24").UnixMilli()+3600000))
		case strings.Contains(r.URL.Path, "/securities/SBER.json"):
			if r.URL.Query().Get("start") == "0" {
				rows := make([]string, moexPage)
				for i := range rows {
					rows[i] = fmt.Sprintf(`["%s", %d.5]`, day("2024-06-14").AddDate(0, 0, i).Format(domain.DateLayout), 300+i)
				}
				rows[1] = `["2024-06-15", null]`
				writeQuoteResponse(t, w, fmt.Sprintf(`{"history":{"data":[%s]}}`, strings.Join(rows, ",")))
				return
			}
			writeQuoteResponse(t, w, `{"history":{"data":[["2024-09-22", 250.1]]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := New(server.URL, server.URL, 5*time.Second).WithBinance(server.URL)
	ctx := context.Background()

	btc, err := client.History(ctx, domain.Asset{Type: domain.CryptoAsset, Ticker: "BTC"}, day("2024-12-12"), day("2024-12-13"))
	if err != nil || len(btc) != 2 || btc[1].Price != 10100025000000 || btc[1].Currency != domain.USD || btc[1].Day.String() != "2024-12-13" {
		t.Fatalf("binance = %+v, %v", btc, err)
	}
	tsla, err := client.History(ctx, domain.Asset{Type: domain.CryptoAsset, Ticker: "TSLAX"}, day("2026-10-23"), day("2026-10-24"))
	if err != nil || len(tsla) != 2 || tsla[1].Price != 41330000000 {
		t.Fatalf("coingecko = %+v, %v", tsla, err)
	}
	sber, err := client.History(ctx, domain.Asset{Type: domain.StockAsset, Ticker: "SBER"}, day("2024-06-14"), day("2024-09-22"))
	if err != nil || len(sber) != moexPage || sber[0].Price != 30050000000 || sber[len(sber)-1].Day.String() != "2024-09-22" || sber[0].Currency != domain.RUB {
		t.Fatalf("moex = %d %+v, %v", len(sber), sber[len(sber)-1], err)
	}
}

func TestRateHistorySkipsDaysWithoutPublishedRates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dynamic":
			w.WriteHeader(http.StatusForbidden)
		case "/archive/2025/01/09/daily_json.js":
			writeQuoteResponse(t, w, `{"Valute":{"USD":{"Nominal":1,"Value":101.6797}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := New(server.URL, server.URL, 5*time.Second).WithCBRDynamic(server.URL + "/dynamic")
	client.cbrURL, client.cbrSpacing = server.URL, 0
	from := time.Date(2025, 1, 8, 0, 0, 0, 0, time.UTC)
	rates, err := client.RateHistory(context.Background(), domain.Asset{Type: "fx", Ticker: "USD"}, from, from.AddDate(0, 0, 1))
	if err != nil || len(rates) != 1 || rates[0].Day.String() != "2025-01-09" || rates[0].Price != 10167970000 {
		t.Fatalf("rates = %+v, err = %v", rates, err)
	}
}

func TestRateHistoryReadsCBRDynamicInOneRequest(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Query().Get("VAL_NM_RQ") != "R01235" || r.URL.Query().Get("date_req1") != "12/12/2024" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=windows-1251")
		writeQuoteResponse(t, w, `<?xml version="1.0" encoding="windows-1251"?><ValCurs ID="R01235" DateRange1="12.12.2024" DateRange2="14.12.2024" name="Foreign Currency Market Dynamic"><Record Date="12.12.2024" Id="R01235"><Nominal>1</Nominal><Value>103,3837</Value></Record><Record Date="14.12.2024" Id="R01235"><Nominal>1</Nominal><Value>104,5</Value></Record></ValCurs>`)
	}))
	defer server.Close()
	client := New(server.URL, server.URL, 5*time.Second).WithCBRDynamic(server.URL)
	from := time.Date(2024, 12, 12, 0, 0, 0, 0, time.UTC)
	rates, err := client.RateHistory(context.Background(), domain.Asset{Type: "fx", Ticker: "USD"}, from, from.AddDate(0, 0, 2))
	if err != nil || requests != 1 || len(rates) != 2 || rates[0].Price != 10338370000 || rates[1].Day.String() != "2024-12-14" || rates[0].Currency != domain.RUB {
		t.Fatalf("rates = %+v, requests = %d, err = %v", rates, requests, err)
	}
}

func TestRateRangeFindsCurrencyCodeInDailyRates(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch {
		case strings.HasPrefix(r.UserAgent(), "Go-http-client"):
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/daily":
			writeQuoteResponse(t, w, `<?xml version="1.0" encoding="windows-1251"?><ValCurs Date="28.11.2026" name="Foreign Currency Market"><Valute ID="R01210"><NumCode>981</NumCode><CharCode>GEL</CharCode><Nominal>1</Nominal><Name>Georgian Lari</Name><Value>31,7449</Value></Valute></ValCurs>`)
		case r.URL.Path == "/dynamic" && r.URL.Query().Get("VAL_NM_RQ") == "R01210" && r.URL.Query().Get("date_req1") == "20/11/2026":
			writeQuoteResponse(t, w, `<?xml version="1.0" encoding="windows-1251"?><ValCurs ID="R01210"><Record Date="21.11.2026" Id="R01210"><Nominal>1</Nominal><Value>30,2</Value></Record></ValCurs>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := New(server.URL, server.URL, 5*time.Second).WithCBRDynamic(server.URL + "/dynamic")
	client.cbrDailyURL = server.URL + "/daily"
	from := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	rates, err := client.RateRange(context.Background(), "GEL", from, from.AddDate(0, 0, 10))
	if err != nil || len(rates) != 1 || rates[0].Price != 30_2000_0000 || rates[0].Ticker != "GEL" || rates[0].Type != domain.FXAsset || len(paths) != 2 {
		t.Fatalf("rates = %+v, paths = %v, err = %v", rates, paths, err)
	}
	if _, err := client.RateRange(context.Background(), "XXX", from, from); err == nil {
		t.Fatal("unknown currency succeeded")
	}
}

func TestRateWaitsBetweenCBRMirrorRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeQuoteResponse(t, w, `{"Valute":{"USD":{"Nominal":1,"Value":82.2732}}}`)
	}))
	defer server.Close()
	client := New(server.URL, server.URL, 5*time.Second)
	client.cbrURL, client.cbrSpacing = server.URL, 100*time.Millisecond
	day := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	started := time.Now()
	for i := range 3 {
		if _, err := client.Rate(context.Background(), "USD", day.AddDate(0, 0, -i)); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(started); elapsed < 200*time.Millisecond {
		t.Fatalf("three requests took %v; want at least 200ms", elapsed)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Rate(ctx, "USD", day); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled wait err = %v", err)
	}
}

func writeQuoteResponse(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := io.WriteString(w, body); err != nil {
		t.Errorf("write quote response: %v", err)
	}
}
