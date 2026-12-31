// Package api serves the JSON API. It only ever handles ciphertext: the
// master password and the decrypted identity never reach the server.
package api

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pquerna/otp/totp"

	"keyfold/internal/hosts"
	"keyfold/internal/logger"
	"keyfold/internal/store"
	"keyfold/internal/vault"
	"keyfold/internal/version"
)

// DefaultMaxBlob is the attachment size limit when none is given.
const DefaultMaxBlob = 100 << 20

// AlivePath is the loopback-only probe that keyfold-server -probe asks.
const AlivePath = "/api/v1/alive"

const (
	maxBody      = 1 << 20
	challengeTTL = 60 * time.Second
	// maxChallenges bounds the memory held by unanswered challenges, which
	// anyone can request: past it, the oldest is dropped.
	maxChallenges = 100
	sessionIdle   = 15 * time.Minute
	sessionMaxAge = 12 * time.Hour
	// The web UI's session lives in a cookie for 7 days, with no idle limit:
	// its page keeps the identity, encrypted, for as long.
	cookieMaxAge = 7 * 24 * time.Hour
	cookieName   = "keyfold_session"
	// csrfHeader must come with every state-changing request a cookie
	// authenticates: a cross-site form cannot set it, and a cross-site script
	// cannot send it without a CORS preflight this server never allows.
	csrfHeader        = "X-Keyfold-CSRF"
	maxClients        = 1024
	maxCallsPerMinute = 60

	// TOTP: a code is a 6 digit number, so guesses are rationed.
	totpMaxFailures = 5
	totpLockout     = 15 * time.Minute
	totpPeriod      = 30 // seconds, the RFC 6238 default
	totpHeader      = "X-TOTP-Code"
	ageHeader       = "age-encryption.org/v1\n"
	installHeader   = "X-Install-Token"

	// Email setup: a code sent to the owner's address stands in for the
	// install token and for a local connection until TOTP is on.
	setupHeader          = "X-Setup-Token"
	setupCodeTTL         = 10 * time.Minute
	setupCodeMaxFailures = 5
	setupResendWait      = time.Minute
	setupTokenTTL        = 30 * time.Minute
	setupMailSubject     = "Keyfold : votre code de configuration"

	// contentSecurityPolicy is sent with every response. The web UI loads its
	// own files only; the one outside call is the breach check (HIBP_RANGE_URL
	// in packages/vault-core/src/hibp.ts). Styles may be inline (chart colors,
	// React style attributes), scripts may not.
	contentSecurityPolicy = "default-src 'self'; connect-src 'self' https://api.pwnedpasswords.com; " +
		"img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; object-src 'none'; " +
		"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
)

type challenge struct {
	revokeFor, device string
	answer            []byte
	expires           time.Time
}

type clientState struct {
	windowEnd    time.Time
	calls        int
	totpFailures int
	totpUntil    time.Time // expires both the failure count and any resulting lockout
}

type server struct {
	oidcTransport   http.RoundTripper // nil in production
	family          *Family
	shares          shareStore
	enableMachines  bool
	changes         changeFeed
	extensionOrigin string
	store           *store.Store
	maxBlob         int64        // attachment size limit, in bytes
	hosts           []string     // host names accepted besides loopback ones
	web             http.Handler // built web UI, nil when the API is served alone

	now     func() time.Time // replaced by tests
	started time.Time

	initMu       sync.Mutex // guards vault creation and the install token
	installToken string
	initStore    func(identity []byte, recipient string) error // replaced by tests

	mu          sync.Mutex
	challenges  map[string]challenge    // sessions live in the store: they outlive a restart
	clients     map[string]*clientState // remote clients only
	localClient clientState             // reserved for requests that pass hosts.Local

	totpLastStep int64 // last accepted time step: a code is used once

	ownerEmail        string // empty: email setup is off
	mailer            Mailer
	setupCode         string // pending email code, guarded by mu
	setupCodeExpires  time.Time
	setupCodeFailures int
	setupSentAt       time.Time
	setupToken        string // granted by a valid email code, guarded by mu
	setupTokenExpires time.Time
}

// Mailer sends one plain text email.
type Mailer interface {
	Send(to, subject, body string) error
}

// Options configures the handler New returns.
type Options struct {
	Family         *Family
	EnableMachines bool
	// ExtensionOrigin permits one exact browser extension origin for bearer requests only.
	ExtensionOrigin string
	// MaxBlob limits the size of one attachment, in bytes. Zero means DefaultMaxBlob.
	MaxBlob int64
	// Hosts are the host names accepted besides loopback ones, lower case and
	// without a port: the names a TLS reverse proxy in front of the server answers to.
	Hosts []string
	// Web serves the built web UI on every path outside /api/. Optional.
	Web http.Handler
	// OwnerEmail and Mailer turn on email setup: a code sent to OwnerEmail lets
	// another device create the vault and turn TOTP on. The install token is
	// then off. Optional, both or neither.
	OwnerEmail string
	Mailer     Mailer
}

