package tenants

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"keyfold/internal/api"
	"keyfold/internal/store"
	"keyfold/internal/vault"
)

func account(t *testing.T, name string) (string, *store.Store, vault.Identity) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	id, err := vault.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Init([]byte("wrapped-"+name), id.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	if err = st.SetTOTP(store.TOTP{Secret: "synthetic", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	const k = "00000000000000000000000000000001"
	if err = st.Put(k, []byte(name), ""); err != nil {
		t.Fatal(err)
	}
	if err = st.PutBlob(k, strings.NewReader(name)); err != nil {
		t.Fatal(err)
	}
	return dir, st, id
}

func TestIndependentAccounts(t *testing.T) {
	a, primary, idA := account(t, "first")
	b, other, idB := account(t, "second")
	other.Close()
	opts := api.Options{Family: api.NewFamily(primary), Hosts: []string{"first.test"}, Web: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })}
	handler, err := New(primary, a, opts, []string{"second.test=" + b}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	request := func(host, method, path, token string, in any) *httptest.ResponseRecorder {
		data, _ := json.Marshal(in)
		r := httptest.NewRequest(method, "https://"+host+path, bytes.NewReader(data))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	login := func(host string, id vault.Identity) string {
		t.Helper()
		ch := request(host, "POST", "/api/v1/challenge", "", nil)
		var c struct {
			ID         string
			Ciphertext []byte
		}
		if err := json.Unmarshal(ch.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		answer, err := vault.Decrypt(c.Ciphertext, id)
		if err != nil {
			t.Fatal(err)
		}
		result := request(host, "POST", "/api/v1/session", "", map[string]any{"id": c.ID, "answer": answer})
		var session struct{ Token string }
		if json.Unmarshal(result.Body.Bytes(), &session) != nil || session.Token == "" {
			t.Fatal("login failed")
		}
		return session.Token
	}
	ta, tb := login("first.test", idA), login("second.test", idB)
	const path = "/api/v1/family"
	who := func(host, token string) string {
		var result struct{ Self string }
		resp := request(host, "GET", path, token, nil)
		if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &result) != nil || result.Self == "" {
			t.Fatal("missing family identity")
		}
		return result.Self
	}
	first, second := who("first.test", ta), who("second.test", tb)
	rev := 0
	change := func(host, token, action string, body map[string]any, want int) {
		t.Helper()
		body["revision"] = rev
		body["action"] = action
		resp := request(host, "POST", path, token, body)
		if resp.Code != want {
			t.Fatalf("%s %d", action, resp.Code)
		}
		if want == 204 {
			rev++
		}
	}
	change("first.test", ta, "invite", map[string]any{"target": second}, 204)
	change("second.test", tb, "accept", map[string]any{}, 204)
	const collection = "00000000000000000000000000000003"
	const item = "00000000000000000000000000000004"
	change("first.test", ta, "create", map[string]any{"collection": collection}, 204)
	change("first.test", ta, "grant", map[string]any{"collection": collection, "target": second, "role": "view"}, 204)
	e1, _ := vault.Encrypt([]byte("shared"), idA.Recipient())
	e2, _ := vault.Encrypt([]byte("shared"), idB.Recipient())
	change("first.test", ta, "put", map[string]any{"collection": collection, "item": item, "envelopes": map[string][]byte{first: e1, second: e2}}, 204)
	change("second.test", tb, "delete", map[string]any{"collection": collection, "item": item}, 403)
	view := request("second.test", "GET", path, tb, nil)
	var response struct {
		Collections map[string]struct{ Items map[string][]byte }
	}
	if json.Unmarshal(view.Body.Bytes(), &response) != nil {
		t.Fatal("bad view")
	}
	plain, err := vault.Decrypt(response.Collections[collection].Items[item], idB)
	if err != nil || string(plain) != "shared" {
		t.Fatal("cannot read shared copy")
	}
	if request("first.test", "POST", path, ta, map[string]any{"revision": 1, "action": "remove", "target": second}).Code != 409 {
		t.Fatal("stale revision accepted")
	}
	change("first.test", ta, "remove", map[string]any{"target": second}, 204)
	if strings.Contains(request("second.test", "GET", path, tb, nil).Body.String(), collection) {
		t.Fatal("revoked collection visible")
	}

	for _, tc := range []struct{ name, own, other string }{{"first", ta, tb}, {"second", tb, ta}} {
		host := tc.name + ".test"
		for _, path := range []string{"/api/v1/items", "/api/v1/sessions", "/api/v1/blobs/00000000000000000000000000000001"} {
			if got := request(host, "GET", path, tc.other, nil); got.Code != 401 {
				t.Fatal("cross-account access")
			}
			got := request(host, "GET", path, tc.own, nil)
			if got.Code != 200 {
				t.Fatalf("%s %d", path, got.Code)
			}
			if strings.Contains(path, "blobs") && got.Body.String() != tc.name {
				t.Fatal("wrong blob")
			}
			if strings.Contains(path, "items") {
				var items []store.Entry
				if json.Unmarshal(got.Body.Bytes(), &items) != nil || len(items) != 1 || string(items[0].Ciphertext) != tc.name {
					t.Fatal("wrong inventory")
				}
			}
		}
		if request(host, "GET", "/sw.js", "", nil).Code != 204 {
			t.Fatal("missing web app")
		}
	}
	if request("unknown.test", "GET", "/sw.js", "", nil).Code != 403 {
		t.Fatal("unexpected fallback")
	}
}

func TestRejectOverlappingAccounts(t *testing.T) {
	a, primary, _ := account(t, "first")
	for _, spec := range []string{"localhost=" + a, "first.test=" + a, "bad*host=" + a, "second.test=" + a, "second.test=" + a + "/blobs", "second.test=relative"} {
		if _, err := New(primary, a, api.Options{Hosts: []string{"first.test"}}, []string{spec}, nil, nil); err == nil {
			t.Fatal("accepted invalid mapping")
		}
	}
}

func TestNoTenantsByDefault(t *testing.T) {
	dir, st, _ := account(t, "first")
	h, err := New(st, dir, api.Options{}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want int
	}{{"https://other.test/api/v1/status", 403}, {"http://localhost/api/v1/status", 200}, {"http://localhost/api/v1/family", 404}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.want {
			t.Fatal("single-owner behavior changed")
		}
	}
}
