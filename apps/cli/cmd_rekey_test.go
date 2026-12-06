package main

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"keyfold/internal/api"
	"keyfold/internal/client"
	"keyfold/internal/kftest"
	"keyfold/internal/store"
	"keyfold/internal/vault"
)

const (
	rekeyPassword = "fake-master-123"
	rekeyItemID   = "0123456789abcdef0123456789abcdef"
	rekeyItem2ID  = "1123456789abcdef0123456789abcdef"
	rekeyBlobID   = "2123456789abcdef0123456789abcdef"
)

var (
	rekeyItem  = []byte(`{"v":2,"name":"fake-old","kind":"token","value":"fake-token-123","note":"","created_at":"","updated_at":""}`)
	rekeyItem2 = []byte(`{"v":2,"name":"fake-other","kind":"token","value":"fake-token-456","note":"","created_at":"","updated_at":""}`)
	rekeyBlob  = []byte("fake attachment bytes")
)

// x25519Vault serves a vault made before hybrid keys: two items, one
// attachment and one deposit key, all on an X25519 identity.
func x25519Vault(t *testing.T) (*client.Client, *store.Store) {
	t.Helper()
	kftest.RuntimeDir(t)
	dir := filepath.Join(t.TempDir(), "data")
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	x, _ := age.GenerateX25519Identity()
	old, err := vault.ParseIdentity(x.String())
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := vault.WrapIdentity(old, rekeyPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Init(wrapped, old.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	for id, plain := range map[string][]byte{rekeyItemID: rekeyItem, rekeyItem2ID: rekeyItem2} {
		ct, _ := vault.Encrypt(plain, old.Recipient())
		if err := st.Put(id, ct, ""); err != nil {
			t.Fatal(err)
		}
	}
	ct, _ := vault.Encrypt(rekeyBlob, old.Recipient())
	if err := st.PutBlob(rekeyBlobID, bytes.NewReader(ct)); err != nil {
		t.Fatal(err)
	}
	if err := st.AddDepositKey(store.DepositKey{ID: strings.Repeat("a", 32), Name: "fake-agent", TokenHash: strings.Repeat("b", 64), Recipient: old.Recipient().String(), Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(api.New(st, api.Options{}))
	t.Cleanup(ts.Close)
	return &client.Client{Base: ts.URL}, st
}

func rekey(t *testing.T, c *client.Client) string {
	t.Helper()
	var stderr bytes.Buffer
	if err := cmdRekey(c, func(string) (string, error) { return rekeyPassword, nil }, &stderr); err != nil {
		t.Fatalf("rekey: %v (%s)", err, stderr.String())
	}
	return stderr.String()
}

// checkConverted proves the vault key is hybrid and reads every file as before.
func checkConverted(t *testing.T, st *store.Store) {
	t.Helper()
	wrapped, rcpt, err := st.Identity()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rcpt, "age1pq1") {
		t.Fatalf("recipient %.12s... is not hybrid", rcpt)
	}
	id, err := vault.UnwrapIdentity(wrapped, rekeyPassword)
	if err != nil || id.Recipient().String() != rcpt {
		t.Fatalf("identity does not match the recipient: %v", err)
	}
	entries, err := st.Items()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{rekeyItemID: rekeyItem, rekeyItem2ID: rekeyItem2}
	for _, e := range entries {
		if plain, err := vault.Decrypt(e.Ciphertext, id); err != nil || !bytes.Equal(plain, want[e.ID]) {
			t.Fatalf("item %s: %v", e.ID, err)
		}
		delete(want, e.ID)
	}
	if len(want) != 0 {
		t.Fatalf("items lost: %v", want)
	}
	f, err := st.Blob(rekeyBlobID)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ct, _ := os.ReadFile(f.Name())
	if plain, err := vault.Decrypt(ct, id); err != nil || !bytes.Equal(plain, rekeyBlob) {
		t.Fatalf("attachment: %v", err)
	}
	if k, _ := st.PendingRekey(); k != nil {
		t.Fatal("the pending key is still there")
	}
	if keys, _ := st.DepositKeys(); len(keys) != 0 {
		t.Fatal("deposit keys pinned to the old recipient were kept")
	}
}

func TestRekeyConvertsX25519Vault(t *testing.T) {
	c, st := x25519Vault(t)
	out := rekey(t, c)
	if !strings.Contains(out, "2 item(s), 1 attachment(s)") || !strings.Contains(out, "1 deposit key(s) revoked") {
		t.Fatalf("unexpected report: %s", out)
	}
	checkConverted(t, st)
	if out := rekey(t, c); !strings.Contains(out, "already uses a hybrid") {
		t.Fatalf("second run: %s", out)
	}
}

// A run stopped after one item resumes with the key stored at the start.
func TestRekeyResumes(t *testing.T) {
	c, st := x25519Vault(t)
	next, _ := vault.GenerateIdentity()
	wrapped, _ := vault.WrapIdentity(next, rekeyPassword)
	if _, err := st.StartRekey(store.Rekey{Identity: wrapped, Recipient: next.Recipient().String()}); err != nil {
		t.Fatal(err)
	}
	ct, _ := vault.Encrypt(rekeyItem, next.Recipient())
	if err := st.Put(rekeyItemID, ct, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishRekey(); err == nil {
		t.Fatal("finish must refuse while files use the old key")
	}
	out := rekey(t, c)
	if !strings.Contains(out, "resuming") || !strings.Contains(out, "1 item(s), 1 attachment(s)") {
		t.Fatalf("unexpected report: %s", out)
	}
	checkConverted(t, st)
	_, rcpt, _ := st.Identity()
	if rcpt != next.Recipient().String() {
		t.Fatal("the resumed run did not keep the stored key")
	}
}
