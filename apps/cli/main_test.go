package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"

	"keyfold/internal/client"
	"keyfold/internal/kftest"
	"keyfold/internal/store"
	"keyfold/internal/vault"
	"keyfold/internal/version"
)

func TestVersion(t *testing.T) {
	kftest.RuntimeDir(t)
	var stderr bytes.Buffer
	out := kftest.FileWith(t, "")
	if code := run([]string{"-server", "http://127.0.0.1:1", "version"}, kftest.FileWith(t, ""), out, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("kf version: exit %d, stderr %q", code, stderr.String())
	}
	got, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	if want := "kf " + version.Display() + "\n"; string(got) != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestGetRefusesTerminal(t *testing.T) {
	tty := openPTY(t)
	// No server and no agent: the refusal must come first.
	var stderr bytes.Buffer
	code := run([]string{"-server", "http://127.0.0.1:1", "get", "fake-name"}, kftest.FileWith(t, ""), tty, &stderr)
	if code != 1 {
		t.Fatalf("exit code %d, want 1", code)
	}
	if !bytes.Contains(stderr.Bytes(), []byte("refusing")) {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestInitInstallTokenHeader(t *testing.T) {
	for _, tc := range []struct{ name, token string }{
		{"with token", "fake-install-token"},
		{"missing token", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("KEYFOLD_INSTALL_TOKEN", tc.token)
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/v1/status", func(w http.ResponseWriter, r *http.Request) {
				if len(r.Header.Values("X-Install-Token")) != 0 {
					t.Error("the status request sent the install token")
				}
				io.WriteString(w, `{"initialized":false}`)
			})
			mux.HandleFunc("POST /api/v1/init", func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Install-Token") != tc.token {
					t.Error("the init request did not send the configured token")
				}
				if tc.token == "" {
					w.WriteHeader(http.StatusForbidden)
					io.WriteString(w, `{"error":"X-Install-Token is required and must match the install token in the server log"}`)
					return
				}
				w.WriteHeader(http.StatusCreated)
			})
			ts := httptest.NewServer(mux)
			defer ts.Close()

			var stderr bytes.Buffer
			err := cmdInit(&client.Client{Base: ts.URL}, func(string) (string, error) { return "fake-install-master-password", nil }, &stderr)
			if tc.token == "" {
				if err == nil || !strings.Contains(err.Error(), "server log") {
					t.Fatal("a missing token must point the user to the server log")
				}
				return
			}
			if err != nil || !strings.Contains(stderr.String(), "vault initialized") {
				t.Fatalf("init did not complete: %v", err)
			}
		})
	}
}

func TestSetThenGet(t *testing.T) {
	url, _, _ := kftest.SetupVault(t)
	var stderr bytes.Buffer
	stdin := kftest.FileWith(t, "fake-passphrase-123\n")
	if code := run([]string{"-server", url, "set", "fake-key", "-kind", "ssh-passphrase"}, stdin, kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("set: exit %d: %s", code, stderr.String())
	}
	out := kftest.FileWith(t, "")
	if code := run([]string{"-server", url, "get", "fake-key"}, kftest.FileWith(t, ""), out, &stderr); code != 0 {
		t.Fatalf("get: exit %d: %s", code, stderr.String())
	}
	got, _ := os.ReadFile(out.Name())
	if string(got) != "fake-passphrase-123\n" {
		t.Fatalf("get printed %q", got)
	}
}

// item reads back the only item named name, straight from the store.
func item(t *testing.T, st *store.Store, id age.Identity, name string) (string, vault.Item) {
	t.Helper()
	entries, err := st.Items()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		it, err := vault.DecryptItem(e.Ciphertext, id)
		if err != nil {
			t.Fatal(err)
		}
		if it.Name == name {
			return e.ETag, it
		}
	}
	t.Fatalf("no item %q", name)
	return "", vault.Item{}
}

func TestMigrateThenSetKeepsFields(t *testing.T) {
	url, st, id := kftest.SetupVault(t)
	// A v1 item, as written before the v2 format.
	ct, err := vault.Encrypt([]byte(`{"name":"fake-old","kind":"password","value":"fake-value-123","note":"fake-note"}`), id.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Put("00000000000000000000000000000001", ct, ""); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	out := kftest.FileWith(t, "")
	if code := run([]string{"-server", url, "migrate"}, kftest.FileWith(t, ""), out, &stderr); code != 0 {
		t.Fatalf("migrate: exit %d: %s", code, stderr.String())
	}
	if got, _ := os.ReadFile(out.Name()); string(got) != "fake-old\tv1 password -> v2 login\n" {
		t.Fatalf("dry run printed %q", got)
	}
	if etag, _ := item(t, st, id, "fake-old"); etag != store.ETag(ct) {
		t.Fatal("the dry run wrote the item")
	}
	if code := run([]string{"-server", url, "migrate", "-apply"}, kftest.FileWith(t, ""), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("migrate -apply: exit %d: %s", code, stderr.String())
	}
	_, it := item(t, st, id, "fake-old")
	if it.V != vault.ItemVersion || it.Kind != "login" || it.Value != "fake-value-123" || it.Note != "fake-note" {
		t.Fatalf("migrated item = %+v", it)
	}

	// set changes the value and keeps what it was not asked to change.
	it.Username = "fake-user"
	it.Project = "fake-project"
	it.Specialty = "Backend"
	it.Languages = []string{"Go", "SQL"}
	it.Tags = []string{"fake-tag", "fake-other"}
	etag, _ := item(t, st, id, "fake-old")
	ct2, err := vault.EncryptItem(it, id.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Put("00000000000000000000000000000001", ct2, etag); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"-server", url, "set", "fake-old"}, kftest.FileWith(t, "fake-value-456\n"), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("set: exit %d: %s", code, stderr.String())
	}
	_, it = item(t, st, id, "fake-old")
	if it.Value != "fake-value-456" || it.Username != "fake-user" || it.Note != "fake-note" || it.Kind != "login" {
		t.Fatalf("after set: %+v", it)
	}
	if it.V != 3 || it.Project != "fake-project" || it.Specialty != "Backend" ||
		strings.Join(it.Languages, ",") != "Go,SQL" || strings.Join(it.Tags, ",") != "fake-tag,fake-other" {
		t.Fatalf("classification after set: %+v", it)
	}

	// Flags do change what they name, and only that.
	args := []string{"-server", url, "set", "fake-old", "-note", "", "-kind", "token"}
	if code := run(args, kftest.FileWith(t, "fake-value-789\n"), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("set with flags: exit %d: %s", code, stderr.String())
	}
	_, it = item(t, st, id, "fake-old")
	if it.Value != "fake-value-789" || it.Note != "" || it.Kind != "token" || it.Username != "fake-user" {
		t.Fatalf("after set with flags: %+v", it)
	}
}

