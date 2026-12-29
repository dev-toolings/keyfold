package gateway

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"keyfold/internal/access"
)

func TestSourceOpenAPI(t *testing.T) {
	const spec = `{"openapi":"3.1.0","components":{"schemas":{"A":{"type":"%s"}}},"paths":{"/issues/{id}":{"get":{"responses":{}},"delete":{"responses":{}}}}}`
	load := func(body string) (map[string]string, error) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.RequestURI != "/spec.json" {
				t.Error("unexpected request")
			}
			fmt.Fprint(w, body)
		}))
		defer srv.Close()
		return discoverSource(t.Context(), access.Rule{Origin: srv.URL, SpecPath: "/spec.json", Catalog: "openapi"}, srv.Client(), nil)
	}
	first, err := load(fmt.Sprintf(spec, "string"))
	if err != nil || len(first) != 2 {
		t.Fatal("missing methods", err)
	}
	second, err := load(fmt.Sprintf(spec, "number"))
	for _, key := range []string{"GET /issues/{id}", "DELETE /issues/{id}"} {
		digest, e := hex.DecodeString(first[key])
		if err != nil || e != nil || len(digest) != 32 || second[key] == first[key] {
			t.Fatal("shared schema change missed")
		}
	}
	for _, bad := range []string{`{"paths":{}}`, `{"openapi":"3.0.3","paths":{"/../bad":{"get":{}}}}`, `{"openapi":"3.1.0","paths":{"/x":{"get":null}}}`} {
		if got, err := load(bad); got != nil || err == nil {
			t.Error("bad OpenAPI accepted")
		}
	}
}

type searchInput struct {
	Query  string `json:"query"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

func runSourceSearch(t *testing.T, catalog string, answer func(searchInput) *mcp.CallToolResult) (map[string]string, error) {
	t.Helper()
	impl := &mcp.Implementation{Name: "fixture", Version: "1"}
	server := mcp.NewServer(impl, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "search"}, func(ctx context.Context, req *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, any, error) {
		if in.Query != "" {
			t.Error("unexpected query")
		}
		return answer(in), nil, nil
	})
	a, b := mcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(impl, nil).Connect(t.Context(), b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	return discoverSource(t.Context(), access.Rule{Catalog: catalog, Operation: access.Operation{Tool: "execute"}}, nil, cs)
}

func TestSourceOpenTrack(t *testing.T) {
	for _, bad := range []bool{false, true} {
		got, err := runSourceSearch(t, "opentrack", func(in searchInput) *mcp.CallToolResult {
			if in.Limit != 25 {
				t.Error("wrong limit")
			}
			var tools []any
			var next any
			if in.Offset == 0 {
				for i := range 25 {
					tools = append(tools, map[string]any{"name": fmt.Sprintf("op_%d", i), "inputSchema": map[string]any{"type": "object"}})
				}
				next = 25
			} else {
				name := "get_issue"
				if bad {
					name = "op_0"
				}
				tools = []any{map[string]any{"name": name, "inputSchema": map[string]any{"type": "object"}}}
			}
			return &mcp.CallToolResult{StructuredContent: map[string]any{"tools": tools, "nextOffset": next, "total": 26}}
		})
		if bad && (err == nil || got != nil) {
			t.Error("duplicate page accepted")
		}
		if !bad && (err != nil || len(got) != 26 || len(got["code:get_issue"]) != 64) {
			t.Error("missing operation", err)
		}
	}
}

func TestSourceEncephalon(t *testing.T) {
	load := func(text string) (map[string]string, error) {
		return runSourceSearch(t, "encephalon", func(in searchInput) *mcp.CallToolResult {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
		})
	}
	const body = "Introduction\n\nbrain.now() -> str\n  clock\nbrain.recall(query, limit=8) -> str\n  "
	a, err := load(body + "one")
	if err != nil || len(a) != 2 || len(a["code:brain.recall"]) != 64 {
		t.Fatal("missing signatures", err)
	}
	b, err := load(body + "two")
	if err != nil || a["code:brain.recall"] == b["code:brain.recall"] || a["code:brain.now"] != b["code:brain.now"] {
		t.Error("bad signature scope")
	}
	if got, err := load("brain.bad;name() -> str"); got != nil || err == nil {
		t.Error("invalid identifier accepted")
	}
}

func TestDiscoverBrainWrappedProse(t *testing.T) {
	const definition = "brain.replace(path, line, ids) -> str\n  Remplace un fait."
	const prose = "brain.replace si la nouvelle information le rend faux)."
	got, err := discoverBrain(definition + "\n\nErreurs\n" + prose)
	if err != nil || len(got) != 1 || got["code:brain.replace"] != sourceDigest(definition) {
		t.Fatal("wrapped prose changed the catalog", err)
	}
	for _, invalid := range []string{
		prose,
		definition + "\n" + definition,
		definition + "\nbrain.bad;name() -> str",
		definition + "\nbrain.bad (query) -> str",
		definition + "\nbrain.bad -> str",
		definition + "\nbrain.bad(query",
	} {
		if got, err := discoverBrain(invalid); got != nil || err == nil {
			t.Error("invalid catalog accepted")
		}
	}
}
