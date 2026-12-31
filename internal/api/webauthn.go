package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

type registeredKey struct {
	ID         string
	Name       string
	RP         string
	Credential webauthn.Credential
}

type webOwner struct {
	Handle []byte
	Keys   []registeredKey
	rp     string
}

func (u webOwner) WebAuthnID() []byte { return u.Handle }

func (u webOwner) WebAuthnName() string { return "Keyfold" }

func (u webOwner) WebAuthnDisplayName() string { return "Keyfold" }

func (u webOwner) WebAuthnCredentials() []webauthn.Credential {
	var credentials []webauthn.Credential
	for _, k := range u.Keys {
		if k.RP == u.rp {
			credentials = append(credentials, k.Credential)
		}
	}
	return credentials
}

type ceremony struct {
	origin, ownerSession, name, factor string
	expires                            time.Time
	session                            webauthn.SessionData
}

type ceremonies struct {
	mu      sync.Mutex
	pending map[string]ceremony
}

func (m *ceremonies) add(c ceremony, now time.Time) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range m.pending {
		if !v.expires.After(now) {
			delete(m.pending, k)
		}
	}
	if len(m.pending) >= maxChallenges {
		return ""
	}
	id := randomHex(24)
	c.expires = now.Add(challengeTTL)
	m.pending[id] = c
	return id
}

func (m *ceremonies) take(id string, now time.Time) (ceremony, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.pending[id]
	delete(m.pending, id)
	return c, ok && c.expires.After(now)
}

// Only an explicitly configured HTTPS host on its standard port is an RP.
// No reliance on forwarded headers, extension origins or development origins.
func (s *server) webAuthnRP(r *http.Request) (*webauthn.WebAuthn, bool) {
	host := strings.ToLower(r.Host)
	if strings.Contains(host, ":") || !slices.Contains(s.hosts, host) || r.Header.Get("Origin") != "https://"+host {
		return nil, false
	}
	rp, err := webauthn.New(&webauthn.Config{RPID: host, RPDisplayName: "Keyfold", RPOrigins: []string{"https://" + host}})
	return rp, err == nil
}

func (s *server) registerWebAuthn(mux *http.ServeMux) {
	m := &ceremonies{pending: map[string]ceremony{}}
	for _, operation := range []string{"list", "register", "confirm", "remove", "login", "verify"} {
		var handler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) { s.webAuthnRequest(w, r, m, operation) }
		if operation != "login" && operation != "verify" {
			handler = s.auth(handler)
		}
		mux.HandleFunc("POST /api/v1/webauthn/"+operation, s.limitCalls(handler))
	}
}

func (s *server) webAuthnRequest(w http.ResponseWriter, r *http.Request, m *ceremonies, operation string) {
	reject := func() { fail(w, http.StatusForbidden, "WebAuthn verification unavailable or refused") }
	rp, ok := s.webAuthnRP(r)
	if !ok {
		reject()
		return
	}
	factor, err := s.store.TOTP()
	if err != nil || !factor.Enabled {
		reject()
		return
	}
	previous, err := s.store.WebAuthn()
	if err != nil {
		internalError(w, err)
		return
	}
	u := webOwner{rp: strings.ToLower(r.Host)}
	if len(previous) > 0 && json.Unmarshal(previous, &u) != nil {
		reject()
		return
	}
	var req struct {
		Code, Name, ID, Email string
		Credential            json.RawMessage
	}
	if !decode(w, r, &req) {
		return
	}
	token, _ := sessionToken(r)
	current := tokenHash(token)
	origin := r.Header.Get("Origin")
	binding := tokenHash(factor.Secret)
	if operation == "list" {
		keys := []map[string]string{}
		for _, k := range u.Keys {
			if k.RP == u.rp {
				keys = append(keys, map[string]string{"id": k.ID, "name": k.Name})
			}
		}
		writeJSON(w, 200, keys)
		return
	}
	if operation == "register" || operation == "remove" {
		if status, msg := s.checkTOTP(w, r, factor.Secret, req.Code); status != 0 {
			fail(w, status, msg)
			return
		}
	}
	switch operation {
	case "login", "register":
		var options any
		var session *webauthn.SessionData
		c := ceremony{origin: origin, factor: binding}
		if operation == "register" {
			name := strings.TrimSpace(req.Name)
			if name == "" || len(name) > 100 || len(u.Keys) >= 20 {
				reject()
				return
			}
			if len(u.Handle) == 0 {
				u.Handle = []byte(randomHex(32))
			}
			c.ownerSession = current
			c.name = name
			options, session, err = rp.BeginRegistration(u, webauthn.WithExclusions(webauthn.Credentials(u.WebAuthnCredentials()).CredentialDescriptors()),
				webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired, ResidentKey: protocol.ResidentKeyRequirementPreferred}))
		} else {
			if s.ownerEmail != "" && !strings.EqualFold(strings.TrimSpace(req.Email), s.ownerEmail) {
				reject()
				return
			}
			options, session, err = rp.BeginLogin(u, webauthn.WithUserVerification(protocol.VerificationRequired))
		}
		if err != nil {
			reject()
			return
		}
		c.session = *session
		id := m.add(c, s.now())
		if id == "" {
			fail(w, 429, "too many challenges")
			return
		}
		writeJSON(w, 200, map[string]any{"id": id, "options": options})
		return
	case "confirm", "verify":
		c, ok := m.take(req.ID, s.now())
		if !ok || c.origin != origin || c.factor != binding {
			reject()
			return
		}
		if operation == "confirm" {
			if c.ownerSession != current || len(u.Keys) >= 20 {
				reject()
				return
			}
			if len(u.Handle) == 0 {
				u.Handle = c.session.UserID
			}
			parsed, err := protocol.ParseCredentialCreationResponseBytes(req.Credential)
			if err != nil {
				reject()
				return
			}
			key, err := rp.CreateCredential(u, c.session, parsed)
			if err != nil {
				reject()
				return
			}
			for _, k := range u.Keys {
				if bytes.Equal(k.Credential.ID, key.ID) {
					reject()
					return
				}
			}
			u.Keys = append(u.Keys, registeredKey{ID: randomHex(16), Name: c.name, RP: u.rp, Credential: *key})
		} else {
			if c.ownerSession != "" || !bytes.Equal(u.Handle, c.session.UserID) {
				reject()
				return
			}
			parsed, err := protocol.ParseCredentialRequestResponseBytes(req.Credential)
			if err != nil {
				reject()
				return
			}
			key, err := rp.ValidateLogin(u, c.session, parsed)
			if err != nil || key.Authenticator.CloneWarning {
				reject()
				return
			}
			i := slices.IndexFunc(u.Keys, func(k registeredKey) bool { return k.RP == u.rp && bytes.Equal(k.Credential.ID, key.ID) })
			if i < 0 {
				reject()
				return
			}
			u.Keys[i].Credential = *key
		}
	case "remove":
		i := slices.IndexFunc(u.Keys, func(k registeredKey) bool { return k.RP == u.rp && k.ID == req.ID })
		if i < 0 {
			reject()
			return
		}
		u.Keys = slices.Delete(u.Keys, i, i+1)
	}
	data, err := json.Marshal(u)
	if err != nil || s.store.SaveWebAuthn(previous, data, factor.Secret) != nil {
		reject()
		return
	}
	if operation == "verify" {
		// Exactly like a verified TOTP, only release the password-wrapped identity.
		// The ordinary vault challenge remains mandatory to create a session.
		id, recipient, err := s.store.Identity()
		if err != nil {
			internalError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"identity": id, "recipient": recipient})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
