package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"keyfold/internal/vault"
)

// cookieLogin opens a web session and returns its cookie. The token must not
// be in the answer: the page never holds it.
func cookieLogin(t *testing.T, ts *httptest.Server, id age.Identity) *http.Cookie {
	t.Helper()
	resp := cookieSession(t, ts, id, "")
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != http.StatusOK || out["token"] != nil {
		t.Fatalf("cookie session: %d %v", resp.StatusCode, out)
	}
	for _, c := range resp.Cookies() {
		if c.Name == cookieName {
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.MaxAge != 7*24*3600 {
				t.Errorf("session cookie %+v: want HttpOnly, SameSite=Strict, 7 days", c)
			}
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

// cookieSession answers a challenge and asks for a cookie session with email.
func cookieSession(t *testing.T, ts *httptest.Server, id age.Identity, email string) *http.Response {
	t.Helper()
	var ch challengeResp
	call(t, ts, "POST", "/api/v1/challenge", "", nil, &ch)
	answer, err := vault.Decrypt(ch.Ciphertext, id)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"id": ch.ID, "answer": answer, "cookie": true, "email": email})
	resp, err := http.Post(ts.URL+"/api/v1/session", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// With an owner email, the web login checks it; kf's bearer login does not ask it.
func TestCookieSessionChecksTheOwnerEmail(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	s.ownerEmail = "owner@example.com"
	for email, want := range map[string]int{"": 403, "other@example.com": 403, " Owner@Example.com ": 200} {
		resp := cookieSession(t, ts, id, email)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("email %q: got %d, want %d", email, resp.StatusCode, want)
		}
	}
	if token := login(t, ts, id); token == "" {
		t.Error("a bearer login without email was refused")
	}
}

func cookieCall(t *testing.T, ts *httptest.Server, method, path string, c *http.Cookie, csrf bool, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(c)
	if csrf {
		req.Header.Set(csrfHeader, "1")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

// The web UI stays unlocked for 7 days, used or not, then must log in again.
func TestCookieSessionLastsSevenDaysWithoutIdleLimit(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	started := time.Unix(1_800_000_000, 0)
	clock := started
	s.now = func() time.Time { return clock }
	c := cookieLogin(t, ts, id)
	clock = started.Add(7*24*time.Hour - time.Minute) // a week without a request
	if code := cookieCall(t, ts, http.MethodGet, "/api/v1/items", c, false, nil).StatusCode; code != http.StatusOK {
		t.Fatalf("cookie session after 7 days less a minute idle: got %d, want 200", code)
	}
	clock = started.Add(7*24*time.Hour + time.Second)
	if code := cookieCall(t, ts, http.MethodGet, "/api/v1/items", c, false, nil).StatusCode; code != http.StatusUnauthorized {
		t.Fatalf("cookie session past 7 days: got %d, want 401", code)
	}
}

// A cookie goes with any request the browser sends, a cross-site one too: a
// state-changing request needs the header a page of another site cannot set.
func TestCookieSessionNeedsTheCSRFHeaderToChangeState(t *testing.T) {
	ts, _, id, _ := setupServer(t)
	c := cookieLogin(t, ts, id)
	ct, err := vault.Encrypt([]byte("fake-item"), id.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	item := map[string]any{"ciphertext": ct}
	path := "/api/v1/items/0000000000000000000000000000000a"
	if code := cookieCall(t, ts, http.MethodPut, path, c, false, item).StatusCode; code != http.StatusForbidden {
		t.Fatalf("PUT without %s: got %d, want 403", csrfHeader, code)
	}
	if code := cookieCall(t, ts, http.MethodPut, path, c, true, item).StatusCode; code/100 != 2 {
		t.Fatalf("PUT with %s: got %d, want 2xx", csrfHeader, code)
	}
	// A bearer token is never sent by the browser on its own: no header needed.
	token := login(t, ts, id)
	if code := call(t, ts, http.MethodPut, "/api/v1/items/0000000000000000000000000000000b", token, item, nil); code/100 != 2 {
		t.Fatalf("PUT with a bearer token: got %d, want 2xx", code)
	}
}

func TestLockClosesTheCookieSession(t *testing.T) {
	ts, _, id, _ := setupServer(t)
	c := cookieLogin(t, ts, id)
	resp := cookieCall(t, ts, http.MethodPost, "/api/v1/lock", c, true, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("lock: %d", resp.StatusCode)
	}
	cleared := false
	for _, rc := range resp.Cookies() {
		cleared = cleared || (rc.Name == cookieName && rc.MaxAge < 0)
	}
	if !cleared {
		t.Error("lock left the session cookie in the browser")
	}
	if code := cookieCall(t, ts, http.MethodGet, "/api/v1/items", c, false, nil).StatusCode; code != http.StatusUnauthorized {
		t.Fatalf("cookie after lock: got %d, want 401", code)
	}
}

// stateChangingRoutes are the routes a session reaches with a method other
// than GET. TestEveryStateChangingRouteNeedsTheCSRFHeader reads api.go to
// check this list is whole, so a new route cannot skip the check unnoticed.
var stateChangingRoutes = []string{
	"POST /api/v1/sessions/challenge", "POST /api/v1/sessions/revoke",
	"PUT /api/v1/items/{id}", "DELETE /api/v1/items/{id}",
	"POST /api/v1/items/{id}/trash", "POST /api/v1/trash/{id}/restore", "DELETE /api/v1/trash/{id}",
	"PUT /api/v1/blobs/{id}", "DELETE /api/v1/blobs/{id}",
	"POST /api/v1/lock", "PUT /api/v1/identity",
	"POST /api/v1/rekey", "POST /api/v1/rekey/finish",
	"POST /api/v1/totp/setup", "POST /api/v1/totp/enable", "POST /api/v1/totp/disable", "POST /api/v1/totp/recovery",
	"POST /api/v1/deposit-keys", "DELETE /api/v1/deposit-keys/{id}",
	"PUT /api/v1/deposit-keys/{id}/catalog", "DELETE /api/v1/deposits/{key}/{id}",
}

func TestEveryStateChangingRouteNeedsTheCSRFHeader(t *testing.T) {
	src, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, m := range regexp.MustCompile(`HandleFunc\("((?:POST|PUT|PATCH|DELETE) [^"]+)", s\.auth\(`).FindAllSubmatch(src, -1) {
		found = append(found, string(m[1]))
	}
	if !slices.Equal(found, stateChangingRoutes) {
		t.Fatalf("api.go routes %v\ndiffer from stateChangingRoutes %v: add the new route to the list", found, stateChangingRoutes)
	}

	ts, _, id, _ := setupServer(t)
	c := cookieLogin(t, ts, id)
	ids := strings.NewReplacer("{id}", "0000000000000000000000000000000a", "{key}", "0000000000000000000000000000000b")
	for _, route := range stateChangingRoutes {
		method, path, _ := strings.Cut(route, " ")
		resp := cookieCall(t, ts, method, ids.Replace(path), c, false, map[string]any{})
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s with the cookie and no %s: got %d, want 403", route, csrfHeader, resp.StatusCode)
		}
	}
	// None of them ran: the session is still open.
	if code := cookieCall(t, ts, http.MethodGet, "/api/v1/items", c, false, nil).StatusCode; code != http.StatusOK {
		t.Fatalf("session after the refused requests: got %d, want 200", code)
	}
}

// The cookie is Secure wherever the browser reaches the server through the
// TLS proxy, and only left plain on direct loopback http.
func TestSessionCookieIsSecureBehindTheProxy(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	s.hosts = []string{"vault.example"}
	for host, secure := range map[string]bool{"": false, "vault.example": true} {
		send := func(path string, body any, out any) *http.Response {
			b, _ := json.Marshal(body)
			req, _ := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			if host != "" {
				req.Host = host
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if out != nil {
				json.NewDecoder(resp.Body).Decode(out)
			}
			return resp
		}
		var ch challengeResp
		send("/api/v1/challenge", nil, &ch)
		answer, err := vault.Decrypt(ch.Ciphertext, id)
		if err != nil {
			t.Fatal(err)
		}
		resp := send("/api/v1/session", map[string]any{"id": ch.ID, "answer": answer, "cookie": true}, nil)
		cookies := resp.Cookies()
		if resp.StatusCode != http.StatusOK || len(cookies) != 1 {
			t.Fatalf("host %q: session %d, cookies %v", host, resp.StatusCode, cookies)
		}
		if cookies[0].Secure != secure {
			t.Errorf("host %q: Secure = %v, want %v", host, cookies[0].Secure, secure)
		}
	}
}

// The policy must never let a script run that the server did not serve as a
// file: no inline script, no eval, no other origin.
func TestContentSecurityPolicyBlocksInjectedScripts(t *testing.T) {
	directives := map[string]string{}
	for _, d := range strings.Split(contentSecurityPolicy, ";") {
		name, value, _ := strings.Cut(strings.TrimSpace(d), " ")
		directives[name] = value
	}
	script, ok := directives["script-src"]
	if !ok {
		script = directives["default-src"]
	}
	if script != "'self'" {
		t.Errorf("scripts allowed from %q, want 'self' only", script)
	}
	for _, d := range []string{"object-src", "base-uri", "frame-ancestors"} {
		if directives[d] != "'none'" {
			t.Errorf("%s = %q, want 'none'", d, directives[d])
		}
	}
}
