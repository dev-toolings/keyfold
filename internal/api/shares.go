package api

import (
	"bytes"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// A share is a short-lived, separate ciphertext. It must not be copied into
// vault backups or live past a server restart. Each tenant owns its own map.
type shareStore struct {
	mu    sync.Mutex
	links map[string]*temporaryShare
}

type shareInfo struct {
	ID      string    `json:"id"`
	Expires time.Time `json:"expires"`
	Reads   int       `json:"reads"`
}

type temporaryShare struct {
	shareInfo
	ciphertext []byte
	timer      *time.Timer
}

func sharesEnabled(r *http.Request) bool {
	host := os.Getenv("KEYFOLD_SHARES_HOST")
	return host != "" && strings.EqualFold(host, r.Host)
}

// No URL path or query contains a capability. The receiver submits its
// random access token in the request body and never sends the fragment key.
func (s *server) shareRoutes(mux *http.ServeMux) {
	enabled := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !sharesEnabled(r) {
				unavailableShare(w)
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("GET /api/v1/shares", enabled(s.auth(s.listShares)))
	mux.HandleFunc("POST /api/v1/shares", enabled(s.auth(s.createShare)))
	mux.HandleFunc("POST /api/v1/shares/revoke", enabled(s.auth(s.revokeShare)))
	mux.HandleFunc("POST /api/v1/shares/open", enabled(s.limitCalls(s.openShare)))
}

func unavailableShare(w http.ResponseWriter) { fail(w, http.StatusNotFound, "share unavailable") }

func (s *server) listShares(w http.ResponseWriter, r *http.Request) {
	rows := []shareInfo{}
	s.shares.mu.Lock()
	for _, share := range s.shares.links {
		if s.now().Before(share.Expires) {
			rows = append(rows, share.shareInfo)
		}
	}
	s.shares.mu.Unlock()
	writeJSON(w, http.StatusOK, rows)
}

func (s *server) createShare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ciphertext []byte `json:"ciphertext"`
		Minutes    int    `json:"minutes"`
		Reads      int    `json:"reads"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !bytes.HasPrefix(req.Ciphertext, []byte(ageHeader+"-> scrypt ")) || len(req.Ciphertext) > 640<<10 || req.Reads < 1 || req.Reads > 10 || req.Minutes < 1 || req.Minutes > 1440 {
		fail(w, http.StatusBadRequest, "invalid share")
		return
	}
	token := randomHex(32)
	digest := tokenHash(token)
	lifetime := time.Duration(req.Minutes) * time.Minute
	id := randomHex(16)
	share := &temporaryShare{shareInfo: shareInfo{ID: id, Expires: s.now().Add(lifetime), Reads: req.Reads}, ciphertext: req.Ciphertext}
	store := &s.shares
	store.mu.Lock()
	if len(store.links) >= 32 {
		store.mu.Unlock()
		fail(w, http.StatusConflict, "too many active shares")
		return
	}
	if store.links == nil {
		store.links = make(map[string]*temporaryShare)
	}
	store.links[digest] = share
	share.timer = time.AfterFunc(lifetime, func() {
		store.mu.Lock()
		delete(store.links, digest)
		store.mu.Unlock()
	})
	store.mu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]string{"id": id, "token": token})
}

func (s *server) revokeShare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &req) {
		return
	}
	store := &s.shares
	store.mu.Lock()
	for key, share := range store.links {
		if share.ID == req.ID {
			share.timer.Stop()
			delete(store.links, key)
			break
		}
	}
	store.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) openShare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &req) {
		return
	}
	digest := tokenHash(req.Token)
	store := &s.shares
	store.mu.Lock()
	share := store.links[digest]
	if share == nil || !s.now().Before(share.Expires) {
		store.mu.Unlock()
		unavailableShare(w)
		return
	}
	share.Reads--
	if share.Reads == 0 {
		share.timer.Stop()
		delete(store.links, digest)
	}
	ciphertext := share.ciphertext
	store.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ciphertext": ciphertext})
}
