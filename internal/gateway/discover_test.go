package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"keyfold/internal/access"
)

func discoveryFixture(t *testing.T, server *mcp.Server) access.Rule {
	t.Helper()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != "/mcp" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected target or credential")
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return access.Rule{Operation: access.Operation{Kind: "mcp", Tool: "alpha"}, Origin: srv.URL + "/mcp", Catalog: "mcp", Public: true, Fields: []string{"result"}}
}

func addDiscoveryTool(t *testing.T, server *mcp.Server, name, desc string) {
	t.Helper()
	server.AddTool(&mcp.Tool{Name: name, Description: desc, InputSchema: map[string]any{"type": "object"}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		t.Error("discovery executed a tool")
		return nil, nil
	})
}

func TestDiscoverMCP(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "v1.2"}, &mcp.ServerOptions{PageSize: 1})
	addDiscoveryTool(t, server, "alpha", "private description")
	addDiscoveryTool(t, server, "beta", "other")
	rule := discoveryFixture(t, server)
	first, err := Discover(t.Context(), rule, "")
	if err != nil || first.Version != "v1.2" || first.Protocol == "" || len(first.Tools) != 2 || len(first.Tools["alpha"]) != 64 {
		t.Fatal(first, err)
	}
	addDiscoveryTool(t, server, "alpha", "updated")
	second, err := Discover(t.Context(), rule, "")
	if err != nil || second.Tools["alpha"] == first.Tools["alpha"] || second.Tools["beta"] != first.Tools["beta"] {
		t.Fatal(second, err)
	}
}

func TestDiscoveryDuplicatePage(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "v1"}, nil)
	addDiscoveryTool(t, server, "alpha", "")
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/list" {
				return &mcp.ListToolsResult{Tools: []*mcp.Tool{{Name: "alpha", InputSchema: map[string]any{"type": "object"}}}, NextCursor: "again"}, nil
			}
			return next(ctx, method, req)
		}
	})
	if d, err := Discover(t.Context(), discoveryFixture(t, server), ""); err == nil || d.Tools != nil {
		t.Fatal("accepted duplicate", d)
	}
}

func TestWatchListChanged(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "v1"}, nil)
	addDiscoveryTool(t, server, "alpha", "")
	ready := make(chan struct{})
	server.AddSendingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			if method == "notifications/subscriptions/acknowledged" {
				close(ready)
			}
			return result, err
		}
	})
	rule := discoveryFixture(t, server)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	changed := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() { done <- Watch(ctx, rule, "", func() { changed <- struct{}{} }) }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("missing subscription")
	}
	addDiscoveryTool(t, server, "beta", "added")
	select {
	case <-changed:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("missing change")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watch did not stop")
	}
}
