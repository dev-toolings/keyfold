package main

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func projectFixture(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil || os.Chmod(dir, 0700) != nil {
		t.Fatal("private directory")
	}
	for file, content := range map[string]string{
		"config/services.yaml":           "token: '%env(STRIPE_SECRET_KEY)%'\napp: '%env(string:TOOLBOX_API_KEY)%'\n",
		"@docker/local/compose.dev.yaml": "services:\n  demo:\n    environment:\n      TOOLBOX_API_KEY: ${CORE_TOOLBOX_API_KEY:-default-is-private}\n      SHARED_KEY: ${CORE_TOOLBOX_API_KEY}\n",
		".env.example":                   "# COMMENT_KEY=value\nSTRIPE_SECRET_KEY=do-not-export\nVITE_PUBLIC_KEY=skip\nSTRIPE_PUBLISHABLE_KEY=skip\n",
		".env":                           "UNDECLARED_TOKEN=do-not-scan\n",
		"@docker/local/.env":             "",
	} {
		path := filepath.Join(dir, file)
		if os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, []byte(content), 0600) != nil {
			t.Fatal("project fixture failed")
		}
	}
	return dir
}

func TestProjectDiscovery(t *testing.T) {
	dir := projectFixture(t)
	const base = "https://vault.example"
	p, err := scanProject(filepath.Join(dir, "config"), base)
	if err != nil {
		t.Fatal(err)
	}
	want := []projectVariable{
		{Key: "CORE_TOOLBOX_API_KEY", File: "@docker/local/.env", Runtime: []string{"TOOLBOX_API_KEY", "SHARED_KEY"}},
		{Key: "STRIPE_SECRET_KEY", File: ".env"},
	}
	if p.root != dir || !reflect.DeepEqual(p.Variables, want) {
		t.Fatal("unexpected project detection or names")
	}
	link, err := p.link(base)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil || u.Path != "/personal/ai" || u.RawQuery != "" || !strings.HasPrefix(u.Fragment, "kf-project=") {
		t.Fatal("project should use a URL fragment only")
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(u.Fragment, "kf-project="))
	var public projectScan
	if err != nil || json.Unmarshal(data, &public) != nil || !reflect.DeepEqual(public.Variables, want) || public.Revision != p.Revision {
		t.Fatal("unexpected browser handoff")
	}
	for _, private := range []string{dir, "do-not", "default-is-private", p.id, "UNDECLARED_TOKEN"} {
		if strings.Contains(string(data), private) {
			t.Fatal("private scan data in link")
		}
	}
	for _, invalid := range []string{"http://example.test", "https://user@vault.example", "https://vault.example/path", "https://vault.example?test"} {
		if _, err := p.link(invalid); err == nil {
			t.Fatal("unsafe origin")
		}
	}
}

func TestProjectSourceLinks(t *testing.T) {
	dir := projectFixture(t)
	if err := os.Symlink(".env", filepath.Join(dir, "compose.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := scanProject(dir, "https://vault.example"); err == nil {
		t.Fatal("followed a symlink")
	}
}
