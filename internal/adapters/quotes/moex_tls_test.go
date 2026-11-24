package quotes

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMOEXClientTrustIsScoped(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/iss/redirect" {
			http.Redirect(w, r, "https://example.com/quote", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	client := New("", DefaultMOEXURL, 5*time.Second)
	if client.moexClient == nil {
		t.Fatal("invalid built-in MOEX root certificate")
	}
	dialer := &net.Dialer{}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", server.Listener.Addr().String())
		},
		TLSClientConfig: &tls.Config{
			RootCAs:    x509.NewCertPool(),
			ServerName: "example.com",
			MinVersion: tls.VersionTLS12,
		},
	}
	defer transport.CloseIdleConnections()
	client.client.Transport = transport
	moexTransport := transport.Clone()
	defer moexTransport.CloseIdleConnections()
	moexTransport.TLSClientConfig.RootCAs = x509.NewCertPool()
	moexTransport.TLSClientConfig.RootCAs.AddCert(server.Certificate())
	client.moexClient.Transport = moexTransport

	ctx := context.Background()
	var body map[string]any
	if err := client.get(ctx, DefaultMOEXURL+"/quote", &body); err != nil {
		t.Fatalf("MOEX request failed: %v", err)
	}
	for _, endpoint := range []string{"https://example.com/quote", "https://iss.moex.com.example.com/quote"} {
		var unknownAuthority x509.UnknownAuthorityError
		if err := client.get(ctx, endpoint, &body); !errors.As(err, &unknownAuthority) {
			t.Errorf("expected no local root trust for %s, got %v", endpoint, err)
		}
	}
	if err := client.get(ctx, DefaultMOEXURL+"/redirect", &body); err == nil || err.Error() != "HTTP 302" {
		t.Errorf("MOEX redirect should stay unfollowed, got %v", err)
	}
}
