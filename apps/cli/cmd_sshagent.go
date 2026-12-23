package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/crypto/ssh"

	"keyfold/internal/agent"
	"keyfold/internal/client"
	"keyfold/internal/sshagent"
	"keyfold/internal/vault"
)

const sshAgentUsage = "usage: kf ssh-agent [-socket PATH] | -add <name> | -remove <name> | -list"

// cmdSSHAgent serves the SSH keys allowed for the agent, or with -add,
// -remove or -list manages which ones are allowed.
func cmdSSHAgent(c *client.Client, args []string, stdout *os.File, stderr io.Writer) error {
	fs := flag.NewFlagSet("ssh-agent", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socket := fs.String("socket", "", "socket path (default: next to the kf agent socket)")
	add := fs.String("add", "", "allow the SSH key item of this name")
	remove := fs.String("remove", "", "refuse the SSH key item of this name")
	list := fs.Bool("list", false, "print the allowed keys")
	if err := fs.Parse(args); err != nil {
		return err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	actions := 0
	for _, on := range []bool{set["add"], set["remove"], *list} {
		if on {
			actions++
		}
	}
	if fs.NArg() != 0 || actions > 1 || (actions == 1 && set["socket"]) {
		return errors.New(sshAgentUsage)
	}
	switch {
	case set["add"]:
		return sshAgentAllow(c, *add, true, stderr)
	case set["remove"]:
		return sshAgentAllow(c, *remove, false, stderr)
	case *list:
		return sshAgentList(c, stdout)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serveSSHAgent(ctx, c.Base, *socket, stdout, stderr)
}

var errSSHKeyEncrypted = errors.New("stored with a passphrase")

// sshSigner parses the private key of an SSH key item. A key stored with a
// passphrase gives errSSHKeyEncrypted: the agent has no way to ask for it.
// The parser's own error is dropped, so nothing read from the key is printed.
func sshSigner(k *vault.SSHKey) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey([]byte(k.Private))
	var missing *ssh.PassphraseMissingError
	switch {
	case errors.As(err, &missing):
		return nil, errSSHKeyEncrypted
	case err != nil:
		return nil, errors.New("not a usable private key")
	}
	return signer, nil
}

// sshKeySource gives the SSH agent the allowed keys of the vault of base. It
// holds no key and no session: each call logs in through the kf agent, so it
// fails as soon as that agent is gone.
type sshKeySource struct {
	base   string
	stderr io.Writer
	mu     sync.Mutex // guards stderr and warned
	warned map[string]bool
}

// warnOnce prints a warning the first time it is given for key.
func (s *sshKeySource) warnOnce(key, format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.warned[key] {
		return
	}
	s.warned[key] = true
	fmt.Fprintf(s.stderr, "kf: warning: "+format+"\n", args...)
}

func (s *sshKeySource) keys() ([]sshagent.Key, error) {
	c := &client.Client{Base: s.base}
	_, entries, err := c.Open()
	if err != nil {
		if !errors.Is(err, agent.ErrNoAgent) { // a locked vault is the expected way to stop
			s.mu.Lock()
			fmt.Fprintln(s.stderr, "kf: ssh-agent:", err)
			s.mu.Unlock()
		}
		return nil, err
	}
	defer c.Logout()
	if len(c.Unreadable) > 0 {
		s.warnOnce("\x00unreadable", "%d item(s) cannot be read and were skipped: %s", len(c.Unreadable), strings.Join(c.Unreadable, ", "))
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Item.Name < entries[j].Item.Name })
	var keys []sshagent.Key
	for _, e := range entries {
		if e.Item.SSHKey == nil || !e.Item.SSHKey.Agent {
			continue
		}
		signer, err := sshSigner(e.Item.SSHKey)
		if err != nil {
			s.warnOnce(e.Item.Name, "%q is %s: the agent does not serve it", e.Item.Name, err)
			continue
		}
		keys = append(keys, sshagent.Key{Signer: signer, Comment: e.Item.Name})
	}
	return keys, nil
}

// serveSSHAgent serves the SSH agent protocol until ctx ends, then removes
// the socket. It starts whether the vault is unlocked or not.
func serveSSHAgent(ctx context.Context, base, socket string, stdout, stderr io.Writer) error {
	path, create := socket, false
	if path == "" {
		path, create = agent.SiblingPath(base, "ssh"), true
	}
	l, err := agent.ListenAt(path, create)
	if errors.Is(err, agent.ErrSocketInUse) {
		return fmt.Errorf("an SSH agent already answers on %s", path)
	}
	if err != nil {
		return err
	}
	defer l.Close()
	source := &sshKeySource{base: base, stderr: stderr, warned: map[string]bool{}}
	failed := make(chan error, 1)
	go func() { failed <- sshagent.Serve(l, sshagent.New(source.keys)) }()
	fmt.Fprintf(stdout, "SSH_AUTH_SOCK=%s; export SSH_AUTH_SOCK;\n", l.Addr())
	select {
	case <-ctx.Done():
		return nil
	case err := <-failed:
		return err
	}
}

// sshAgentAllow sets or clears the agent flag of one SSH key item, nothing
// else: not even its update date, which says when the key itself changed.
func sshAgentAllow(c *client.Client, name string, allow bool, stderr io.Writer) error {
	id, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	e, ok := client.Find(entries, name)
	if !ok {
		return fmt.Errorf("no item named %q", name)
	}
	if e.Item.SSHKey == nil {
		return fmt.Errorf("item %q has no SSH key", name)
	}
	if allow {
		if _, err := sshSigner(e.Item.SSHKey); err != nil {
			fmt.Fprintf(stderr, "kf: warning: %q is %s: the agent does not serve it\n", name, err)
		}
	}
	if e.Item.SSHKey.Agent == allow {
		return nil
	}
	it, _ := vault.Upgrade(e.Item)
	key := *it.SSHKey // a copy: the entry read from the vault stays as it was
	key.Agent = allow
	it.SSHKey = &key
	return c.Put(e, it, id.Recipient())
}

// sshAgentList prints the name and the fingerprint of each allowed key, and
// why the agent does not serve one when that is the case.
func sshAgentList(c *client.Client, stdout io.Writer) error {
	_, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	sort.Slice(entries, func(i, j int) bool { return entries[i].Item.Name < entries[j].Item.Name })
	for _, e := range entries {
		k := e.Item.SSHKey
		if k == nil || !k.Agent {
			continue
		}
		fingerprint, state := k.Fingerprint, ""
		signer, err := sshSigner(k)
		switch {
		case err == nil:
			fingerprint = ssh.FingerprintSHA256(signer.PublicKey()) // of the key the agent serves
		case errors.Is(err, errSSHKeyEncrypted):
			state = "\tencrypted, not served"
		default:
			state = "\tunusable key, not served"
		}
		fmt.Fprintf(stdout, "%s\t%s%s\n", e.Item.Name, fingerprint, state)
	}
	return nil
}
