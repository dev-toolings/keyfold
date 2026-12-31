package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOrganizationProvisioning(t *testing.T) {
	primary, member := newInitTestStore(t), newInitTestStore(t)
	if err := primary.Init([]byte("a"), "first"); err != nil {
		t.Fatal(err)
	}
	if err := member.Init([]byte("b"), "second"); err != nil {
		t.Fatal(err)
	}
	f := NewFamily(primary)
	f.Attach("first", primary)
	f.Attach("second", member)
	s := newServer(primary)
	s.family = f
	secret := randomHex(32)
	t.Setenv("KEYFOLD_SCIM_TOKEN_SHA256", tokenHash(secret))
	t.Setenv("KEYFOLD_SCIM_OWNER", tokenHash("first"))
	h := s.handler()
	send := func(method, path, key string, data any, want int) []byte {
		t.Helper()
		body, _ := json.Marshal(data)
		req := httptest.NewRequest(method, "https://localhost/api/scim/v2/"+path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s %s got %d want %d", method, path, out.Code, want)
		}
		return out.Body.Bytes()
	}
	id := tokenHash("second")
	user := map[string]any{"externalId": "stable", "keyfoldAccount": id, "userName": "test-member", "active": true}
	send("GET", "Users", "invalid", nil, 401)
	send("POST", "Users", secret, user, 201)
	send("POST", "Users", secret, user, 200)
	user["userName"] = "renamed"
	send("PUT", "Users/"+id, secret, user, 200)
	var list struct {
		TotalResults int
		Resources    []directoryUser
	}
	if json.Unmarshal(send("GET", "Users?count=1", secret, nil, 200), &list) != nil || list.TotalResults != 1 || list.Resources[0].UserName != "renamed" {
		t.Fatal("pagination or rename")
	}
	state, raw, err := f.loadDirectory()
	if err != nil || !state.change(id, familyChange{Action: "accept"}, time.Now()) || f.saveDirectory(state, raw, "accept", id, time.Now()) != nil {
		t.Fatal("invitation")
	}
	group := map[string]any{"externalId": "household", "displayName": "Household", "members": []scimMember{{Value: id}}}
	var created scimResource
	if json.Unmarshal(send("POST", "Groups", secret, group, 201), &created) != nil || len(created.Members) != 1 || created.Members[0].Value != id {
		t.Fatal("group creation")
	}
	send("DELETE", "Groups/"+created.ID, secret, nil, 204)
	send("GET", "Groups/"+created.ID, secret, nil, 404)
	if err := member.AddSession("fake", time.Now(), time.Now().Add(time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	send("DELETE", "Users/"+id, secret, nil, 204)
	if n, err := member.SessionCount(); err != nil || n != 0 {
		t.Fatal("session survived")
	}
	send("DELETE", "Users/"+id, secret, nil, 204)
	t.Setenv("KEYFOLD_SCIM_OWNER", tokenHash("different"))
	h = s.handler()
	send("GET", "Users", secret, nil, 403)
}
