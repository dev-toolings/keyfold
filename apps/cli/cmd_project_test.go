package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keyfold/internal/access"
	"keyfold/internal/client"
	"keyfold/internal/kftest"
	"keyfold/internal/vault"
)

func projectOwner(t *testing.T) (projectScan, *client.Client, string) {
	t.Helper()
	home := t.TempDir()
	if os.Chmod(home, 0700) != nil {
		t.Fatal("owner directory")
	}
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv(access.SocketEnv, "")
	base, _, _ := kftest.SetupVault(t)
	root := projectFixture(t)
	t.Chdir(filepath.Join(root, "config"))
	p, err := scanProject(root, base)
	if err != nil {
		t.Fatal(err)
	}
	kftest.StoreItem(t, base, vault.Item{Name: "stripe.dev", Kind: "token", Environment: "local", Value: fakeProxySecret})
	c := &client.Client{Base: base}
	_, entries, err := c.Open()
	if err != nil {
		t.Fatal(err)
	}
	c.Logout()
	return p, c, entries[0].ID
}

func TestProjectBindings(t *testing.T) {
	p, c, id := projectOwner(t)
	runProject := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if code, err := cmdProject(c, args, nil, &out, io.Discard); code != 0 || err != nil || strings.Contains(out.String(), fakeProxySecret) {
			t.Fatal("unsafe or failed command", err)
		}
		return out.String()
	}
	if !strings.Contains(runProject("init"), "/personal/ai#kf-project=") {
		t.Fatal("missing handoff")
	}
	runProject("link", "-scan", p.Revision, id, "STRIPE_SECRET_KEY")
	runProject("link", "stripe.dev", "CORE_TOOLBOX_API_KEY")
	runProject("link", "stripe.dev", "STRIPE_SECRET_KEY")
	path, profile, err := p.profile()
	if err != nil || strings.HasPrefix(path, p.root+"/") || len(profile.Rules) != 2 || profile.Rules[0].LocalEnv != filepath.Join(p.root, "@docker/local/.env") || profile.Rules[1].LocalEnv != filepath.Join(p.root, ".env") {
		t.Fatal("wrong private mappings", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte(fakeProxySecret)) {
		t.Fatal("value persisted")
	}
	if !strings.Contains(runProject("status"), "env.STRIPE_SECRET_KEY") {
		t.Fatal("no operation name")
	}
	if info, err := os.Stat(profile.Rules[0].LocalEnv); err != nil || info.Size() != 0 {
		t.Fatal("link wrote a secret")
	}
	runProject("unlink", "STRIPE_SECRET_KEY")
	if strings.Contains(runProject("status"), "env.STRIPE_SECRET_KEY") {
		t.Fatal("binding retained")
	}
	runProject("unlink", "CORE_TOOLBOX_API_KEY")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("empty profile retained")
	}
}

func TestProjectRejectsWrongSelection(t *testing.T) {
	p, c, id := projectOwner(t)
	kftest.StoreItem(t, c.Base, vault.Item{Name: "other", Kind: "token", Environment: "prod", Value: fakeProxySecret})
	other, err := scanProject(projectFixture(t), c.Base)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"-scan", other.Revision, id, "STRIPE_SECRET_KEY"},
		{"-scan", p.Revision, "unknown", "STRIPE_SECRET_KEY"},
		{"stripe.dev", "KEY_OUTSIDE_PROJECT"},
		{"stripe.dev", "STRIPE_SECRET_KEY", "other", "CORE_TOOLBOX_API_KEY"},
		{"stripe.dev", "STRIPE_SECRET_KEY", "stripe.dev", "STRIPE_SECRET_KEY"},
	} {
		if err := p.linkItems(c, args, io.Discard); err == nil {
			t.Fatal("invalid selection accepted")
		}
		if path, _, err := p.profile(); err != nil || path != "" {
			t.Fatal("partial profile written")
		}
	}
	if err := os.WriteFile(filepath.Join(p.root, ".env.example"), []byte("OTHER_SECRET=\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := cmdProject(c, []string{"link", "-scan", p.Revision, id, "STRIPE_SECRET_KEY"}, nil, io.Discard, io.Discard); err == nil {
		t.Fatal("stale scan accepted")
	}
	t.Setenv(access.SocketEnv, "/run/session.sock")
	if _, err := cmdProject(c, []string{"link", "stripe.dev", "STRIPE_SECRET_KEY"}, nil, io.Discard, io.Discard); err == nil {
		t.Fatal("session client used owner command")
	}
}

type projectViews chan string

func (v projectViews) Write(data []byte) (int, error) { v <- string(data); return len(data), nil }

func TestProjectConsole(t *testing.T) {
	p, c, _ := projectOwner(t)
	if err := p.linkItems(c, []string{"stripe.dev", "CORE_TOOLBOX_API_KEY"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	in, input := io.Pipe()
	defer input.Close()
	views := make(projectViews, 4)
	done := make(chan error, 1)
	go func() {
		_, err := cmdProject(c, []string{"serve"}, in, views, views)
		done <- err
	}()
	next := func() string {
		t.Helper()
		select {
		case v := <-views:
			if strings.Contains(v, fakeProxySecret) {
				t.Fatal("credential in console")
			}
			return v
		case e := <-done:
			t.Fatal("unexpected session exit", e)
		case <-time.After(5 * time.Second):
			t.Fatal("no session output")
		}
		return ""
	}
	var session struct{ ID, Socket string }
	if json.Unmarshal([]byte(next()), &session) != nil || session.Socket == "" {
		t.Fatal("missing session")
	}
	next()
	send := access.Client(session.Socket)
	req := access.Request{Action: "deliver", Name: "env.CORE_TOOLBOX_API_KEY"}
	var pending struct{ ID, Status string }
	data, err := send(t.Context(), req)
	if err != nil || json.Unmarshal(data, &pending) != nil || pending.Status != "pending" {
		t.Fatal("not pending", err)
	}
	fmt.Fprintln(input, "refresh")
	if !strings.Contains(next(), "@docker/local/.env") {
		t.Fatal("owner cannot see destination")
	}
	fmt.Fprintln(input, "approve", pending.ID)
	if !strings.Contains(next(), "decision recorded") {
		t.Fatal("approval rejected")
	}
	if data, err = send(t.Context(), req); err != nil || string(data) != `{"status":"added"}` {
		t.Fatal("unexpected delivery", err)
	}
	if data, err = os.ReadFile(filepath.Join(p.root, "@docker/local/.env")); err != nil || string(data) != "CORE_TOOLBOX_API_KEY="+fakeProxySecret+"\n" {
		t.Fatal("incorrect destination")
	}
	fmt.Fprintln(input, "quit")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := send(t.Context(), req); err == nil {
		t.Fatal("access after owner quit")
	}
}
