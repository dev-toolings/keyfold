// Package broker authorizes calls for a single owner-defined session.
package broker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"sync"
	"time"

	"keyfold/internal/access"
)

var (
	identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
	invalid    = errors.New("invalid agent profile")
	denied     = errors.New("access denied")
)

type Broker struct {
	mu         sync.Mutex
	session    access.Session
	operations []*operation
	routes     map[string]*operation
	pending    map[string]*operation
	events     []access.Event
	metered    bool
	unlocked   func() bool
	dispatch   access.Dispatch
}

type operation struct {
	rule      access.Rule
	pendingID string
	granted   bool
	once      bool
	suspended bool
}

// NewFolder starts only the exact deliveries the owner just confirmed.
// One grant per variable, claimed under the same lock as the session quota.
func NewFolder(id string, p access.Profile, valid func() bool, dispatch access.Dispatch) (*Broker, error) {
	if len(p.Rules) > 20 || p.MaxCalls != len(p.Rules) || p.TTLSeconds > 1200 {
		return nil, invalid
	}
	b, err := New(id, p, valid, dispatch)
	if err != nil {
		return nil, err
	}
	for _, op := range b.operations {
		r := op.rule
		if r.Kind != "deliver" || !r.Approval || r.LocalEnv == "" || r.Target != "" || r.Public || r.Name != "env."+r.Key {
			return nil, invalid
		}
		op.once, op.granted = true, true
		b.record(r.Name, "approved")
	}
	return b, nil
}

// New freezes the policy. The owner validates private adapter bindings before
// passing the profile here. Only declared public metadata leaves this package.
func New(id string, p access.Profile, unlocked func() bool, dispatch access.Dispatch) (*Broker, error) {
	if !identifier.MatchString(id) || !identifier.MatchString(p.Name) || p.TTLSeconds <= 0 || int64(p.TTLSeconds) > math.MaxInt64/int64(time.Second) || p.MaxCalls <= 0 || p.Budget < 0 || len(p.Rules) == 0 || unlocked == nil || dispatch == nil {
		return nil, invalid
	}
	b := &Broker{
		session: access.Session{ID: id, Profile: p.Name, Expires: time.Now().Add(time.Duration(p.TTLSeconds) * time.Second), Remaining: p.MaxCalls, Budget: p.Budget},
		routes:  make(map[string]*operation), pending: make(map[string]*operation), metered: p.Budget > 0, unlocked: unlocked, dispatch: dispatch,
	}
	for _, r := range p.Rules {
		if !identifier.MatchString(r.Name) || !identifier.MatchString(r.Service) || r.Cost < 0 {
			return nil, invalid
		}
		if r.Kind != "api" && (r.Method != "" || r.Path != "") || r.Kind != "mcp" && (r.Tool != "" || r.Arguments != nil) {
			return nil, invalid
		}
		requests := []access.Request{{Action: "invoke", Name: r.Name}}
		if r.Approval {
			requests = append(requests, access.Request{Action: "requestAccess", Name: r.Name})
		}
		switch r.Kind {
		case "api":
			if r.Method == "" || r.Path == "" {
				return nil, invalid
			}
			requests = append(requests, access.Request{Action: "request", Service: r.Service, Method: r.Method, Path: r.Path})
		case "mcp":
			if r.Tool == "" {
				return nil, invalid
			}
			requests = append(requests, access.Request{Action: "call", Service: r.Service, Tool: r.Tool, Arguments: r.Arguments})
		case "deliver":
			requests = append(requests, access.Request{Action: "deliver", Name: r.Name})
		case "command":
		default:
			return nil, invalid
		}
		op := &operation{}
		for _, req := range requests {
			key := route(req)
			if key == "" || b.routes[key] != nil {
				return nil, invalid
			}
			b.routes[key] = op
		}
		op.rule = cloneRule(r)
		b.operations = append(b.operations, op)
	}
	return b, nil
}

// JSON sorts object keys and preserves json.Number. An empty arguments
// object is equivalent to omission only for an argument-free MCP call.
func route(r access.Request) string {
	if r.Arguments != nil && r.Action != "call" {
		return ""
	}
	data, err := json.Marshal(r)
	if err != nil {
		return ""
	}
	return string(data)
}

func cloneRule(r access.Rule) access.Rule {
	r.Command = slices.Clone(r.Command)
	r.Fields = slices.Clone(r.Fields)
	if r.GitHub != nil {
		app := *r.GitHub
		r.GitHub = &app
	}
	r.Operation = cloneOperation(r.Operation)
	return r
}

func cloneOperation(op access.Operation) access.Operation {
	if op.Arguments != nil {
		// The route was already encoded successfully during registration.
		data, _ := json.Marshal(op.Arguments)
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		op.Arguments = nil
		if err := d.Decode(&op.Arguments); err != nil {
			panic("invalid registered arguments")
		}
	}
	return op
}

