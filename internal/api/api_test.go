package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/pquerna/otp/totp"

	"keyfold/internal/logger"
	"keyfold/internal/store"
	"keyfold/internal/vault"
	"keyfold/internal/version"
)

func init() { vault.ScryptWorkFactor = 10 }

// setup starts an initialized server and returns it with its identity and data dir.
func setup(t *testing.T) (*httptest.Server, vault.Identity, string) {
	t.Helper()
	ts, _, id, dir := setupServer(t)
	return ts, id, dir
}

// setupServer is setup, plus the server itself so a test can drive its clock.
func setupServer(t *testing.T) (*httptest.Server, *server, vault.Identity, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(st)
	ts := httptest.NewServer(s.handler())
	t.Cleanup(ts.Close)
	id, _ := vault.GenerateIdentity()
	wrapped, err := vault.WrapIdentity(id, "fake-master-123")
	if err != nil {
		t.Fatal(err)
	}
	if code := call(t, ts, "POST", "/api/v1/init", "", map[string]any{"identity": wrapped, "recipient": id.Recipient().String()}, nil); code != http.StatusCreated {
		t.Fatalf("init: %d", code)
	}
	return ts, s, id, dir
}

func call(t *testing.T, ts *httptest.Server, method, path, token string, in, out any) int {
	t.Helper()
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, ts.URL+path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func newInitTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func initTestRequest(t *testing.T, address, token string) (*http.Request, vault.Identity) {
	t.Helper()
	id, err := vault.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := vault.WrapIdentity(id, "fake-install-master-password")
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"identity": wrapped, "recipient": id.Recipient().String()})
	if err != nil {
		t.Fatal(err)
	}
	r := clientRequest(http.MethodPost, "/api/v1/init", address)
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("X-Install-Token", token)
	}
	return r, id
}

func TestNonLocalInitRequiresInstallToken(t *testing.T) {
	st := newInitTestStore(t)
	h := newServer(st).handler()
	r, _ := initTestRequest(t, "192.0.2.1", "")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("init without a token: got %d, want 403", w.Code)
	}
	var reply map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	if len(reply) != 1 {
		t.Error("the response must contain only the error field")
	}
	if !strings.Contains(reply["error"], "X-Install-Token") || !strings.Contains(reply["error"], "server log") {
		t.Error("the error must point to the header and the server log")
	}
	if st.Initialized() {
		t.Fatal("init without a token created the vault")
	}
}

func TestInstallTokenCreatesVaultOnce(t *testing.T) {
	st := newInitTestStore(t)
	s := newServer(st)
	h := s.handler()
	token := s.installToken
	r, owner := initTestRequest(t, "192.0.2.1", token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("init with the token: got %d, want 201", w.Code)
	}
	if s.installToken != "" {
		t.Fatal("the install token was retained after creation")
	}

	r, _ = initTestRequest(t, "192.0.2.2", token)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusConflict {
		t.Fatalf("init with a used token: got %d, want 409", w.Code)
	}
	wrapped, recipient, err := st.Identity()
	if err != nil {
		t.Fatal(err)
	}
	id, err := vault.UnwrapIdentity(wrapped, "fake-install-master-password")
	if err != nil {
		t.Fatal(err)
	}
	if id.String() != owner.String() || recipient != owner.Recipient().String() {
		t.Fatal("the vault identity or recipient does not belong to the first caller")
	}
}

func TestInitWithDirectorySyncError(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(st)
	h := s.handler()
	token := s.installToken
	syncErr := &os.PathError{Op: "sync", Path: dir, Err: fs.ErrPermission}

	s.initStore = func([]byte, string) error { return syncErr }
	r, _ := initTestRequest(t, "192.0.2.1", token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusInternalServerError || st.Initialized() || s.installToken != token {
		t.Fatalf("init error before identity write: got %d, want 500 with the vault uninitialized and the token retained", w.Code)
	}

	s.initStore = func(identity []byte, recipient string) error {
		if err := st.Init(identity, recipient); err != nil {
			return err
		}
		return syncErr
	}
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(logger.New("production", &log))
	t.Cleanup(func() { slog.SetDefault(previous) })

	r, owner := initTestRequest(t, "192.0.2.1", token)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated || !st.Initialized() || s.installToken != "" {
		t.Fatalf("init error after identity write: got %d, want 201 with the vault initialized and the token consumed", w.Code)
	}
	if !strings.Contains(log.String(), `"msg":"internal error"`) || !strings.Contains(log.String(), syncErr.Error()) {
		t.Fatal("the directory sync failure was not logged as an internal error")
	}
	wrapped, recipient, err := st.Identity()
	if err != nil {
		t.Fatal(err)
	}
	id, err := vault.UnwrapIdentity(wrapped, "fake-install-master-password")
	if err != nil {
		t.Fatal(err)
	}
	if id.String() != owner.String() || recipient != owner.Recipient().String() {
		t.Fatal("the vault identity or recipient does not belong to the successful caller")
	}
}

func TestWrongInstallTokenDoesNotConsumeIt(t *testing.T) {
	s := newServer(newInitTestStore(t))
	h := s.handler()
	token := s.installToken
	wrong := strings.Repeat("x", len(token))
	r, _ := initTestRequest(t, "192.0.2.1", wrong)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("init with a wrong token: got %d, want 403", w.Code)
	}
	if strings.Contains(w.Body.String(), token) || strings.Contains(w.Body.String(), wrong) {
		t.Fatal("the error includes an install token")
	}

	r, _ = initTestRequest(t, "192.0.2.1", token)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("init with the right token after a wrong one: got %d, want 201", w.Code)
	}
}