// New returns the handler for the given store: the API under /api/ and, when
// o.Web is set, the web UI everywhere else, behind the same host check and
// access log.
func New(st *store.Store, o Options) http.Handler {
	s := newServer(st)
	if o.MaxBlob > 0 {
		s.maxBlob = o.MaxBlob
	}
	s.hosts = o.Hosts
	s.enableMachines = o.EnableMachines
	s.family = o.Family
	if ValidExtensionOrigin(o.ExtensionOrigin) {
		s.extensionOrigin = o.ExtensionOrigin
	}
	s.web = o.Web
	s.ownerEmail, s.mailer = o.OwnerEmail, o.Mailer
	if s.emailSetup() {
		s.installToken = ""
	}
	if s.installToken != "" {
		slog.Info("Use this install token to create the vault from a non-local device", "installToken", s.installToken)
	}
	return s.handler()
}

func newServer(st *store.Store) *server {
	s := &server{
		store: st, maxBlob: DefaultMaxBlob, now: time.Now, started: time.Now(),
		initStore:  st.Init,
		challenges: map[string]challenge{}, clients: map[string]*clientState{},
	}
	if !st.Initialized() {
		s.installToken = randomHex(16)
	}
	return s
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+AlivePath, alive)
	mux.HandleFunc("GET /api/v1/status", s.limitCalls(s.status))
	mux.HandleFunc("POST /api/v1/init", s.limitCalls(s.initVault))
	mux.HandleFunc("POST /api/v1/setup/email", s.limitCalls(s.setupEmail))
	mux.HandleFunc("POST /api/v1/setup/verify", s.limitCalls(s.setupVerify))
	mux.HandleFunc("GET /api/v1/identity", s.limitCalls(s.identity))
	mux.HandleFunc("POST /api/v1/challenge", s.limitCalls(s.challenge))
	mux.HandleFunc("POST /api/v1/session", s.limitCalls(s.session))
	mux.HandleFunc("GET /api/v1/sessions", s.auth(s.listSessions))
	mux.HandleFunc("POST /api/v1/sessions/challenge", s.auth(s.revokeChallenge))
	mux.HandleFunc("POST /api/v1/sessions/revoke", s.auth(s.revokeSessions))
	mux.HandleFunc("GET /api/v1/health", s.auth(s.health))
	mux.HandleFunc("GET /api/v1/changes", s.auth(s.listChanges))
	mux.HandleFunc("GET /api/v1/items", s.auth(s.listItems))
	mux.HandleFunc("PUT /api/v1/items/{id}", s.auth(s.putItem))
	mux.HandleFunc("DELETE /api/v1/items/{id}", s.auth(s.deleteItem))
	mux.HandleFunc("POST /api/v1/items/{id}/trash", s.auth(s.deleteItem))
	mux.HandleFunc("GET /api/v1/trash", s.auth(s.listTrash))
	mux.HandleFunc("POST /api/v1/trash/{id}/restore", s.auth(s.restoreTrash))
	mux.HandleFunc("DELETE /api/v1/trash/{id}", s.auth(s.purgeTrash))
	mux.HandleFunc("PUT /api/v1/blobs/{id}", s.auth(s.putBlob))
	mux.HandleFunc("GET /api/v1/blobs", s.auth(s.listBlobs))
	mux.HandleFunc("GET /api/v1/blobs/{id}", s.auth(s.getBlob))
	mux.HandleFunc("DELETE /api/v1/blobs/{id}", s.auth(s.deleteBlob))
	mux.HandleFunc("POST /api/v1/lock", s.auth(s.lock))
	mux.HandleFunc("PUT /api/v1/identity", s.auth(s.putIdentity))
	mux.HandleFunc("POST /api/v1/rekey", s.auth(s.startRekey))
	mux.HandleFunc("POST /api/v1/rekey/finish", s.auth(s.finishRekey))
	mux.HandleFunc("POST /api/v1/totp/setup", s.auth(s.totpSetup))
	mux.HandleFunc("POST /api/v1/totp/enable", s.auth(s.totpEnable))
	mux.HandleFunc("POST /api/v1/totp/disable", s.auth(s.totpDisable))
	mux.HandleFunc("POST /api/v1/totp/recovery", s.auth(s.recoveryCodes))
	mux.HandleFunc("GET /api/v1/deposit-keys", s.auth(s.listDepositKeys))
	mux.HandleFunc("POST /api/v1/deposit-keys", s.auth(s.createDepositKey))
	mux.HandleFunc("DELETE /api/v1/deposit-keys/{id}", s.auth(s.deleteDepositKey))
	mux.HandleFunc("PUT /api/v1/deposit-keys/{id}/catalog", s.auth(s.putCatalog))
	mux.HandleFunc("GET /api/v1/deposits", s.auth(s.listDeposits))
	mux.HandleFunc("DELETE /api/v1/deposits/{key}/{id}", s.auth(s.deleteDeposit))
	mux.HandleFunc("POST /api/v1/inbox", s.limitCalls(s.depositAuth(s.inboxPut)))
	mux.HandleFunc("GET /api/v1/inbox/catalog", s.limitCalls(s.depositAuth(s.inboxCatalog)))
	if s.family != nil {
		if s.store == s.family.primary && os.Getenv("KEYFOLD_SCIM_TOKEN_SHA256") != "" {
			mux.HandleFunc("/api/scim/v2/{kind}", s.limitCalls(s.scim))
			mux.HandleFunc("/api/scim/v2/{kind}/{resource}", s.limitCalls(s.scim))
		}
		if os.Getenv("KEYFOLD_LDAP_FILE") != "" {
			mux.HandleFunc("POST /api/v1/family/ldap", s.limitCalls(s.auth(s.ldapSync)))
		}
		org := s.registerOrganization(mux)
		mux.HandleFunc("GET /api/v1/family", s.auth(org))
		mux.HandleFunc("POST /api/v1/family", s.limitCalls(s.auth(org)))
	}
	s.registerWebAuthn(mux)
	s.shareRoutes(mux)
	if s.enableMachines {
		s.machineRoutes(mux)
	}
	if s.web != nil {
		mux.Handle("/api/", http.NotFoundHandler()) // an unknown API path is not a page of the UI
		mux.Handle("/", s.web)
	}
	return logger.Access(s.allowedHost(secure(s.extensionAccess(s.limitBody(mux)))))
}

