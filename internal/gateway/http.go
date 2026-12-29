package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"keyfold/internal/access"
)

const remoteLimit = 1 << 20

var (
	errRemote    = errors.New("remote operation failed")
	remoteHeader = regexp.MustCompile("^[a-zA-Z0-9_-]+$")
	remoteText   = regexp.MustCompile("^[ -~]*$")
)

// ValidateRemote checks the owner's fixed binding before any vault lookup.
func ValidateRemote(r access.Rule) error {
	if r.Public && (r.Ref != "" || r.Header != "" || r.Prefix != "" || r.GitHub != nil) {
		return errors.New("public operation cannot bind credentials")
	}
	if (!r.Public && strings.TrimSpace(r.Ref) == "") || len(r.Fields) == 0 {
		return errors.New("remote operation needs a reference and result fields")
	}
	for _, key := range r.Fields {
		if strings.TrimSpace(key) == "" {
			return errors.New("empty result field")
		}
	}
	if (r.Header != "" && !remoteHeader.MatchString(r.Header)) || !remoteText.MatchString(r.Prefix) || strings.HasPrefix(r.Prefix, " ") {
		return errors.New("invalid credential header or prefix")
	}
	switch http.CanonicalHeaderKey(r.Header) {
	case "Host", "Content-Length", "Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Content-Type", "Accept", "Mcp-Session-Id", "Mcp-Protocol-Version":
		return errors.New("reserved credential header")
	}
	u, err := url.Parse(r.Origin)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(r.Origin, "?#%") || u.String() != r.Origin ||
		(u.Scheme != "https" && (u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback())) {
		return errors.New("invalid remote origin")
	}
	switch r.Kind {
	case "api":
		switch r.Method {
		case "GET", "POST", "PUT", "PATCH", "DELETE":
		default:
			return errors.New("invalid API method")
		}
		if u.Path != "" || !remotePath(r.Path) || r.Tool != "" || r.Arguments != nil {
			return errors.New("invalid fixed API target")
		}
	case "mcp":
		if (u.Path != "" && !remotePath(u.Path)) || strings.TrimSpace(r.Tool) == "" || r.Method != "" || r.Path != "" || r.GitHub != nil {
			return errors.New("invalid fixed MCP target")
		}
	default:
		return errors.New("invalid remote kind")
	}
	return nil
}

func remotePath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && (p == "/" || path.Clean(p) == strings.TrimSuffix(p, "/")) && (&url.URL{Path: p}).EscapedPath() == p
}

// Both the SDK and the API client must pass the exact endpoint check before
// attaching a credential. Never pass upstream headers or errors to the caller.
type remoteTransport struct{ endpoint, header, value string }

func (rt remoteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != rt.endpoint {
		return nil, errRemote
	}
	out := req.Clone(req.Context())
	if rt.header != "" {
		out.Header.Set(rt.header, rt.value)
	}
	resp, err := http.DefaultTransport.RoundTrip(out)
	if err != nil {
		return nil, errRemote
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || resp.ContentLength > remoteLimit {
		resp.Body.Close()
		return nil, errRemote
	}
	resp.Body = http.MaxBytesReader(nil, resp.Body, remoteLimit)
	return resp, nil
}

func remoteClient(r access.Rule, credential, endpoint string) (*http.Client, error) {
	if r.Public != (credential == "") || strings.TrimSpace(credential) != credential || !remoteText.MatchString(credential) {
		return nil, errRemote
	}
	header := http.CanonicalHeaderKey(r.Header)
	if !r.Public && header == "" {
		header = "Authorization"
	}
	if header == "Authorization" && r.Prefix == "" {
		r.Prefix = "Bearer "
	}
	client := &http.Client{
		Transport:     remoteTransport{endpoint, header, r.Prefix + credential},
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errRemote },
	}
	return client, nil
}

// Remote accepts only the operator's rule, never the session request.
func Remote(ctx context.Context, r access.Rule, credential string) (any, error) {
	if err := ValidateRemote(r); err != nil {
		return nil, err
	}
	client, err := remoteClient(r, credential, r.Origin+r.Path)
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	if r.Kind == "mcp" {
		fields, err = remoteMCP(ctx, client, r)
	} else {
		fields, err = remoteAPI(ctx, client, r)
	}
	if err != nil {
		return nil, errRemote
	}
	result := make(map[string]any, len(r.Fields))
	for _, key := range r.Fields {
		value := fields[key]
		switch value.(type) {
		case string, bool, float64, json.Number:
		default:
			return nil, errRemote
		}
		if credential != "" && (strings.Contains(key, credential) || strings.Contains(fmt.Sprint(value), credential)) {
			return nil, errRemote
		}
		result[key] = value
	}
	return result, nil
}

func remoteAPI(ctx context.Context, client *http.Client, r access.Rule) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, r.Method, r.Origin+r.Path, nil)
	if err != nil {
		return nil, errRemote
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, errRemote
	}
	defer resp.Body.Close()
	return remoteObject(resp.Body)
}

func remoteObject(body io.Reader) (map[string]any, error) {
	dec := json.NewDecoder(body)
	dec.UseNumber()
	var fields map[string]any
	if dec.Decode(&fields) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, errRemote
	}
	return fields, nil
}