func TestLocalInitNeedsNoInstallToken(t *testing.T) {
	s := newServer(newInitTestStore(t))
	r, _ := initTestRequest(t, "", "")
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("local init without a token: got %d, want 201", w.Code)
	}
	if s.installToken != "" {
		t.Fatal("the install token was retained after local creation")
	}
}

func TestInstallTokenOnlyLoggedAtStartup(t *testing.T) {
	for _, face := range []struct{ env, pattern string }{
		{"production", `"installToken":"([0-9a-f]{32,})"`},
		{"development", `installToken=([0-9a-f]{32,})`},
	} {
		t.Run(face.env, func(t *testing.T) {
			var log bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(logger.New(face.env, &log))
			t.Cleanup(func() { slog.SetDefault(previous) })

			st := newInitTestStore(t)
			h := New(st, Options{})
			startup := log.String()
			match := regexp.MustCompile(face.pattern).FindStringSubmatch(startup)
			if len(match) != 2 || strings.Count(startup, "\n") != 1 || !strings.Contains(startup, "create the vault") {
				t.Fatal("startup must log one readable install token and its purpose")
			}
			token := match[1]
			log.Reset()

			r, _ := initTestRequest(t, "192.0.2.1", token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusCreated {
				t.Fatalf("init with the logged token: got %d, want 201", w.Code)
			}
			if !strings.Contains(log.String(), "/api/v1/init") || strings.Contains(log.String(), token) {
				t.Fatal("init must have an access line without the install token")
			}
			log.Reset()

			New(st, Options{})
			if log.Len() != 0 {
				t.Fatal("startup of an existing vault logged an install message")
			}
		})
	}
}

type challengeResp struct {
	ID         string `json:"id"`
	Ciphertext []byte `json:"ciphertext"`
}

func login(t *testing.T, ts *httptest.Server, id age.Identity) string {
	t.Helper()
	var ch challengeResp
	call(t, ts, "POST", "/api/v1/challenge", "", nil, &ch)
	answer, err := vault.Decrypt(ch.Ciphertext, id)
	if err != nil {
		t.Fatal(err)
	}
	var s struct{ Token string }
	if code := call(t, ts, "POST", "/api/v1/session", "", map[string]any{"id": ch.ID, "answer": answer}, &s); code != http.StatusOK {
		t.Fatalf("session: %d", code)
	}
	return s.Token
}

// Vaults made before hybrid keys keep their X25519 identity: they must still
// be created and opened.
func TestX25519VaultLogsIn(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(newServer(st).handler())
	t.Cleanup(ts.Close)
	x, _ := age.GenerateX25519Identity()
	id, err := vault.ParseIdentity(x.String())
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := vault.WrapIdentity(id, "fake-master-123")
	if err != nil {
		t.Fatal(err)
	}
	if code := call(t, ts, "POST", "/api/v1/init", "", map[string]any{"identity": wrapped, "recipient": x.Recipient().String()}, nil); code != http.StatusCreated {
		t.Fatalf("init: %d", code)
	}
	if login(t, ts, id) == "" {
		t.Fatal("no session token")
	}
}

// The hybrid identity could not read a file encrypted to X25519.
func TestHybridVaultRefusesX25519Files(t *testing.T) {
	ts, id, _ := setup(t)
	token := login(t, ts, id)
	x, _ := age.GenerateX25519Identity()
	old, _ := vault.Encrypt([]byte("fake"), x.Recipient())
	pq, _ := vault.Encrypt([]byte("fake"), id.Recipient())
	item := "/api/v1/items/0123456789abcdef0123456789abcdef"
	if code := call(t, ts, "PUT", item, token, map[string]any{"ciphertext": old}, nil); code != http.StatusConflict {
		t.Errorf("X25519 item: %d, want 409", code)
	}
	if code := call(t, ts, "PUT", item, token, map[string]any{"ciphertext": pq}, nil); code != http.StatusNoContent {
		t.Errorf("hybrid item: %d, want 204", code)
	}
	req, _ := http.NewRequest("PUT", ts.URL+"/api/v1/blobs/0123456789abcdef0123456789abcdef", bytes.NewReader(old))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("X25519 attachment: %d, want 409", resp.StatusCode)
	}
}

func TestNoPlaintextOnDisk(t *testing.T) {
	ts, id, dir := setup(t)
	token := login(t, ts, id)
	fakes := []vault.Item{
		{V: vault.ItemVersion, Name: "fake-name-alpha", Kind: "login", Value: "fake-passphrase-123", Note: "fake-note-xyz", Username: "fake-user-xyz"},
		{V: vault.ItemVersion, Name: "fake-name-beta", Kind: "ssh-passphrase", Value: "fake-passphrase-456"},
	}
	for i, it := range fakes {
		ct, err := vault.EncryptItem(it, id.Recipient())
		if err != nil {
			t.Fatal(err)
		}
		path := "/api/v1/items/" + []string{"00000000000000000000000000000001", "00000000000000000000000000000002"}[i]
		if code := call(t, ts, "PUT", path, token, map[string]any{"ciphertext": ct}, nil); code != http.StatusNoContent {
			t.Fatalf("put: %d", code)
		}
	}
	var listed []store.Entry
	call(t, ts, "GET", "/api/v1/items", token, nil, &listed)
	if len(listed) != 2 {
		t.Fatalf("listed %d items, want 2", len(listed))
	}

	needles := []string{"fake-name-alpha", "fake-name-beta", "fake-passphrase-123", "fake-passphrase-456", "fake-note-xyz", "fake-user-xyz", "fake-master-123"}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range needles {
			if bytes.Contains(data, []byte(n)) {
				t.Errorf("%s contains %q", path, n)
			}
		}
		return nil
	})
}