// limitsFor returns a client's state, or the wait for an available slot, with s.mu held.
func (s *server) limitsFor(r *http.Request, now time.Time) (*clientState, time.Duration) {
	if hosts.Local(r) {
		return &s.localClient, 0
	}
	address := hosts.Client(r)
	if client := s.clients[address]; client != nil {
		return client, 0
	}
	if len(s.clients) >= maxClients {
		var retry time.Duration
		for addr, client := range s.clients {
			// A slot frees when both the call window and the TOTP restriction expire.
			remaining := max(client.windowEnd.Sub(now), client.totpUntil.Sub(now))
			if remaining <= 0 {
				delete(s.clients, addr)
			} else if retry == 0 || remaining < retry {
				retry = remaining
			}
		}
		if len(s.clients) >= maxClients {
			// New remote clients wait while all slots have active restrictions.
			// This preserves call budgets and TOTP limits under address churn.
			return nil, retry
		}
	}
	client := &clientState{}
	s.clients[address] = client
	return client, 0
}

func retryAfter(wait time.Duration) string {
	return strconv.Itoa(int((wait + time.Second - 1) / time.Second))
}

// limitCalls gives each remote client one budget shared by the session-free routes.
func (s *server) limitCalls(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if hosts.Local(r) {
			next(w, r)
			return
		}
		s.mu.Lock()
		now := s.now()
		client, retry := s.limitsFor(r, now)
		if client != nil {
			if !now.Before(client.windowEnd) {
				client.windowEnd = now.Add(time.Minute)
				client.calls = 0
			}
			if client.calls < maxCallsPerMinute {
				client.calls++
				s.mu.Unlock()
				next(w, r)
				return
			}
			retry = client.windowEnd.Sub(now)
		}
		s.mu.Unlock()
		w.Header().Set("Retry-After", retryAfter(retry))
		fail(w, http.StatusTooManyRequests, "too many requests, try again later")
	}
}

// secure sets the response headers that keep the web UI, which holds the
// decrypted vault in memory, out of frames and free of foreign scripts. API
// answers (ciphertext, session tokens) are never cached. HSTS is sent on a
// declared host only: a loopback name is served over plain HTTP.
func secure(next http.Handler) http.Handler {
	_, policy := aliasPolicy()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		if !hosts.Loopback(hosts.Name(r.Host)) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// limitBody caps request bodies: 1 MiB, or maxBlob for an attachment. It sets
// the limit on the request itself (no copy), so the route pattern the mux sets
// stays visible to logger.Access.
func (s *server) limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int64(maxBody)
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/blobs/"):
			n = s.maxBlob
		case r.URL.Path == "/api/v1/inbox":
			n = inboxBody
		}
		r.Body = http.MaxBytesReader(w, r.Body, n)
		next.ServeHTTP(w, r)
	})
}

