package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"keyfold/internal/access"
	"keyfold/internal/kftest"
)

func TestCatalogPreflight(t *testing.T) {
	config := t.TempDir()
	if err := os.Chmod(config, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv(access.SocketEnv, "")
	base, _, _ := kftest.SetupVault(t)
	kftest.Set(t, base, "test-key", fakeProxySecret, "token")

	for _, change := range []string{"description", "schema", "removed"} {
		t.Run(change, func(t *testing.T) {
			server := sdk.NewServer(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
			// Count requests even when the SDK would reject them before the handler.
			var calls atomic.Int32
			server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
				return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
					if method == "tools/call" {
						calls.Add(1)
					}
					return next(ctx, method, req)
				}
			})
			publish := func(description string, props map[string]any) {
				server.AddTool(&sdk.Tool{Name: "state", Description: description, InputSchema: map[string]any{"type": "object", "properties": props}}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
					return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: fakeProxySecret}}, StructuredContent: map[string]any{"state": "ready", "private": fakeProxySecret}}, nil
				})
			}
			publish("Read status", map[string]any{})
			handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer "+fakeProxySecret || r.RequestURI != "/mcp" {
					t.Error("wrong endpoint or credential")
				}
				handler.ServeHTTP(w, r)
			}))
			t.Cleanup(upstream.Close)
			profile := access.Profile{Name: change, TTLSeconds: 120, MaxCalls: 8, Rules: []access.Rule{{
				Operation: access.Operation{Name: "check", Kind: "mcp", Service: "project", Tool: "state"},
				Catalog:   "mcp", Origin: upstream.URL + "/mcp", Ref: "kf://test-key/value", Fields: []string{"state"},
			}}}
			path := filepath.Join(t.TempDir(), "profile.json")
			data, err := json.Marshal(profile)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}

			owner := func(success bool, verb string, extra ...string) []byte {
				t.Helper()
				var stderr bytes.Buffer
				out := kftest.FileWith(t, "")
				args := append([]string{"-server", base, "mcp", verb, "-profile", path}, extra...)
				code := run(args, kftest.FileWith(t, ""), out, &stderr)
				result, err := os.ReadFile(out.Name())
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(result, []byte(fakeProxySecret)) || strings.Contains(stderr.String(), fakeProxySecret) {
					t.Fatal("owner output exposed credential")
				}
				if (code == 0) != success {
					t.Fatalf("mcp %s exited %d: %s", verb, code, stderr.String())
				}
				return result
			}
			var diff struct {
				Revision string
				Services []struct {
					Service string
					Added   []string
				}
			}
			owner(true, "validate")
			owner(true, "list")
			owner(true, "status")
			if err := json.Unmarshal(owner(true, "diff"), &diff); err != nil || diff.Revision == "" || len(diff.Services) != 1 || diff.Services[0].Service != "project" || len(diff.Services[0].Added) != 1 {
				t.Fatal("expected a revision with one new project operation")
			}
			owner(true, "sync", "-approve", diff.Revision)
			// launchSession writes the same profile to a different file.
			_, socket, _ := launchSession(t, base, profile)
			send := access.Client(socket)
			invoke := func(allowed bool) {
				t.Helper()
				result, err := send(t.Context(), access.Request{Action: "invoke", Name: "check"})
				if bytes.Contains(result, []byte(fakeProxySecret)) || (err != nil && strings.Contains(err.Error(), fakeProxySecret)) {
					t.Fatal("agent received credential")
				}
				if (err == nil) != allowed || allowed && string(result) != `{"state":"ready"}` || calls.Load() != 1 {
					t.Fatalf("expected allowed=%t with exactly one cumulative tools/call, got %d calls", allowed, calls.Load())
				}
			}
			invoke(true)
			switch change {
			case "description":
				publish("Modified status", map[string]any{})
			case "schema":
				publish("Read status", map[string]any{"detail": map[string]any{"type": "boolean"}})
			case "removed":
				server.RemoveTools("state")
			}
			// No intervening refresh or sync should be necessary to stop dispatch.
			invoke(false)
			owner(false, "sync", "-approve", diff.Revision)
			invoke(false)
			if change == "description" {
				if err := json.Unmarshal(owner(true, "diff"), &diff); err != nil {
					t.Fatal(err)
				}
				owner(true, "sync", "-approve", diff.Revision)
				raw, err := send(t.Context(), access.Request{Action: "invoke", Name: "check"})
				if err != nil || string(raw) != `{"state":"ready"}` || calls.Load() != 2 {
					t.Fatal("approved change did not reach the active session")
				}
			}
		})
	}
}