func TestNoTokenGets401(t *testing.T) {
	ts, _, _ := setup(t)
	for _, token := range []string{"", "0000000000000000000000000000000000000000000000000000000000000000"} {
		if code := call(t, ts, "GET", "/api/v1/items", token, nil, nil); code != http.StatusUnauthorized {
			t.Errorf("token %q: got %d, want 401", token, code)
		}
	}
}

func TestWrongAnswerGetsNoToken(t *testing.T) {
	ts, _, _ := setup(t)
	var ch challengeResp
	call(t, ts, "POST", "/api/v1/challenge", "", nil, &ch)
	var s struct{ Token string }
	code := call(t, ts, "POST", "/api/v1/session", "", map[string]any{"id": ch.ID, "answer": make([]byte, 32)}, &s)
	if code != http.StatusUnauthorized || s.Token != "" {
		t.Fatalf("got %d and token %q, want 401 and no token", code, s.Token)
	}
}

func TestForeignHostAndCrossSiteWriteGet403(t *testing.T) {
	ts, _, _ := setup(t)
	rebind, _ := http.NewRequest("GET", ts.URL+"/api/v1/identity", nil)
	rebind.Host = "evil.example"
	crossSite, _ := http.NewRequest("POST", ts.URL+"/api/v1/challenge", nil)
	crossSite.Header.Set("Origin", "http://evil.example")
	for name, req := range map[string]*http.Request{"foreign host": rebind, "cross-site write": crossSite} {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: got %d, want 403", name, resp.StatusCode)
		}
	}
}

// getIdentity fetches the encrypted identity with an optional session and TOTP code.
func getIdentity(t *testing.T, ts *httptest.Server, token, code string, out any) int {
	t.Helper()
	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/identity", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if code != "" {
		req.Header.Set("X-TOTP-Code", code)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

// enableTOTP turns the second factor on at the given time and returns its secret.
func enableTOTP(t *testing.T, ts *httptest.Server, token string, at time.Time) string {
	t.Helper()
	var setup struct{ Secret string }
	if code := call(t, ts, "POST", "/api/v1/totp/setup", token, nil, &setup); code != http.StatusOK || setup.Secret == "" {
		t.Fatalf("setup: %d", code)
	}
	if code := getIdentity(t, ts, "", "", nil); code != http.StatusOK {
		t.Fatalf("a pending TOTP is enforced: %d", code)
	}
	otp, _ := totp.GenerateCode(setup.Secret, at)
	if code := call(t, ts, "POST", "/api/v1/totp/enable", token, map[string]string{"code": otp}, nil); code != http.StatusNoContent {
		t.Fatalf("enable: %d", code)
	}
	return setup.Secret
}

func TestNonLocalIdentityRequiresTOTPEnabled(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	token := login(t, ts, id)
	h := s.handler()
	for _, tc := range []struct{ name, token string }{
		{"without a session", ""},
		{"with a live session", token},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := clientRequest(http.MethodGet, "/api/v1/identity", "192.0.2.1")
			if tc.token != "" {
				r.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusForbidden {
				t.Fatalf("identity with TOTP disabled: got %d, want 403", w.Code)
			}
			var reply map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			if len(reply) != 1 || reply["error"] != "Enable the second factor on the server machine first" {
				t.Fatal("the response must contain only the error directing the owner to enable the second factor on the server machine")
			}
		})
	}
}

func TestLocalIdentityWithoutTOTP(t *testing.T) {
	ts, _, _ := setup(t)
	if code := getIdentity(t, ts, "", "", nil); code != http.StatusOK {
		t.Fatalf("local identity with TOTP disabled: got %d, want 200", code)
	}
}

func TestNonLocalIdentityWithValidTOTP(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	clock := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return clock }
	secret := enableTOTP(t, ts, login(t, ts, id), clock)
	clock = clock.Add(totpPeriod * time.Second)
	code, err := totp.GenerateCode(secret, clock)
	if err != nil {
		t.Fatal(err)
	}
	r := clientRequest(http.MethodGet, "/api/v1/identity", "192.0.2.1")
	r.Header.Set(totpHeader, code)
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("non-local identity with a valid code: got %d, want 200", w.Code)
	}
}