// allowedHost rejects requests whose Host is neither a loopback name nor one
// of the declared hosts. It stops DNS rebinding, where a hostile page reaches
// the server under its own domain name. Cross-site writes are rejected by
// http.CrossOriginProtection.
func (s *server) allowedHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if host := hosts.Name(r.Host); !hosts.Loopback(host) && !slices.Contains(s.hosts, host) {
			fail(w, http.StatusForbidden, "forbidden host")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// logInternalError logs err (paths and OS errors only, never content).
func logInternalError(w http.ResponseWriter, err error) {
	slog.Error("internal error", "err", err, "requestId", w.Header().Get("X-Request-Id"))
}

func internalError(w http.ResponseWriter, err error) {
	logInternalError(w, err)
	fail(w, http.StatusInternalServerError, "internal error")
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.TOTP()
	if err != nil {
		internalError(w, err)
		return
	}
	status := map[string]any{"initialized": s.store.Initialized(), "totp": t.Enabled, "emailSetup": s.emailSetup()}
	if s.family != nil {
		status["family"] = true
	}
	if sharesEnabled(r) {
		status["shares"] = true
	}
	if providers, _ := aliasPolicy(); len(providers) > 0 {
		status["aliasProviders"] = providers
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *server) emailSetup() bool {
	return s.ownerEmail != "" && s.mailer != nil
}

// setupOpen answers false, after writing the error, unless email setup is on
// and the vault is missing or has TOTP off.
func (s *server) setupOpen(w http.ResponseWriter) bool {
	if !s.emailSetup() {
		fail(w, http.StatusNotFound, "email setup is off")
		return false
	}
	t, err := s.store.TOTP()
	if err != nil {
		internalError(w, err)
		return false
	}
	if s.store.Initialized() && t.Enabled {
		fail(w, http.StatusConflict, "setup is complete")
		return false
	}
	return true
}

// setupEmail sends a 6 digit code when the address is the owner's, at most once
// a minute. Every request gets the same immediate empty answer: the email goes
// out in the background and a failure is only logged, so neither the status
// nor the delay tells the owner's address from another.
func (s *server) setupEmail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if !decode(w, r, &req) {
		return
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000))
	code := fmt.Sprintf("%06d", n)
	owner := strings.EqualFold(strings.TrimSpace(req.Email), s.ownerEmail)
	// The state check and the new code share mu with totpEnable, so no code is
	// stored once TOTP is on.
	s.mu.Lock()
	if !s.setupOpen(w) {
		s.mu.Unlock()
		return
	}
	now := s.now()
	send := owner && !now.Before(s.setupSentAt.Add(setupResendWait)) // else the last code stays valid
	if send {
		s.setupSentAt = now
		s.setupCode, s.setupCodeExpires, s.setupCodeFailures = code, now.Add(setupCodeTTL), 0
	}
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
	if !send {
		return
	}
	body := "Votre code de configuration Keyfold : " + code + "\r\n\r\n" +
		"Il expire dans 10 minutes. Si vous n'avez rien demandé, ignorez ce message.\r\n"
	requestID := w.Header().Get("X-Request-Id")
	go func() {
		if err := s.mailer.Send(s.ownerEmail, setupMailSubject, body); err != nil {
			slog.Error("setup email not sent", "err", err, "requestId", requestID)
		}
	}()
}

// setupVerify trades a valid email code for a setup token. A code is used once
// and dropped after 5 wrong tries. The state check runs under mu, which
// totpEnable takes after saving TOTP: no token is granted once TOTP is on.
func (s *server) setupVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.setupOpen(w) {
		return
	}
	now := s.now()
	if s.setupCode == "" || !now.Before(s.setupCodeExpires) {
		s.setupCode = ""
		fail(w, http.StatusForbidden, "no valid code, ask for a new one")
		return
	}
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(req.Code)), []byte(s.setupCode)) != 1 {
		if s.setupCodeFailures++; s.setupCodeFailures >= setupCodeMaxFailures {
			s.setupCode = ""
		}
		fail(w, http.StatusForbidden, "wrong code")
		return
	}
	s.setupCode = ""
	s.setupToken, s.setupTokenExpires = randomHex(32), now.Add(setupTokenTTL)
	writeJSON(w, http.StatusOK, map[string]string{"token": s.setupToken})
}

// validSetupToken reports whether r carries the live token setupVerify granted.
func (s *server) validSetupToken(r *http.Request) bool {
	token := r.Header.Get(setupHeader)
	s.mu.Lock()
	defer s.mu.Unlock()
	return token != "" && s.setupToken != "" && s.now().Before(s.setupTokenExpires) &&
		subtle.ConstantTimeCompare([]byte(token), []byte(s.setupToken)) == 1
}

