package api

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"keyfold/internal/store"
)

func (s *server) listTrash(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.Trash(s.now())
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *server) restoreTrash(w http.ResponseWriter, r *http.Request) {
	s.changeTrash(w, r, true)
}

func (s *server) purgeTrash(w http.ResponseWriter, r *http.Request) {
	s.changeTrash(w, r, false)
}

func (s *server) changeTrash(w http.ResponseWriter, r *http.Request, restore bool) {
	id := r.PathValue("id")
	version := strings.Trim(r.Header.Get("If-Match"), `"`)
	if !store.ValidID(id) || !store.ValidID(version) {
		fail(w, http.StatusBadRequest, "trash id and version required")
		return
	}
	var err error
	if restore {
		err = s.store.RestoreTrash(id, version, r.Header.Get("X-Keyfold-Inventory"), s.now())
	} else {
		if r.Header.Get("X-Keyfold-Confirm") != "purge" {
			fail(w, http.StatusBadRequest, "permanent deletion requires confirmation")
			return
		}
		err = s.store.PurgeTrash(id, version, s.now())
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		fail(w, http.StatusNotFound, "no such item in trash")
	case errors.Is(err, store.ErrConflict):
		fail(w, http.StatusPreconditionFailed, "inventory changed, reload before continuing")
	case err != nil:
		internalError(w, err)
	default:
		if restore {
			s.changes.notify()
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