// A deployment restarts the server: an unlocked client must stay unlocked.
func TestSessionSurvivesARestart(t *testing.T) {
	ts, s, id, dir := setupServer(t)
	token := login(t, ts, id)
	ts.Close()
	if err := s.store.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	restarted := httptest.NewServer(newServer(st).handler())
	t.Cleanup(restarted.Close)
	if code := call(t, restarted, http.MethodGet, "/api/v1/items", token, nil, nil); code != http.StatusOK {
		t.Fatalf("session after a restart: got %d, want 200", code)
	}
	db, err := os.ReadFile(filepath.Join(dir, "keyfold.db"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(db, []byte(token)) {
		t.Fatal("the database holds the session token in clear")
	}
}

func TestSessionMaximumLifetime(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	started := time.Unix(1_800_000_000, 0)
	clock := started
	s.now = func() time.Time { return clock }
	old := login(t, ts, id)
	for elapsed := 10 * time.Minute; elapsed < 12*time.Hour; elapsed += 10 * time.Minute {
		clock = started.Add(elapsed)
		if code := call(t, ts, http.MethodGet, "/api/v1/items", old, nil, nil); code != http.StatusOK {
			t.Fatalf("active session after %s: got %d, want 200", elapsed, code)
		}
	}
	young := login(t, ts, id)
	clock = started.Add(12*time.Hour + time.Second)
	if code := call(t, ts, http.MethodGet, "/api/v1/items", old, nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("active session past 12 hours: got %d, want 401", code)
	}
	if n, err := s.store.SessionCount(); err != nil || n != 1 {
		t.Fatalf("%d sessions stored (%v), want only the younger one: the expired session was retained", n, err)
	}
	if code := call(t, ts, http.MethodGet, "/api/v1/items", young, nil, nil); code != http.StatusOK {
		t.Fatalf("younger session: got %d, want 200", code)
	}
}

func TestTOTPGatesIdentity(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	clock := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return clock }
	token := login(t, ts, id)
	secret := enableTOTP(t, ts, token, clock)
	clock = clock.Add(30 * time.Second)
	good, _ := totp.GenerateCode(secret, clock)

	if code := getIdentity(t, ts, "", "", nil); code != http.StatusForbidden {
		t.Errorf("no code: got %d, want 403", code)
	}
	if code := getIdentity(t, ts, "", "000000", nil); code != http.StatusForbidden {
		t.Errorf("wrong code: got %d, want 403", code)
	}
	if code := getIdentity(t, ts, "", good, nil); code != http.StatusOK {
		t.Errorf("good code: got %d, want 200", code)
	}
	if code := getIdentity(t, ts, "", good, nil); code != http.StatusForbidden {
		t.Errorf("replayed code: got %d, want 403", code)
	}
	if code := getIdentity(t, ts, token, "", nil); code != http.StatusOK {
		t.Errorf("live session: got %d, want 200", code)
	}
	// A wrong code on a password change must not end the session (403, not 401).
	if code := call(t, ts, "PUT", "/api/v1/identity", token, map[string]any{"identity": []byte(ageHeader + "x")}, nil); code != http.StatusForbidden {
		t.Errorf("password change without code: got %d, want 403", code)
	}
	if code := call(t, ts, "GET", "/api/v1/items", token, nil, nil); code != http.StatusOK {
		t.Errorf("session ended by a wrong code: %d", code)
	}
}

func TestTOTPLockout(t *testing.T) {
	const clientB = "192.0.2.2"
	for _, c := range []struct{ name, clientA string }{
		{"proxied", "192.0.2.1"},
		{"direct loopback", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts, s, id, _ := setupServer(t)
			clock := time.Unix(1_800_000_000, 0)
			s.now = func() time.Time { return clock }
			secret := enableTOTP(t, ts, login(t, ts, id), clock)
			clock = clock.Add(totpPeriod * time.Second)
			handler := s.handler()
			get := func(address, code string) int {
				r := clientRequest(http.MethodGet, "/api/v1/identity", address)
				r.Header.Set(totpHeader, code)
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				return w.Code
			}
			for i := range totpMaxFailures {
				if code := get(c.clientA, "wrong"); code != http.StatusForbidden {
					t.Fatalf("client A wrong code %d: got %d, want 403", i+1, code)
				}
			}
			good, _ := totp.GenerateCode(secret, clock)
			if code := get(clientB, good); code != http.StatusOK {
				t.Fatalf("client B: got %d, want 200", code)
			}
			if code := get(c.clientA, good); code != http.StatusTooManyRequests {
				t.Fatalf("client A: got %d, want 429", code)
			}
			if code := get("192.0.2.3", good); code != http.StatusForbidden {
				t.Fatalf("client C replay: got %d, want 403", code)
			}
			clock = clock.Add(totpLockout)
			good, _ = totp.GenerateCode(secret, clock)
			if code := get(c.clientA, good); code != http.StatusOK {
				t.Fatalf("client A after the lockout: got %d, want 200", code)
			}
		})
	}
}

func clientRequest(method, path, address string) *http.Request {
	r := httptest.NewRequest(method, "http://localhost"+path, nil)
	r.RemoteAddr = "127.0.0.1:1234"
	if address != "" {
		r.Header.Set("X-Forwarded-For", address)
	}
	return r
}

const clientLimitTestSecret = "JBSWY3DPEHPK3PXP"