func (s *server) initVault(w http.ResponseWriter, r *http.Request) {
	s.initMu.Lock()
	defer s.initMu.Unlock()
	if s.store.Initialized() {
		fail(w, http.StatusConflict, "already initialized")
		return
	}
	if !hosts.Local(r) && !s.validSetupToken(r) &&
		(s.installToken == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get(installHeader)), []byte(s.installToken)) != 1) {
		if s.emailSetup() {
			fail(w, http.StatusForbidden, "verify the owner email to create the vault from another device")
		} else {
			fail(w, http.StatusForbidden, installHeader+" is required and must match the install token in the server log")
		}
		return
	}
	var req struct {
		Identity  []byte `json:"identity"`
		Recipient string `json:"recipient"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !bytes.HasPrefix(req.Identity, []byte(ageHeader)) {
		fail(w, http.StatusBadRequest, "identity is not an age file")
		return
	}
	if _, err := vault.ParseRecipient(req.Recipient); err != nil {
		fail(w, http.StatusBadRequest, "recipient is not an X25519 or hybrid age recipient")
		return
	}
	if err := s.initStore(req.Identity, req.Recipient); err != nil {
		// A directory sync can fail after the identity has been written.
		if !s.store.Initialized() {
			internalError(w, err)
			return
		}
		logInternalError(w, err)
	}
	s.installToken = ""
	writeJSON(w, http.StatusCreated, map[string]bool{"initialized": true})
}

// identity hands out the encrypted identity. With TOTP off, only local
// requests and holders of an email setup token can fetch it. With TOTP on, a
// valid code or live session is required.
func (s *server) identity(w http.ResponseWriter, r *http.Request) {
	if !s.store.Initialized() {
		fail(w, http.StatusNotFound, "not initialized")
		return
	}
	t, err := s.store.TOTP()
	if err != nil {
		internalError(w, err)
		return
	}
	if !t.Enabled && !hosts.Local(r) && !s.validSetupToken(r) {
		fail(w, http.StatusForbidden, "Enable the second factor on the server machine first")
		return
	}
	live, err := s.liveSession(r)
	if err != nil {
		internalError(w, err)
		return
	}
	if t.Enabled && !live {
		if code, msg := s.checkFactor(w, r, t.Secret, r.Header.Get(totpHeader), true); code != 0 {
			fail(w, code, msg)
			return
		}
	}
	id, rcpt, err := s.store.Identity()
	if err != nil {
		internalError(w, err)
		return
	}
	out := map[string]any{"identity": id, "recipient": rcpt}
	// A client resuming a key conversion needs the new identity too.
	if k, err := s.store.PendingRekey(); err != nil {
		internalError(w, err)
		return
	} else if k != nil {
		out["rekey"] = k
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) challenge(w http.ResponseWriter, r *http.Request) {
	s.issueChallenge(w, "", "")
}

func (s *server) issueChallenge(w http.ResponseWriter, revokeFor, device string) {
	if !s.store.Initialized() {
		fail(w, http.StatusNotFound, "not initialized")
		return
	}
	_, rcptStr, err := s.store.Identity()
	if err != nil {
		internalError(w, err)
		return
	}
	rcpt, err := vault.ParseRecipient(rcptStr)
	if err != nil {
		internalError(w, errors.New("stored recipient is invalid"))
		return
	}
	answer := make([]byte, 32)
	rand.Read(answer)
	ct, err := vault.Encrypt(answer, rcpt)
	if err != nil {
		internalError(w, err)
		return
	}
	id := randomHex(16)
	now := s.now()
	s.mu.Lock()
	for k, c := range s.challenges {
		if now.After(c.expires) {
			delete(s.challenges, k)
		}
	}
	// Full: drop the oldest instead of refusing, so a flood of requests cannot
	// lock the owner out. A real login answers its challenge within a second.
	if len(s.challenges) >= maxChallenges {
		oldest := ""
		for k, c := range s.challenges {
			if oldest == "" || c.expires.Before(s.challenges[oldest].expires) {
				oldest = k
			}
		}
		delete(s.challenges, oldest)
	}
	s.challenges[id] = challenge{revokeFor: revokeFor, device: device, answer: answer, expires: now.Add(challengeTTL)}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "ciphertext": ct})
}

func (s *server) session(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     string `json:"id"`
		Answer []byte `json:"answer"`
		Cookie bool   `json:"cookie"` // the web UI: the token goes in a cookie, out of the page's reach
		Email  string `json:"email"`  // the web UI's login, checked when the server knows the owner's email
	}
	if !decode(w, r, &req) {
		return
	}
	s.mu.Lock()
	now := s.now()
	c, ok := s.challenges[req.ID]
	delete(s.challenges, req.ID) // single use, whatever the answer
	s.mu.Unlock()
	if !ok || c.revokeFor != "" || now.After(c.expires) || subtle.ConstantTimeCompare(c.answer, req.Answer) != 1 {
		fail(w, http.StatusUnauthorized, "challenge failed")
		return
	}
	// The web UI logs in with the owner's email, like a classic login. It is
	// no secret: the challenge answer is what proves the identity.
	if req.Cookie && s.ownerEmail != "" && !strings.EqualFold(strings.TrimSpace(req.Email), s.ownerEmail) {
		fail(w, http.StatusForbidden, "wrong owner email")
		return
	}
	token := randomHex(32)
	client := "api"
	if s.extensionOrigin != "" && r.Header.Get("Origin") == s.extensionOrigin {
		if req.Cookie {
			fail(w, http.StatusForbidden, "extension requires bearer session")
			return
		}
		client = "extension"
	}
	if !req.Cookie {
		if err := s.store.AddClientSession(tokenHash(token), now, now.Add(sessionMaxAge), sessionIdle, client, "", sessionAgent(r)); err != nil {
			internalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"token": token})
		return
	}
	var previous string
	if old, err := r.Cookie(cookieName); err == nil {
		previous = tokenHash(old.Value)
	}
	if err := s.store.AddClientSession(tokenHash(token), now, now.Add(cookieMaxAge), 0, "web", previous, sessionAgent(r)); err != nil {
		internalError(w, err)
		return
	}
	setSessionCookie(w, r, token, int(cookieMaxAge.Seconds()))
	writeJSON(w, http.StatusOK, map[string]bool{"cookie": true})
}

// setSessionCookie sets the session cookie, or removes it with a negative
// maxAge. It is Secure unless the request came straight over loopback, where
// the browser talks plain http to the server.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/api/", MaxAge: maxAge,
		HttpOnly: true, Secure: !hosts.Local(r), SameSite: http.SameSiteStrictMode,
	})
}

// sessionToken returns the session token of r: its bearer token, else its
// session cookie. fromCookie tells which.
func sessionToken(r *http.Request) (token string, fromCookie bool) {
	if t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return t, false
	}
	if c, err := r.Cookie(cookieName); err == nil {
		return c.Value, true
	}
	return "", false
}

// liveSession reports whether r carries a live session token, and refreshes its idle timer.
func (s *server) liveSession(r *http.Request) (bool, error) {
	token, _ := sessionToken(r)
	if token == "" {
		return false, nil
	}
	return s.store.TouchClientSession(tokenHash(token), s.now(), sessionAgent(r))
}

// auth rejects requests without a live session token, and a state-changing
// request a cookie authenticates without the CSRF header.
func (s *server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if live, err := s.liveSession(r); err != nil {
			internalError(w, err)
			return
		} else if !live {
			fail(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if _, fromCookie := sessionToken(r); fromCookie && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get(csrfHeader) != "1" {
			fail(w, http.StatusForbidden, csrfHeader+" header required")
			return
		}
		next(w, r)
	}
}

// checkTOTP returns 0 when code is valid for secret, else an HTTP status and a
// message. It accepts the previous, current and next 30 s window, refuses a
// code from a window already used, and locks the client out after 5 failures.
// The count and lockout expire 15 minutes after the last counted failure.
// A wrong code answers 403 so the caller's session stays open.
func (s *server) checkTOTP(w http.ResponseWriter, r *http.Request, secret, code string) (int, string) {
	return s.checkFactor(w, r, secret, code, false)
}

func (s *server) checkFactor(w http.ResponseWriter, r *http.Request, secret, code string, allowRecovery bool) (int, string) {
	s.mu.Lock()
	now := s.now()
	client, retry := s.limitsFor(r, now)
	if client == nil {
		s.mu.Unlock()
		w.Header().Set("Retry-After", retryAfter(retry))
		return http.StatusTooManyRequests, "too many requests, try again later"
	}
	defer s.mu.Unlock()
	if !now.Before(client.totpUntil) {
		client.totpFailures = 0
	}
	if client.totpFailures >= totpMaxFailures {
		return http.StatusTooManyRequests, "too many wrong TOTP codes, try again later"
	}
	if code == "" {
		return http.StatusForbidden, "TOTP code required"
	}
	if allowRecovery && store.ValidID(code) {
		used, err := s.store.ConsumeRecoveryCode(secret, code)
		if err != nil {
			return http.StatusInternalServerError, "could not verify recovery code"
		}
		if used {
			client.totpFailures = 0
			client.totpUntil = time.Time{}
			return 0, ""
		}
	}
	for _, skew := range []int64{0, -1, 1} {
		at := now.Add(time.Duration(skew*totpPeriod) * time.Second)
		want, err := totp.GenerateCode(secret, at)
		if err != nil || subtle.ConstantTimeCompare([]byte(want), []byte(code)) != 1 {
			continue
		}
		if step := at.Unix() / totpPeriod; step > s.totpLastStep {
			s.totpLastStep = step
			client.totpFailures = 0
			client.totpUntil = time.Time{}
			return 0, ""
		}
		break // a replayed code counts as a failure
	}
	client.totpFailures++
	client.totpUntil = now.Add(totpLockout)
	return http.StatusForbidden, "invalid TOTP code"
}

// putIdentity stores the identity wrapped with a new master password. The
// browser checks the new file opens to the same recipient before sending it.
func (s *server) putIdentity(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Identity []byte `json:"identity"`
		Code     string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !bytes.HasPrefix(req.Identity, []byte(ageHeader)) {
		fail(w, http.StatusBadRequest, "identity is not an age file")
		return
	}
	t, err := s.store.TOTP()
	if err != nil {
		internalError(w, err)
		return
	}
	if t.Enabled {
		if code, msg := s.checkTOTP(w, r, t.Secret, req.Code); code != 0 {
			fail(w, code, msg)
			return
		}
	}
	if err := s.store.SetIdentity(req.Identity); errors.Is(err, store.ErrRekeyPending) {
		fail(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// totpSetup creates a pending secret and returns it with its QR code. It is
// only enforced once enabled with a first valid code.
var pngEncode = png.Encode

func (s *server) totpSetup(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.TOTP()
	if err != nil {
		internalError(w, err)
		return
	}
	if t.Enabled {
		fail(w, http.StatusConflict, "TOTP is already enabled")
		return
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "Keyfold", AccountName: "vault"})
	if err != nil {
		internalError(w, err)
		return
	}
	img, err := key.Image(256, 256)
	if err != nil {
		internalError(w, err)
		return
	}
	var qr bytes.Buffer
	if err := pngEncode(&qr, img); err != nil {
		internalError(w, err)
		return
	}
	if err := s.store.SetTOTP(store.TOTP{Secret: key.Secret()}); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"secret": key.Secret(),
		"uri":    key.URL(),
		"qr":     "data:image/png;base64," + base64.StdEncoding.EncodeToString(qr.Bytes()),
	})
}

func (s *server) totpEnable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	t, err := s.store.TOTP()
	if err != nil {
		internalError(w, err)
		return
	}
	if t.Secret == "" || t.Enabled {
		fail(w, http.StatusConflict, "no pending TOTP setup")
		return
	}
	if code, msg := s.checkTOTP(w, r, t.Secret, req.Code); code != 0 {
		fail(w, code, msg)
		return
	}
	t.Enabled = true
	if err := s.store.SetTOTP(t); err != nil {
		internalError(w, err)
		return
	}
	s.mu.Lock()
	s.setupCode, s.setupToken = "", "" // setup is complete: TOTP now guards remote access
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) totpDisable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	t, err := s.store.TOTP()
	if err != nil {
		internalError(w, err)
		return
	}
	if !t.Enabled {
		fail(w, http.StatusConflict, "TOTP is not enabled")
		return
	}
	if code, msg := s.checkFactor(w, r, t.Secret, req.Code, true); code != 0 {
		fail(w, code, msg)
		return
	}
	if err := s.store.ClearTOTP(); err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) listItems(w http.ResponseWriter, r *http.Request) {
	entries, err := s.store.Items()
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *server) putItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		fail(w, http.StatusBadRequest, "invalid item id")
		return
	}
	var req struct {
		Ciphertext []byte `json:"ciphertext"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !bytes.HasPrefix(req.Ciphertext, []byte(ageHeader)) {
		fail(w, http.StatusBadRequest, "ciphertext is not an age file")
		return
	}
	if !s.keyAccepted(w, req.Ciphertext) {
		return
	}
	// If-Match carries the ETag the client read: a write over a newer
	// version fails instead of overwriting it in silence. "If-None-Match: *"
	// creates the item only if the id is free.
	var err error
	if r.Header.Get("If-None-Match") == "*" {
		err = s.store.Create(id, req.Ciphertext)
	} else {
		err = s.store.Put(id, req.Ciphertext, strings.Trim(r.Header.Get("If-Match"), `"`))
	}
	if errors.Is(err, store.ErrConflict) {
		fail(w, http.StatusPreconditionFailed, "item changed since it was read")
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	s.changes.notify()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) deleteItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		fail(w, http.StatusBadRequest, "invalid item id")
		return
	}
	err := s.store.MoveToTrash(id, strings.Trim(r.Header.Get("If-Match"), `"`), s.now())
	if errors.Is(err, store.ErrRekeyPending) {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusNotFound, "no such item")
		return
	} else if errors.Is(err, store.ErrConflict) {
		fail(w, http.StatusPreconditionFailed, "item changed since it was read")
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	s.changes.notify()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) lock(w http.ResponseWriter, r *http.Request) {
	token, fromCookie := sessionToken(r)
	if err := s.store.DeleteSession(tokenHash(token)); err != nil {
		internalError(w, err)
		return
	}
	if fromCookie {
		setSessionCookie(w, r, "", -1)
	}
	w.WriteHeader(http.StatusNoContent)
}

