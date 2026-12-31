package api

import (
	"net/http"
	"sync"
	"time"
)

// Each server has its own random cursor. Restarting a host or missing
// several writes produces one invalidation, without exposing item metadata.
type changeFeed struct {
	mu       sync.Mutex
	revision string
	next     chan struct{}
}

func (f *changeFeed) current() (string, <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.next == nil {
		f.next = make(chan struct{})
		f.revision = randomHex(16)
	}
	return f.revision, f.next
}

func (f *changeFeed) notify() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.next != nil {
		close(f.next)
		f.next = nil
	}
}

func (s *server) listChanges(w http.ResponseWriter, r *http.Request) {
	revision, changed := s.changes.current()
	if r.URL.Query().Get("since") == revision {
		select {
		case <-r.Context().Done():
			return
		case <-changed:
		case <-time.After(20 * time.Second):
		}
		// The session could have expired or been revoked during the wait.
		if live, err := s.liveSession(r); err != nil {
			internalError(w, err)
			return
		} else if !live {
			fail(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		revision, _ = s.changes.current()
	}
	writeJSON(w, http.StatusOK, map[string]string{"revision": revision})
}
