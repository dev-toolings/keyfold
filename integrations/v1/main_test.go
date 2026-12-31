package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	sdk "keyfold/packages/sdk/v1"
	"net/http"
	"strings"
	"testing"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type scopeClient struct {
	current sdk.Session
	count   int
}

func (c *scopeClient) Session(context.Context) (sdk.Session, error) { return c.current, nil }
func (c *scopeClient) Invoke(context.Context, string) (json.RawMessage, error) {
	c.count++
	return json.RawMessage(`{"status":"ok"}`), nil
}
func TestGuard(t *testing.T) {
	for _, op := range []string{"terraform.plan", "ansible.lookup", "kubernetes.sync"} {
		m := mapping{Server: "https://vault.example.test", ID: strings.Repeat("a", 32), Project: strings.Repeat("b", 32), Environment: "prod", Operation: op}
		if op == "kubernetes.sync" {
			m.Namespace = "demo"
		}
		c := &scopeClient{current: sdk.Session{Profile: m.profile(), Operations: []sdk.Operation{{Name: m.name(), Service: m.Environment, Kind: "command", Approval: true}}}}
		status := 204
		transport := fakeTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://vault.example.test/api/v1/machines/check" || r.Header.Get("Authorization") != "Machine synthetic" {
				t.Fatal("request contract")
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(""))}, nil
		})
		run := func() error { return guard(t.Context(), m, "synthetic", c, transport) }
		if run() != nil || run() != nil || c.count != 2 {
			t.Fatal("repeat")
		}
		status = 403
		if !errors.Is(run(), sdk.ErrDenied) || c.count != 2 {
			t.Fatal("revocation")
		}
		status = 503
		if !errors.Is(run(), sdk.ErrUnavailable) || c.count != 2 {
			t.Fatal("outage")
		}
		status = 204
		m.Project = strings.Repeat("c", 32)
		if run() == nil || c.count != 2 {
			t.Fatal("scope")
		}
		if m.Namespace != "" {
			m.Project = strings.Repeat("b", 32)
			m.Namespace = "other"
			if run() == nil || c.count != 2 {
				t.Fatal("namespace")
			}
		}
	}
}
