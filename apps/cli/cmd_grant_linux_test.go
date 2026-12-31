package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keyfold/internal/client"
	"keyfold/internal/kftest"
	"keyfold/internal/vault"
)

// fakeSeal stands for systemd-creds: it checks the name and reverses the data.
func fakeSeal(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "seal")
	script := "#!/bin/sh\n[ \"$2\" = --user ] || exit 1\ncase \"$1\" in\n" +
		"encrypt) printf '%s\\n' \"$3\"; base64 ;;\n" +
		"decrypt) read -r name; [ \"$name\" = \"$3\" ] || exit 1; base64 -d ;;\nesac\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	old := sealCommand
	sealCommand = path
	t.Cleanup(func() { sealCommand = old })
}

func TestStandingGrant(t *testing.T) {
	fakeSeal(t)
	config := t.TempDir()
	if err := os.Chmod(config, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", config)
	base, _, _ := kftest.SetupVault(t)
	const value = `p"w /+é-secret`
	kftest.StoreItem(t, base, vault.Item{Name: "panel prod", Kind: "login", Value: value, Username: "owner@example.test",
		History: []vault.Revision{{Value: "former-value"}}})
	kftest.Set(t, base, "other", "other-secret", "token")

	grant := func(password, answer string, args ...string) (string, error) {
		t.Helper()
		leader, tty := openPTYPair(t)
		fmt.Fprintln(leader, answer)
		err := cmdGrant(&client.Client{Base: base}, args, tty, func(string) (string, error) { return password, nil }, tty)
		tty.Close()
		out, _ := io.ReadAll(leader)
		return string(out), err
	}
	run := func(args ...string) (string, int, error) {
		t.Helper()
		var out, errs bytes.Buffer
		code, err := execGranted(base, args, nil, &out, &errs)
		if strings.Contains(out.String()+errs.String(), value) {
			t.Fatal("secret in output")
		}
		return out.String(), code, err
	}
	use := []string{"-env", "PW=kf://panel prod/value", "-env", "WHO=kf://panel prod/username", "--"}
	reveal := append(use, "/bin/sh", "-c", `echo "$WHO:$PW"; printf %s "$PW" | base64; [ "$PW" = 'p"w /+é-secret' ] && exit 7`)

	if _, _, err := run(reveal...); err == nil {
		t.Fatal("used an item nobody granted")
	}
	// The unlocked vault of SetupVault must not replace the master password.
	if _, err := grant("wrong", "y", "panel prod"); err == nil {
		t.Fatal("granted without the master password")
	}
	if _, err := grant("fake-master-123", "n", "panel prod"); err == nil {
		t.Fatal("granted after a refusal")
	}
	if err := cmdGrant(&client.Client{Base: base}, []string{"panel prod"}, kftest.FileWith(t, "y\n"),
		func(string) (string, error) { return "fake-master-123", nil }, kftest.FileWith(t, "")); err == nil {
		t.Fatal("granted outside a terminal")
	}
	if _, _, err := run(reveal...); err == nil {
		t.Fatal("a refused grant was saved")
	}

	if out, err := grant("fake-master-123", "y", "panel prod"); err != nil || strings.Contains(out, "secret") {
		t.Fatal(out, err)
	}
	out, code, err := run(reveal...)
	if err != nil || code != 7 || out != "owner@example.test:[keyfold]\n[keyfold]\n" {
		t.Fatalf("%q %d %v", out, code, err)
	}
	if _, _, err := run("-env", "PW=kf://other/value", "--", "/bin/true"); err == nil {
		t.Fatal("the grant opened another item")
	}

	files, _ := filepath.Glob(filepath.Join(config, "keyfold", "grants", "*"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	data, _ := os.ReadFile(files[0])
	if info, _ := os.Stat(files[0]); info.Mode() != 0o600 || bytes.Contains(data, []byte("former-value")) {
		t.Fatal("grant file")
	}
	var list bytes.Buffer
	if err := listGrants(base, &list); err != nil || !strings.Contains(list.String(), `"panel prod"`) || strings.Contains(list.String(), "secret") {
		t.Fatal(list.String(), err)
	}
	if err := ungrant(base, "panel prod"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(reveal...); err == nil {
		t.Fatal("used a removed grant")
	}
}

func TestMaskSplitWrites(t *testing.T) {
	var out bytes.Buffer
	m := newMask(&out, []string{"abcdef"})
	for _, part := range []string{"x ab", "cd", "ef y abc", " z"} {
		if n, err := m.Write([]byte(part)); err != nil || n != len(part) {
			t.Fatal(n, err)
		}
	}
	if err := m.Flush(); err != nil || out.String() != "x [keyfold] y abc z" {
		t.Fatalf("%q %v", out.String(), err)
	}
}

// The real seal, where the host has it. A grant copied under another name must
// not open.
func TestSealOnThisHost(t *testing.T) {
	sealed, err := sealGrant("fixture", []byte("fixture-value"), "encrypt")
	if err != nil {
		t.Skip("no systemd-creds for this user:", err)
	}
	if bytes.Contains(sealed, []byte("fixture-value")) {
		t.Fatal("not encrypted")
	}
	if data, err := sealGrant("fixture", sealed, "decrypt"); err != nil || string(data) != "fixture-value" {
		t.Fatal(err)
	}
	if _, err := sealGrant("another", sealed, "decrypt"); err == nil {
		t.Fatal("opened under another name")
	}
}