func newClientLimitTestServer(t *testing.T) *server {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Init([]byte(ageHeader+"test identity"), "test recipient"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetTOTP(store.TOTP{Secret: clientLimitTestSecret, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	return newServer(st)
}

func TestClientLockoutSurvivesTablePressure(t *testing.T) {
	s := newClientLimitTestServer(t)
	clock := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return clock }
	status := s.limitCalls(s.status)
	for i := 1; i <= maxClients; i++ {
		w := httptest.NewRecorder()
		status(w, clientRequest(http.MethodGet, "/api/v1/status", fmt.Sprintf("2001:db8::%x", i)))
		if w.Code != http.StatusOK {
			t.Fatalf("fill client %d: got %d, want 200", i, w.Code)
		}
	}
	r := clientRequest(http.MethodGet, "/api/v1/identity", "2001:db8::1")
	r.Header.Set(totpHeader, "wrong")
	for i := range totpMaxFailures {
		w := httptest.NewRecorder()
		s.identity(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("wrong code %d: got %d, want 403", i+1, w.Code)
		}
	}
	for i := maxClients + 1; i <= 2*maxClients; i++ {
		clock = clock.Add(time.Millisecond)
		status(httptest.NewRecorder(), clientRequest(http.MethodGet, "/api/v1/status", fmt.Sprintf("2001:db8::%x", i)))
	}
	good, err := totp.GenerateCode(clientLimitTestSecret, clock)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set(totpHeader, good)
	w := httptest.NewRecorder()
	s.identity(w, r)
	if w.Code != http.StatusTooManyRequests || !bytes.Contains(w.Body.Bytes(), []byte("too many wrong TOTP codes")) {
		t.Fatalf("locked client after table pressure: got %d %s, want TOTP lockout", w.Code, w.Body)
	}
}

func TestClientCallLimit(t *testing.T) {
	_, s, _, _ := setupServer(t)
	if err := s.store.SetTOTP(store.TOTP{Secret: clientLimitTestSecret, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	clock := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return clock }
	handler := s.handler()
	call := func(method, path, address string) *httptest.ResponseRecorder {
		t.Helper()
		r := clientRequest(method, "/api/v1/"+path, address)
		if path == "identity" {
			code, err := totp.GenerateCode(clientLimitTestSecret, clock)
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set(totpHeader, code)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	const clientA, clientB = "192.0.2.1", "192.0.2.2"
	for i := range maxCallsPerMinute {
		if w := call("POST", "challenge", clientA); w.Code != http.StatusOK {
			t.Fatalf("client A challenge %d: got %d, want 200", i+1, w.Code)
		}
	}
	for _, route := range []struct{ method, path string }{
		{"POST", "challenge"}, {"GET", "identity"}, {"GET", "status"}, {"POST", "init"}, {"POST", "session"},
	} {
		w := call(route.method, route.path, clientA)
		if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "60" {
			t.Errorf("client A %s: got %d with Retry-After %q, want 429 with 60", route.path, w.Code, w.Header().Get("Retry-After"))
		}
		var body struct{ Error string }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error == "" {
			t.Errorf("client A %s: want a JSON error, got %s", route.path, w.Body)
		}
	}
	if w := call("POST", "challenge", clientB); w.Code != http.StatusOK {
		t.Errorf("client B challenge: got %d, want 200", w.Code)
	}
	if w := call("GET", "identity", clientB); w.Code != http.StatusOK {
		t.Errorf("client B identity: got %d, want 200", w.Code)
	}
	clock = clock.Add(time.Minute - time.Millisecond)
	if w := call("GET", "identity", clientA); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" {
		t.Errorf("before reset: got %d with Retry-After %q, want 429 with 1", w.Code, w.Header().Get("Retry-After"))
	}
	clock = clock.Add(time.Millisecond)
	if w := call("GET", "identity", clientA); w.Code != http.StatusOK {
		t.Errorf("after reset: got %d, want 200", w.Code)
	}
}

func TestClientTableBound(t *testing.T) {
	s := newClientLimitTestServer(t)
	clock := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return clock }
	status := s.limitCalls(s.status)
	call := func(address string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		status(w, clientRequest(http.MethodGet, "/api/v1/status", address))
		return w
	}
	proxy := clientRequest(http.MethodGet, "/api/v1/identity", "")
	proxy.Header.Set("X-Forwarded-Proto", "https")
	proxy.Header.Set(totpHeader, "wrong")
	for i := range totpMaxFailures {
		w := httptest.NewRecorder()
		s.identity(w, proxy)
		if w.Code != http.StatusForbidden {
			t.Fatalf("proxy wrong code %d: got %d, want 403", i+1, w.Code)
		}
	}
	for i := 1; i < maxClients; i++ {
		if w := call(fmt.Sprintf("2001:db8::%x", i)); w.Code != http.StatusOK {
			t.Fatalf("fill client %d: got %d, want 200", i, w.Code)
		}
	}
	const newcomer = "192.0.2.1"
	callResult := call(newcomer)
	totpResult := httptest.NewRecorder()
	// Call the identity handler directly to reach TOTP admission.
	s.identity(totpResult, clientRequest(http.MethodGet, "/api/v1/identity", newcomer))
	for _, result := range []struct {
		name string
		w    *httptest.ResponseRecorder
	}{{"call limit", callResult}, {"TOTP", totpResult}} {
		if got, retry := result.w.Code, result.w.Header().Get("Retry-After"); got != http.StatusTooManyRequests || retry != "60" {
			t.Errorf("new client at %s: got %d with Retry-After %q, want 429 with 60", result.name, got, retry)
		}
		var body struct{ Error string }
		if err := json.Unmarshal(result.w.Body.Bytes(), &body); err != nil || body.Error == "" {
			t.Errorf("new client at %s: want a JSON error, got %s", result.name, result.w.Body)
		}
	}
	if w := call("2001:db8::1"); w.Code != http.StatusOK {
		t.Errorf("existing client: got %d, want 200", w.Code)
	}
	good, err := totp.GenerateCode(clientLimitTestSecret, clock)
	if err != nil {
		t.Fatal(err)
	}
	proxy.Header.Set(totpHeader, good)
	w := httptest.NewRecorder()
	s.identity(w, proxy)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("locked proxy with good code: got %d, want 429", w.Code)
	}
	local := clientRequest(http.MethodGet, "/api/v1/identity", "")
	local.Header.Set(totpHeader, good)
	w = httptest.NewRecorder()
	s.limitCalls(s.identity)(w, local)
	if w.Code != http.StatusOK {
		t.Errorf("local with good code: got %d, want 200", w.Code)
	}
	if len(s.clients) != maxClients || s.clients[newcomer] != nil {
		t.Fatalf("want %d remote clients and no newcomer, got %d clients", maxClients, len(s.clients))
	}
	clock = clock.Add(time.Minute)
	if w := call(newcomer); w.Code != http.StatusOK {
		t.Errorf("new client after call windows expire: got %d, want 200", w.Code)
	}
	if len(s.clients) != 2 || s.clients[newcomer] == nil || s.clients["127.0.0.1"] == nil {
		t.Fatalf("want only the newcomer and locked proxy, got %d clients", len(s.clients))
	}
}

func TestClientFailuresExpire(t *testing.T) {
	s := newClientLimitTestServer(t)
	clock := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return clock }
	const clientA, clientB, newcomer = "192.0.2.1", "192.0.2.2", "192.0.2.3"
	check := func(address, code string) int {
		r := clientRequest(http.MethodGet, "/api/v1/identity", address)
		r.Header.Set(totpHeader, code)
		w := httptest.NewRecorder()
		s.identity(w, r)
		return w.Code
	}
	for i := 1; i < totpMaxFailures; i++ {
		if got := check(clientA, "wrong"); got != http.StatusForbidden {
			t.Fatalf("client A wrong code %d: got %d, want 403", i, got)
		}
	}
	if got := check(clientB, "wrong"); got != http.StatusForbidden {
		t.Fatalf("client B wrong code: got %d, want 403", got)
	}
	clock = clock.Add(totpLockout - time.Millisecond)
	for i := range maxClients - 2 {
		s.clients[fmt.Sprintf("2001:db8::%x", i+1)] = &clientState{windowEnd: clock.Add(time.Minute)}
	}
	status := s.limitCalls(s.status)
	r := clientRequest(http.MethodGet, "/api/v1/status", newcomer)
	w := httptest.NewRecorder()
	status(w, r)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" {
		t.Fatalf("new client before failures expire: got %d with Retry-After %q, want 429 with 1", w.Code, w.Header().Get("Retry-After"))
	}
	clock = clock.Add(time.Millisecond)
	for i := 1; i < totpMaxFailures; i++ {
		if got := check(clientA, "wrong"); got != http.StatusForbidden {
			t.Fatalf("client A wrong code %d after expiry: got %d, want 403", i, got)
		}
	}
	good, err := totp.GenerateCode(clientLimitTestSecret, clock)
	if err != nil {
		t.Fatal(err)
	}
	if got := check(clientA, good); got != http.StatusOK {
		t.Fatalf("client A good code after expiry: got %d, want 200", got)
	}
	w = httptest.NewRecorder()
	status(w, r)
	if w.Code != http.StatusOK || s.clients[clientB] != nil {
		t.Fatalf("new client after failures expire: got %d, client B retained: %t", w.Code, s.clients[clientB] != nil)
	}
}

