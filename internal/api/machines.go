package api

import (
	"encoding/json"
	"errors"
	"keyfold/internal/store"
	"net/http"
	"strings"
)

func (s *server) machineRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/machines", s.auth(s.machines))
	mux.HandleFunc("POST /api/v1/machines/challenge", s.auth(s.machineChallenge))
	mux.HandleFunc("POST /api/v1/machines/change", s.auth(s.changeMachine))
	mux.HandleFunc("POST /api/v1/machines/check", s.limitCalls(s.checkMachine))
}

type machineChange struct {
	Action    string        `json:"action"`
	Machine   store.Machine `json:"machine"`
	Challenge string        `json:"challenge"`
	Answer    []byte        `json:"answer"`
}

// Bind the one-use owner proof to the entire intended change.
func (m machineChange) scope() string {
	body, _ := json.Marshal(m.Machine)
	return "machine:" + m.Action + ":" + tokenHash(string(body))
}

func (s *server) machineChallenge(w http.ResponseWriter, r *http.Request) {
	var change machineChange
	if !decode(w, r, &change) {
		return
	}
	switch change.Action {
	case "enroll", "rotate", "disable", "revoke":
	default:
		fail(w, 400, "invalid machine action")
		return
	}
	token, _ := sessionToken(r)
	s.issueChallenge(w, tokenHash(token), change.scope())
}
func (s *server) changeMachine(w http.ResponseWriter, r *http.Request) {
	var change machineChange
	if !decode(w, r, &change) {
		return
	}
	if !s.consumeOwnerProof(r, change.Challenge, change.Answer, change.scope()) {
		fail(w, 403, "fresh authorization required")
		return
	}
	var secret, hash string
	if change.Action == "enroll" || change.Action == "rotate" {
		secret = randomHex(32)
		hash = tokenHash(secret)
	}
	err := s.store.ChangeMachine(change.Action, change.Machine, hash, s.now())
	if errors.Is(err, store.ErrConflict) {
		fail(w, 409, "invalid machine scope or state")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, struct {
		Token string `json:"token,omitempty"`
	}{secret})
}
func (s *server) machines(w http.ResponseWriter, _ *http.Request) {
	list, err := s.store.Machines()
	if err != nil {
		internalError(w, err)
		return
	}
	for i, m := range list {
		if m.State == "enabled" && !s.now().Before(m.Expires) {
			list[i].State = "expired"
		}
	}
	writeJSON(w, 200, list)
}
func (s *server) checkMachine(w http.ResponseWriter, r *http.Request) {
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Machine ")
	if !ok || len(r.Header.Values("Authorization")) != 1 || r.Header.Get("Cookie") != "" || !depositToken.MatchString(secret) {
		fail(w, 403, "machine denied")
		return
	}
	var scope store.Machine
	if !decode(w, r, &scope) {
		return
	}
	allowed, err := s.store.AuthorizeMachine(scope, tokenHash(secret), s.now())
	if err != nil {
		internalError(w, err)
		return
	}
	if !allowed {
		fail(w, 403, "machine denied")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
