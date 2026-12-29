package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"keyfold/internal/access"
)

const sourceLimit = 1024

var (
	sourceName     = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	brainProse     = regexp.MustCompile(`^brain\.[A-Za-z_][A-Za-z0-9_]{0,121} +\p{L}[^(]*$`)
	brainSignature = regexp.MustCompile(`^(brain\.[A-Za-z_][A-Za-z0-9_]{0,121})\([^()]*\) -> [A-Za-z_][A-Za-z0-9_]*$`)
	specVersion    = regexp.MustCompile(`^3\.[01]\.[0-9]+$`)
	specRoute      = regexp.MustCompile(`^/[A-Za-z0-9_./~{}:-]{0,511}$`)
)

// Discovery has no access to the owner's execution arguments.
func discoverSource(ctx context.Context, r access.Rule, client *http.Client, session *mcp.ClientSession) (map[string]string, error) {
	if r.Catalog == "openapi" && client != nil {
		return discoverSpec(ctx, r, client)
	}
	if session == nil {
		return nil, errRemote
	}
	switch r.Catalog {
	case "opentrack":
		return discoverTracker(ctx, session)
	case "encephalon":
		result, err := sourceSearch(ctx, session, map[string]any{"query": ""})
		if err != nil || len(result.Content) != 1 {
			return nil, errRemote
		}
		block, ok := result.Content[0].(*mcp.TextContent)
		if !ok || len(block.Text) > remoteLimit {
			return nil, errRemote
		}
		return discoverBrain(block.Text)
	}
	return nil, errRemote
}

func sourceSearch(ctx context.Context, session *mcp.ClientSession, args map[string]any) (*mcp.CallToolResult, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: args})
	if err != nil || result == nil || result.IsError || result.NeedsInput() {
		return nil, errRemote
	}
	return result, nil
}

// JSON marshaling sorts object keys. All definitions here are decoded JSON or text.
func sourceDigest(value any) string {
	data, _ := json.Marshal(value)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func discoverTracker(ctx context.Context, session *mcp.ClientSession) (map[string]string, error) {
	const limit = 25
	out := make(map[string]string)
	total := -1
	for {
		offset := len(out)
		result, err := sourceSearch(ctx, session, map[string]any{"query": "", "limit": limit, "offset": offset})
		if err != nil {
			return nil, errRemote
		}
		data, err := json.Marshal(result.StructuredContent)
		var page struct {
			Tools []map[string]any `json:"tools"`
			Next  json.RawMessage  `json:"nextOffset"`
			Total *int             `json:"total"`
		}
		if err != nil || len(data) > remoteLimit || json.Unmarshal(data, &page) != nil || page.Tools == nil || page.Total == nil ||
			*page.Total < 0 || *page.Total > sourceLimit || total != -1 && total != *page.Total {
			return nil, errRemote
		}
		total = *page.Total
		if len(page.Tools) != min(limit, total-offset) {
			return nil, errRemote
		}
		for _, tool := range page.Tools {
			name, _ := tool["name"].(string)
			schema, _ := tool["inputSchema"].(map[string]any)
			key := "code:" + name
			if !sourceName.MatchString(name) || schema == nil || out[key] != "" {
				return nil, errRemote
			}
			out[key] = sourceDigest(tool)
		}
		if len(out) == total {
			if string(page.Next) != "null" {
				return nil, errRemote
			}
			return out, nil
		}
		var next int
		if json.Unmarshal(page.Next, &next) != nil || next != len(out) {
			return nil, errRemote
		}
	}
}

func discoverBrain(text string) (map[string]string, error) {
	out := make(map[string]string)
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "brain.") {
			continue
		}
		// Wrapped prose can start with a member name and end with a closing parenthesis.
		if brainProse.MatchString(lines[i]) && !strings.Contains(lines[i], "->") {
			continue
		}
		match := brainSignature.FindStringSubmatch(lines[i])
		if match == nil || len(out) >= sourceLimit {
			return nil, errRemote
		}
		key := "code:" + match[1]
		if out[key] != "" {
			return nil, errRemote
		}
		start := i
		for i+1 < len(lines) && strings.HasPrefix(lines[i+1], " ") {
			i++
		}
		out[key] = sourceDigest(strings.Join(lines[start:i+1], "\n"))
	}
	if len(out) == 0 {
		return nil, errRemote
	}
	return out, nil
}

// Hash shared data once. References remain data and never initiate requests.
func discoverSpec(ctx context.Context, r access.Rule, client *http.Client) (map[string]string, error) {
	if !remotePath(r.SpecPath) {
		return nil, errRemote
	}
	req, err := http.NewRequestWithContext(ctx, "GET", r.Origin+r.SpecPath, nil)
	if err != nil {
		return nil, errRemote
	}
	locked := *client
	locked.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := locked.Do(req)
	if err != nil {
		return nil, errRemote
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errRemote
	}
	doc, err := remoteObject(http.MaxBytesReader(nil, resp.Body, remoteLimit))
	version, _ := doc["openapi"].(string)
	paths, _ := doc["paths"].(map[string]any)
	if err != nil || !specVersion.MatchString(version) || paths == nil || len(paths) > sourceLimit {
		return nil, errRemote
	}
	delete(doc, "paths")
	shared := sourceDigest(doc)
	out := make(map[string]string)
	for route, raw := range paths {
		if strings.HasPrefix(route, "x-") {
			continue
		}
		item, ok := raw.(map[string]any)
		if !ok || !specRoute.MatchString(route) || path.Clean(route) != strings.TrimSuffix(route, "/") && route != "/" {
			return nil, errRemote
		}
		operations := make(map[string]any)
		for method, value := range item {
			switch method {
			case "get", "put", "post", "delete", "options", "head", "patch", "trace":
				if _, ok := value.(map[string]any); !ok {
					return nil, errRemote
				}
				operations[method] = value
				delete(item, method)
			}
		}
		if len(operations) == 0 || len(out)+len(operations) > sourceLimit {
			return nil, errRemote
		}
		common := sourceDigest(item)
		for method, op := range operations {
			key := strings.ToUpper(method) + " " + route
			out[key] = sourceDigest([]any{key, shared, common, op})
		}
	}
	return out, nil
}
