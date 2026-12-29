package broker

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"keyfold/internal/access"
)

func profile() access.Profile {
	return access.Profile{Name: "work", TTLSeconds: 60, MaxCalls: 10, Rules: []access.Rule{
		{Operation: access.Operation{Name: "read", Service: "issues", Kind: "api", Method: "GET", Path: "/1", Cost: 2}, Ref: "private-ref"},
		{Operation: access.Operation{Name: "write", Service: "issues", Kind: "mcp", Tool: "update", Arguments: map[string]any{"id": 1}, Approval: true}},
		{Operation: access.Operation{Name: "push", Service: "deployment", Kind: "deliver", Approval: true}},
	}}
}
func start(t *testing.T, p access.Profile, fn access.Dispatch) *Broker {
	t.Helper()
	b, err := New("session", p, func() bool { return true }, fn)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func dispatch(_ context.Context, r access.Rule) (any, error) { return r.Name, nil }

func TestFolderGrantIsSharedAndSingleUse(t *testing.T) {
	p := access.Profile{Name: "local", TTLSeconds: 1200, MaxCalls: 2}
	for _, k := range []string{"FIRST_KEY", "SECOND_KEY"} {
		p.Rules = append(p.Rules, access.Rule{Operation: access.Operation{Name: "env." + k, Kind: "deliver", Service: "project", Approval: true}, Key: k, Item: "private", LocalEnv: "/owner/.env"})
	}
	var dispatched atomic.Int32
	b, err := NewFolder("one", p, func() bool { return true }, func(context.Context, access.Rule) (any, error) {
		dispatched.Add(1)
		return nil, errors.New("write refused")
	})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			req := access.Request{Action: []string{"deliver", "invoke"}[i%2], Name: "env.FIRST_KEY"}
			if _, err := b.Handle(t.Context(), req); err == nil {
				t.Error("grant replayed or left pending")
			}
		})
	}
	wg.Wait()
	b.SetAvailable("env.FIRST_KEY", true)
	result, err := b.Handle(t.Context(), access.Request{Action: "permissions"})
	if err != nil {
		t.Fatal(err)
	}
	s := result.(access.Session)
	if dispatched.Load() != 1 || s.Remaining != 1 || len(s.Operations) != 1 || s.Operations[0].Name != "env.SECOND_KEY" || s.Operations[0].Approval || len(b.Report().Pending) != 0 {
		t.Fatal("a failed attempt must consume only its own grant")
	}
	p.Rules[0].LocalEnv = ""
	p.Rules[0].Target = "remote"
	if _, err := NewFolder("two", p, func() bool { return true }, dispatch); err == nil {
		t.Fatal("remote delivery accepted")
	}
}

func TestExact(t *testing.T) {
	p := profile()
	b := start(t, p, dispatch)
	p.Rules[0].Path = "/2"
	p.Rules[1].Arguments["id"] = 2
	for _, r := range []access.Request{
		{Action: "request", Service: "issues", Method: "GET", Path: "/2"},
		{Action: "request", Service: "issues", Method: "POST", Path: "/1"},
		{Action: "call", Service: "issues", Tool: "update", Arguments: map[string]any{"id": 2}},
		{Action: "deliver", Name: "read"},
		{Action: "session", Name: "read"},
		{Action: "invoke", Name: "read", Arguments: map[string]any{}},
		{Action: "invoke", Name: "unknown"},
		{Action: "requestAccess", Name: "read"},
		{Action: "revoke"},
	} {
		if _, err := b.Handle(t.Context(), r); err == nil {
			t.Fatalf("allowed %+v", r)
		}
	}
	if v, err := b.Handle(t.Context(), access.Request{Action: "request", Service: "issues", Method: "GET", Path: "/1"}); err != nil || v != "read" {
		t.Fatal(v, err)
	}
	report, _ := json.Marshal(b.Report())
	if strings.Contains(string(report), "private-ref") || strings.Contains(string(report), "unknown") {
		t.Fatal("reported private or untrusted data")
	}
}

func TestApproval(t *testing.T) {
	b := start(t, profile(), dispatch)
	r := access.Request{Action: "call", Service: "issues", Tool: "update", Arguments: map[string]any{"id": 1}}
	pending := func(r access.Request) string {
		t.Helper()
		v, err := b.Handle(t.Context(), r)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(v)
		var reply struct{ Status, ID string }
		if json.Unmarshal(data, &reply) != nil || reply.Status != "pending" || reply.ID == "" {
			t.Fatal(v)
		}
		return reply.ID
	}
	id := pending(r)
	if pending(access.Request{Action: "requestAccess", Name: "write"}) != id || b.Decide(id, false) != nil || b.Decide(id, true) == nil {
		t.Fatal("invalid denial")
	}
	id = pending(r)
	if b.Decide(id, true) != nil || b.Report().Session.Remaining != 10 {
		t.Fatal("approval executed prematurely")
	}
	pending(access.Request{Action: "deliver", Name: "push"})
	if v, err := b.Handle(t.Context(), r); err != nil || v != "write" {
		t.Fatal(v, err)
	}
	if pending(r) == id {
		t.Fatal("decision reused")
	}
	b.Revoke()
	if len(b.Report().Pending) != 0 || b.Decide(id, true) == nil {
		t.Fatal("stale decision")
	}
	if _, err := b.Handle(t.Context(), r); err == nil {
		t.Fatal("revoked")
	}
}

