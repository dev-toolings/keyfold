package api

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
)

const oidcCookie = "__Host-keyfold-organization"

type pendingLogin struct {
	session, subject, account, host, browser, nonce, verifier string
	expires                                                   time.Time
}
type approval struct {
	subject, account string
	expires          time.Time
}

type organizationLogin struct {
	*server
	federation
	config      oauth2.Config
	interactive bool
	mu          sync.Mutex
	pending     map[string]pendingLogin
	approvals   map[string]approval
}

func httpsEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && u.RawQuery == ""
}

// Pin endpoints and provider key at startup. No dynamic discovery or redirects
// during code exchange. The identity provider never receives a vault credential.
func (s *server) registerOrganization(mux *http.ServeMux) http.HandlerFunc {
	issuer, audience, path := os.Getenv("KEYFOLD_ORG_ISSUER"), os.Getenv("KEYFOLD_ORG_AUDIENCE"), os.Getenv("KEYFOLD_ORG_PUBLIC_KEY_FILE")
	auth, token := os.Getenv("KEYFOLD_ORG_AUTH_URL"), os.Getenv("KEYFOLD_ORG_TOKEN_URL")
	if issuer == "" && audience == "" && path == "" && auth == "" && token == "" {
		return s.familyRequest
	}
	o := &organizationLogin{server: s, federation: federation{issuer: issuer, audience: audience}, interactive: auth != "" || token != "", pending: map[string]pendingLogin{}, approvals: map[string]approval{}}
	if data, err := os.ReadFile(path); err == nil {
		o.key, _ = jwt.ParseRSAPublicKeyFromPEM(data)
	}
	if o.interactive && httpsEndpoint(issuer) && httpsEndpoint(auth) && httpsEndpoint(token) && audience != "" && o.key != nil {
		o.config = oauth2.Config{ClientID: audience, Endpoint: oauth2.Endpoint{AuthURL: auth, TokenURL: token, AuthStyle: oauth2.AuthStyleInParams}, Scopes: []string{"openid"}}
		mux.HandleFunc("GET /api/v1/oidc/status", s.auth(o.status))
		mux.HandleFunc("POST /api/v1/oidc/start", s.limitCalls(s.auth(o.start)))
		mux.HandleFunc("GET /api/v1/oidc/callback", s.limitCalls(o.callback))
	}
	return o.access
}

func (o *organizationLogin) identity() (directoryUser, bool) {
	state, _, err := o.family.loadDirectory()
	if err != nil {
		return directoryUser{}, false
	}
	_, recipient, err := o.store.Identity()
	if err != nil {
		return directoryUser{}, false
	}
	account := tokenHash(recipient)
	if state.Members[account] == "owner" {
		return directoryUser{}, true
	}
	user := state.Directory.Users[account]
	invite := state.Invites[account]
	if !user.Active || user.ID != account || user.ExternalID == "" || (state.Members[account] == "" && (invite.Status != "pending" || !o.now().Before(invite.Expires))) {
		return directoryUser{}, false
	}
	return user, false
}

func (o *organizationLogin) approved(r *http.Request, user directoryUser) bool {
	if !user.Active {
		return false
	}
	if !o.interactive {
		return o.verify(r.Header.Get("X-Keyfold-ID-Token"), user.ExternalID)
	}
	token, _ := sessionToken(r)
	o.mu.Lock()
	defer o.mu.Unlock()
	grant := o.approvals[tokenHash(token)]
	return grant.account == user.ID && grant.subject == user.ExternalID && o.now().Before(grant.expires)
}

func (o *organizationLogin) access(w http.ResponseWriter, r *http.Request) {
	user, owner := o.identity()
	if !owner && !o.approved(r, user) {
		fail(w, 403, "organization authorization required")
		return
	}
	o.familyRequest(w, r)
}
func (o *organizationLogin) status(w http.ResponseWriter, r *http.Request) {
	user, owner := o.identity()
	writeJSON(w, 200, map[string]bool{"enabled": !owner && user.Active, "authorized": o.approved(r, user)})
}