// putBlob stores an attachment, encrypted by the client, streamed to disk.
// Attachments are immutable: a new version gets a new id.
func (s *server) putBlob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		fail(w, http.StatusBadRequest, "invalid blob id")
		return
	}
	body := bufio.NewReaderSize(r.Body, store.HeaderSize)
	head, _ := body.Peek(store.HeaderSize) // a shorter attachment holds its whole header
	if !bytes.HasPrefix(head, []byte(ageHeader)) {
		fail(w, http.StatusBadRequest, "attachment is not an age file")
		return
	}
	if !s.keyAccepted(w, head) {
		return
	}
	err := s.store.PutBlob(id, body)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		fail(w, http.StatusRequestEntityTooLarge, "attachment too large")
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// keyAccepted refuses a file encrypted to X25519 once the vault uses, or is
// converting to, a hybrid key: the vault identity could not read it after the
// conversion.
func (s *server) keyAccepted(w http.ResponseWriter, head []byte) bool {
	pq, err := s.store.PostQuantumOnly()
	if err != nil {
		internalError(w, err)
		return false
	}
	if pq && !store.PostQuantum(head) {
		fail(w, http.StatusConflict, "the vault uses a hybrid post-quantum key: unlock again to encrypt to it")
		return false
	}
	return true
}

