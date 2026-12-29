package main

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keyfold/internal/access"
	"keyfold/internal/client"
	"keyfold/internal/mcp"
	"keyfold/internal/vault"
)

func TestFolderSelection(t *testing.T) {
	dir := projectFixture(t)
	p, err := scanFolder(dir, "https://vault.example")
	if err != nil {
		t.Fatal(err)
	}
	input := func(s string) *bufio.Scanner { return bufio.NewScanner(strings.NewReader(s)) }
	for _, bad := range []string{"PUBLIC_API_KEY", "STRIPE_PUBLISHABLE_KEY", "../SECRET", "1 CORE_TOOLBOX_API_KEY", "TOOLBOX_API_KEY", "21", "", strings.Repeat("TOKEN ", 21)} {
		if _, err := p.chooseVariables(input(bad), io.Discard, access.Profile{}); err == nil {
			t.Fatal("invalid variable selection")
		}
	}
	selected, err := p.chooseVariables(input("1,2"), io.Discard, access.Profile{})
	if err != nil || len(selected) != 2 || selected[0].Key != "CORE_TOOLBOX_API_KEY" || selected[1].Key != "STRIPE_SECRET_KEY" {
		t.Fatal("unexpected selection", err)
	}
	entries := []client.Entry{
		{Item: vault.Item{Name: "toolbox.dev", Kind: "token", Value: fakeProxySecret}},
		{Item: vault.Item{Name: "stripe.dev", Kind: "token", Value: fakeProxySecret}},
		{Item: vault.Item{Name: "stripe", Kind: "token", Value: fakeProxySecret, Environment: "prod"}},
	}
	var out bytes.Buffer
	cfg, err := p.confirmFolder(input("\n\ny\n"), &out, access.Profile{}, selected, entries)
	if err != nil || len(cfg.Grants) != 2 || cfg.Grants[0].Rule.LocalEnv != filepath.Join(dir, "@docker/local/.env") || cfg.Grants[1].Rule.Item != "stripe.dev" || strings.Contains(out.String(), fakeProxySecret) {
		t.Fatal("incorrect or unsafe selection", err)
	}
	if _, err := p.confirmFolder(input("stripe\ny\n"), io.Discard, access.Profile{}, selected[:1], entries); err == nil {
		t.Fatal("production item accepted")
	}
	entries[2].Item.Environment = "local"
	if name := p.suggestItem(entries, selected[1]); name != "" {
		t.Fatal("ambiguous match suggested")
	}
	dst := filepath.Join(dir, ".env")
	if mcp.CheckLocalTarget(dst) != nil || os.Chmod(dst, 0644) != nil || mcp.CheckLocalTarget(dst) == nil {
		t.Fatal("unsafe local target accepted")
	}
}

func TestFolderMissingComposeDestination(t *testing.T) {
	dir := projectFixture(t)
	if err := os.Remove(filepath.Join(dir, "@docker/local/.env")); err != nil {
		t.Fatal(err)
	}
	p, err := scanFolder(dir, "https://vault.example")
	if err != nil || len(p.Variables) != 1 || p.Variables[0].Key != "STRIPE_SECRET_KEY" {
		t.Fatal("unexpected destinations", err)
	}
	for _, key := range []string{"CORE_TOOLBOX_API_KEY", "TOOLBOX_API_KEY"} {
		in := bufio.NewScanner(strings.NewReader(key))
		if _, err := p.chooseVariables(in, io.Discard, access.Profile{}); err == nil {
			t.Fatal("missing Compose destination redirected to the root file")
		}
	}
	if err := os.Remove(filepath.Join(dir, ".env")); err != nil {
		t.Fatal(err)
	}
	p, err = scanFolder(dir, "https://vault.example")
	if err != nil || len(p.targets) != 0 || len(p.Variables) != 0 {
		t.Fatal(".env.example alone is not a delivery target", err)
	}
}