func (o *organizationLogin) client(host string) oauth2.Config {
	config := o.config
	config.RedirectURL = "https://" + host + "/api/v1/oidc/callback"
	return config
}

func (o *organizationLogin) start(w http.ResponseWriter, r *http.Request) {
	user, _ := o.identity()
	token, cookie := sessionToken(r)
	if !user.Active || !cookie || !slices.Contains(o.hosts, r.Host) {
		fail(w, 403, "organization sign-in unavailable")
		return
	}
	now := o.now()
	state, browser := randomHex(32), randomHex(32)
	pending := pendingLogin{session: tokenHash(token), subject: user.ExternalID, account: user.ID, host: r.Host, browser: tokenHash(browser), nonce: randomHex(32), verifier: oauth2.GenerateVerifier(), expires: now.Add(5 * time.Minute)}
	o.mu.Lock()
	for id, flow := range o.pending {
		if !now.Before(flow.expires) || flow.session == pending.session {
			delete(o.pending, id)
		}
	}
	for id, grant := range o.approvals {
		if !now.Before(grant.expires) {
			delete(o.approvals, id)
		}
	}
	if len(o.pending) >= 128 {
		o.mu.Unlock()
		fail(w, 429, "too many pending logins")
		return
	}
	o.pending[state] = pending
	o.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: browser, Path: "/", MaxAge: 300, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	cfg := o.client(r.Host)
	writeJSON(w, 200, map[string]string{"url": cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(pending.verifier), oauth2.SetAuthURLParam("nonce", pending.nonce))})
}

// The Strict session cookie stays Strict. Only a separate, single-use Lax
// browser binding returns on the top-level cross-site callback.
func (o *organizationLogin) callback(w http.ResponseWriter, r *http.Request) {
	dest := "/personal/settings?organization=failed"
	defer func() { http.Redirect(w, r, dest, http.StatusSeeOther) }()
	query := r.URL.Query()
	state := query.Get("state")
	browser, err := r.Cookie(oidcCookie)
	if err != nil || len(query["state"]) != 1 {
		return
	}
	o.mu.Lock()
	flow, ok := o.pending[state]
	if ok && flow.host == r.Host && subtle.ConstantTimeCompare([]byte(flow.browser), []byte(tokenHash(browser.Value))) == 1 {
		delete(o.pending, state)
	} else {
		ok = false
	}
	o.mu.Unlock()
	if !ok {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	if !o.now().Before(flow.expires) || query.Has("error") || len(query["code"]) != 1 || query.Get("code") == "" || (query.Has("iss") && query.Get("iss") != o.issuer) {
		return
	}
	httpClient := &http.Client{Timeout: 10 * time.Second, Transport: o.oidcTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	cfg := o.client(flow.host)
	ctx := context.WithValue(r.Context(), oauth2.HTTPClient, httpClient)
	token, err := cfg.Exchange(ctx, query.Get("code"), oauth2.VerifierOption(flow.verifier))
	if err != nil {
		return
	}
	signed, _ := token.Extra("id_token").(string)
	claims, valid := o.validate(signed, flow.subject)
	if !valid || claims.Nonce != flow.nonce || claims.IssuedAt == nil || (claims.AuthorizedParty != "" && claims.AuthorizedParty != o.audience) {
		return
	}
	user, _ := o.identity()
	if !user.Active || user.ID != flow.account || user.ExternalID != flow.subject {
		return
	}
	now := o.now()
	live, err := o.store.TouchSession(flow.session, now)
	if err != nil || !live || !now.Before(flow.expires) {
		return
	}
	expiry := now.Add(15 * time.Minute)
	if claims.ExpiresAt.Time.Before(expiry) {
		expiry = claims.ExpiresAt.Time
	}
	o.mu.Lock()
	o.approvals[flow.session] = approval{flow.subject, flow.account, expiry}
	o.mu.Unlock()
	dest = "/personal/settings?section=family"
}
