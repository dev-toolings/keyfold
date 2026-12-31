package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"keyfold/internal/access"
	"os"
	"testing"
)

func TestSession(t *testing.T) {
	b, err := os.ReadFile("fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Reply  json.RawMessage
		Status string
	}
	if err = json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		c := Client{send: func(ctx context.Context, r access.Request) (json.RawMessage, error) {
			if r.Action != "session" {
				t.Fatal("unexpected action")
			}
			return tc.Reply, nil
		}}
		s, err := c.Session(t.Context())
		if tc.Status == "ok" {
			if err != nil || s.Profile != "demo" || len(s.Operations) != 1 {
				t.Fatal("unexpected session")
			}
		} else if err == nil || err.Error() != tc.Status {
			t.Fatal(tc.Status)
		}
	}
	c, err := New("/nonexistent/keyfold-test-socket")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Session(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatal("expected unavailable")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = c.Invoke(ctx, "demo.plan"); !errors.Is(err, context.Canceled) {
		t.Fatal("expected cancellation")
	}
}