func TestDisableTOTP(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	clock := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return clock }
	token := login(t, ts, id)
	secret := enableTOTP(t, ts, token, clock)
	clock = clock.Add(30 * time.Second)
	good, _ := totp.GenerateCode(secret, clock)
	if code := call(t, ts, "POST", "/api/v1/totp/disable", token, map[string]string{"code": good}, nil); code != http.StatusNoContent {
		t.Fatalf("disable: %d", code)
	}
	if code := getIdentity(t, ts, "", "", nil); code != http.StatusOK {
		t.Fatalf("identity after disable: got %d, want 200", code)
	}
}

func TestChangePasswordKeepsItems(t *testing.T) {
	ts, id, _ := setup(t)
	token := login(t, ts, id)
	ct, err := vault.EncryptItem(vault.Item{V: vault.ItemVersion, Name: "fake-name", Kind: "token", Value: "fake-value-123"}, id.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	call(t, ts, "PUT", "/api/v1/items/00000000000000000000000000000001", token, map[string]any{"ciphertext": ct}, nil)

	var before struct{ Identity []byte }
	getIdentity(t, ts, token, "", &before)
	current, err := vault.UnwrapIdentity(before.Identity, "fake-master-123")
	if err != nil {
		t.Fatal(err)
	}
	rewrapped, err := vault.WrapIdentity(current, "fake-new-master-456")
	if err != nil {
		t.Fatal(err)
	}
	if code := call(t, ts, "PUT", "/api/v1/identity", token, map[string]any{"identity": rewrapped}, nil); code != http.StatusNoContent {
		t.Fatalf("change password: %d", code)
	}

	var after struct{ Identity []byte }
	getIdentity(t, ts, token, "", &after)
	if _, err := vault.UnwrapIdentity(after.Identity, "fake-master-123"); err == nil {
		t.Error("the old master password still opens the vault")
	}
	opened, err := vault.UnwrapIdentity(after.Identity, "fake-new-master-456")
	if err != nil {
		t.Fatal(err)
	}
	var listed []store.Entry
	call(t, ts, "GET", "/api/v1/items", token, nil, &listed)
	if len(listed) != 1 {
		t.Fatalf("listed %d items", len(listed))
	}
	if it, err := vault.DecryptItem(listed[0].Ciphertext, opened); err != nil || it.Value != "fake-value-123" {
		t.Fatalf("item unreadable after the change: %v", err)
	}
}

func TestPutIfMatch(t *testing.T) {
	ts, id, _ := setup(t)
	token := login(t, ts, id)
	path := "/api/v1/items/00000000000000000000000000000001"
	put := func(value, ifMatch string) int {
		t.Helper()
		ct, err := vault.EncryptItem(vault.Item{V: vault.ItemVersion, Name: "fake-name", Kind: "token", Value: value}, id.Recipient())
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]any{"ciphertext": ct})
		req, _ := http.NewRequest("PUT", ts.URL+path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+token)
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	etag := func() string {
		t.Helper()
		var listed []store.Entry
		call(t, ts, "GET", "/api/v1/items", token, nil, &listed)
		return listed[0].ETag
	}

	if code := put("fake-value-1", "deadbeef"); code != http.StatusPreconditionFailed {
		t.Fatalf("If-Match on a missing item: %d, want 412", code)
	}
	if code := put("fake-value-1", ""); code != http.StatusNoContent {
		t.Fatalf("create: %d", code)
	}
	first := etag()
	if code := put("fake-value-2", first); code != http.StatusNoContent {
		t.Fatalf("update with the current ETag: %d", code)
	}
	if code := put("fake-value-3", first); code != http.StatusPreconditionFailed {
		t.Fatalf("update with a stale ETag: %d, want 412", code)
	}

	del := func(ifMatch string) int {
		t.Helper()
		req, _ := http.NewRequest("DELETE", ts.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("If-Match", ifMatch)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := del(first); code != http.StatusPreconditionFailed {
		t.Fatalf("delete with a stale ETag: %d, want 412", code)
	}
	if code := del(etag()); code != http.StatusNoContent {
		t.Fatalf("delete with the current ETag: %d", code)
	}
}

func TestChallengeFloodDoesNotLockOut(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	for range maxChallenges * 2 {
		now = now.Add(time.Millisecond)
		if code := call(t, ts, "POST", "/api/v1/challenge", "", nil, nil); code != http.StatusOK {
			t.Fatalf("challenge: %d", code)
		}
	}
	s.mu.Lock()
	pending := len(s.challenges)
	s.mu.Unlock()
	if pending != maxChallenges {
		t.Fatalf("%d pending challenges, want %d", pending, maxChallenges)
	}
	login(t, ts, id) // the owner still gets in
}

// rawCall sends body as is, for attachments.
func rawCall(t *testing.T, ts *httptest.Server, method, path, token string, body []byte) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func TestBlobOverOneMiB(t *testing.T) {
	ts, s, id, _ := setupServer(t)
	token := login(t, ts, id)
	plain := bytes.Repeat([]byte("fake-attachment "), 200_000) // 3.2 MB, past the 1 MiB item limit
	ct, err := vault.Encrypt(plain, id.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/blobs/00000000000000000000000000000009"
	if code, _ := rawCall(t, ts, "PUT", path, "", ct); code != http.StatusUnauthorized {
		t.Fatalf("put without a session: %d", code)
	}
	if code, _ := rawCall(t, ts, "PUT", path, token, []byte("fake-plaintext")); code != http.StatusBadRequest {
		t.Fatalf("put of a non-age body: %d", code)
	}
	if code, out := rawCall(t, ts, "PUT", path, token, ct); code != http.StatusNoContent {
		t.Fatalf("put: %d %s", code, out)
	}
	code, got := rawCall(t, ts, "GET", path, token, nil)
	if code != http.StatusOK || !bytes.Equal(got, ct) {
		t.Fatalf("get: %d, %d bytes, want %d", code, len(got), len(ct))
	}

	s.maxBlob = 1 << 20
	if code, _ := rawCall(t, ts, "PUT", "/api/v1/blobs/0000000000000000000000000000000a", token, ct); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("put over -max-blob: %d", code)
	}
	if code, _ := rawCall(t, ts, "GET", "/api/v1/blobs/0000000000000000000000000000000a", token, nil); code != http.StatusNotFound {
		t.Fatalf("a refused upload left a blob: %d", code)
	}
	if code, _ := rawCall(t, ts, "DELETE", path, token, nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := rawCall(t, ts, "GET", path, token, nil); code != http.StatusNotFound {
		t.Fatalf("get after delete: %d", code)
	}
}

func TestItemBodyStillLimited(t *testing.T) {
	ts, id, _ := setup(t)
	token := login(t, ts, id)
	big := map[string]any{"ciphertext": bytes.Repeat([]byte("x"), 2<<20)}
	if code := call(t, ts, "PUT", "/api/v1/items/00000000000000000000000000000001", token, big, nil); code != http.StatusBadRequest {
		t.Fatalf("2 MiB item body: %d", code)
	}
}

func TestStatusReportsVaultInitialization(t *testing.T) {
	st := newInitTestStore(t)
	t.Cleanup(func() { _ = st.Close() })
	h := newServer(st).handler()
	check := func(want bool) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, clientRequest(http.MethodGet, "/api/v1/status", ""))
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("status: got HTTP %d and %q, want 200 JSON", w.Code, w.Header().Get("Content-Type"))
		}
		var state map[string]bool
		if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		if initialized, ok := state["initialized"]; !ok || initialized != want {
			t.Fatalf("status: got initialized=%v (present=%v), want %v", initialized, ok, want)
		}
	}
	check(false)
	if err := st.Init([]byte("fixture identity"), "fixture recipient"); err != nil {
		t.Fatal(err)
	}
	check(true)
}