func TestSetKeepsEnvironment(t *testing.T) {
	url, st, id := kftest.SetupVault(t)
	kftest.StoreItem(t, url, vault.Item{Name: "fake-token", Kind: "token", Value: "fake-before", Environment: "prod"})
	var stderr bytes.Buffer
	if code := run([]string{"-server", url, "set", "fake-token"}, kftest.FileWith(t, "fake-after\n"), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("set: exit %d: %s", code, stderr.String())
	}
	if _, it := item(t, st, id, "fake-token"); it.Value != "fake-after" || it.Environment != "prod" || it.V != 5 {
		t.Fatalf("after set: %+v", it)
	}
}

func TestMoveFilesItemsUnderAProject(t *testing.T) {
	url, st, id := kftest.SetupVault(t)
	kftest.StoreItem(t, url, vault.Item{Name: "fake-a", Kind: "token", Value: "fake-value-a", Note: "fake-note"})
	kftest.StoreItem(t, url, vault.Item{Name: "fake-b", Kind: "token", Value: "fake-value-b", Environment: "local"})
	var stderr bytes.Buffer
	args := []string{"-server", url, "move", "-project", " Fake Projet ", "-env", "prod", "fake-a", "fake-b"}
	if code := run(args, kftest.FileWith(t, ""), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("move: exit %d: %s", code, stderr.String())
	}
	for _, name := range []string{"fake-a", "fake-b"} {
		if _, it := item(t, st, id, name); it.Project != "Fake Projet" || it.Environment != "prod" || it.V != 5 ||
			it.Value != "fake-value-"+name[5:] {
			t.Fatalf("%s after move: %+v", name, it)
		}
	}
	if _, p := item(t, st, id, "Fake Projet"); p.Kind != vault.ProjectKind || p.NameKey != "fake projet" {
		t.Fatalf("project record: %+v", p)
	}

	// The existing project keeps its spelling and is not created twice; an
	// unset flag changes nothing; an unknown name stops before any write.
	stderr.Reset()
	if code := run([]string{"-server", url, "move", "-project", "fake PROJET", "fake-a"}, kftest.FileWith(t, ""), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("second move: exit %d: %s", code, stderr.String())
	}
	if strings.Contains(stderr.String(), "created") {
		t.Fatalf("project created twice: %s", stderr.String())
	}
	if _, it := item(t, st, id, "fake-a"); it.Project != "Fake Projet" || it.Environment != "prod" || it.Note != "fake-note" {
		t.Fatalf("fake-a after second move: %+v", it)
	}
	if code := run([]string{"-server", url, "move", "-env", "", "fake-b", "fake-missing"}, kftest.FileWith(t, ""), kftest.FileWith(t, ""), &stderr); code == 0 {
		t.Fatal("move of a missing item succeeded")
	}
	if _, it := item(t, st, id, "fake-b"); it.Environment != "prod" {
		t.Fatalf("fake-b changed by a failed move: %+v", it)
	}
}

func TestLocalCommandsIgnoreTheServerURL(t *testing.T) {
	kftest.RuntimeDir(t)
	t.Setenv("KEYFOLD_SERVER", "http://192.0.2.10:8717")
	var stderr bytes.Buffer
	if code := run([]string{"lock"}, kftest.FileWith(t, ""), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Errorf("kf lock: exit %d, stderr %q", code, stderr.String())
	}
}

// An agent that cannot open its socket says why on stdout, which unlock shows:
// it has no terminal of its own.
func TestAgentStartErrorIsReported(t *testing.T) {
	long := filepath.Join(t.TempDir(), strings.Repeat("d", 120))
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", long) // past the Unix socket path limit
	id, _ := vault.GenerateIdentity()
	out := kftest.FileWith(t, "")
	err := cmdAgent("https://vault.example.test", nil, kftest.FileWith(t, id.String()+"\n"), out)
	if err == nil {
		t.Fatal("the agent started on a socket path past the limit")
	}
	out.Seek(0, 0)
	b, _ := io.ReadAll(out)
	if line := strings.TrimSpace(string(b)); line != err.Error() {
		t.Fatalf("agent stdout = %q, want the error %q", line, err)
	}
}
