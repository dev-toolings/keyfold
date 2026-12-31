package api

import (
	"net/http"
	"testing"

	"keyfold/internal/store"
	"keyfold/internal/vault"
)

func TestChanges(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	if code := call(t, ts, "GET", "/api/v1/changes", "", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", code)
	}
	token := login(t, ts, id)
	read := func(previous string) string {
		t.Helper()
		var reply map[string]string
		code := call(t, ts, "GET", "/api/v1/changes?since="+previous, token, nil, &reply)
		if code != http.StatusOK || len(reply) != 1 || len(reply["revision"]) != 32 || reply["revision"] == previous {
			t.Fatalf("expected a fresh opaque revision, status %d", code)
		}
		return reply["revision"]
	}
	first := read("")
	_, wait := s.changes.current()
	const endpoint = "/api/v1/items/00000000000000000000000000000001"
	for _, suffix := range []string{"create", "update"} {
		ct, err := vault.Encrypt([]byte(suffix), id.Recipient())
		if err != nil {
			t.Fatal(err)
		}
		if code := call(t, ts, "PUT", endpoint, token, map[string]any{"ciphertext": ct}, nil); code != 204 {
			t.Fatalf("put: %d", code)
		}
	}
	select {
	case <-wait:
	default:
		t.Fatal("subscriber not notified")
	}
	next := read(first)
	if code := call(t, ts, "DELETE", endpoint, token, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	trashed := read(next)
	rows, err := s.store.Trash(s.now())
	if err != nil || len(rows) != 1 {
		t.Fatal("missing deleted item")
	}
	req, err := http.NewRequest("POST", ts.URL+"/api/v1/trash/"+rows[0].ID+"/restore", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("If-Match", rows[0].Version)
	req.Header.Set("X-Keyfold-Inventory", store.ItemsVersion(nil))
	response, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 204 {
		t.Fatalf("restore: %d", response.StatusCode)
	}
	read(trashed)
	if code := call(t, ts, "POST", "/api/v1/lock", token, nil, nil); code != 204 {
		t.Fatalf("lock: %d", code)
	}
	if code := call(t, ts, "GET", "/api/v1/changes", token, nil, nil); code != 401 {
		t.Fatalf("locked: %d", code)
	}
}
