package api

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/pquerna/otp/totp"

	"keyfold/internal/store"
)

func TestWebAuthnOrigin(t *testing.T) {
	s := &server{hosts: []string{"vault.example.test"}}
	for _, tc := range []struct {
		host, origin string
		ok           bool
	}{
		{"vault.example.test", "https://vault.example.test", true},
		{"other.example.test", "https://other.example.test", false},
		{"vault.example.test", "https://other.example.test", false},
		{"vault.example.test", "http://vault.example.test", false},
		{"vault.example.test:8080", "https://vault.example.test:8080", false},
		{"vault.example.test", "", false},
	} {
		r := httptest.NewRequest("POST", "https://"+tc.host+"/", nil)
		r.Header.Set("Origin", tc.origin)
		_, ok := s.webAuthnRP(r)
		if ok != tc.ok {
			t.Fatalf("incorrect relying party decision for %s / %s", tc.host, tc.origin)
		}
	}
}

func TestWebAuthnChallengeIsSingleUse(t *testing.T) {
	now := time.Now()
	m := &ceremonies{pending: map[string]ceremony{}}
	id := m.add(ceremony{origin: "https://vault.example.test"}, now)
	if _, ok := m.take(id, now); !ok {
		t.Fatal("missing challenge")
	}
	if _, ok := m.take(id, now); ok {
		t.Fatal("reused challenge")
	}
	id = m.add(ceremony{}, now)
	if _, ok := m.take(id, now.Add(challengeTTL)); ok {
		t.Fatal("expired challenge")
	}
}

// A synthetic authenticator exercises the full HTTP flow without a listener,
// a real key, a browser or an account. No test credential leaves the process.
func TestWebAuthnLifecycle(t *testing.T) {
	st := newInitTestStore(t)
	defer st.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.Init([]byte("wrapped"), "test-recipient"))
	now := time.Now()
	factor, err := totp.Generate(totp.GenerateOpts{Issuer: "Test", AccountName: "vault"})
	must(err)
	must(st.SetTOTP(store.TOTP{Secret: factor.Secret(), Enabled: true}))
	session := randomHex(32)
	must(st.AddSession(tokenHash(session), now, now.Add(time.Hour), 0))
	s := newServer(st)
	s.now = func() time.Time { return now }
	const host = "vault.example.test"
	const origin = "https://" + host
	s.hosts = []string{host}
	mux := http.NewServeMux()
	s.registerWebAuthn(mux)
	post := func(op string, input any, auth bool, want int) []byte {
		t.Helper()
		data, err := json.Marshal(input)
		must(err)
		r := httptest.NewRequest("POST", origin+"/api/v1/webauthn/"+op, bytes.NewReader(data))
		r.Header.Set("Origin", origin)
		if auth {
			r.Header.Set("Authorization", "Bearer "+session)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s status %d want %d", op, w.Code, want)
		}
		if len(w.Header().Values("Set-Cookie")) != 0 {
			t.Fatal("unexpected session")
		}
		return w.Body.Bytes()
	}
	type request = map[string]any
	var start struct {
		ID      string
		Options struct {
			PublicKey struct {
				Challenge        string
				UserVerification string
			}
		}
	}
	code, err := totp.GenerateCode(factor.Secret(), now)
	must(err)
	post("register", request{"name": "test"}, true, 403)
	must(json.Unmarshal(post("register", request{"name": "test", "code": code}, true, 200), &start))
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	public, err := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: key.X.FillBytes(make([]byte, 32)), -3: key.Y.FillBytes(make([]byte, 32))})
	must(err)
	id := make([]byte, 32)
	_, err = rand.Read(id)
	must(err)
	rp := sha256.Sum256([]byte(host))
	auth := append(rp[:], 0x45, 0, 0, 0, 0)
	auth = append(auth, make([]byte, 16)...)
	auth = append(auth, 0, 32)
	auth = append(auth, id...)
	auth = append(auth, public...)
	att, err := cbor.Marshal(request{"fmt": "none", "attStmt": request{}, "authData": auth})
	must(err)
	b64 := base64.RawURLEncoding.EncodeToString
	credential := func(response request) request {
		return request{"id": start.ID, "credential": request{"type": "public-key", "id": b64(id), "rawId": b64(id), "response": response}}
	}
	clientData := func(kind string) []byte {
		data, err := json.Marshal(request{"type": "webauthn." + kind, "origin": origin, "challenge": start.Options.PublicKey.Challenge})
		must(err)
		return data
	}
	post("confirm", credential(request{"attestationObject": b64(att), "clientDataJSON": b64(clientData("create"))}), true, 204)
	var keys []struct{ ID string }
	must(json.Unmarshal(post("list", request{}, true, 200), &keys))
	if len(keys) != 1 {
		t.Fatal("key not listed")
	}
	begin := func() {
		must(json.Unmarshal(post("login", request{}, false, 200), &start))
		if start.Options.PublicKey.UserVerification != "required" {
			t.Fatal("verification not required")
		}
	}
	assertion := func(flags byte) request {
		client := clientData("get")
		hash := sha256.Sum256(client)
		ad := append(rp[:], flags, 0, 0, 0, 1)
		digest := sha256.Sum256(append(ad, hash[:]...))
		sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
		must(err)
		return credential(request{"clientDataJSON": b64(client), "authenticatorData": b64(ad), "signature": b64(sig)})
	}
	begin()
	post("verify", assertion(1), false, 403)
	begin()
	valid := assertion(5)
	var result struct {
		Identity []byte
		Token    string
	}
	must(json.Unmarshal(post("verify", valid, false, 200), &result))
	if string(result.Identity) != "wrapped" || result.Token != "" {
		t.Fatal("wrong release boundary")
	}
	post("verify", valid, false, 403)
	begin()
	now = now.Add(30 * time.Second)
	code, err = totp.GenerateCode(factor.Secret(), now)
	must(err)
	post("remove", request{"id": keys[0].ID, "code": code}, true, 204)
	post("verify", assertion(5), false, 403)
	post("login", request{}, false, 403)
	state, err := st.TOTP()
	must(err)
	if !state.Enabled {
		t.Fatal("last key removal must retain TOTP")
	}
}
