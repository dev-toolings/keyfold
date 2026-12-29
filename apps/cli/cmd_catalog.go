package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	"keyfold/internal/access"
	"keyfold/internal/agent"
	"keyfold/internal/broker"
	"keyfold/internal/catalog"
	"keyfold/internal/client"
	"keyfold/internal/gateway"
)

func resolveBinding(ctx context.Context, base string, r access.Rule) (string, error) {
	if r.Ref == "" {
		return "", nil
	}
	c := &client.Client{Base: base, Ctx: ctx}
	_, items, err := c.Open()
	if err != nil {
		return "", err
	}
	c.Logout()
	credential, err := client.Resolve(items, r.Ref, time.Now())
	if err != nil || credential == "" {
		return "", errors.New("credential unavailable")
	}
	if r.GitHub != nil {
		return gateway.GitHubToken(ctx, r, credential)
	}
	return credential, nil
}

// Fetch metadata with the same trusted credential and exact endpoint as the
// fixed binding. Never surface server-provided errors or vault references.
func observe(ctx context.Context, base string, rules []access.Rule) (catalog.Snapshot, gateway.Discovery) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	r := rules[0]
	var d gateway.Discovery
	credential, err := resolveBinding(ctx, base, r)
	if err == nil {
		d, err = gateway.Discover(ctx, r, credential)
	}
	if err != nil {
		d = gateway.Discovery{}
	}
	return catalog.Observe(rules, d.Tools), d
}

func cmdCatalog(base string, args []string, out, stderr io.Writer) error {
	verb := args[0]
	fs := flag.NewFlagSet("mcp "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("profile", "", "private owner profile")
	var approve string
	if verb == "sync" {
		fs.StringVar(&approve, "approve", "", "exact reviewed revision")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || *file == "" {
		return errors.New("usage: kf mcp list|validate|status|diff|sync -profile FILE")
	}
	p, err := readProfile(*file)
	if err != nil {
		return err
	}
	if _, err := broker.New("validation", p, func() bool { return true }, dispatchRule(base)); err != nil {
		return err
	}
	groups, err := catalog.Group(p)
	if err != nil {
		return err
	}
	names := slices.Sorted(maps.Keys(groups))
	enc := json.NewEncoder(out)
	if verb == "list" {
		return enc.Encode(names)
	}
	if verb == "validate" {
		if err := checkLocalTargets(p); err != nil {
			return err
		}
		return enc.Encode(map[string]any{"valid": true, "services": names})
	}
	if len(names) == 0 {
		return errors.New("profile has no catalog sources")
	}
	approved, err := agent.Catalog(base, p.Name)
	if err != nil {
		return err
	}
	state := catalog.State{}
	report := catalog.Report{}
	unavailable := false
	for _, name := range names {
		group := groups[name]
		snapshot, d := observe(context.Background(), base, group)
		state[name] = snapshot
		item := catalog.Compare(group, snapshot, approved[name])
		item.Protocol, item.Version = d.Protocol, d.Version
		if item.Status == "unavailable" {
			unavailable = true
		}
		report.Services = append(report.Services, item)
	}
	report.Revision = catalog.Digest([]any{base, p, state})
	if approve != "" {
		if unavailable || approve != report.Revision {
			return errors.New("catalog unavailable or changed: inspect a fresh diff before approval")
		}
		if err := agent.ApproveCatalog(base, p.Name, state); err != nil {
			return err
		}
		for i, name := range names {
			item := catalog.Compare(groups[name], state[name], state[name])
			item.Version, item.Protocol = report.Services[i].Version, report.Services[i].Protocol
			report.Services[i] = item
		}
	}
	if err := enc.Encode(report); err != nil {
		return err
	}
	if unavailable {
		return errors.New("one or more catalogs unavailable")
	}
	return nil
}

// The monitoring loop updates discovery for connected clients. Dispatch also
// checks the live definition, so a dropped notification cannot grant access.
type catalogMonitor struct {
	base, profile string
	groups        map[string][]access.Rule
	b             *broker.Broker
	mu            sync.Mutex
	approved      catalog.State
}

// Pick up owner decisions from other processes without waiting for a provider
// notification. A revoked or replaced binding loses pending one-shot grants.
func (m *catalogMonitor) handle(ctx context.Context, req access.Request) (any, error) {
	if len(m.groups) > 0 {
		current, err := agent.Catalog(m.base, m.profile)
		if err != nil {
			current = nil
		}
		for service := range m.groups {
			m.mu.Lock()
			changed := !reflect.DeepEqual(current[service], m.approved[service])
			m.mu.Unlock()
			if changed {
				m.refresh(ctx, service, "")
			}
		}
	}
	return m.b.Handle(ctx, req)
}

func (m *catalogMonitor) refresh(ctx context.Context, service, requested string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || m.b.Report().Session.Revoked {
		return false
	}
	rules := m.groups[service]
	s, _ := observe(ctx, m.base, rules)
	approved, err := agent.Catalog(m.base, m.profile)
	allowed := false
	for _, r := range rules {
		ok := err == nil && s.Allows(r, approved[service])
		if ok && !s.Allows(r, m.approved[service]) {
			m.b.SetAvailable(r.Name, false)
		}
		m.b.SetAvailable(r.Name, ok)
		if r.Name == requested {
			allowed = ok
		}
	}
	m.approved[service] = approved[service]
	return allowed
}

func (m *catalogMonitor) start(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	m.approved = make(catalog.State)
	var wg sync.WaitGroup
	for service, rules := range m.groups {
		m.refresh(ctx, service, "")
		changed := make(chan struct{}, 1)
		if rules[0].Kind == "mcp" {
			wg.Go(func() { m.watch(ctx, rules[0], changed) })
		}
		wg.Go(func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				case <-changed:
				}
				if m.b.Report().Session.Revoked {
					return
				}
				m.refresh(ctx, service, "")
			}
		})
	}
	return func() { cancel(); wg.Wait() }
}

func (m *catalogMonitor) watch(ctx context.Context, rule access.Rule, changed chan<- struct{}) {
	notify := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	for ctx.Err() == nil {
		if m.b.Report().Session.Revoked {
			return
		}
		credential, err := resolveBinding(ctx, m.base, rule)
		if err == nil {
			_ = gateway.Watch(ctx, rule, credential, notify)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}
