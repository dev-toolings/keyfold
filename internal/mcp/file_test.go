package mcp

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"keyfold/internal/kftest"
	"keyfold/internal/vault"
)

// fakeSSHKey writes an ed25519 private key, encrypted with passphrase when it
// is set, and returns its path and fingerprint.
func fakeSSHKey(t *testing.T, dir, name, passphrase string) (string, string) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	var block *pem.Block
	var err error
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(priv, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	sshPub, _ := ssh.NewPublicKey(pub)
	return path, ssh.FingerprintSHA256(sshPub)
}

// importFile stores each kind from a local file, returns no content and
// refuses a name already taken.
func TestMCPImportFile(t *testing.T) {
	url, st, id := kftest.SetupVault(t)
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	keyPath, fp := fakeSSHKey(t, dir, "id_fake", "")
	lockedPath, lockedFP := fakeSSHKey(t, dir, "id_fake_locked", "fake-key-passphrase")
	keyFile, _ := os.ReadFile(keyPath)
	calls := []map[string]any{
		{"path": write("pw", "fake-login-pw-1\n"), "name": "fake-login", "kind": "login", "username": "fake-user", "project": "fake-proj", "environment": "prod"},
		{"path": write("note", "fake note line 1\nfake note line 2\n"), "name": "fake-note", "kind": "note"},
		{"path": write("id.env", "FIRST_NAME=fake-first\nIBAN='fake-iban-2'\nEMPTY=\n"), "name": "fake-identity", "kind": "identity"},
		{"path": keyPath, "name": "ssh.fake", "kind": "ssh-key", "urls": []string{"ssh://ops@fake-host:7022"}, "fields": []map[string]any{{"name": "alias", "value": "fake-alias"}}},
		{"path": lockedPath, "name": "ssh.fake-locked", "kind": "ssh-key"},
		{"path": write("pass", "fake-key-passphrase\n"), "name": "ssh.fake-locked.passphrase", "kind": "ssh-passphrase"},
	}
	session := mcpSession(t, unlockedOps(url))
	var results string
	for _, c := range calls {
		got, isErr := callOp(t, session, "importFile", c)
		if isErr {
			t.Fatalf("importFile %v: %s", c["name"], got)
		}
		results += got
	}
	for _, refused := range []map[string]any{
		{"path": write("pw2", "fake-other\n"), "name": "fake-login", "kind": "login"},                     // name taken
		{"path": write("bad-key", "fake-not-a-key\n"), "name": "ssh.bad", "kind": "ssh-key"},              // not a key
		{"path": "relative/file", "name": "fake-rel", "kind": "token"},                                    // not absolute
		{"path": dir, "name": "fake-dir", "kind": "token"},                                                // a directory
		{"path": write("empty", "\n"), "name": "fake-empty", "kind": "token"},                             // empty
		{"path": write("pw3", "fake-x\n"), "name": "fake-env", "kind": "token", "environment": "staging"}, // unknown environment
		{"path": keyPath, "name": "ssh.fake", "kind": "ssh-key", "replace": true},                         // replace needs a deposit key
	} {
		got, isErr := callOp(t, session, "importFile", refused)
		if !isErr {
			t.Errorf("importFile %v succeeded: %s", refused["name"], got)
		}
		results += got
	}
	for _, secret := range []string{"fake-login-pw-1", "fake note line", "fake-first", "fake-iban-2", "fake-key-passphrase", "fake-not-a-key", string(keyFile[40:80])} {
		if strings.Contains(results, secret) {
			t.Errorf("a tool result contains file content %q", secret)
		}
	}

	byName := map[string]vault.Item{}
	entries, _ := st.Items()
	for _, e := range entries {
		it, err := vault.DecryptItem(e.Ciphertext, id)
		if err != nil {
			t.Fatal(err)
		}
		byName[it.Name] = it
	}
	if it := byName["fake-login"]; it.Value != "fake-login-pw-1" || it.Username != "fake-user" || it.Project != "fake-proj" || it.Environment != "prod" {
		t.Errorf("login = %+v", it)
	}
	if it := byName["fake-note"]; it.Kind != "note" || it.Value != "fake note line 1\nfake note line 2" {
		t.Errorf("note = %+v", it)
	}
	if it := byName["fake-identity"]; len(it.Fields) != 2 || it.Fields[0] != (vault.Field{Name: "FIRST_NAME", Value: "fake-first"}) || it.Fields[1].Value != "fake-iban-2" {
		t.Errorf("identity fields = %+v", it.Fields)
	}
	if it := byName["ssh.fake"]; len(it.URLs) != 1 || it.URLs[0] != "ssh://ops@fake-host:7022" || len(it.Fields) != 1 || it.Fields[0].Value != "fake-alias" {
		t.Errorf("ssh key addresses and fields = %v %v", it.URLs, it.Fields)
	}
	if it := byName["ssh.fake"]; it.SSHKey == nil || it.SSHKey.Private != string(keyFile) || it.SSHKey.Fingerprint != fp || !strings.HasPrefix(it.SSHKey.Public, "ssh-ed25519 ") {
		t.Errorf("ssh key = %+v", it.SSHKey)
	}
	if it := byName["ssh.fake-locked"]; it.SSHKey == nil || it.SSHKey.Fingerprint != lockedFP {
		t.Errorf("encrypted ssh key = %+v", it.SSHKey)
	}
	if it := byName["ssh.fake-locked.passphrase"]; it.Kind != "ssh-passphrase" || it.Value != "fake-key-passphrase" {
		t.Errorf("passphrase = %+v", it)
	}
}

func TestDepositImportFileTwiceMakesNoCopy(t *testing.T) {
	url, st, id, k, keyID := depositVault(t)
	keyPath, fp := fakeSSHKey(t, t.TempDir(), "id_fake", "")
	session := mcpSession(t, depositOps(url, k))
	for range 2 {
		got, isErr := callOp(t, session, "importFile", map[string]any{"path": keyPath, "name": "ssh.fake", "kind": "ssh-key"})
		if isErr || !strings.Contains(got, `"pending":true`) {
			t.Fatalf("deposit: %s", got)
		}
	}
	if entries, _ := st.Items(); len(entries) != 0 {
		t.Fatal("a deposit reached the vault before review")
	}
	// The same key with an address is a new deposit; on a name of the catalog it needs replace.
	cat, _ := json.Marshal(map[string]any{"items": []listedItem{{Name: "ssh.fake", Kind: "ssh-key"}}})
	ct, _ := vault.Encrypt(cat, k.identity.Recipient())
	if err := st.PutCatalog(keyID, ct); err != nil {
		t.Fatal(err)
	}
	withURL := map[string]any{"path": keyPath, "name": "ssh.fake", "kind": "ssh-key", "urls": []string{"ssh://ops@fake-host:22"}}
	if got, isErr := callOp(t, session, "importFile", withURL); !isErr || !strings.Contains(got, "already exists") {
		t.Fatalf("deposit on a catalog name without replace: %s", got)
	}
	withURL["replace"] = true
	if got, isErr := callOp(t, session, "importFile", withURL); isErr {
		t.Fatalf("deposit with replace: %s", got)
	}
	items := deposited(t, st, id)
	if len(items) != 2 || len(items[1].URLs)+len(items[0].URLs) != 1 {
		t.Fatalf("deposited %+v", items)
	}
	if len(items) != 2 || items[0].Kind != "ssh-key" || items[0].SSHKey == nil || items[0].SSHKey.Fingerprint != fp {
		t.Fatalf("deposited %+v", items)
	}
}
