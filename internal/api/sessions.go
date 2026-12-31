package api

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"keyfold/internal/store"
)

// Request headers are self-reported. Only keep known display names, never the
// raw header, version, device model or any value used to authorize a request.
func sessionAgent(r *http.Request) store.SessionAgent {
	var agent store.SessionAgent
	ua := r.UserAgent()
	brands := r.Header.Get("Sec-CH-UA")
	has := func(token string) bool { return strings.Contains(ua, token) }
	// Most Chromium browsers also advertise Chrome and Safari.
	switch {
	case has("Edg/"), has("EdgA/"), has("EdgiOS/"), has("Edge/"), strings.Contains(brands, `"Microsoft Edge"`):
		agent.Browser = "Edge"
	case has("OPR/"), has("OPiOS/"), has("Opera/"):
		agent.Browser = "Opera"
	case has("SamsungBrowser/"):
		agent.Browser = "Samsung Internet"
	case strings.Contains(brands, `"Brave"`):
		agent.Browser = "Brave"
	case has("Firefox/"), has("FxiOS/"):
		agent.Browser = "Firefox"
	case has("Chromium/"):
		agent.Browser = "Chromium"
	case has("Chrome/"), has("CriOS/"):
		agent.Browser = "Chrome"
	case has("Safari/") && has("Version/"):
		agent.Browser = "Safari"
	}
	switch {
	case has("iPad"):
		agent.Platform = "iPadOS"
	case has("iPhone"), has("iPod"):
		agent.Platform = "iOS"
	case has("Android"):
		agent.Platform = "Android"
	case has("Windows NT"):
		agent.Platform = "Windows"
	case has("CrOS"):
		agent.Platform = "ChromeOS"
	case has("Macintosh"), has("Mac OS X"):
		agent.Platform = "macOS"
	case has("Linux"):
		agent.Platform = "Linux"
	}
	return agent
}

func (s *server) listSessions(w http.ResponseWriter, r *http.Request) {
	token, _ := sessionToken(r)
	list, err := s.store.Sessions(tokenHash(token), s.now())
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// Bind the one-use proof to both caller and intended scope. A login challenge
// cannot double as permission to revoke another session, or vice versa.
func (s *server) revokeChallenge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Device string `json:"device"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !store.ValidID(req.Device) && req.Device != "others" {
		fail(w, http.StatusBadRequest, "invalid device")
		return
	}
	token, _ := sessionToken(r)
	s.issueChallenge(w, tokenHash(token), req.Device)
}

func (s *server) revokeSessions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     string `json:"id"`
		Device string `json:"device"`
		Answer []byte `json:"answer"`
	}
	if !decode(w, r, &req) {
		return
	}
	token, _ := sessionToken(r)
	current := tokenHash(token)
	if (!store.ValidID(req.Device) && req.Device != "others") || !s.consumeOwnerProof(r, req.ID, req.Answer, req.Device) {
		fail(w, http.StatusForbidden, "fresh authorization required")
		return
	}
	n, err := s.store.RevokeSessions(current, req.Device, s.now())
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"revoked": n})
}

func (s *server) consumeOwnerProof(r *http.Request, id string, answer []byte, scope string) bool {
	token, _ := sessionToken(r)
	s.mu.Lock()
	c, ok := s.challenges[id]
	delete(s.challenges, id)
	s.mu.Unlock()
	return ok && token != "" && c.revokeFor == tokenHash(token) && scope == c.device && s.now().Before(c.expires) && subtle.ConstantTimeCompare(c.answer, answer) == 1
}
