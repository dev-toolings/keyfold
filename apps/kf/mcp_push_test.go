package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keyfold/internal/vault"
)

// Every accepted value reads back unchanged through Shuttle's parser and
// kf.importEnv's; the others are refused.
func TestEncodeEnvValueReadsBack(t *testing.T) {
	for _, v := range []string{
		"plain", "a #b", "a\t#b", " lead", "trail ", "'quoted'", `"dq"`, `it's`, `say "hi"`,
		`back\slash`, `-----BEGIN KEY-----\nMIIB\n-----END KEY-----`, "$HOME", "#start", `a'b"c\`, "=x=",
	} {
		enc, reason := encodeEnvValue(v)
		if reason != "" {
			t.Errorf("%q refused: %s", v, reason)
			continue
		}
		if _, got, _ := shuttleLine("K=" + enc); got != v {
			t.Errorf("%q written %s, Shuttle reads %q", v, enc, got)
		}
		if _, got := parseEnv([]byte("K=" + enc + "\n")); got["K"] != v {
			t.Errorf("%q written %s, importEnv reads %q", v, enc, got["K"])
		}
	}
	for v, want := range map[string]string{"l1\nl2": "multiline", "a\rb": "multiline", ` x'"`: "encoding"} {
		if _, reason := encodeEnvValue(v); reason != want {
			t.Errorf("%q: reason %q, want %q", v, reason, want)
		}
	}
}

