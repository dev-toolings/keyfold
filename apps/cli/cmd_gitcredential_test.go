package main

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"

	"keyfold/internal/kftest"
	"keyfold/internal/store"
	"keyfold/internal/vault"
)

// gitCredential runs the helper as git does: the request on stdin, the answer
// on a stdout that is not a terminal. It returns the exit code, stdout and stderr.
func gitCredential(t *testing.T, url, action, request string) (int, string, string) {
	t.Helper()
	var stderr bytes.Buffer
	out := kftest.FileWith(t, "")
	code := run([]string{"-server", url, "git-credential", action}, kftest.FileWith(t, request), out, &stderr)
	stdout, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return code, string(stdout), stderr.String()
}

// US5 scenario 1: the one item with the scheme and host asked for answers.
func TestGitCredentialGetAnswersWithTheMatchingItem(t *testing.T) {
	url, _, _ := kftest.SetupVault(t)
	kftest.StoreItem(t, url, vault.Item{Name: "fake-forge", Kind: "login", Username: "fake-user", Value: "fake-token-123",
		URLs: []string{"https://docs.example.test", "https://Git.Example.test/fake/repo"}})
	kftest.StoreItem(t, url, vault.Item{Name: "fake-forge-port", Kind: "token", Value: "fake-token-456",
		URLs: []string{"https://git.example.test:8443"}})

	code, stdout, stderr := gitCredential(t, url, "get", "protocol=https\nhost=git.example.test\n\n")
	if code != 0 || stdout != "username=fake-user\npassword=fake-token-123\n" || stderr != "" {
		t.Errorf("get: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	// The port is part of the host; an item without a username gives the value only.
	code, stdout, stderr = gitCredential(t, url, "get", "protocol=https\nhost=git.example.test:8443\n")
	if code != 0 || stdout != "password=fake-token-456\n" || stderr != "" {
		t.Errorf("get with a port: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	t.Run("terminal", func(t *testing.T) {
		tty := openPTY(t)
		var stderr bytes.Buffer
		args := []string{"-server", url, "git-credential", "get"}
		if code := run(args, kftest.FileWith(t, "protocol=https\nhost=git.example.test\n\n"), tty, &stderr); code != 1 || !strings.Contains(stderr.String(), "refusing") {
			t.Errorf("get on a terminal: exit %d, stderr %q, want a refusal", code, stderr.String())
		}
	})
}

// US5 scenario 2: no match prints nothing and exits 0.
func TestGitCredentialGetWithoutMatchPrintsNothing(t *testing.T) {
	url, _, _ := kftest.SetupVault(t)
	for _, it := range []vault.Item{
		{Name: "fake-other-host", Kind: "login", Username: "fake-user", Value: "fake-value-1", URLs: []string{"https://other.example.test"}},
		{Name: "fake-other-scheme", Kind: "login", Username: "fake-user", Value: "fake-value-2", URLs: []string{"http://git.example.test"}},
		{Name: "fake-other-kind", Kind: "ssh-passphrase", Value: "fake-value-3", URLs: []string{"https://git.example.test"}},
		{Name: "fake-no-address", Kind: "token", Value: "fake-value-4"},
	} {
		kftest.StoreItem(t, url, it)
	}
	code, stdout, stderr := gitCredential(t, url, "get", "protocol=https\nhost=git.example.test\n\n")
	if code != 0 || stdout != "" || stderr != "" {
		t.Errorf("get: exit %d, stdout %q, stderr %q, want 0 and nothing", code, stdout, stderr)
	}
}

// US5 scenario 3: several matches print nothing on stdout and name the items.
func TestGitCredentialGetWithSeveralMatchesNamesThem(t *testing.T) {
	url, _, _ := kftest.SetupVault(t)
	kftest.StoreItem(t, url, vault.Item{Name: "fake-forge-work", Kind: "login", Username: "fake-user-work", Value: "fake-token-work",
		URLs: []string{"https://git.example.test"}})
	kftest.StoreItem(t, url, vault.Item{Name: "fake-forge-home", Kind: "token", Username: "fake-user-home", Value: "fake-token-home",
		URLs: []string{"https://git.example.test/fake"}})

	code, stdout, stderr := gitCredential(t, url, "get", "protocol=https\nhost=git.example.test\n\n")
	if code != 1 || stdout != "" || stderr != "kf: several items match https://git.example.test: fake-forge-home, fake-forge-work\n" {
		t.Errorf("get: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	// The username git gives picks one of them.
	code, stdout, stderr = gitCredential(t, url, "get", "protocol=https\nhost=git.example.test\nusername=fake-user-home\n\n")
	if code != 0 || stdout != "username=fake-user-home\npassword=fake-token-home\n" || stderr != "" {
		t.Errorf("get with a username: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// US5 scenario 4: store and erase exit 0 and leave the vault as it was.
func TestGitCredentialStoreAndEraseChangeNothing(t *testing.T) {
	url, st, _ := kftest.SetupVault(t)
	kftest.StoreItem(t, url, vault.Item{Name: "fake-forge", Kind: "login", Username: "fake-user", Value: "fake-token-123",
		URLs: []string{"https://git.example.test"}})
	records := func() []store.Entry {
		t.Helper()
		entries, err := st.Items()
		if err != nil {
			t.Fatal(err)
		}
		return entries
	}
	before := records()
	request := "protocol=https\nhost=git.example.test\nusername=fake-user\npassword=fake-token-from-git\n\n"
	for _, action := range []string{"store", "erase"} {
		if code, stdout, stderr := gitCredential(t, url, action, request); code != 0 || stdout != "" || stderr != "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want 0 and nothing", action, code, stdout, stderr)
		}
	}
	if after := records(); len(after) != 1 || !reflect.DeepEqual(after, before) {
		t.Errorf("store and erase changed the vault: %d record(s)", len(after))
	}
	if code, stdout, stderr := gitCredential(t, url, "fake-action", request); code != 2 || stdout != "" || !strings.Contains(stderr, "usage: kf git-credential") {
		t.Errorf("unknown action: exit %d, stdout %q, stderr %q, want 2 and the usage", code, stdout, stderr)
	}

	// A locked vault: store and erase still exit 0, get fails without an answer.
	if code, _, stderr := kfOut(t, url, "lock"); code != 0 {
		t.Fatalf("kf lock: exit %d: %s", code, stderr)
	}
	if code, _, _ := gitCredential(t, url, "store", request); code != 0 {
		t.Errorf("store on a locked vault: exit %d, want 0", code)
	}
	if code, stdout, stderr := gitCredential(t, url, "get", request); code != 1 || stdout != "" || !strings.Contains(stderr, "kf unlock") {
		t.Errorf("get on a locked vault: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