func (s *server) listBlobs(w http.ResponseWriter, r *http.Request) {
	ids, err := s.store.BlobIDs()
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ids)
}

// startRekey records the hybrid key a vault converts to. kf rekey then
// re-encrypts every item and attachment and calls finishRekey.
func (s *server) startRekey(w http.ResponseWriter, r *http.Request) {
	if s.family != nil {
		fail(w, http.StatusConflict, "detach family membership and disable family mode before rekey")
		return
	}
	var req store.Rekey
	if !decode(w, r, &req) {
		return
	}
	if !bytes.HasPrefix(req.Identity, []byte(ageHeader)) {
		fail(w, http.StatusBadRequest, "identity is not an age file")
		return
	}
	if !strings.HasPrefix(req.Recipient, "age1pq1") {
		fail(w, http.StatusBadRequest, "recipient is not a hybrid age recipient")
		return
	}
	if _, err := vault.ParseRecipient(req.Recipient); err != nil {
		fail(w, http.StatusBadRequest, "recipient is not a hybrid age recipient")
		return
	}
	revoked, err := s.store.StartRekey(req)
	if errors.Is(err, store.ErrTrashNotEmpty) || errors.Is(err, store.ErrRekeyPending) || errors.Is(err, store.ErrDepositsWaiting) {
		fail(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"revokedDepositKeys": revoked})
}

