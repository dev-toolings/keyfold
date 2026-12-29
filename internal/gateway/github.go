package gateway

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"keyfold/internal/access"
)

const githubOrigin = "https://api.github.com"

var githubRepository = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9_.-]+$`)
var errGitHub = errors.New("GitHub App exchange failed")

func ValidateGitHub(r access.Rule) error {
	app := r.GitHub
	if app == nil || app.AppID <= 0 || app.InstallationID <= 0 || !githubRepository.MatchString(app.Repository) ||
		r.Kind != "api" || r.Origin != githubOrigin || r.Method != "GET" || !remotePath(r.Path) ||
		!strings.HasPrefix(r.Path, "/repos/"+app.Repository+"/") || strings.TrimSpace(r.Ref) == "" ||
		r.Header != "" || r.Prefix != "" || r.Arguments != nil || r.Tool != "" {
		return errors.New("invalid GitHub App repository rule")
	}
	return nil
}

func GitHubToken(ctx context.Context, r access.Rule, privateKey string) (string, error) {
	return githubToken(ctx, r, privateKey, http.DefaultTransport)
}

func githubToken(ctx context.Context, r access.Rule, privateKey string, transport http.RoundTripper) (string, error) {
	if err := ValidateGitHub(r); err != nil {
		return "", err
	}
	app := r.GitHub
	jwt, err := githubJWT(privateKey, app.AppID)
	if err != nil {
		return "", errGitHub
	}
	_, repo, _ := strings.Cut(app.Repository, "/")
	data, _ := json.Marshal(struct {
		Repositories []string          `json:"repositories"`
		Permissions  map[string]string `json:"permissions"`
	}{[]string{repo}, map[string]string{"pull_requests": "read"}})
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	endpoint := fmt.Sprintf("%s/app/installations/%d/access_tokens", githubOrigin, app.InstallationID)
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(data))
	if err != nil {
		return "", errGitHub
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Content-Type", "application/json")
	// One round trip only. A redirect must never forward the App JWT.
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return "", errGitHub
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return "", errGitHub
	}
	var result struct {
		Token   string    `json:"token"`
		Expires time.Time `json:"expires_at"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(nil, resp.Body, remoteLimit))
	if err != nil || json.Unmarshal(body, &result) != nil || !result.Expires.After(time.Now()) ||
		result.Token == "" || !remoteText.MatchString(result.Token) || strings.Contains(result.Token, " ") {
		return "", errGitHub
	}
	return result.Token, nil
}

func githubJWT(privateKey string, appID int64) (string, error) {
	block, _ := pem.Decode([]byte(privateKey))
	if block == nil {
		return "", errGitHub
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return "", errGitHub
		}
		var ok bool
		key, ok = parsed.(*rsa.PrivateKey)
		if !ok {
			return "", errGitHub
		}
	}
	now := time.Now().Unix()
	claims := fmt.Sprintf(`{"iss":%d,"iat":%d,"exp":%d}`, appID, now-60, now+540)
	encode := base64.RawURLEncoding.EncodeToString
	message := encode([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + encode([]byte(claims))
	sum := sha256.Sum256([]byte(message))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", errGitHub
	}
	return message + "." + encode(signature), nil
}
