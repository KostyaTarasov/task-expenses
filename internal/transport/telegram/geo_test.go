package telegram

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDetectCountryCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"address":{"country_code":"us"}}`))
	}))
	defer srv.Close()

	oldURL, oldClient := geoReverseBaseURL, geoHTTPClient
	geoReverseBaseURL, geoHTTPClient = srv.URL, srv.Client()
	defer func() { geoReverseBaseURL, geoHTTPClient = oldURL, oldClient }()

	code, err := detectCountryCode(context.Background(), 40.7128, -74.0060)
	if err != nil {
		t.Fatalf("detectCountryCode: %v", err)
	}
	if code != "US" {
		t.Fatalf("code = %q", code)
	}
}

func TestDetectCountryCodeEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"address":{}}`))
	}))
	defer srv.Close()

	oldURL, oldClient := geoReverseBaseURL, geoHTTPClient
	geoReverseBaseURL, geoHTTPClient = srv.URL, srv.Client()
	defer func() { geoReverseBaseURL, geoHTTPClient = oldURL, oldClient }()

	if _, err := detectCountryCode(context.Background(), 0, 0); err == nil {
		t.Fatal("expected error")
	}
}