func TestLimits(t *testing.T) {
	for _, budget := range []int{0, 7} {
		p := profile()
		p.Budget = budget
		var count atomic.Int32
		b := start(t, p, func(context.Context, access.Rule) (any, error) { count.Add(1); return "private", errors.New("private") })
		var wg sync.WaitGroup
		for range 200 {
			wg.Go(func() {
				v, err := b.Handle(t.Context(), access.Request{Action: "invoke", Name: "read"})
				if v != nil || err == nil || strings.Contains(err.Error(), "private") {
					t.Error("unsafe failure")
				}
			})
		}
		wg.Wait()
		want := int32(10)
		if budget > 0 {
			want = 3
		}
		if count.Load() != want || len(b.Report().Events) > 128 {
			t.Fatal(count.Load())
		}
	}
}

func TestInactive(t *testing.T) {
	for _, expired := range []bool{false, true} {
		unlocked := true
		b, err := New("session", profile(), func() bool { return unlocked }, dispatch)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Handle(t.Context(), access.Request{Action: "invoke", Name: "write"}); err != nil {
			t.Fatal(err)
		}
		id := b.Report().Pending[0].ID
		if expired {
			b.session.Expires = time.Now()
		} else {
			unlocked = false
		}
		if b.Decide(id, true) == nil || len(b.Report().Pending) != 0 {
			t.Fatal("pending after shutdown")
		}
		if _, err := b.Handle(t.Context(), access.Request{Action: "invoke", Name: "read"}); err == nil {
			t.Fatal("inactive")
		}
	}
}

func TestInvalid(t *testing.T) {
	for _, change := range []func(*access.Profile){
		func(p *access.Profile) { p.TTLSeconds = 0 },
		func(p *access.Profile) { p.MaxCalls = 0 },
		func(p *access.Profile) { p.Rules[0].Cost = -1 },
		func(p *access.Profile) { p.Rules[0].Service = "" },
		func(p *access.Profile) { p.Rules[0].Kind = "other" },
		func(p *access.Profile) { p.Rules[0].Name = "push" },
		func(p *access.Profile) { r := p.Rules[0]; r.Name = "alias"; p.Rules = append(p.Rules, r) },
	} {
		p := profile()
		change(&p)
		if _, err := New("session", p, func() bool { return true }, dispatch); err == nil {
			t.Fatal("accepted invalid profile")
		}
	}
}

func TestSetAvailable(t *testing.T) {
	b := start(t, profile(), dispatch)
	handle := func(r access.Request) any {
		t.Helper()
		v, err := b.Handle(t.Context(), r)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	write := access.Request{Action: "invoke", Name: "write"}
	call := access.Request{Action: "call", Service: "issues", Tool: "update", Arguments: map[string]any{"id": 1}}
	handle(write)
	id := b.Report().Pending[0].ID
	b.SetAvailable("write", false)
	b.SetAvailable("push", false)
	report := b.Report()
	if len(report.Session.Operations) != 3 || len(report.Pending) != 0 || b.Decide(id, true) == nil {
		t.Fatal("owner lost rules or retained a stale decision")
	}
	for _, r := range []access.Request{write, call, {Action: "requestAccess", Name: "write"}, {Action: "deliver", Name: "push"}} {
		if _, err := b.Handle(t.Context(), r); err == nil {
			t.Fatalf("allowed %s", r.Action)
		}
	}
	for _, action := range []string{"permissions", "session"} {
		ops := handle(access.Request{Action: action}).(access.Session).Operations
		if len(ops) != 1 || ops[0].Name != "read" {
			t.Fatal(ops)
		}
	}
	if services := handle(access.Request{Action: "services"}).([]string); len(services) != 1 || services[0] != "issues" {
		t.Fatal(services)
	}
	if handle(access.Request{Action: "invoke", Name: "read"}) != "read" {
		t.Fatal("unaffected rule blocked")
	}
	b.SetAvailable("write", true)
	handle(call)
	if err := b.Decide(b.Report().Pending[0].ID, true); err != nil {
		t.Fatal(err)
	}
	b.SetAvailable("write", false)
	b.SetAvailable("write", true)
	if len(handle(access.Request{Action: "permissions"}).(access.Session).Operations) != 2 {
		t.Fatal("restored rule hidden")
	}
	handle(write)
	if len(b.Report().Pending) != 1 {
		t.Fatal("old grant survived")
	}
	if err := b.Decide(b.Report().Pending[0].ID, true); err != nil || handle(call) != "write" {
		t.Fatal("fresh grant failed")
	}
	b.Revoke()
	b.SetAvailable("write", true)
	if _, err := b.Handle(t.Context(), write); err == nil {
		t.Fatal("session revived")
	}
}

func TestConcurrentAvailability(t *testing.T) {
	b := start(t, profile(), func(context.Context, access.Rule) (any, error) {
		t.Error("dispatched without approval")
		return nil, nil
	})
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() { b.SetAvailable("write", false); b.SetAvailable("write", true) })
		wg.Go(func() {
			for _, action := range []string{"services", "permissions"} {
				if _, err := b.Handle(t.Context(), access.Request{Action: action}); err != nil {
					t.Error(err)
				}
			}
			_, _ = b.Handle(t.Context(), access.Request{Action: "invoke", Name: "write"})
		})
	}
	wg.Wait()
	b.SetAvailable("write", false)
	if len(b.Report().Pending) != 0 {
		t.Fatal("pending after suspension")
	}
}