// pushTarget declares the sources fake-prod (writable) and fake-ro, and puts
// on PATH an ssh that runs the remote command here and logs its arguments.
func pushTarget(t *testing.T, content string, mode os.FileMode) (envFile, argsFile string) {
	t.Helper()
	dir := t.TempDir()
	envFile = filepath.Join(dir, "app", ".env")
	os.Mkdir(filepath.Dir(envFile), 0o700)
	if err := os.WriteFile(envFile, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	os.Chmod(envFile, mode)
	bin := filepath.Join(dir, "bin")
	os.Mkdir(bin, 0o700)
	argsFile = filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> '" + argsFile + "'\nexec sh -c \"$5\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	config := filepath.Join(dir, "config")
	t.Setenv("XDG_CONFIG_HOME", config)
	os.MkdirAll(filepath.Join(config, "keyfold"), 0o700)
	sources := `{"fake-prod": {"host": "fake-host", "path": "` + envFile + `", "environment": "prod", "push": true},
		"fake-ro": {"host": "fake-host", "path": "` + envFile + `"}}`
	if err := os.WriteFile(filepath.Join(config, "keyfold", "sources.json"), []byte(sources), 0o600); err != nil {
		t.Fatal(err)
	}
	return envFile, argsFile
}

func TestMCPPushEnv(t *testing.T) {
	url, _, id := setupVault(t)
	set := func(name, value string, args ...string) {
		t.Helper()
		var stderr bytes.Buffer
		if code := run(append([]string{"-server", url, "set", name}, args...), fileWith(t, value+"\n"), fileWith(t, ""), &stderr); code != 0 {
			t.Fatalf("set %s: %s", name, stderr.String())
		}
	}
	set("fake-prod.APP_SECRET", "fake-old-app-1", "-kind", "token")
	set("fake-prod.APP_SECRET", "fake-new-app-2")
	set("fake-prod.OPENAI_API_KEY", "fake-vault-openai")
	set("fake-prod.EMPTY_ONE", "fake-filled-3")
	set("fake-prod.NEW_ONE", "fake a #b")
	set("fake-prod.UNCHANGED", "fake-same-4")
	set("fake-prod.ML", "fake-l1\nfake-l2")
	set("fake-prod.NOTE", "fake-note-5", "-kind", "note")
	// An item classified preprod, as the web UI stores it.
	c := &client{base: url, ctx: context.Background()}
	if err := c.login(id); err != nil {
		t.Fatal(err)
	}
	pre := vault.Item{V: vault.ItemVersion, Name: "fake-stripe.preprod", Kind: "token", Value: "fake-preprod-6", Environment: "preprod", CreatedAt: "2026-12-05T00:00:00Z", UpdatedAt: "2026-12-05T00:00:00Z"}
	if err := c.put(newEntry(), pre, id.Recipient()); err != nil {
		t.Fatal(err)
	}

	original := "# fake comment\nexport APP_SECRET=fake-old-app-1\n  OPENAI_API_KEY=\"fake-hand-changed\"\r\nEMPTY_ONE=\nUNCHANGED=fake-same-4\nKEEP=fake-untouched # stays"
	envFile, argsFile := pushTarget(t, original, 0o640)
	session := mcpSession(t, unlockedOps(url))
	var results string
	push := func(arg map[string]any) (pushOutput, bool) {
		t.Helper()
		raw, isErr := callOp(t, session, "pushEnv", arg)
		results += raw
		var res struct {
			StructuredContent struct{ Result pushOutput } `json:"structuredContent"`
		}
		json.Unmarshal([]byte(raw), &res)
		return res.StructuredContent.Result, isErr
	}
	statuses := func(out pushOutput) string {
		var s []string
		for _, k := range out.Keys {
			s = append(s, k.Key+"="+k.Status+strings.TrimSuffix("/"+k.Reason, "/"))
		}
		return strings.Join(s, " ")
	}
	read := func() string {
		b, _ := os.ReadFile(envFile)
		return string(b)
	}
	keys := []string{"APP_SECRET", "OPENAI_API_KEY", "EMPTY_ONE", "NEW_ONE", "UNCHANGED", "MISSING", "ML", "NOTE", "STRIPE", "BAD-KEY"}
	arg := map[string]any{"target": "fake-prod", "keys": keys, "items": map[string]string{"STRIPE": "fake-stripe.preprod"}}

	if got, isErr := callOp(t, session, "pushEnv", map[string]any{"target": "fake-ro", "keys": []string{"APP_SECRET"}}); !isErr || !strings.Contains(got, `\"push\": true`) {
		t.Fatalf("push to a read-only source: %s", got)
	}

	want := "APP_SECRET=updated OPENAI_API_KEY=conflict EMPTY_ONE=added NEW_ONE=added UNCHANGED=unchanged MISSING=missing ML=refused/multiline NOTE=refused/kind STRIPE=refused/environment BAD-KEY=refused/key"
	out, isErr := push(arg)
	if isErr || statuses(out) != want || out.Applied {
		t.Fatalf("dry run = %q (applied %v, error %v), want %q", statuses(out), out.Applied, isErr, want)
	}
	if read() != original {
		t.Fatal("a dry run changed the file")
	}

	arg["apply"] = true
	out, isErr = push(arg)
	if isErr || statuses(out) != want || !out.Applied {
		t.Fatalf("apply = %q (applied %v, error %v)", statuses(out), out.Applied, isErr)
	}
	wantFile := "# fake comment\nexport APP_SECRET=fake-new-app-2\n  OPENAI_API_KEY=\"fake-hand-changed\"\r\nEMPTY_ONE=fake-filled-3\nUNCHANGED=fake-same-4\nKEEP=fake-untouched # stays\nNEW_ONE='fake a #b'\n"
	if got := read(); got != wantFile {
		t.Fatalf("file after apply:\n%q\nwant\n%q", got, wantFile)
	}
	if fi, _ := os.Stat(envFile); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode after apply = %o, want 640", fi.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(envFile), ".kf-push.*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}

	// overwrite keeps the file value in the item's history, then replaces it.
	out, isErr = push(map[string]any{"target": "fake-prod", "keys": []string{"OPENAI_API_KEY"}, "apply": true, "overwrite": true})
	if isErr || statuses(out) != "OPENAI_API_KEY=conflict/overwrite" || !out.Applied {
		t.Fatalf("overwrite = %q (error %v)", statuses(out), isErr)
	}
	if !strings.Contains(read(), "  OPENAI_API_KEY=fake-vault-openai\r\n") {
		t.Fatalf("overwritten line: %q", read())
	}
	_, entries, err := c.open()
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := find(entries, "fake-prod.OPENAI_API_KEY"); len(e.item.History) == 0 || e.item.History[0].Value != "fake-hand-changed" || e.item.Value != "fake-vault-openai" {
		t.Fatalf("history after overwrite: %+v", e.item.History)
	}
	again, _ := push(map[string]any{"target": "fake-prod", "keys": []string{"OPENAI_API_KEY", "APP_SECRET"}})
	if statuses(again) != "OPENAI_API_KEY=unchanged APP_SECRET=unchanged" {
		t.Errorf("after the writes = %q", statuses(again))
	}

	// The file changed since it was read: nothing is written.
	src := importSource{Host: "fake-host", Path: envFile}
	before := read()
	remote := "sh -c " + shellQuote(pushWriteScript) + " sh " + shellQuote(envFile) + " " + strings.Repeat("0", 64)
	if _, err := runOnSource(context.Background(), src, remote, strings.NewReader("fake-replacement\n")); err == nil || !strings.Contains(err.Error(), pushChanged) {
		t.Fatalf("write over a changed file: %v", err)
	}
	if read() != before {
		t.Fatal("the file was written although it changed since it was read")
	}

	args, _ := os.ReadFile(argsFile)
	for _, secret := range []string{"fake-old-app-1", "fake-new-app-2", "fake-vault-openai", "fake-hand-changed", "fake-filled-3", "fake a #b", "fake-same-4", "fake-l1", "fake-note-5", "fake-preprod-6", "fake-untouched"} {
		if strings.Contains(results, secret) {
			t.Errorf("a tool result contains %q", secret)
		}
		if strings.Contains(string(args), secret) {
			t.Errorf("an ssh argument contains %q", secret)
		}
	}
}

func TestPushEnvNeedsAnUnlockedVault(t *testing.T) {
	url, _, _, k, _ := depositVault(t)
	o := depositOps(url, k)
	if o.pushEnv != nil {
		t.Fatal("deposit mode offers kf.pushEnv, which needs to read values")
	}
	for _, f := range o.api() {
		if f.Name == "kf.pushEnv" {
			t.Error("search in deposit mode describes kf.pushEnv")
		}
	}
}
