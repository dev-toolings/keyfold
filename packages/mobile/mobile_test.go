package mobile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"keyfold/internal/api"
	"keyfold/internal/store"
	"keyfold/internal/vault"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type localTransport struct {
	handler                http.Handler
	disconnected, rejected atomic.Bool
}

func (l *localTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if l.disconnected.Load() {
		return nil, fmt.Errorf("offline")
	}
	w := httptest.NewRecorder()
	req.RemoteAddr = "127.0.0.1:1234"
	req.Host = "localhost"
	if l.rejected.Load() {
		w.WriteHeader(401)
	} else {
		l.handler.ServeHTTP(w, req)
	}
	return w.Result(), nil
}
func TestNative(t *testing.T) {
	old := vault.ScryptWorkFactor
	vault.ScryptWorkFactor = 10
	t.Cleanup(func() { vault.ScryptWorkFactor = old })
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, _ := vault.GenerateIdentity()
	wrapped, _ := vault.WrapIdentity(id, "test-only")
	if err := st.Init(wrapped, id.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	const key = "00000000000000000000000000000001"
	for i, it := range []vault.Item{
		{V: 5, Name: "Example", Kind: "login", Value: "synthetic-secret", Environment: "prod", Project: "Demo", Tags: []string{"test"}, History: []vault.Revision{{Value: "old"}}, Attachments: []vault.BlobRef{{ID: key, Name: "example.txt"}}, TOTP: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"},
		{V: 4, Name: "Demo", NameKey: "demo", Kind: "project", CreatedAt: "2026-01-01", UpdatedAt: "2026-01-01"},
		{V: 2, Name: "test", Kind: "login", Reprompt: true},
	} {
		ct, err := vault.EncryptItem(it, id.Recipient())
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Put(fmt.Sprintf("%032d", i+1), ct, ""); err != nil {
			t.Fatal(err)
		}
	}
	ct, _ := vault.Encrypt([]byte(`{"v":99}`), id.Recipient())
	st.Put(fmt.Sprintf("%032d", 4), ct, "")
	if _, err := NewVault("http://example.test"); err == nil {
		t.Fatal("missing TLS")
	}
	v, err := NewVault("https://localhost")
	if err != nil {
		t.Fatal(err)
	}
	transport := &localTransport{handler: api.New(st, api.Options{})}
	v.http.Transport = transport
	if err := v.SignIn("test-only", ""); err != nil {
		t.Fatal(err)
	}
	snapshot, err := v.Sync()
	if err != nil || len(snapshot) == 0 || bytes.Contains(snapshot, []byte("synthetic-secret")) {
		t.Fatal("invalid snapshot", err)
	}
	if v.Unreadable() != 1 || v.LastSync() == 0 {
		t.Fatal("wrong sync status")
	}
	if _, err := v.Read("00000000000000000000000000000002", ""); err != nil {
		t.Fatal("missing project")
	}
	transport.disconnected.Store(true)
	if _, err := v.Sync(); err != errOffline || v.Rejected() {
		t.Fatal("transport error treated as terminal")
	}
	if err := v.UpdateValue(key, "changed", ""); err != errOffline {
		t.Fatal("offline changes accepted")
	}
	secret := strings.Repeat("x", 32)
	device, err := v.DeviceCopy(secret)
	if err != nil {
		t.Fatal(err)
	}
	clone, _ := NewVault("https://localhost")
	if err := clone.Unlock(device, secret); err != nil {
		t.Fatal(err)
	}
	if _, err := clone.Read(fmt.Sprintf("%032d", 3), secret); err == nil {
		t.Fatal("device secret bypassed reprompt")
	}
	if _, err := clone.Read(fmt.Sprintf("%032d", 3), "test-only"); err != nil {
		t.Fatal(err)
	}
	clone.Lock()
	v.Lock()
	if _, err := v.Read(key, ""); err == nil {
		t.Fatal("read after lock")
	}
	transport.disconnected.Store(true)
	if err := v.Unlock(snapshot, "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
	if err := v.Unlock(snapshot, "test-only"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Sync(); err == nil {
		t.Fatal("offline sync")
	}
	listing, err := v.Search("example")
	if err != nil || !strings.Contains(listing, "Example") || strings.Contains(listing, "synthetic-secret") {
		t.Fatal("unsafe listing")
	}
	data, err := v.Read(key, "")
	var it vault.Item
	if err != nil || json.Unmarshal([]byte(data), &it) != nil || it.Environment != "prod" || len(it.History) != 1 || len(it.Attachments) != 1 || len(it.Tags) != 1 || it.Project != "Demo" {
		t.Fatal("incomplete record")
	}
	if code, err := v.Code(key, 59, ""); err != nil || code != "287082" {
		t.Fatal("wrong TOTP")
	}
	transport.disconnected.Store(false)
	if err := v.SignIn("test-only", ""); err != nil {
		t.Fatal(err)
	}
	if err := v.UpdateValue(key, "changed", ""); err != nil {
		t.Fatal(err)
	}
	if err := st.Put(key, ct, ""); err != nil {
		t.Fatal(err)
	}
	if err := v.UpdateValue(key, "other", ""); err != errConflict {
		t.Fatal("stale edit accepted")
	}
	transport.rejected.Store(true)
	if _, err := v.Sync(); err == nil || !v.Rejected() {
		t.Fatal("rejection not reported")
	}
	if _, err := v.Search(""); err == nil {
		t.Fatal("rejected session still readable")
	}
}

func TestProviderSave(t *testing.T) {
	old := vault.ScryptWorkFactor
	vault.ScryptWorkFactor = 10
	t.Cleanup(func() { vault.ScryptWorkFactor = old })
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, _ := vault.GenerateIdentity()
	wrapped, _ := vault.WrapIdentity(id, "test-only")
	if err := st.Init(wrapped, id.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	v, _ := NewVault("https://localhost")
	transport := &localTransport{handler: api.New(st, api.Options{})}
	v.http.Transport = transport
	if err := v.SignIn("test-only", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Sync(); err != nil {
		t.Fatal(err)
	}
	const service = "https://example.test"
	target, err := v.SaveTarget(service, "user")
	if err != nil || target != "new" {
		t.Fatal("missing creation option")
	}
	if err := v.SaveLogin(service, "user", "old", target); err != nil {
		t.Fatal(err)
	}
	if err := v.SaveLogin(service, "user", "old", target); err == nil {
		t.Fatal("duplicate accepted")
	}
	target, err = v.SaveTarget(service, "user")
	if err != nil || target == "new" {
		t.Fatal("missing update option")
	}
	if err := v.SaveLogin(service, "user", "updated", target); err != nil {
		t.Fatal(err)
	}
	records, _ := st.Items()
	if len(records) != 1 {
		t.Fatal("wrong record count")
	}
	it, err := vault.DecryptItem(records[0].Ciphertext, id)
	if err != nil || it.Value != "updated" || len(it.History) != 1 || it.History[0].Value != "old" {
		t.Fatal("lost revision")
	}
	transport.disconnected.Store(true)
	if err := v.SaveLogin(service, "other", "another", "new"); err != errOffline {
		t.Fatal("offline save accepted")
	}
}
