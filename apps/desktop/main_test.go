package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccountBoundaries(t *testing.T) {
	root := t.TempDir()
	a, err := add(root, "personal", "https://vault.example.test/")
	if err != nil {
		t.Fatal(err)
	}
	b, err := add(root, "work", "https://vault.example.test")
	if err != nil {
		t.Fatal(err)
	}
	if a.Profile == b.Profile || a.Origin != b.Origin {
		t.Fatal("isolation")
	}
	args := a.args()
	if len(args) != 2 || args[0] != "--user-data-dir="+a.Profile || args[1] != "--app=https://vault.example.test/personal/unlock" {
		t.Fatal("launch arguments")
	}
	if _, err := add(root, "personal", "https://different.example.test"); err == nil {
		t.Fatal("overwritten account")
	}
	if err := os.WriteFile(filepath.Join(a.Profile, "pending"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := detach(root, "personal"); err != nil {
		t.Fatal(err)
	}
	if _, err := load(root, "personal"); err == nil {
		t.Fatal("still active")
	}
	if _, err := os.Stat(filepath.Join(a.Profile, "pending")); err != nil {
		t.Fatal("lost pending data")
	}
	if _, err := load(root, "work"); err != nil {
		t.Fatal(err)
	}
	restored, err := add(root, "personal", "https://vault.example.test")
	if err != nil || restored.Profile != a.Profile {
		t.Fatal("restore")
	}
}
func TestInvalidAccount(t *testing.T) {
	root := t.TempDir()
	for _, alias := range []string{"", "../work", "CON", "--user-data-dir", "my account", strings.Repeat("x", 50)} {
		if _, err := add(root, alias, "https://vault.example.test"); err == nil {
			t.Fatal("unsafe name")
		}
	}
	for _, raw := range []string{"http://vault.test", "https://user@host.test", "https://host.test/path", "https://host.test/?a", "https://host.test/#frag", "file:///tmp/x", "https://*.test"} {
		if _, err := add(root, "demo", raw); err == nil {
			t.Fatal("unsafe origin")
		}
	}
}
