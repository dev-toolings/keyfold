package gateway_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"keyfold/internal/access"
	"keyfold/internal/broker"
	"keyfold/internal/gateway"
)

func TestExampleProfile(t *testing.T) {
	f, err := os.Open("../../docs/agent-profile.example.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var p access.Profile
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		t.Fatal(err)
	}
	if len(p.Rules) != 3 {
		t.Fatal("expected three bindings")
	}
	for _, r := range p.Rules {
		if err := gateway.ValidateRemote(r); err != nil {
			t.Fatalf("%s: %v", r.Name, err)
		}
	}

	var sent []access.Rule
	b, err := broker.New("example", p, func() bool { return true }, func(_ context.Context, r access.Rule) (any, error) {
		sent = append(sent, r)
		return r.Name, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	const issue = "async () => (await tracker.call('get_issue', {identifier: 'DEV-KF-60'})).structuredContent.status"
	const recall = "lines = brain.recall('keyfold', project='keyfold').splitlines()\nprint('{\"count\":%d}' % sum(1 for line in lines if line.strip()))"
	for _, tc := range []struct {
		name    string
		request access.Request
		fields  []string
	}{
		{"github.pr", access.Request{Action: "request", Service: "github", Method: "GET", Path: "/repos/example/project/pulls/42"}, []string{"state", "draft"}},
		{"opentrack.issue", access.Request{Action: "call", Service: "opentrack", Tool: "execute", Arguments: map[string]any{"code": issue}}, []string{"result"}},
		{"encephalon.recall", access.Request{Action: "call", Service: "encephalon", Tool: "execute", Arguments: map[string]any{"code": recall}}, []string{"count"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent = nil
			name, err := b.Handle(t.Context(), tc.request)
			if err != nil || name != tc.name || len(sent) != 1 {
				t.Fatalf("dispatch: %v, %v", name, err)
			}
			r := sent[0]
			origin := "https://" + tc.request.Service + ".example.org"
			if r.Kind == "mcp" {
				origin += "/mcp"
			}
			if r.Origin != origin || r.Ref != "kf://"+tc.request.Service+"/value" || !slices.Equal(r.Fields, tc.fields) {
				t.Fatal("incorrect binding")
			}
			other := tc.request
			if other.Action == "request" {
				other.Path = "/repos/example/project/pulls/43"
			} else {
				other.Arguments = map[string]any{"code": "another script"}
			}
			if _, err := b.Handle(t.Context(), other); err == nil || len(sent) != 1 {
				t.Fatal("alternate resource reached dispatch")
			}
		})
	}
}
