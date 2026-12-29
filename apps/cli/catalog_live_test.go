package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"keyfold/internal/access"
	"keyfold/internal/catalog"
	"keyfold/internal/kftest"
)

// This opt-in check uses only public metadata with a disposable owner profile.
// No user's vault, installed configuration or credentials are required.
func TestPublicCatalogLive(t *testing.T) {
	if os.Getenv("KEYFOLD_TEST_PUBLIC_MCP") != "1" {
		t.Skip("set KEYFOLD_TEST_PUBLIC_MCP=1 to contact DeepWiki")
	}
	kftest.RuntimeDir(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	p := access.Profile{Name: "public-check", TTLSeconds: 120, MaxCalls: 3, Rules: []access.Rule{{
		Operation: access.Operation{Name: "sdk.structure", Kind: "mcp", Service: "deepwiki", Tool: "read_wiki_structure", Arguments: map[string]any{"repoName": "modelcontextprotocol/go-sdk"}},
		Catalog:   "mcp", Public: true, Origin: "https://mcp.deepwiki.com/mcp", Fields: []string{"result"},
	}}}
	raw, _ := json.Marshal(p)
	path := filepath.Join(dir, "profile.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	const base = "http://127.0.0.1:8717"
	var buf bytes.Buffer
	if err := cmdCatalog(base, []string{"diff", "-profile", path}, &buf, io.Discard); err != nil {
		t.Fatal(err)
	}
	var report catalog.Report
	if err := json.Unmarshal(buf.Bytes(), &report); err != nil || len(report.Services) != 1 || report.Services[0].Status != "pending" {
		t.Fatal("expected new public catalog")
	}
	t.Logf("DeepWiki %s, MCP %s, %d tools", report.Services[0].Version, report.Services[0].Protocol, len(report.Services[0].Added))
	if err := cmdCatalog(base, []string{"sync", "-profile", path, "-approve", report.Revision}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	_, socket, _ := launchSession(t, base, p)
	send := access.Client(socket)
	raw, err := send(t.Context(), access.Request{Action: "invoke", Name: "sdk.structure"})
	if err != nil {
		t.Fatal(err)
	}
	var result struct{ Result string }
	if json.Unmarshal(raw, &result) != nil || result.Result == "" {
		t.Fatal("missing structured read result")
	}
	t.Logf("received %d bytes of public documentation", len(result.Result))
	if _, err := send(t.Context(), access.Request{Action: "invoke", Name: "other"}); err == nil {
		t.Fatal("unexpected permission")
	}
}
