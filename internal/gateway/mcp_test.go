package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"keyfold/internal/access"
)

func TestRemoteMCP(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	type input struct {
		Query string `json:"query"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "recall"}, func(ctx context.Context, req *mcp.CallToolRequest, in input) (*mcp.CallToolResult, any, error) {
		result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "fixture-token"}}}
		switch in.Query {
		case "project":
			result.StructuredContent = map[string]any{"count": 2, "private": "fixture-token"}
		case "error":
			result.IsError = true
			result.StructuredContent = map[string]any{"count": 2}
		case "reflection":
			result.StructuredContent = map[string]any{"count": "fixture-token"}
		case "json":
			result.Content = []mcp.Content{&mcp.TextContent{Text: `{"count":"ok","extra":"fixture-token"}`}}
		case "echo":
			result.Content = []mcp.Content{&mcp.TextContent{Text: `{"count":"fixture-token"}`}}
		case "tail":
			result.Content = []mcp.Content{&mcp.TextContent{Text: `{"count":3} free text`}}
		case "raw":
		default:
			t.Error("unexpected query")
		}
		return result, nil, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" || r.RequestURI != "/mcp" {
			t.Error("wrong endpoint or credential")
		}
		handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	rule := access.Rule{Operation: access.Operation{Kind: "mcp", Tool: "recall"}, Origin: srv.URL + "/mcp", Ref: "kf://fixture/value", Fields: []string{"count"}}
	for _, q := range []string{"project", "error", "reflection", "raw", "json", "echo", "tail"} {
		rule.Arguments = map[string]any{"query": q}
		got, err := Remote(t.Context(), rule, "fixture-token")
		if q == "json" {
			if err != nil || !reflect.DeepEqual(got, map[string]any{"count": "ok"}) {
				t.Fatal("expected JSON projection", err)
			}
		} else if q == "project" {
			if err != nil || !reflect.DeepEqual(got, map[string]any{"count": json.Number("2")}) {
				t.Fatal("expected only count", err)
			}
		} else if err == nil || got != nil {
			t.Error("unsafe result", q)
		}
	}
}
