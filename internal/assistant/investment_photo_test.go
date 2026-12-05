package assistant

import (
	"strings"
	"testing"
)

func TestParseInvestmentPhotoAllocationWithWrappedJSON(t *testing.T) {
	raw := "Результат:\n```json\n{\"kind\":\"buy\",\"status\":\"filled\",\"received\":\"+0,10157018 ANTx\",\"paid\":\"8,42 $\",\"date\":\"2026-11-19\"}\n```"
	got := parseInvestmentPhoto(raw)
	if got.Kind != "buy" || got.Status != "filled" || got.Received != "0,10157018 ANTx" ||
		got.Paid != "8,42 $" || got.Date != "2026-11-19" {
		t.Fatalf("photo = %+v", got)
	}
}

func TestInvestmentPhotoPromptExplainsRussianAllocationScreen(t *testing.T) {
	for _, field := range []string{
		"«19 ноября 2026 г. в 21:09» → «2026-11-19»",
		"«Стоимость на сегодня» (например, «9,67 $»)",
		`{"kind":"buy","status":"filled","received":"0,10157018 ANTx","paid":"8,42 $","date":"2026-11-19"}`,
		`{"kind":"buy","status":"filled","received":"0.01637 ETH","date":"2026-11-21","unit_price":"1611.37 USDT","fee":"0.000029466 ETH"}`,
		`{"kind":"buy","status":"filled","contract":"BTCUSDT","paid":"72.1784 USDT","date":"2026-12-03","unit_price":"52684.9 USDT"}`,
		`{"kind":"sell","status":"filled","contract":"XAUTUSDT","received":"74.1731 USDT","date":"2026-12-03","unit_price":"3742.34 USDT","fee":"0.133511721840 USDT"}`,
		"не вычисляй и не выдумывай paid",
	} {
		if !strings.Contains(readInvestmentPhotoPrompt.RU, field) {
			t.Fatalf("investment photo prompt lacks %q", field)
		}
	}
}

func TestParseInvestmentPhotoNormalizesThousandsAndDropsZeroFee(t *testing.T) {
	buyRaw := `{"kind":"buy","status":"filled","contract":"BTCUSDT","paid":"72.1784 USDT","date":"2026-12-03","unit_price":"52,684.90000000 USDT","fee":"0.000000000000 USDT"}`
	buy := parseInvestmentPhoto(buyRaw)
	if buy.Kind != "buy" || buy.Contract != "BTCUSDT" || buy.Paid != "72.1784 USDT" ||
		buy.UnitPrice != "52684.90000000 USDT" || buy.Fee != "" {
		t.Fatalf("buy = %+v", buy)
	}

	sellRaw := `{"kind":"sell","status":"filled","contract":"XAUTUSDT","received":"74.1731 USDT","date":"2026-12-03","unit_price":"3,742.34000000 USDT","fee":"0.133511721840 USDT"}`
	sell := parseInvestmentPhoto(sellRaw)
	if sell.Kind != "sell" || sell.Contract != "XAUTUSDT" || sell.Received != "74.1731 USDT" ||
		sell.UnitPrice != "3742.34000000 USDT" || sell.Fee != "0.133511721840 USDT" {
		t.Fatalf("sell = %+v", sell)
	}

	journalRaw := `{"kind":"journal","contract":"BTCUSDT","direction":"Buy","cash_flow":"-72.1784 USDT","position":"0.000","unit_price":"52 684.90 USDT"}`
	journal := parseInvestmentPhoto(journalRaw)
	if journal.Kind != "journal" || journal.UnitPrice != "52684.90 USDT" || journal.CashFlow != "-72.1784 USDT" {
		t.Fatalf("journal = %+v", journal)
	}

	euroRaw := `{"kind":"buy","status":"filled","paid":"1,234,567 USDT","received":"1,500 BTC","unit_price":"3.742,34 USDT"}`
	euro := parseInvestmentPhoto(euroRaw)
	if euro.Paid != "1234567 USDT" || euro.Received != "1,500 BTC" || euro.UnitPrice != "3742,34 USDT" {
		t.Fatalf("euro = %+v", euro)
	}

	signedBuy := parseInvestmentPhoto(`{"kind":"buy","status":"filled","contract":"BTCUSDT","paid":"-72.1784 USDT","received":"-0.001 BTC","unit_price":"-52684.9 USDT"}`)
	if signedBuy.Paid != "72.1784 USDT" || signedBuy.Received != "" || signedBuy.UnitPrice != "" {
		t.Fatalf("signedBuy = %+v", signedBuy)
	}

	unicodeMinus := parseInvestmentPhoto(`{"kind":"sell","status":"filled","paid":"−1,234.50 BTC","unit_price":"52497.5 USDT"}`)
	if unicodeMinus.Paid != "1234.50 BTC" {
		t.Fatalf("unicodeMinus = %+v", unicodeMinus)
	}
}
