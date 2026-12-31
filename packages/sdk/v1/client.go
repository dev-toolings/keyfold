// Package sdk exposes version 1 of the restricted session client.
// It never connects to a web API or an owner socket implicitly.
package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"keyfold/internal/access"
	"path/filepath"
	"strings"
)

var (
	ErrDenied      = errors.New("denied")
	ErrInvalid     = errors.New("invalid")
	ErrUnsupported = errors.New("unsupported")
	ErrUnavailable = errors.New("unavailable")
)

type Client struct{ send access.Send }
type Operation struct {
	Name     string `json:"name"`
	Service  string `json:"service"`
	Kind     string `json:"kind"`
	Approval bool   `json:"approval,omitempty"`
}
type Session struct {
	Profile    string      `json:"profile"`
	Remaining  int         `json:"remaining"`
	Revoked    bool        `json:"revoked"`
	Operations []Operation `json:"operations"`
}

func New(socket string) (Client, error) {
	if !filepath.IsAbs(socket) || strings.ContainsRune(socket, 0) {
		return Client{}, ErrInvalid
	}
	return Client{send: access.Client(socket)}, nil
}
func (c Client) request(ctx context.Context, r access.Request) (json.RawMessage, error) {
	if c.send == nil {
		return nil, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := c.send(ctx, r)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		switch err.Error() {
		case "session unavailable":
			return nil, ErrUnavailable
		case "session request refused or operation failed":
			return nil, ErrDenied
		default:
			return nil, ErrUnsupported
		}
	}
	return data, nil
}
func (c Client) Session(ctx context.Context) (Session, error) {
	data, err := c.request(ctx, access.Request{Action: "session"})
	if err != nil {
		return Session{}, err
	}
	var s Session
	var shape struct {
		Remaining *int
		Revoked   *bool
	}
	if json.Unmarshal(data, &s) != nil || json.Unmarshal(data, &shape) != nil || shape.Remaining == nil || shape.Revoked == nil || s.Profile == "" || s.Operations == nil {
		return Session{}, ErrUnsupported
	}
	if s.Revoked || s.Remaining <= 0 {
		return Session{}, ErrDenied
	}
	for _, op := range s.Operations {
		if op.Name == "" || op.Service == "" || op.Kind == "" {
			return Session{}, ErrUnsupported
		}
	}
	return s, nil
}

// Invoke runs only a named operation bound by the owner. Responses are
// operation-specific. Pending approval is a valid response, not completion.
func (c Client) Invoke(ctx context.Context, name string) (json.RawMessage, error) {
	if name == "" || len(name) > 256 || strings.TrimSpace(name) != name {
		return nil, ErrInvalid
	}
	return c.request(ctx, access.Request{Action: "invoke", Name: name})
}
