package api

import (
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestOneUseRecoveryCodes(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	now := time.Unix(1800000000, 0)
	s.now = func() time.Time { return now }
	token := login(t, ts, id)
	path := "/api/v1/totp/recovery"
	if call(t, ts, "POST", path, token, map[string]string{"code": "123456"}, nil) != 409 {
		t.Fatal("requires enabled TOTP")
	}
	secret := enableTOTP(t, ts, token, now)
	generate := func() []string {
		t.Helper()
		now = now.Add(30 * time.Second)
		otp, _ := totp.GenerateCode(secret, now)
		var out struct{ Codes []string }
		if call(t, ts, "POST", path, token, map[string]string{"code": otp}, &out) != 200 || len(out.Codes) != 10 {
			t.Fatal("missing recovery codes")
		}
		return out.Codes
	}
	old := generate()
	next := generate()
	for _, bad := range []string{old[1], strings.Repeat("a", 32)} {
		if getIdentity(t, ts, "", bad, nil) != 403 {
			t.Fatal("accepted invalid recovery code")
		}
	}
	results := make(chan int, 2)
	for range 2 {
		go func() { results <- getIdentity(t, ts, "", next[0], nil) }()
	}
	a, b := <-results, <-results
	if (a != 200 || b != 403) && (a != 403 || b != 200) {
		t.Fatalf("concurrent recovery: %d %d", a, b)
	}
	if call(t, ts, "GET", "/api/v1/items", "", nil, nil) != 401 {
		t.Fatal("recovery bypassed login")
	}
	if call(t, ts, "POST", path, token, map[string]string{"code": next[1]}, nil) != 403 {
		t.Fatal("recovery allowed regeneration")
	}
	if call(t, ts, "POST", "/api/v1/totp/disable", token, map[string]string{"code": next[1]}, nil) != 204 {
		t.Fatal("could not disable factor")
	}
}
