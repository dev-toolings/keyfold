package access

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"time"
)

// Decode accepts one bounded JSON document and preserves numeric MCP arguments.
func Decode(in io.Reader, dst any, limit int64) error {
	input := &io.LimitedReader{R: in, N: limit + 1}
	d := json.NewDecoder(input)
	d.DisallowUnknownFields()
	d.UseNumber()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF || input.N == 0 {
		return errors.New("invalid or oversized JSON")
	}
	return nil
}

// Server binds exactly one handler. The caller creates separate listeners
// for the owner and the sandbox, never a shared router with a role flag.
func Server(handle func(context.Context, Request) (any, error)) *http.Server {
	return &http.Server{
		ReadTimeout: 5 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 5 * time.Second,
		MaxHeaderBytes: 4096, ErrorLog: log.New(io.Discard, "", 0),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req Request
			if r.Method != "POST" || r.RequestURI != "/" || Decode(r.Body, &req, 64<<10) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			result, err := handle(ctx, req)
			if err != nil {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(result)
		}),
	}
}

// Client dials only the mounted socket. Never use a proxy, redirects, cookies
// or a fallback to the owner's unlocked agent.
func Client(socket string) Send {
	return func(ctx context.Context, r Request) (json.RawMessage, error) {
		if !filepath.IsAbs(socket) {
			return nil, errors.New("set KF_AGENT_SOCKET to the absolute path of a session socket")
		}
		data, err := json.Marshal(r)
		if err != nil {
			return nil, errors.New("invalid session request")
		}
		req, err := http.NewRequestWithContext(ctx, "POST", "http://keyfold/", bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		transport := &http.Transport{DisableKeepAlives: true, DisableCompression: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}}
		c := http.Client{Transport: transport, Timeout: 32 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := c.Do(req)
		if err != nil {
			return nil, errors.New("session unavailable")
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, errors.New("session request refused or operation failed")
		}
		var out json.RawMessage
		if err := Decode(res.Body, &out, 2<<20); err != nil {
			return nil, err
		}
		return out, nil
	}
}
