package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
	xagent "golang.org/x/crypto/ssh/agent"

	"keyfold/internal/agent"
	"keyfold/internal/kftest"
	"keyfold/internal/vault"
)

// fakeSSHKey makes a throwaway ed25519 key as an item stores it, protected by
// passphrase when one is given, and returns its public key.
func fakeSSHKey(t *testing.T, passphrase string) (*vault.SSHKey, ssh.PublicKey) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var block *pem.Block
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(private, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ssh.NewPublicKey(private.Public())
	if err != nil {
		t.Fatal(err)
	}
	return &vault.SSHKey{
		Private:     string(pem.EncodeToMemory(block)),
		Public:      strings.TrimSuffix(string(ssh.MarshalAuthorizedKey(pub)), "\n"),
		Fingerprint: ssh.FingerprintSHA256(pub),
	}, pub
}

// syncBuffer is a stderr the serving goroutines and the test can share.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startSSHAgent runs kf ssh-agent for the vault at url and returns a standard
// SSH agent client connected to the socket it printed, with its stderr. The
// end of the test stops it, as a signal does, and checks the socket is gone.
func startSSHAgent(t *testing.T, url string) (xagent.ExtendedAgent, *syncBuffer) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stdout, w := io.Pipe()
	stderr := &syncBuffer{}
	done := make(chan error, 1)
	go func() {
		err := serveSSHAgent(ctx, url, "", w, stderr)
		w.Close()
		done <- err
	}()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		cancel()
		t.Fatalf("kf ssh-agent printed %q and stopped: %v", line, <-done)
	}
	path, ok := strings.CutPrefix(line, "SSH_AUTH_SOCK=")
	path, exported := strings.CutSuffix(path, "; export SSH_AUTH_SOCK;\n")
	if !ok || !exported || filepath.Base(path) != filepath.Base(agent.SiblingPath(url, "ssh")) {
		t.Errorf("first line = %q, want SSH_AUTH_SOCK=<dir>/%s; export SSH_AUTH_SOCK;", line, filepath.Base(agent.SiblingPath(url, "ssh")))
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("socket dir: %v, want mode 0700", err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("socket: %v, want mode 0600", err)
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		cancel()
		t.Fatalf("dial %s: %v", path, err)
	}
	t.Cleanup(func() {
		conn.Close()
		cancel()
		if err := <-done; err != nil {
			t.Errorf("kf ssh-agent stopped with %v", err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the socket outlived kf ssh-agent: %v", err)
		}
	})
	return xagent.NewClient(conn), stderr
}

// kfOut runs kf against the vault at url and returns its exit code, stdout and stderr.
func kfOut(t *testing.T, url string, args ...string) (int, string, string) {
	t.Helper()
	var stderr bytes.Buffer
	out := kftest.FileWith(t, "")
	code := run(append([]string{"-server", url}, args...), kftest.FileWith(t, ""), out, &stderr)
	stdout, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return code, string(stdout), stderr.String()
}

// US4 scenario 1: an allowed key is listed under its item name and signs.
func TestSSHAgentListsAndSignsWithAnAllowedKey(t *testing.T) {
	url, _, _ := kftest.SetupVault(t)
	key, pub := fakeSSHKey(t, "")
	key.Agent = true
	kftest.StoreItem(t, url, vault.Item{Name: "fake-server-key", Kind: "ssh-key", SSHKey: key})
	client, stderr := startSSHAgent(t, url)

	keys, err := client.List()
	if err != nil || len(keys) != 1 {
		t.Fatalf("List() = %d key(s), %v, want 1", len(keys), err)
	}
	if !bytes.Equal(keys[0].Marshal(), pub.Marshal()) || keys[0].Comment != "fake-server-key" {
		t.Fatalf("List() = %s %q, want the key of the item with its name as comment", keys[0].Type(), keys[0].Comment)
	}
	data := []byte("fake session data")
	sig, err := client.Sign(keys[0], data)
	if err != nil {
		t.Fatalf("Sign() = %v", err)
	}
	if err := pub.Verify(data, sig); err != nil {
		t.Errorf("the signature does not verify with the public key: %v", err)
	}
	if got := stderr.String(); got != "" {
		t.Errorf("stderr = %q, want nothing", got)
	}
}

// US4 scenario 2: a key that is not allowed is neither listed nor used. The
// same holds for an allowed key stored with a passphrase, with one warning.
func TestSSHAgentHidesAKeyThatIsNotAllowed(t *testing.T) {
	url, _, _ := kftest.SetupVault(t)
	allowed, allowedPub := fakeSSHKey(t, "")
	allowed.Agent = true
	refused, refusedPub := fakeSSHKey(t, "")
	encrypted, encryptedPub := fakeSSHKey(t, "fake-passphrase-123")
	kftest.StoreItem(t, url, vault.Item{Name: "fake-allowed", Kind: "ssh-key", SSHKey: allowed})
	kftest.StoreItem(t, url, vault.Item{Name: "fake-refused", Kind: "ssh-key", SSHKey: refused})
	kftest.StoreItem(t, url, vault.Item{Name: "fake-encrypted", Kind: "ssh-key", SSHKey: encrypted})

	// Allowing a key the agent cannot open sets the flag and says so.
	if code, _, stderr := kfOut(t, url, "ssh-agent", "-add", "fake-encrypted"); code != 0 || !strings.Contains(stderr, "passphrase") {
		t.Fatalf("-add of an encrypted key: exit %d, stderr %q, want 0 and a warning", code, stderr)
	}
	want := "fake-allowed\t" + allowed.Fingerprint + "\nfake-encrypted\t" + encrypted.Fingerprint + "\tencrypted, not served\n"
	if code, stdout, stderr := kfOut(t, url, "ssh-agent", "-list"); code != 0 || stdout != want {
		t.Fatalf("-list: exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}

	client, stderr := startSSHAgent(t, url)
	for range 2 {
		keys, err := client.List()
		if err != nil || len(keys) != 1 || !bytes.Equal(keys[0].Marshal(), allowedPub.Marshal()) {
			t.Fatalf("List() = %v, %v, want the allowed key only", keys, err)
		}
	}
	data := []byte("fake session data")
	for name, pub := range map[string]ssh.PublicKey{"fake-refused": refusedPub, "fake-encrypted": encryptedPub} {
		if _, err := client.Sign(pub, data); err == nil {
			t.Errorf("Sign() answered with the key of %s", name)
		}
	}
	if _, err := client.Sign(allowedPub, data); err != nil {
		t.Errorf("Sign() with the allowed key = %v", err)
	}
	if got := stderr.String(); strings.Count(got, "fake-encrypted") != 1 || strings.Contains(got, "fake-refused") {
		t.Errorf("stderr = %q, want one warning naming fake-encrypted", got)
	}
}

// US4 scenario 3: kf lock empties a running agent, on the same connection.
func TestSSHAgentServesNothingAfterLock(t *testing.T) {
	url, _, _ := kftest.SetupVault(t)
	key, pub := fakeSSHKey(t, "")
	key.Agent = true
	kftest.StoreItem(t, url, vault.Item{Name: "fake-server-key", Kind: "ssh-key", SSHKey: key})
	client, _ := startSSHAgent(t, url)
	if keys, err := client.List(); err != nil || len(keys) != 1 {
		t.Fatalf("List() before the lock = %d key(s), %v, want 1", len(keys), err)
	}
	if _, err := client.Sign(pub, []byte("fake session data")); err != nil {
		t.Fatalf("Sign() before the lock = %v", err)
	}

	if code, _, stderr := kfOut(t, url, "lock"); code != 0 {
		t.Fatalf("kf lock: exit %d: %s", code, stderr)
	}
	if keys, err := client.List(); err != nil || len(keys) != 0 {
		t.Errorf("List() after the lock = %d key(s), %v, want none", len(keys), err)
	}
	if _, err := client.Sign(pub, []byte("fake session data")); err == nil {
		t.Error("Sign() answered after the lock")
	}
}

// US4 scenario 4: -add then -remove set then clear the flag, nothing else.
func TestSSHAgentAddThenRemoveChangesOnlyTheFlag(t *testing.T) {
	url, st, id := kftest.SetupVault(t)
	key, _ := fakeSSHKey(t, "")
	const stamp = "2026-01-01T00:00:00Z"
	kftest.StoreItem(t, url, vault.Item{Name: "fake-server-key", Kind: "ssh-key", Note: "fake-note", SSHKey: key,
		URLs: []string{"ssh://fake-user@host.example.test"}, Fields: []vault.Field{{Name: "fake-field", Value: "fake-value", Hidden: true}},
		Project: "fake-project", Environment: "prod", Tags: []string{"fake-tag"}, CreatedAt: stamp, UpdatedAt: stamp})
	kftest.StoreItem(t, url, vault.Item{Name: "fake-login", Kind: "login", Value: "fake-value"})
	_, before := item(t, st, id, "fake-server-key")
	if before.SSHKey == nil || before.SSHKey.Agent {
		t.Fatalf("fixture: %+v", before.SSHKey)
	}

	if code, _, stderr := kfOut(t, url, "ssh-agent", "-add", "fake-server-key"); code != 0 || stderr != "" {
		t.Fatalf("-add: exit %d, stderr %q", code, stderr)
	}
	_, added := item(t, st, id, "fake-server-key")
	want := before
	flagged := *before.SSHKey
	flagged.Agent = true
	want.SSHKey = &flagged
	if !added.SSHKey.Agent || !reflect.DeepEqual(added, want) {
		t.Fatalf("after -add: the flag is %v and the other fields changed or not:\n got %+v\nwant %+v", added.SSHKey.Agent, added, want)
	}
	// The list names the key by its fingerprint and never prints the key.
	code, stdout, _ := kfOut(t, url, "ssh-agent", "-list")
	if code != 0 || stdout != "fake-server-key\t"+key.Fingerprint+"\n" {
		t.Errorf("-list: exit %d, stdout %q", code, stdout)
	}

	if code, _, stderr := kfOut(t, url, "ssh-agent", "-remove", "fake-server-key"); code != 0 || stderr != "" {
		t.Fatalf("-remove: exit %d, stderr %q", code, stderr)
	}
	if _, removed := item(t, st, id, "fake-server-key"); !reflect.DeepEqual(removed, before) {
		t.Fatalf("after -remove:\n got %+v\nwant %+v", removed, before)
	}
	if code, stdout, _ := kfOut(t, url, "ssh-agent", "-list"); code != 0 || stdout != "" {
		t.Errorf("-list after -remove: exit %d, stdout %q", code, stdout)
	}

	// An item that is not an SSH key is refused and not written.
	etag, _ := item(t, st, id, "fake-login")
	if code, _, stderr := kfOut(t, url, "ssh-agent", "-add", "fake-login"); code != 1 || !strings.Contains(stderr, "no SSH key") {
		t.Errorf("-add on a login: exit %d, stderr %q, want 1", code, stderr)
	}
	if after, _ := item(t, st, id, "fake-login"); after != etag {
		t.Error("a refused -add wrote the item")
	}
}

// A key stored with kf set must be one the SSH agent can serve. Before, the
// item held the key as a plain value only, and -add refused it with "has no
// SSH key": no CLI command could make a key the agent serves.
func TestSetSSHKeyStoresAKeyTheAgentCanServe(t *testing.T) {
	url, st, id := kftest.SetupVault(t)
	key, pub := fakeSSHKey(t, "")
	var stderr bytes.Buffer
	if code := run([]string{"-server", url, "set", "fake-cli-key", "-kind", "ssh-key"}, kftest.FileWith(t, key.Private), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("set: exit %d: %s", code, stderr.String())
	}
	if code, _, stderr := kfOut(t, url, "ssh-agent", "-add", "fake-cli-key"); code != 0 || stderr != "" {
		t.Fatalf("-add: exit %d, stderr %q", code, stderr)
	}
	code, stdout, _ := kfOut(t, url, "ssh-agent", "-list")
	if code != 0 || stdout != "fake-cli-key\t"+ssh.FingerprintSHA256(pub)+"\n" {
		t.Fatalf("-list: exit %d, stdout %q", code, stdout)
	}

	// A new value keeps the consent already given, and kf get still prints
	// what was set.
	next, nextPub := fakeSSHKey(t, "")
	if code := run([]string{"-server", url, "set", "fake-cli-key"}, kftest.FileWith(t, next.Private), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("second set: exit %d: %s", code, stderr.String())
	}
	_, it := item(t, st, id, "fake-cli-key")
	if it.SSHKey == nil || !it.SSHKey.Agent || it.SSHKey.Fingerprint != ssh.FingerprintSHA256(nextPub) {
		t.Fatalf("after a new value: %+v", it.SSHKey)
	}
	if it.Value != strings.TrimSuffix(next.Private, "\n") {
		t.Error("kf set no longer keeps the value kf get prints")
	}

	// A value that is not a key is stored as before, without a key pair.
	if code := run([]string{"-server", url, "set", "fake-not-a-key", "-kind", "ssh-key"}, kftest.FileWith(t, "fake-not-a-key-value\n"), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("set of a plain value: exit %d: %s", code, stderr.String())
	}
	if _, plain := item(t, st, id, "fake-not-a-key"); plain.SSHKey != nil || plain.Value != "fake-not-a-key-value" {
		t.Errorf("a plain value: %+v", plain)
	}
}