func TestAliveWithoutSession(t *testing.T) {
	w := httptest.NewRecorder()
	New(newInitTestStore(t), Options{}).ServeHTTP(w, clientRequest(http.MethodGet, "/api/v1/alive", ""))
	if w.Code != http.StatusOK || w.Body.String() != `{"alive":true}` {
		t.Fatalf("alive: got %d %q, want 200 and the exact liveness response", w.Code, w.Body)
	}
}

func TestAliveRejectsNonLocalRequests(t *testing.T) {
	s := newServer(newInitTestStore(t))
	s.hosts = []string{"vault.example"}
	handler := s.handler()
	for _, c := range []struct {
		name, address, host, peer string
		status                    int
		body                      string
	}{
		{"forwarded", "192.0.2.1", "localhost", "127.0.0.1:1234", http.StatusNotFound, "{\"error\":\"not found\"}\n"},
		{"remote peer", "", "localhost", "192.0.2.1:1234", http.StatusNotFound, "{\"error\":\"not found\"}\n"},
		{"declared host", "", "vault.example", "127.0.0.1:1234", http.StatusNotFound, "{\"error\":\"not found\"}\n"},
		{"forbidden host", "", "other.example", "127.0.0.1:1234", http.StatusForbidden, "{\"error\":\"forbidden host\"}\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := clientRequest(http.MethodGet, "/api/v1/alive", c.address)
			r.Host, r.RemoteAddr = c.host, c.peer
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != c.status || w.Body.String() != c.body {
				t.Fatalf("alive: got %d %q, want %d %q", w.Code, w.Body, c.status, c.body)
			}
		})
	}
	if len(s.clients) != 0 {
		t.Errorf("rejected probes left %d client entries", len(s.clients))
	}
}

