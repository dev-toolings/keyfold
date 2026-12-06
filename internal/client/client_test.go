package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientReportsUntrustedCertificate(t *testing.T) {
	ts := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(ts.Close)

	original := httpClient
	httpClient = &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: x509.NewCertPool()},
	}}
	t.Cleanup(func() { httpClient = original })

	c := &Client{Base: ts.URL}
	err := c.Do(http.MethodGet, "/api/v1/status", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "does not trust") || !strings.Contains(err.Error(), "certificate signed by unknown authority") {
		t.Fatalf("got %v, want the untrusted certificate cause", err)
	}
}

func TestClientReportsCancellationWithoutRequestDetails(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := &Client{Base: "http://127.0.0.1:1", Ctx: ctx, Token: "fake-session-token"}
	err := c.Do(http.MethodPost, "/api/v1/session?proof=fake-query-secret", "fake-request-body", nil)
	const want = "server unreachable at http://127.0.0.1:1: context canceled"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestPlainHTTPIsOnlyAcceptedForLoopback(t *testing.T) {
	// Refused before any network call; the accepted ones fail later, on a closed port.
	for server, refused := range map[string]bool{
		"http://192.0.2.10:8717": true,
		"http://vault.example":   true,
		"ftp://127.0.0.1":        true,
		"http://127.0.0.1:1":     false,
		"http://localhost:1":     false,
		"http://[::1]:1":         false,
		"https://127.0.0.1:1":    false,
	} {
		err := (&Client{Base: server}).Do("GET", "/api/v1/status", nil, nil)
		if got := err != nil && strings.Contains(err.Error(), "plain http"); got != refused {
			t.Errorf("%s: refused = %v, want %v (error: %v)", server, got, refused, err)
		}
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	var leaked string
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = r.Header.Get("Authorization") + r.Header.Get("X-TOTP-Code")
	}))
	t.Cleanup(elsewhere.Close)
	hits := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(ts.Close)

	c := &Client{Base: ts.URL, Token: "fake-token", TOTP: "123456"}
	if err := c.Do("GET", "/api/v1/items", nil, nil); err == nil {
		t.Error("a redirect answer was taken for a success")
	}
	if hits != 1 || leaked != "" {
		t.Errorf("hits = %d, headers that reached the redirect target = %q", hits, leaked)
	}
}
