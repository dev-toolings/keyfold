package gateway

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"keyfold/internal/access"
	"net/http"
	"strings"
	"testing"
	"time"
)

func githubRule() access.Rule {
	return access.Rule{Operation: access.Operation{Kind: "api", Method: "GET", Path: "/repos/example/project/pulls/42"}, Origin: "https://api.github.com", Ref: "kf://app/value", GitHub: &access.GitHubApp{AppID: 1, InstallationID: 2, Repository: "example/project"}}
}
func TestValidateGitHub(t *testing.T) {
	for _, edit := range []func(*access.Rule){
		func(r *access.Rule) { r.Method = "POST" },
		func(r *access.Rule) { r.Path = "/repos/example/project2/pulls/42" },
		func(r *access.Rule) { r.Path += "/../other" },
		func(r *access.Rule) { r.Path += "/%2e" },
		func(r *access.Rule) { r.GitHub.InstallationID = 0 },
		func(r *access.Rule) { r.Origin += ".invalid" },
		func(r *access.Rule) { r.Header = "X-Api-Key" },
	} {
		r := githubRule()
		edit(&r)
		if ValidateGitHub(r) == nil {
			t.Fatal("invalid app rule allowed")
		}
	}
}

type githubTransport func(*http.Request) (*http.Response, error)

func (f githubTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestGitHubToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	private := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	valid := fmt.Sprintf(`{"token":"fixture","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	for _, tc := range []struct {
		status int
		body   string
		ok     bool
	}{
		{201, valid, true}, {302, valid, false}, {403, valid, false}, {201, `{"token":"fixture"}`, false}, {201, `{"token":"fixture","expires_at":"2000-01-01T00:00:00Z"}`, false}, {201, valid + "x", false},
	} {
		calls := 0
		transport := githubTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.Method != "POST" || req.URL.String() != "https://api.github.com/app/installations/2/access_tokens" {
				t.Fatal("bad target")
			}
			body, _ := io.ReadAll(req.Body)
			if string(body) != `{"repositories":["project"],"permissions":{"pull_requests":"read"}}` {
				t.Fatal("bad scope")
			}
			parts := strings.Split(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "), ".")
			if len(parts) != 3 {
				t.Fatal("missing JWT")
			}
			sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
			sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
			var claims struct {
				Iss      int64
				Exp, Iat int64
			}
			data, _ := base64.RawURLEncoding.DecodeString(parts[1])
			if rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig) != nil || json.Unmarshal(data, &claims) != nil || claims.Iss != 1 || claims.Exp-claims.Iat > 600 {
				t.Fatal("invalid JWT")
			}
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://example.invalid"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		got, err := githubToken(t.Context(), githubRule(), private, transport)
		if calls != 1 || tc.ok != (err == nil) || tc.ok && got != "fixture" || !tc.ok && (got != "" || strings.Contains(err.Error(), "fixture")) {
			t.Fatal("unexpected exchange result", tc.status)
		}
	}
	if _, err := GitHubToken(t.Context(), githubRule(), "invalid"); err == nil {
		t.Fatal("bad key accepted")
	}
}
