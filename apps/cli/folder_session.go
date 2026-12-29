package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"time"

	"keyfold/internal/access"
	"keyfold/internal/agent"
	"keyfold/internal/broker"
	"keyfold/internal/mcp"
	"keyfold/internal/vault"
)

// Private parent-to-child pipe only. No password, identity, login token,
// unrelated fields or vault connection is needed by the detached process.
type folderSetup struct {
	Revision string
	Grants   []folderGrant
}

type folderGrant struct {
	Rule    access.Rule
	Value   string
	History []vault.Revision
}

func folderSession(socket string) (access.Session, error) {
	var s access.Session
	data, err := access.Client(socket)(context.Background(), access.Request{Action: "session"})
	if err != nil || json.Unmarshal(data, &s) != nil || !sessionID.MatchString(s.ID) || s.Profile != "folder-"+s.ID {
		return s, errors.New("no active folder session")
	}
	return s, nil
}

func startFolder(base string, setup folderSetup) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	cmd := exec.Command(exe, "-server", base, "agent", "-folder")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = []string{}
	// In particular, do not inherit credentials from the owner's shell.
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR", "TMPDIR"} {
		if v, ok := os.LookupEnv(name); ok {
			cmd.Env = append(cmd.Env, name+"="+v)
		}
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	defer out.Close()
	writeErr := json.NewEncoder(in).Encode(setup)
	in.Close()
	line, err := bufio.NewReader(out).ReadString('\n')
	id := strings.TrimSpace(line)
	if writeErr != nil || err != nil || !sessionID.MatchString(id) {
		cmd.Process.Kill()
		cmd.Wait()
		return "", errors.New("could not start folder session, check kf agent sessions and the private runtime directory")
	}
	cmd.Process.Release()
	return id, nil
}

func serveFolder(base string, in, out *os.File) error {
	var setup folderSetup
	if err := access.Decode(in, &setup, 32<<20); err != nil {
		return err
	}
	in.Close()
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	p, err := scanFolder(dir, base)
	if err != nil || setup.Revision != p.Revision {
		return errors.New("folder declarations changed")
	}
	path, saved, err := p.profile()
	if err != nil || path == "" {
		return errors.New("missing private project bindings")
	}
	id := rand.Text()[:12]
	profile := access.Profile{Name: "folder-" + id, TTLSeconds: 1200, MaxCalls: len(setup.Grants)}
	values := make(map[string]*folderGrant)
	for i := range setup.Grants {
		g := &setup.Grants[i]
		r := g.Rule
		target := p.destination(r.Key)
		if target == "" {
			target = filepath.Join(p.root, ".env")
		}
		if !slices.ContainsFunc(saved.Rules, func(v access.Rule) bool { return reflect.DeepEqual(v, r) }) ||
			!folderKey.MatchString(r.Key) || publicName.MatchString(r.Key) || g.Value == "" || target != r.LocalEnv || mcp.ValidateDelivery(r) != nil {
			return errors.New("invalid folder binding")
		}
		profile.Rules = append(profile.Rules, r)
		values[r.Name] = g
	}
	root, err := os.Stat(p.root)
	if err != nil {
		return err
	}
	valid := func() bool {
		info, err := os.Stat(p.root)
		if err != nil || !os.SameFile(root, info) {
			return false
		}
		_, current, err := p.profile()
		return err == nil && reflect.DeepEqual(saved, current)
	}
	b, err := broker.NewFolder(id, profile, valid, func(ctx context.Context, r access.Rule) (any, error) {
		g := values[r.Name]
		item := vault.Item{Value: g.Value, History: g.History}
		g.Value, g.History = "", nil
		return mcp.DeliverLocal(ctx, r, item)
	})
	if err != nil {
		return err
	}
	defer b.Revoke()
	socket, err := agent.FolderSocket(base)
	if err != nil {
		return err
	}
	session, err := agent.ListenAt(socket, true)
	if err != nil {
		return err
	}
	defer session.Close()
	owner, err := agent.ListenAt(agent.SiblingPath(base, "o"+id), false)
	if err != nil {
		return err
	}
	defer owner.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(profile.TTLSeconds)*time.Second)
	defer cancel()
	finish := func() {
		state := b.Report().Session
		if state.Revoked || state.Remaining == 0 {
			cancel()
		}
	}
	cli := access.Server(func(ctx context.Context, req access.Request) (any, error) {
		defer finish()
		if req.Action == "deliver" && folderKey.MatchString(req.Name) {
			req.Name = "env." + req.Name
		}
		return b.Handle(ctx, req)
	})
	handle := ownerHandler(b, profile)
	admin := access.Server(func(ctx context.Context, req access.Request) (any, error) {
		defer finish()
		return handle(ctx, req)
	})
	defer cli.Close()
	defer admin.Close()
	go func() { cli.Serve(session); cancel() }()
	go func() { admin.Serve(owner); cancel() }()
	if _, err := fmt.Fprintln(out, id); err != nil {
		return err
	}
	out.Close()
	<-ctx.Done()
	b.Revoke()
	// Let the final caller read its status before closing either listener.
	drain, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	return errors.Join(cli.Shutdown(drain), admin.Shutdown(drain))
}
