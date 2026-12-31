package api

import (
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"keyfold/internal/vault"
)

func TestPrivateShares(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	token := login(t, ts, id)
	endpoint := "/api/v1/shares"
	t.Setenv("KEYFOLD_SHARES_HOST", "")
	if got := call(t, ts, "GET", endpoint, token, nil, nil); got != 404 {
		t.Fatalf("disabled: %d", got)
	}
	u, _ := url.Parse(ts.URL)
	t.Setenv("KEYFOLD_SHARES_HOST", u.Host)
	if got := call(t, ts, "GET", endpoint, "", nil, nil); got != 401 {
		t.Fatalf("unauthenticated: %d", got)
	}
	ciphertext, err := vault.WrapIdentity(id, "test-only")
	if err != nil {
		t.Fatal(err)
	}
	create := func() map[string]string {
		t.Helper()
		var share map[string]string
		if got := call(t, ts, "POST", endpoint, token, map[string]any{"ciphertext": ciphertext, "minutes": 10, "reads": 1}, &share); got != 201 || share["token"] == "" || share["id"] == "" {
			t.Fatalf("create: %d", got)
		}
		return share
	}
	open := func(row map[string]string) int {
		return call(t, ts, "POST", endpoint+"/open", "", map[string]string{"token": row["token"]}, nil)
	}
	row := create()
	var count atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if open(row) == http.StatusOK {
				count.Add(1)
			}
		})
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal("read limit not enforced")
	}
	row = create()
	if got := call(t, ts, "POST", endpoint+"/revoke", token, map[string]string{"id": row["id"]}, nil); got != 204 {
		t.Fatalf("revoke: %d", got)
	}
	if open(row) != 404 {
		t.Fatal("revoked share available")
	}
	row = create()
	now := s.now().Add(11 * time.Minute)
	s.now = func() time.Time { return now }
	if open(row) != 404 {
		t.Fatal("expired share available")
	}
}
