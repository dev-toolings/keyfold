package api

import (
	"bytes"
	"encoding/json"
	"keyfold/internal/vault"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSessionAgent(t *testing.T) {
	for _, tt := range []struct{ ua, brands, browser, platform string }{
		{"Mozilla/5.0 (Windows NT 10.0) Chrome/125 Safari/537.36 Edg/125", "", "Edge", "Windows"},
		{"Mozilla/5.0 (Linux; Android 14) Chrome/125 Mobile Safari/537.36", "", "Chrome", "Android"},
		{"Mozilla/5.0 (Linux; Android 14) Chrome/125 SamsungBrowser/24", "", "Samsung Internet", "Android"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS like Mac OS X) FxiOS/122 Mobile Safari/605", "", "Firefox", "iOS"},
		{"Mozilla/5.0 (iPad; CPU OS like Mac OS X) Version/17 Mobile Safari/605", "", "Safari", "iPadOS"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X) Chrome/125 Safari/537.36", `"Brave";v="125"`, "Brave", "macOS"},
		{"Mozilla/5.0 (X11; Linux x86_64) Chrome/125 Safari/537.36 OPR/109", "", "Opera", "Linux"},
		{"Go-http-client/1.1", "", "", ""},
		{"", "", "", ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("User-Agent", tt.ua)
		r.Header.Set("Sec-CH-UA", tt.brands)
		got := sessionAgent(r)
		if got.Browser != tt.browser || got.Platform != tt.platform {
			t.Errorf("got %q on %q, want %q on %q", got.Browser, got.Platform, tt.browser, tt.platform)
		}
	}
}

func TestDeviceInventoryAndRevocation(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	a, b := cookieLogin(t, ts, id), cookieLogin(t, ts, id)
	cli := login(t, ts, id)
	if call(t, ts, "GET", "/api/v1/sessions", "", nil, nil) != 401 {
		t.Fatal("expected authentication")
	}
	request := func(method, path string, data any) *httptest.ResponseRecorder {
		body, _ := json.Marshal(data)
		req := httptest.NewRequest(method, "http://localhost/api/v1/"+path, bytes.NewReader(body))
		req.AddCookie(a)
		req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; private-marker) Firefox/125.0")
		req.Header.Set(csrfHeader, "1")
		rec := httptest.NewRecorder()
		s.handler().ServeHTTP(rec, req)
		return rec
	}
	result := request("GET", "sessions", nil)
	var rows []struct {
		Current            bool
		Device, Client, ID string
		Browser, Platform  string
	}
	if result.Code != 200 || json.Unmarshal(result.Body.Bytes(), &rows) != nil || len(rows) != 3 {
		t.Fatalf("inventory status %d, rows %d", result.Code, len(rows))
	}
	for _, v := range []string{a.Value, b.Value, cli} {
		if strings.Contains(result.Body.String(), v) || strings.Contains(result.Body.String(), tokenHash(v)) {
			t.Fatal("inventory exposed credentials")
		}
	}
	var target string
	if strings.Contains(result.Body.String(), "private-marker") || strings.Contains(result.Body.String(), "125.0") {
		t.Fatal("inventory included raw user agent data")
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if len(row.ID) != 32 || seen[row.ID] {
			t.Fatal("invalid session id")
		}
		seen[row.ID] = true
		if row.Current {
			if row.Browser != "Firefox" || row.Platform != "Linux" {
				t.Fatal("missing current browser or platform")
			}
		} else if row.Browser != "" || row.Platform != "" {
			t.Fatal("attributed current labels to a different session")
		}
		if row.Client == "web" && !row.Current {
			target = row.Device
		}
	}
	if target == "" {
		t.Fatal("missing other browser")
	}
	if request("POST", "sessions/revoke", map[string]any{"device": target}).Code != 403 {
		t.Fatal("missing proof accepted")
	}
	revoke := func(device string, want int) {
		t.Helper()
		ch := request("POST", "sessions/challenge", map[string]any{"device": device})
		var c challengeResp
		if ch.Code != 200 || json.Unmarshal(ch.Body.Bytes(), &c) != nil {
			t.Fatalf("challenge %d", ch.Code)
		}
		answer, err := vault.Decrypt(c.Ciphertext, id)
		if err != nil {
			t.Fatal(err)
		}
		req := map[string]any{"device": device, "id": c.ID, "answer": answer}
		res := request("POST", "sessions/revoke", req)
		var out struct{ Revoked int }
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &out) != nil || out.Revoked != want {
			t.Fatalf("revoke status %d count %d want %d", res.Code, out.Revoked, want)
		}
		if request("POST", "sessions/revoke", req).Code != 403 {
			t.Fatal("replayed proof")
		}
	}
	revoke(target, 1)
	revoke(target, 0)
	if cookieCall(t, ts, http.MethodGet, "/api/v1/items", b, false, nil).StatusCode != 401 || call(t, ts, "GET", "/api/v1/items", cli, nil, nil) != 200 {
		t.Fatal("wrong session removed")
	}
	revoke("others", 1)
	if call(t, ts, "GET", "/api/v1/items", cli, nil, nil) != 401 || request("GET", "sessions", nil).Code != 200 {
		t.Fatal("wrong session retained")
	}
}
