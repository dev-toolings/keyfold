// Package kftest holds the test helpers shared by the kf CLI and its MCP
// server: a vault served over HTTP with an agent holding its identity. Only
// tests import it.
package kftest

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keyfold/internal/agent"
	"keyfold/internal/api"
	"keyfold/internal/client"
	"keyfold/internal/store"
	"keyfold/internal/vault"
)

// A cheap scrypt keeps the tests that wrap an identity fast.
func init() { vault.ScryptWorkFactor = 10 }

// FileWith returns an open file holding content, for use as stdin or stdout.
func FileWith(t *testing.T, content string) *os.File {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "io")
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(content)
	f.Seek(0, 0)
	t.Cleanup(func() { f.Close() })
	return f
}

// RuntimeDir points XDG_RUNTIME_DIR at a new directory only this user can
// write to, as the real one is: the agent refuses any other.
func RuntimeDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", dir)
}

// SetupVault starts a server on a new vault and an agent holding its identity.
func SetupVault(t *testing.T) (string, *store.Store, vault.Identity) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := vault.GenerateIdentity()
	wrapped, err := vault.WrapIdentity(id, "fake-master-123")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Init(wrapped, id.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(api.New(st, api.Options{}))
	t.Cleanup(ts.Close)

	RuntimeDir(t)
	l, err := agent.Listen(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { agent.Serve(l, id.String(), time.Minute); close(done) }()
	t.Cleanup(func() { agent.Lock(ts.URL); <-done })
	return ts.URL, st, id
}

// StoreItem stores it straight in the vault, with the agent identity's recipient.
func StoreItem(t *testing.T, url string, it vault.Item) {
	t.Helper()
	c := &client.Client{Base: url}
	id, _, err := c.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Logout()
	it.V = vault.ItemVersion
	if err := c.Put(client.NewEntry(), it, id.Recipient()); err != nil {
		t.Fatal(err)
	}
}

// Value returns the value of the item named name, read with the agent identity.
func Value(t *testing.T, url, name string) string {
	t.Helper()
	c := &client.Client{Base: url}
	_, entries, err := c.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Logout()
	e, ok := client.Find(entries, name)
	if !ok {
		t.Fatalf("no item named %q", name)
	}
	return e.Item.Value
}

// Set stores value under name as `kf set` does: an existing item keeps its
// fields and the former value in its history. An empty kind keeps the item's
// kind, login for a new one.
func Set(t *testing.T, url, name, value, kind string) {
	t.Helper()
	c := &client.Client{Base: url}
	id, entries, err := c.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Logout()
	now := time.Now().UTC().Format(time.RFC3339)
	e, ok := client.Find(entries, name)
	if ok {
		e.Item, _ = vault.Upgrade(e.Item)
	} else {
		e = client.NewEntry()
		e.Item = vault.Item{V: vault.ItemVersion, Name: name, Kind: "login", CreatedAt: now}
	}
	it := vault.WithValue(e.Item, value, now)
	it.UpdatedAt = now
	if kind != "" {
		it.Kind = kind
	}
	if err := c.Put(e, it, id.Recipient()); err != nil {
		t.Fatal(err)
	}
}
