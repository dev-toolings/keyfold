package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"syscall"
	"time"

	"keyfold/internal/access"
	"keyfold/internal/agent"
	"keyfold/internal/broker"
	"keyfold/internal/catalog"
	"keyfold/internal/client"
	"keyfold/internal/console"
	"keyfold/internal/gateway"
	"keyfold/internal/mcp"
	"keyfold/internal/sandbox"
)

func sessionCall(base string, req access.Request, out io.Writer) error {
	socket := os.Getenv(access.SocketEnv)
	if socket == "" && base != "" {
		var err error
		socket, err = agent.FolderSocket(base)
		if err != nil {
			return err
		}
		if _, err := os.Lstat(socket); errors.Is(err, os.ErrNotExist) {
			return errors.New("no session here: run kf init in the owner terminal or mount KF_AGENT_SOCKET")
		}
	}
	data, err := access.Client(socket)(context.Background(), req)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(data)
}

func cmdAPI(args []string, out io.Writer) error {
	if len(args) != 3 {
		return errors.New("usage: kf api SERVICE METHOD PATH")
	}
	return sessionCall("", access.Request{Action: "request", Service: args[0], Method: args[1], Path: args[2]}, out)
}

func cmdBroker(base string, args []string, in io.Reader, out, stderr io.Writer) (int, error) {
	action, rest := args[0], args[1:]
	switch action {
	case "serve", "run":
		if action == "run" && len(rest) > 1 && rest[0] == "--" && os.Getenv(access.SocketEnv) == "" {
			socket, err := agent.FolderSocket(base)
			if err != nil {
				return 1, err
			}
			if _, err := folderSession(socket); err != nil {
				return 1, errors.New("no active folder session: run kf init first")
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return sandbox.Run(ctx, socket, rest[1:], in, out, stderr)
		}
		fs := flag.NewFlagSet("agent "+action, flag.ContinueOnError)
		fs.SetOutput(stderr)
		path := fs.String("profile", "", "owner profile JSON file")
		if err := fs.Parse(rest); err != nil {
			return 2, err
		}
		if *path == "" || (action == "serve") != (fs.NArg() == 0) {
			return 2, errors.New("usage: kf agent serve -profile FILE | run -profile FILE -- command [args]")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serveBroker(ctx, base, *path, fs.Args(), in, out, stderr, false)
	case "session", "services", "permissions":
		if len(rest) == 0 {
			return 0, sessionCall(base, access.Request{Action: action}, out)
		}
	case "invoke", "deliver", "requestAccess":
		if len(rest) == 1 {
			return 0, sessionCall(base, access.Request{Action: action, Name: rest[0]}, out)
		}
	case "sessions", "logs", "console", "approve", "deny", "revoke":
		if action == "revoke" && len(rest) == 0 && os.Getenv(access.SocketEnv) == "" {
			socket, err := agent.FolderSocket(base)
			if err != nil {
				return 1, err
			}
			current, err := folderSession(socket)
			if err != nil {
				return 1, err
			}
			rest = []string{current.ID}
		}
		return 0, manageBroker(base, action, rest, in, out)
	}
	return 2, errors.New("invalid agent command or arguments")
}

func readProfile(path string) (access.Profile, error) {
	var p access.Profile
	f, err := os.Open(path)
	if err != nil {
		return p, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return p, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return p, errors.New("use a private profile file you own (chmod 600)")
	}
	if err := access.Decode(f, &p, 256<<10); err != nil {
		return p, err
	}
	for i, r := range p.Rules {
		if err := validateBinding(r); err != nil {
			return p, fmt.Errorf("rule %d: %w", i+1, err)
		}
	}
	return p, nil
}

// Keep saved bindings readable for status and unlink after a deletion.
// Check the targets separately when validating or starting a session.
func checkLocalTargets(p access.Profile) error {
	for _, r := range p.Rules {
		if r.LocalEnv != "" {
			if err := mcp.CheckLocalTarget(r.LocalEnv); err != nil {
				return fmt.Errorf("%s: %w", r.Name, err)
			}
		}
	}
	return nil
}

func validateBinding(r access.Rule) error {
	invalid := errors.New("invalid operation binding or missing approval")
	if r.Ref != "" {
		name, field, err := client.ParseRef(r.Ref)
		if err != nil || name == "" || field == "" {
			return errors.New("expected a vault reference")
		}
	}
	if r.Kind != "deliver" && (r.Target != "" || r.LocalEnv != "" || r.Key != "" || r.Item != "") {
		return invalid
	}
	if r.Kind != "command" && (r.Command != nil || r.Env != "") {
		return invalid
	}
	if r.Kind != "api" && r.Kind != "mcp" && (r.Origin != "" || r.Fields != nil || r.Header != "" || r.Prefix != "" || r.GitHub != nil) {
		return invalid
	}
	switch r.Kind {
	case "api", "mcp":
		if r.Kind == "api" && r.Method != "GET" && !r.Approval {
			return invalid
		}
		if err := gateway.ValidateRemote(r); err != nil {
			return err
		}
		if r.GitHub != nil {
			return gateway.ValidateGitHub(r)
		}
	case "command":
		return gateway.ValidateCommand(r)
	case "deliver":
		return mcp.ValidateDelivery(r)
	default:
		return invalid
	}
	return nil
}

// Resolve only in the trusted process, after authorization. Do not retain
// decrypted entries or reuse a provider token across operations.
func dispatchRule(base string) access.Dispatch {
	return func(ctx context.Context, r access.Rule) (any, error) {
		if r.Kind == "deliver" {
			return mcp.Deliver(ctx, base, r)
		}
		credential, err := resolveBinding(ctx, base, r)
		if err != nil {
			return nil, err
		}
		if r.Kind == "command" {
			return gateway.Command(ctx, r, credential)
		}
		return gateway.Remote(ctx, r, credential)
	}
}

func serveBroker(ctx context.Context, base, path string, args []string, in io.Reader, out, stderr io.Writer, ownerConsole bool) (int, error) {
	p, err := readProfile(path)
	if err != nil {
		return 1, err
	}
	if err := checkLocalTargets(p); err != nil {
		return 1, err
	}
	groups, err := catalog.Group(p)
	if err != nil {
		return 1, err
	}
	public := len(p.Rules) > 0
	for _, r := range p.Rules {
		public = public && r.Public
	}
	// A re-unlock replaces the socket. Old sessions must stay invalid even
	// when the lock and the next unlock both happen between requests.
	socketInfo, err := os.Stat(agent.SocketPath(base))
	if err != nil && !public {
		return 1, agent.ErrNoAgent
	}
	unlocked := func() bool {
		// Owner edits revoke this session. Never carry approvals or used
		// quotas across a change of destination, arguments or permissions.
		current, err := readProfile(path)
		if err != nil || !reflect.DeepEqual(current, p) {
			return false
		}
		if public {
			return true
		}
		info, err := os.Stat(agent.SocketPath(base))
		if err != nil || !os.SameFile(info, socketInfo) || !info.ModTime().Equal(socketInfo.ModTime()) {
			return false
		}
		_, err = agent.Identity(base)
		return err == nil
	}
	if !unlocked() {
		return 1, agent.ErrNoAgent
	}
	id := rand.Text()[:12]
	monitor := &catalogMonitor{base: base, profile: p.Name, groups: groups}
	dispatch := dispatchRule(base)
	b, err := broker.New(id, p, unlocked, func(ctx context.Context, r access.Rule) (any, error) {
		if r.Catalog != "" && !monitor.refresh(ctx, r.Service, r.Name) {
			return nil, errors.New("catalog approval required")
		}
		return dispatch(ctx, r)
	})
	if err != nil {
		return 1, err
	}
	defer b.Revoke()
	session, err := agent.ListenAt(agent.SiblingPath(base, "s"+id), public)
	if err != nil {
		return 1, err
	}
	defer session.Close()
	owner, err := agent.ListenAt(agent.SiblingPath(base, "o"+id), false)
	if err != nil {
		return 1, err
	}
	defer owner.Close()
	monitor.b = b
	cli, admin := access.Server(monitor.handle), access.Server(ownerHandler(b, p))
	defer cli.Close()
	defer admin.Close()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(p.TTLSeconds)*time.Second)
	defer cancel()
	stop := monitor.start(ctx)
	defer stop()
	failed := make(chan error, 2)
	go func() { failed <- cli.Serve(session) }()
	go func() { failed <- admin.Serve(owner) }()
	socket := session.Addr().String()
	if len(args) == 0 {
		if err := json.NewEncoder(out).Encode(map[string]string{"id": id, "socket": socket}); err != nil {
			return 1, err
		}
		var done chan error
		if ownerConsole {
			done = make(chan error, 1)
			go func() { done <- manageBroker(base, "console", []string{id}, in, stderr) }()
		}
		select {
		case err := <-done:
			return 0, err
		case <-ctx.Done():
			return 0, nil
		case err := <-failed:
			return 1, err
		}
	}
	fmt.Fprintln(stderr, "Keyfold session", id)
	go func() {
		select {
		case <-failed:
			cancel()
		case <-ctx.Done():
		}
	}()
	return sandbox.Run(ctx, socket, args, in, out, stderr)
}

// ownerHandler is reachable only through the separate owner listener. Include
// the exact destination in the decision, without publishing private bindings
// in the agent's discovery response.
func ownerHandler(b *broker.Broker, p access.Profile) func(context.Context, access.Request) (any, error) {
	destinations := make(map[string]string)
	for _, r := range p.Rules {
		switch r.Kind {
		case "deliver":
			target := r.Target
			if r.LocalEnv != "" {
				target = "local " + r.LocalEnv
			}
			destinations[r.Name] = r.Item + " -> " + target + " " + r.Key
		case "command":
			cmd, _ := json.Marshal(r.Command)
			destinations[r.Name] = string(cmd)
		case "mcp":
			args, _ := json.Marshal(r.Arguments)
			destinations[r.Name] = r.Origin + " " + r.Tool + " " + string(args)
		case "api":
			destinations[r.Name] = r.Method + " " + r.Origin + r.Path
		}
	}
	return func(_ context.Context, r access.Request) (any, error) {
		switch r.Action {
		case "report":
			report := b.Report()
			for i, item := range report.Pending {
				report.Pending[i].Destination = destinations[item.Operation.Name]
			}
			return report, nil
		case "approve", "deny":
			return true, b.Decide(r.Name, r.Action == "approve")
		case "revoke":
			b.Revoke()
			return true, nil
		default:
			return nil, errors.New("invalid owner action")
		}
	}
}

var sessionID = regexp.MustCompile("^[A-Z2-7]{12}$")

func ownerClient(base, id string) access.Send {
	return access.Client(agent.SiblingPath(base, "o"+id))
}

func ownerReport(send access.Send) (access.Report, error) {
	var report access.Report
	raw, err := send(context.Background(), access.Request{Action: "report"})
	if err == nil {
		err = json.Unmarshal(raw, &report)
	}
	return report, err
}

func manageBroker(base, action string, args []string, in io.Reader, out io.Writer) error {
	usage := errors.New("usage: kf agent sessions | logs ID | console ID | approve ID REQUEST | deny ID REQUEST | revoke [ID|--all]")
	if action == "lock" || action == "sessions" && len(args) == 0 || action == "revoke" && len(args) == 1 && args[0] == "--all" {
		pattern := agent.SiblingPath(base, "o")
		entries, err := os.ReadDir(filepath.Dir(pattern))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		sessions := []access.Session{}
		var failures []error
		suffix := strings.TrimPrefix(filepath.Base(pattern), "o")
		for _, e := range entries {
			name := e.Name()
			if !strings.HasPrefix(name, "o") || !strings.HasSuffix(name, suffix) {
				continue
			}
			id := strings.TrimSuffix(name[1:], suffix)
			if !sessionID.MatchString(id) {
				continue
			}
			send := ownerClient(base, id)
			if action == "revoke" {
				_, err = send(context.Background(), access.Request{Action: "revoke"})
			} else {
				var report access.Report
				report, err = ownerReport(send)
				if err == nil && action == "lock" && report.Session.Profile == "folder-"+id {
					_, err = send(context.Background(), access.Request{Action: "revoke"})
				} else if err == nil && action == "sessions" {
					sessions = append(sessions, report.Session)
				}
			}
			if err != nil {
				failures = append(failures, fmt.Errorf("session %s unavailable", id))
			}
		}
		if action == "sessions" {
			if err := json.NewEncoder(out).Encode(sessions); err != nil {
				return err
			}
		}
		return errors.Join(failures...)
	}
	if len(args) == 0 || !sessionID.MatchString(args[0]) {
		return usage
	}
	send := ownerClient(base, args[0])
	decide := func(id string, allow bool) error {
		op := "deny"
		if allow {
			op = "approve"
		}
		_, err := send(context.Background(), access.Request{Action: op, Name: id})
		return err
	}
	revoke := func() error { _, err := send(context.Background(), access.Request{Action: "revoke"}); return err }
	if len(args) == 2 && (action == "approve" || action == "deny") {
		return decide(args[1], action == "approve")
	}
	if len(args) != 1 {
		return usage
	}
	switch action {
	case "logs":
		report, err := ownerReport(send)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(report)
	case "console":
		return console.Run(in, out, func() (access.Report, error) { return ownerReport(send) }, decide, revoke)
	case "revoke":
		return revoke()
	default:
		return usage
	}
}
