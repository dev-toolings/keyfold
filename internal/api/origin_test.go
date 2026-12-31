package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtensionOrigin(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	token := login(t, ts, id)
	c := cookieLogin(t, ts, id)
	const origin = "chrome-extension://abcdefghijklmnopabcdefghijklmnop"
	send := func(site, method, path string, bearer, cookie bool) (int, string) {
		req := httptest.NewRequest(method, "http://localhost/api/v1/"+path, nil)
		req.Header.Set("Origin", site)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		if bearer {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie {
			req.AddCookie(c)
			req.Header.Set(csrfHeader, "1")
		}
		if method == "OPTIONS" {
			req.Header.Set("Access-Control-Request-Method", "POST")
		}
		rec := httptest.NewRecorder()
		s.handler().ServeHTTP(rec, req)
		return rec.Code, rec.Header().Get("Access-Control-Allow-Origin")
	}
	if code, _ := send(origin, "POST", "challenge", false, false); code != 403 {
		t.Fatalf("default %d", code)
	}
	s.extensionOrigin = origin
	for _, tc := range []struct {
		site, method, path string
		bearer, cookie     bool
		want               int
	}{
		{origin, "OPTIONS", "session", false, false, 204},
		{origin, "GET", "items", true, false, 200},
		{origin, "GET", "items", false, false, 401},
		{origin, "POST", "challenge", false, false, 200},
		{origin, "POST", "lock", false, true, 403},
		{origin, "POST", "rekey", true, false, 403},
		{"chrome-extension://bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "POST", "challenge", false, false, 403},
		{"https://example.test", "POST", "challenge", false, false, 403},
	} {
		code, allow := send(tc.site, tc.method, tc.path, tc.bearer, tc.cookie)
		if code != tc.want || (code < 400 && allow != origin) || (tc.site != origin && allow != "") {
			t.Errorf("%s %s: %d %q", tc.method, tc.path, code, allow)
		}
	}
}

func TestExtensionOriginValidation(t *testing.T) {
	const firefox = "moz-extension://11111111-2222-4333-8444-555555555555"
	if !ValidExtensionOrigin(strings.Replace(firefox, "moz-extension", "safari-web-extension", 1)) {
		t.Fatal("missing Safari support")
	}
	if !ValidExtensionOrigin(firefox) {
		t.Fatal("missing Firefox support")
	}
	for _, bad := range []string{"*", "moz-extension://*", firefox + "/", "chrome-extension://example", "https://example.test"} {
		if ValidExtensionOrigin(bad) {
			t.Fatal("invalid extension origin accepted")
		}
	}
	s := newServer(newInitTestStore(t))
	s.extensionOrigin = firefox
	r := httptest.NewRequest("GET", "https://localhost/api/v1/status", nil)
	r.Header.Set("Origin", firefox)
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != firefox {
		t.Fatal("Firefox origin not returned")
	}
}

func TestOptInAliasProviders(t *testing.T) {
	t.Setenv("KEYFOLD_ALIAS_PROVIDERS", "simplelogin,https://invalid.test")
	r := httptest.NewRequest("GET", "https://localhost/api/v1/status", nil)
	w := httptest.NewRecorder()
	newServer(newInitTestStore(t)).handler().ServeHTTP(w, r)
	policy := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(policy, "https://app.simplelogin.io") || strings.Contains(policy, "invalid.test") || strings.Contains(policy, "app.addy.io") || !strings.Contains(w.Body.String(), `"aliasProviders":["simplelogin"]`) {
		t.Fatal("provider opt-in did not match CSP")
	}
}

func TestShareCapabilityIsHostSpecific(t *testing.T) {
	s := newServer(newInitTestStore(t))
	for _, host := range []string{"", "other.test", "LOCALHOST"} {
		t.Setenv("KEYFOLD_SHARES_HOST", host)
		req := httptest.NewRequest("GET", "https://localhost/api/v1/status", nil)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)
		if strings.Contains(w.Body.String(), `"shares":true`) != (host == "LOCALHOST") {
			t.Fatal("wrong share capability")
		}
	}
}