// finishRekey swaps the vault key and closes every session: a client that
// unlocked with the old identity must unlock again.
func (s *server) finishRekey(w http.ResponseWriter, r *http.Request) {
	if err := s.store.FinishRekey(); errors.Is(err, store.ErrNotConverted) || errors.Is(err, store.ErrNoRekey) {
		fail(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) getBlob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		fail(w, http.StatusBadRequest, "invalid blob id")
		return
	}
	f, err := s.store.Blob(id)
	if errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusNotFound, "no such attachment")
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	io.Copy(w, f)
}

func (s *server) deleteBlob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.ValidID(id) {
		fail(w, http.StatusBadRequest, "invalid blob id")
		return
	}
	err := s.store.DeleteBlob(id)
	if errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusNotFound, "no such attachment")
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func alive(w http.ResponseWriter, r *http.Request) {
	if !hosts.Local(r) {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"alive":true}`)
}

// health reports what the server knows about the vault: counts and sizes of
// the ciphertext it stores, free disk space, sessions. It never sees a name
// or a value: content indicators are computed by the clients.
func (s *server) health(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.Usage()
	if err != nil {
		internalError(w, err)
		return
	}
	t, err := s.store.TOTP()
	if err != nil {
		internalError(w, err)
		return
	}
	sessions, err := s.store.SessionCount()
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"api":            "v1",
		"version":        version.Version,
		"items":          u.Items,
		"blobs":          u.Blobs,
		"blob_bytes":     u.BlobBytes,
		"free_bytes":     u.FreeBytes,
		"max_blob":       s.maxBlob,
		"totp":           t.Enabled,
		"sessions":       sessions,
		"uptime_seconds": int64(s.now().Sub(s.started).Seconds()),
	})
}
