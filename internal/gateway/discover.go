package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"keyfold/internal/access"
)

// Discovery contains only display-safe identifiers and contract digests.
type Discovery struct {
	Version  string
	Protocol string
	Tools    map[string]string
}

var (
	discoveryName    = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,128}$`)
	discoveryVersion = regexp.MustCompile(`^[a-zA-Z0-9_.+-]{1,64}$`)
)

func discoveryClient(r access.Rule, credential string) (*http.Client, error) {
	if ValidateRemote(r) != nil {
		return nil, errRemote
	}
	endpoint := r.Origin
	switch r.Catalog {
	case "openapi":
		if r.Kind != "api" || !remotePath(r.SpecPath) {
			return nil, errRemote
		}
		endpoint += r.SpecPath
	case "mcp", "opentrack", "encephalon":
		if r.Kind != "mcp" || !discoveryName.MatchString(r.Tool) {
			return nil, errRemote
		}
	default:
		return nil, errRemote
	}
	return remoteClient(r, credential, endpoint)
}

// Discover never executes a listed tool. Only explicitly configured source
// adapters can issue their fixed catalog queries.
func Discover(ctx context.Context, r access.Rule, credential string) (Discovery, error) {
	client, err := discoveryClient(r, credential)
	if err != nil {
		return Discovery{}, errRemote
	}
	d := Discovery{Tools: make(map[string]string)}
	var session *mcp.ClientSession
	if r.Catalog != "openapi" {
		session, err = connectDiscovery(ctx, r, client, nil, nil)
		if err != nil {
			return Discovery{}, errRemote
		}
		defer session.Close()
		init := session.InitializeResult()
		if init.ServerInfo == nil || !discoveryVersion.MatchString(init.ServerInfo.Version) || !discoveryVersion.MatchString(init.ProtocolVersion) {
			return Discovery{}, errRemote
		}
		d.Version, d.Protocol = init.ServerInfo.Version, init.ProtocolVersion
		if credential != "" && (strings.Contains(d.Version, credential) || strings.Contains(d.Protocol, credential)) {
			return Discovery{}, errRemote
		}
		if err := listDiscoveryTools(ctx, session, d.Tools); err != nil {
			return Discovery{}, errRemote
		}
	}
	if r.Catalog != "mcp" {
		extra, err := discoverSource(ctx, r, client, session)
		if err != nil {
			return Discovery{}, errRemote
		}
		for name, digest := range extra {
			if _, exists := d.Tools[name]; exists {
				return Discovery{}, errRemote
			}
			d.Tools[name] = digest
		}
	}
	if credential != "" {
		for name := range d.Tools {
			if strings.Contains(name, credential) {
				return Discovery{}, errRemote
			}
		}
	}
	return d, nil
}

func listDiscoveryTools(ctx context.Context, session *mcp.ClientSession, tools map[string]string) error {
	seen := make(map[string]bool)
	cursor := ""
	for range 64 {
		page, err := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil || len(tools)+len(page.Tools) > 1024 {
			return errRemote
		}
		for _, tool := range page.Tools {
			if !discoveryName.MatchString(tool.Name) || tools[tool.Name] != "" {
				return errRemote
			}
			schema, ok := tool.InputSchema.(map[string]any)
			if !ok || schema["type"] != "object" {
				return errRemote
			}
			raw, err := json.Marshal(tool)
			if err != nil {
				return errRemote
			}
			sum := sha256.Sum256(raw)
			tools[tool.Name] = hex.EncodeToString(sum[:])
		}
		cursor = page.NextCursor
		if cursor == "" {
			return nil
		}
		if len(cursor) > 4096 || seen[cursor] {
			return errRemote
		}
		seen[cursor] = true
	}
	return errRemote
}

func connectDiscovery(ctx context.Context, r access.Rule, httpClient *http.Client, changed func(), ended chan struct{}) (*mcp.ClientSession, error) {
	opts := &mcp.ClientOptions{Logger: slog.New(slog.DiscardHandler)}
	if changed != nil {
		opts.ToolListChangedHandler = func(context.Context, *mcp.ToolListChangedRequest) { changed() }
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "keyfold", Version: "1"}, opts)
	client.AddSendingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			// A subscription can end without closing the SDK session.
			if method == "subscriptions/listen" && ended != nil {
				close(ended)
			}
			// Inspect the page before the SDK silently drops malformed entries.
			if page, ok := result.(*mcp.ListToolsResult); ok && err == nil {
				if page == nil || page.Tools == nil {
					return nil, errRemote
				}
				for _, tool := range page.Tools {
					if tool == nil {
						return nil, errRemote
					}
				}
			}
			return result, err
		}
	})
	return client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: r.Origin, HTTPClient: httpClient, MaxRetries: -1, DisableStandaloneSSE: changed == nil, MaxEventSize: remoteLimit,
	}, nil)
}

// Watch returns on cancellation or subscription loss. Reconnect and polling
// are owned by the caller.
func Watch(ctx context.Context, r access.Rule, credential string, changed func()) error {
	client, err := discoveryClient(r, credential)
	if err != nil || r.Kind != "mcp" || changed == nil {
		return errRemote
	}
	// The SSE response may stay open for the entire owner session.
	client.Timeout = 0
	handshake, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ended := make(chan struct{})
	session, err := connectDiscovery(handshake, r, client, changed, ended)
	if err != nil {
		return errRemote
	}
	defer session.Close()
	caps := session.InitializeResult().Capabilities
	if caps == nil || caps.Tools == nil || !caps.Tools.ListChanged {
		return errRemote
	}
	done := make(chan struct{})
	go func() { _ = session.Wait(); close(done) }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return errRemote
	case <-ended:
		return errRemote
	}
}