func (b *Broker) record(name, status string) {
	const limit = 128
	if len(b.events) == limit {
		b.events = slices.Delete(b.events, 0, 1)
	}
	b.events = append(b.events, access.Event{Time: time.Now(), Name: name, Status: status})
}

func (b *Broker) active() bool {
	if !b.session.Revoked && !b.unlocked() {
		b.revoke()
	}
	if b.session.Revoked || !time.Now().Before(b.session.Expires) || b.session.Remaining == 0 {
		clear(b.pending)
		return false
	}
	return true
}

// SetAvailable gates all routes to an existing operation. Approval for an
// earlier contract cannot carry over to a replacement.
func (b *Broker) SetAvailable(name string, available bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	op := b.routes[route(access.Request{Action: "invoke", Name: name})]
	if op == nil || op.once || op.suspended == !available {
		return
	}
	op.suspended = !available
	if op.suspended {
		delete(b.pending, op.pendingID)
		op.pendingID = ""
		op.granted = false
		b.record(name, "suspended")
	} else {
		b.record(name, "restored")
	}
}

func (b *Broker) snapshot(owner bool) access.Session {
	s := b.session
	s.Operations = make([]access.Operation, 0, len(b.operations))
	for _, op := range b.operations {
		if owner || !op.suspended {
			public := cloneOperation(op.rule.Operation)
			if op.once && !owner {
				public.Approval = false // already confirmed in the owner's terminal
			}
			s.Operations = append(s.Operations, public)
		}
	}
	return s
}

func (b *Broker) Report() access.Report {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.active()
	report := access.Report{Session: b.snapshot(true), Events: slices.Clone(b.events)}
	for id, op := range b.pending {
		report.Pending = append(report.Pending, access.Pending{ID: id, Operation: cloneOperation(op.rule.Operation)})
	}
	return report
}

func (b *Broker) Revoke() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.revoke()
}

func (b *Broker) revoke() {
	if !b.session.Revoked {
		b.session.Revoked = true
		clear(b.pending)
		b.record("", "revoked")
	}
}

func (b *Broker) Decide(id string, allow bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	op := b.pending[id]
	if !b.active() || op == nil {
		return denied
	}
	delete(b.pending, id)
	op.pendingID = ""
	op.granted = allow
	if allow {
		b.record(op.rule.Name, "approved")
	} else {
		b.record(op.rule.Name, "denied")
	}
	return nil
}

// Handle reserves one execution before releasing the lock. A failed dispatch
// still consumes its grant and quota because it may have had side effects.
func (b *Broker) Handle(ctx context.Context, r access.Request) (any, error) {
	b.mu.Lock()
	op, reply, err := b.authorize(ctx, r)
	b.mu.Unlock()
	if op == nil {
		return reply, err
	}
	result, err := b.dispatch(ctx, cloneRule(op.rule))
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		b.record(op.rule.Name, "failed")
		return nil, errors.New("operation failed")
	}
	b.record(op.rule.Name, "completed")
	return result, nil
}

func (b *Broker) authorize(ctx context.Context, r access.Request) (*operation, any, error) {
	if !b.active() || ctx.Err() != nil {
		return nil, nil, denied
	}
	key := route(r)
	switch key {
	case route(access.Request{Action: "session"}), route(access.Request{Action: "permissions"}):
		return nil, b.snapshot(false), nil
	case route(access.Request{Action: "services"}):
		services := []string{}
		for _, op := range b.operations {
			if !op.suspended && !slices.Contains(services, op.rule.Service) {
				services = append(services, op.rule.Service)
			}
		}
		return nil, services, nil
	}
	op := b.routes[key]
	if op == nil || op.suspended {
		b.record("", "denied")
		return nil, nil, denied
	}
	if b.metered && op.rule.Cost > b.session.Budget {
		b.record(op.rule.Name, "denied")
		return nil, nil, denied
	}
	if op.rule.Approval && !op.granted {
		if op.pendingID == "" {
			op.pendingID = rand.Text()
			b.pending[op.pendingID] = op
			b.record(op.rule.Name, "pending")
		}
		return nil, map[string]string{"status": "pending", "id": op.pendingID}, nil
	}
	if r.Action == "requestAccess" {
		return nil, map[string]string{"status": "approved"}, nil
	}
	op.granted = false
	if op.once {
		op.suspended = true
	}
	b.session.Remaining--
	if b.metered {
		b.session.Budget -= op.rule.Cost
	}
	for id, p := range b.pending {
		if b.session.Remaining == 0 || b.metered && p.rule.Cost > b.session.Budget {
			delete(b.pending, id)
		}
	}
	b.record(op.rule.Name, "started")
	return op, nil, nil
}
