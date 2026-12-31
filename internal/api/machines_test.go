package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"keyfold/internal/store"
	"keyfold/internal/vault"
)

func TestMachineProofAndScope(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := vault.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Init([]byte("fixture"), id.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	s := newServer(st)
	owner := randomHex(32)
	if err := st.AddSession(tokenHash(owner), s.now(), s.now().Add(time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	request := func(path, auth string, data any) *httptest.ResponseRecorder {
		body, _ := json.Marshal(data)
		req := httptest.NewRequest("POST", "http://localhost/api/v1/machines/"+path, bytes.NewReader(body))
		req.Header.Set("Authorization", auth)
		rec := httptest.NewRecorder()
		s.handler().ServeHTTP(rec, req)
		return rec
	}
	change := machineChange{Action: "enroll", Machine: store.Machine{ID: randomHex(16), Project: randomHex(16), Environment: "prod", Operation: "terraform.plan", Expires: s.now().Add(time.Hour)}}
	auth := "Bearer " + owner
	if request("challenge", auth, change).Code != 404 {
		t.Fatal("enabled by default")
	}
	s.enableMachines = true
	proof := func() {
		res := request("challenge", auth, change)
		var c challengeResp
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &c) != nil {
			t.Fatalf("challenge %d", res.Code)
		}
		answer, err := vault.Decrypt(c.Ciphertext, id)
		if err != nil {
			t.Fatal(err)
		}
		change.Challenge = c.ID
		change.Answer = answer
	}
	proof()
	modified := change
	modified.Machine.Environment = "local"
	if request("change", auth, modified).Code != 403 {
		t.Fatal("changed owner approval")
	}
	proof()
	res := request("change", auth, change)
	var issued struct{ Token string }
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &issued) != nil || issued.Token == "" {
		t.Fatalf("enrollment %d", res.Code)
	}
	if request("change", auth, change).Code != 403 {
		t.Fatal("proof replay")
	}
	machine := "Machine " + issued.Token
	if request("check", machine, change.Machine).Code != 204 || request("check", auth, change.Machine).Code != 403 {
		t.Fatal("scope check")
	}
	if request("challenge", machine, change).Code != 401 {
		t.Fatal("owner required")
	}
	list, err := st.Machines()
	data, _ := json.Marshal(list)
	if err != nil || len(list) != 1 || strings.Contains(string(data), issued.Token) || strings.Contains(string(data), tokenHash(issued.Token)) {
		t.Fatal("inventory")
	}
}
