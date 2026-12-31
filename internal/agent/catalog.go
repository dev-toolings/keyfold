package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"keyfold/internal/catalog"
)

const maxCatalog = 1 << 20

var (
	profileName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
	digest      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	errCatalog  = errors.New("invalid or unsafe catalog approval")
)

func catalogPath(server, profile string, create bool) (string, error) {
	if server == "" || !profileName.MatchString(profile) {
		return "", errCatalog
	}
	return privateConfigPath("catalogs", catalog.Digest([2]string{server, profile}), create)
}

// ProjectProfilePath keeps generated agent profiles outside the checkout.
func ProjectProfilePath(id string, create bool) (string, error) {
	if !digest.MatchString(id) {
		return "", errors.New("invalid project identifier")
	}
	return privateConfigPath("projects", id, create)
}

// FolderSocket identifies a single canonical working directory on this
// server. Never search parents or pick an unrelated active session.
func FolderSocket(server string) (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	id := catalog.Digest([2]string{server, root})
	return SiblingPath(server, "p"+id[:20]), nil
}

// GrantDir holds the standing grants of this user, sealed for this machine.
func GrantDir(create bool) (string, error) {
	path, err := privateConfigPath("grants", "x", create)
	return filepath.Dir(path), err
}

func privateConfigPath(area, id string, create bool) (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	parent := filepath.Join(config, "keyfold")
	if create {
		if err := os.MkdirAll(parent, 0700); err != nil {
			return "", err
		}
	}
	dir, err := ownDir(filepath.Join(parent, area), create)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, id+".json"), nil
}

func catalogInfo(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() || info.Mode() != 0600 || info.Size() > maxCatalog {
		return nil, errCatalog
	}
	return info, nil
}

func decodeCatalog(data []byte) (catalog.State, error) {
	var state catalog.State
	if json.Unmarshal(data, &state) != nil || state == nil {
		return nil, errCatalog
	}
	// The owner writes encoding/json's exact representation. Reject
	// duplicate or unknown fields before applying any approval.
	encoded, err := json.Marshal(state)
	if err != nil || !bytes.Equal(encoded, data) {
		return nil, errCatalog
	}
	for service, s := range state {
		if !profileName.MatchString(service) || s.Bindings == nil || s.Tools == nil {
			return nil, errCatalog
		}
		for _, entries := range []map[string]string{s.Bindings, s.Tools} {
			for key, value := range entries {
				if strings.TrimSpace(key) == "" || !digest.MatchString(value) {
					return nil, errCatalog
				}
			}
		}
	}
	return state, nil
}

// Catalog reads the persisted approvals for an exact server and profile pair.
func Catalog(server, profile string) (catalog.State, error) {
	path, err := catalogPath(server, profile, false)
	if errors.Is(err, os.ErrNotExist) {
		return catalog.State{}, nil
	}
	if err != nil {
		return nil, err
	}
	prior, err := catalogInfo(path)
	if errors.Is(err, os.ErrNotExist) {
		return catalog.State{}, nil
	}
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(prior, info) {
		return nil, errCatalog
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCatalog+1))
	if err != nil || len(data) > maxCatalog {
		return nil, errCatalog
	}
	return decodeCatalog(data)
}

// ApproveCatalog atomically replaces a private file containing names and digests.
func ApproveCatalog(server, profile string, state catalog.State) error {
	data, err := json.Marshal(state)
	if err != nil || len(data) > maxCatalog {
		return errCatalog
	}
	if _, err := decodeCatalog(data); err != nil {
		return err
	}
	path, err := catalogPath(server, profile, true)
	if err != nil {
		return err
	}
	if _, err := catalogInfo(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".approval-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