func TestAliveDoesNotUseClientBudget(t *testing.T) {
	s := newServer(newInitTestStore(t))
	handler := s.handler()
	for i := range maxCallsPerMinute + 1 {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, clientRequest(http.MethodGet, "/api/v1/alive", ""))
		if w.Code != http.StatusOK {
			t.Fatalf("probe %d: got %d, want 200", i+1, w.Code)
		}
	}
	if len(s.clients) != 0 || s.localClient != (clientState{}) {
		t.Fatalf("probes changed client state: %d remote clients, local state %+v", len(s.clients), s.localClient)
	}
}

func TestHealth(t *testing.T) {
	ts, id, _ := setup(t)
	if code := call(t, ts, "GET", "/api/v1/health", "", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("health without a session: %d", code)
	}
	token := login(t, ts, id)
	ct, _ := vault.EncryptItem(vault.Item{V: vault.ItemVersion, Name: "fake-name", Kind: "login", Value: "fake-value"}, id.Recipient())
	call(t, ts, "PUT", "/api/v1/items/00000000000000000000000000000001", token, map[string]any{"ciphertext": ct}, nil)
	blob, _ := vault.Encrypt([]byte("fake-attachment"), id.Recipient())
	rawCall(t, ts, "PUT", "/api/v1/blobs/00000000000000000000000000000002", token, blob)

	var h map[string]any
	if code := call(t, ts, "GET", "/api/v1/health", token, nil, &h); code != http.StatusOK {
		t.Fatalf("health: %d", code)
	}
	if h["version"] != version.Version {
		t.Errorf("health version = %v, want %q", h["version"], version.Version)
	}
	if h["items"] != 1.0 || h["blobs"] != 1.0 || h["blob_bytes"] != float64(len(blob)) || h["sessions"] != 1.0 || h["free_bytes"].(float64) <= 0 {
		t.Fatalf("health = %v", h)
	}
}

func TestDeclaredHostReachesAPIAndWebUI(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ui := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ui") })
	ts := httptest.NewServer(New(st, Options{Hosts: []string{"vault.example"}, Web: ui}))
	t.Cleanup(ts.Close)

	for _, c := range []struct {
		name, method, path, host, origin string
		want                             int
	}{
		{"declared host", "GET", "/api/v1/status", "vault.example", "", http.StatusOK},
		{"declared host, other case and a port", "GET", "/api/v1/status", "VAULT.example:443", "", http.StatusOK},
		{"foreign host", "GET", "/api/v1/status", "evil.example", "", http.StatusForbidden},
		{"web UI on the declared host", "GET", "/", "vault.example", "", http.StatusOK},
		{"web UI on a foreign host", "GET", "/", "evil.example", "", http.StatusForbidden},
		{"unknown API path is not a UI page", "GET", "/api/v1/nope", "vault.example", "", http.StatusNotFound},
		// Behind a TLS proxy the browser sends an https origin for the same host:
		// the write passes the cross-origin check and reaches the handler (404, no vault yet).
		{"same-origin write behind a TLS proxy", "POST", "/api/v1/challenge", "vault.example", "https://vault.example", http.StatusNotFound},
		{"cross-site write", "POST", "/api/v1/challenge", "vault.example", "https://evil.example", http.StatusForbidden},
	} {
		req, _ := http.NewRequest(c.method, ts.URL+c.path, nil)
		req.Host = c.host
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Errorf("%s: got %d, want %d", c.name, resp.StatusCode, c.want)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ui := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ui") })
	ts := httptest.NewServer(New(st, Options{Hosts: []string{"vault.example"}, Web: ui}))
	t.Cleanup(ts.Close)

	for _, c := range []struct {
		name, path, host string
		noStore, hsts    bool
	}{
		{"API on loopback", "/api/v1/status", "", true, false},
		{"web UI on loopback", "/", "", false, false},
		{"API on the declared host", "/api/v1/status", "vault.example", true, true},
		{"web UI on the declared host", "/", "vault.example", false, true},
	} {
		req, _ := http.NewRequest("GET", ts.URL+c.path, nil)
		if c.host != "" {
			req.Host = c.host
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		h := resp.Header
		if h.Get("Content-Security-Policy") != contentSecurityPolicy || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: security headers missing: %v", c.name, h)
		}
		if got := h.Get("Cache-Control") == "no-store"; got != c.noStore {
			t.Errorf("%s: Cache-Control no-store = %v, want %v", c.name, got, c.noStore)
		}
		if got := h.Get("Strict-Transport-Security") != ""; got != c.hsts {
			t.Errorf("%s: HSTS sent = %v, want %v", c.name, got, c.hsts)
		}
	}
}
