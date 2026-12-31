package api

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
)

type oidcExchange func(*http.Request) (*http.Response, error)

func (fn oidcExchange) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestInteractiveOrganizationLogin(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "provider.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KEYFOLD_ORG_PUBLIC_KEY_FILE", path)
	t.Setenv("KEYFOLD_ORG_ISSUER", "https://identity.test")
	t.Setenv("KEYFOLD_ORG_AUDIENCE", "client")
	t.Setenv("KEYFOLD_ORG_AUTH_URL", "https://identity.test/auth")
	t.Setenv("KEYFOLD_ORG_TOKEN_URL", "https://identity.test/token")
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
	state, raw, err := f.loadDirectory()
	if err != nil {
		t.Fatal(err)
	}
	id := tokenHash("second")
	state.Members[id] = "member"
	state.Directory.Users[id] = directoryUser{ID: id, Active: true, ExternalID: "user"}
	if err = f.saveDirectory(state, raw, "provision", id, time.Now()); err != nil {
		t.Fatal(err)
	}
	s := newServer(member)
	s.family = f
	s.hosts = []string{"member.test"}
	const session = "synthetic-cookie"
	if err := member.AddSession(tokenHash(session), time.Now(), time.Now().Add(time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	var query url.Values
	mode := "ok"
	s.oidcTransport = oidcExchange(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://identity.test/token" || r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("code") != "synthetic-code" || oauth2.S256ChallengeFromVerifier(r.Form.Get("code_verifier")) != query.Get("code_challenge") {
			t.Fatal("unexpected code exchange")
		}
		if mode == "offline" {
			return nil, errors.New("provider outage")
		}
		sub, nonce := "user", query.Get("nonce")
		if mode == "subject" {
			sub = "different"
		}
		if mode == "nonce" {
			nonce = "different"
		}
		claims := jwt.MapClaims{"sub": sub, "nonce": nonce, "aud": "client", "iss": "https://identity.test", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix()}
		signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]string{"access_token": "synthetic", "id_token": signed})
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})
	h := s.handler()
	call := func(method, path string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://member.test/api/v1/"+path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		req.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s got %d expected %d", method, strings.Split(path, "?")[0], w.Code, want)
		}
		return w
	}
	c := &http.Cookie{Name: cookieName, Value: session}
	call("GET", "family", c, 403)
	login := func() (*http.Cookie, string) {
		t.Helper()
		out := call("POST", "oidc/start", c, 200)
		var start struct{ URL string }
		if json.Unmarshal(out.Body.Bytes(), &start) != nil {
			t.Fatal("missing authorization URL")
		}
		u, err := url.Parse(start.URL)
		if err != nil {
			t.Fatal(err)
		}
		query = u.Query()
		if query.Get("state") == "" || query.Get("nonce") == "" || query.Get("code_challenge_method") != "S256" || query.Get("redirect_uri") != "https://member.test/api/v1/oidc/callback" {
			t.Fatal("bad authorization request")
		}
		cookies := out.Result().Cookies()
		if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
			t.Fatal("missing transaction cookie")
		}
		return cookies[0], "oidc/callback?code=synthetic-code&state=" + url.QueryEscape(query.Get("state"))
	}
	for _, invalid := range []string{"offline", "subject", "nonce"} {
		mode = invalid
		ticket, callback := login()
		call("GET", callback, ticket, 303)
		call("GET", "family", c, 403)
	}
	mode = "ok"
	ticket, callback := login()
	call("GET", callback, nil, 303)
	call("GET", "family", c, 403)
	ticket, callback = login()
	if result := call("GET", callback, ticket, 303); result.Header().Get("Location") != "/personal/settings?section=family" {
		t.Fatal("login did not return to the family settings")
	}
	call("GET", "family", c, 200)
	if replay := call("GET", callback, ticket, 303); replay.Header().Get("Location") != "/personal/settings?organization=failed" {
		t.Fatal("state was reused")
	}
	state, raw, err = f.loadDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if !state.change(id, familyChange{Action: "leave"}, time.Now()) || f.saveDirectory(state, raw, "leave", id, time.Now()) != nil {
		t.Fatal("membership removal")
	}
	call("GET", "family", c, 403)
	state, raw, err = f.loadDirectory()
	if err != nil {
		t.Fatal(err)
	}
	state.Members[id] = "member"
	if err = f.saveDirectory(state, raw, "reenroll", id, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err = member.AddSession(tokenHash("another"), time.Now(), time.Now().Add(time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	call("GET", "family", &http.Cookie{Name: cookieName, Value: "another"}, 403)
	if err = member.DeleteSession(tokenHash(session)); err != nil {
		t.Fatal(err)
	}
	call("GET", "family", c, 401)
	if err = primary.AddSession(tokenHash(session), time.Now(), time.Now().Add(time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	owner := newServer(primary)
	owner.family = f
	owner.hosts = []string{"owner.test"}
	t.Setenv("KEYFOLD_ORG_PUBLIC_KEY_FILE", filepath.Join(t.TempDir(), "missing"))
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "https://owner.test/api/v1/family", nil)
	req.AddCookie(c)
	owner.handler().ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal("local owner fallback unavailable")
	}
	h = s.handler()
	call("GET", "family", &http.Cookie{Name: cookieName, Value: "another"}, 403)
}
