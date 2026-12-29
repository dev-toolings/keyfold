package gateway

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"keyfold/internal/access"
)

func remoteMCP(ctx context.Context, httpClient *http.Client, r access.Rule) (map[string]any, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "keyfold", Version: "1"}, &mcp.ClientOptions{Logger: slog.New(slog.DiscardHandler)})
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: r.Origin, HTTPClient: httpClient, MaxRetries: -1, DisableStandaloneSSE: true, MaxEventSize: remoteLimit,
	}, nil)
	if err != nil {
		return nil, errRemote
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: r.Tool, Arguments: r.Arguments})
	if err != nil || result.IsError || result.NeedsInput() {
		return nil, errRemote
	}
	// Encephalon returns the fixed script's JSON in a single text block.
	// Never use text to override a structured result.
	if result.StructuredContent == nil && len(result.Content) == 1 {
		if block, ok := result.Content[0].(*mcp.TextContent); ok {
			return remoteObject(strings.NewReader(block.Text))
		}
	}
	fields, ok := result.StructuredContent.(map[string]any)
	if !ok {
		return nil, errRemote
	}
	return fields, nil
}
