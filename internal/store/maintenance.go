package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

const maintenanceFile = ".maintenance"

// OpenOffline opens a local development vault and takes the server's writer lock.
// Reject unexpected entries before Open can create directories or change modes.
func OpenOffline(dir string) (*Store, error) {
	info, err := os.Lstat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	case !info.IsDir():
		return nil, fmt.Errorf("%s is not a data directory", dir)
	default:
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			switch entry.Name() {
			case blobsDir, legacyItemsDir, legacyDepositsDir:
				if entry.IsDir() {
					continue
				}
			case dbFile, dbFile + "-wal", dbFile + "-shm", versionFile, lockFile, maintenanceFile,
				legacyIdentityFile, legacyRecipientFile, legacyTOTPFile, legacyRekeyFile:
				if entry.Type().IsRegular() {
					continue
				}
			default:
				if match, _ := filepath.Match(tmpPattern, entry.Name()); match && entry.Type().IsRegular() {
					continue // Lock removes temp files left by an interrupted write.
				}
			}
			return nil, fmt.Errorf("unexpected entry in data directory: %s", filepath.Join(dir, entry.Name()))
		}
	}
	st, err := Open(dir)
	if err != nil {
		return nil, err
	}
	if err := st.acquireLock(true); err != nil {
		return nil, err
	}
	return st, nil
}

// Seed initializes an empty, locked store and marks partial writes for reset.
func (s *Store) Seed(identity []byte, recipient string, entries []Entry) error {
	if s.lock == nil {
		return errors.New("seed requires the data directory lock")
	}
	if err := s.SeedReady(); err != nil {
		return err
	}
	marker := filepath.Join(s.dir, maintenanceFile)
	if err := writeAtomic(marker, strings.NewReader("seed\n")); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := s.Put(entry.ID, entry.Ciphertext, ""); err != nil {
			return err
		}
	}
	if err := s.Init(identity, recipient); err != nil {
		return err
	}
	return remove(marker)
}

// legacyFiles are the layout 1 files and directories: maintenance treats them
// as vault state.
var legacyFiles = []string{legacyIdentityFile, legacyRecipientFile, legacyTOTPFile, legacyRekeyFile, legacyItemsDir, legacyDepositsDir}

// SeedReady returns why Seed would refuse the directory, or nil when it holds
// no vault state.
func (s *Store) SeedReady() error {
	if s.Initialized() {
		return errors.New("the vault is already initialized; use an empty DATA directory for demo data")
	}
	state := errors.New("the data directory contains vault state; use an empty DATA directory for demo data")
	for _, name := range append([]string{maintenanceFile}, legacyFiles...) {
		if _, err := os.Lstat(filepath.Join(s.dir, name)); err == nil {
			return state
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	var rows int
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM settings) + (SELECT count(*) FROM items) + (SELECT count(*) FROM trash) +
		(SELECT count(*) FROM deposit_keys) + (SELECT count(*) FROM sessions)`).Scan(&rows); err != nil {
		return err
	}
	if rows != 0 {
		return state
	}
	files, err := os.ReadDir(filepath.Join(s.dir, blobsDir))
	if err != nil {
		return err
	}
	if len(files) != 0 {
		return state
	}
	return nil
}

// Reset removes the vault state while keeping the layout and writer lock.
func (s *Store) Reset() error {
	if s.lock == nil {
		return errors.New("reset requires the data directory lock")
	}
	lock, err := lockSnapshot(s.dir, unix.LOCK_EX)
	if err != nil {
		return err
	}
	defer lock.Close()
	marker := filepath.Join(s.dir, maintenanceFile)
	if err := writeAtomic(marker, strings.NewReader("reset\n")); err != nil {
		return err
	}
	// A server calls Open before trying to lock. Keep the directory it opened.
	dir := filepath.Join(s.dir, blobsDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	if err := syncDir(dir); err != nil {
		return err
	}
	for _, name := range legacyFiles {
		if err := os.RemoveAll(filepath.Join(s.dir, name)); err != nil {
			return err
		}
	}
	if err := s.write(func(tx *sql.Tx) error {
		// The cascade empties deposits and catalogs.
		for _, table := range []string{"settings", "items", "trash", "deposit_keys", "sessions"} {
			if _, err := tx.Exec(`DELETE FROM ` + table); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	// Make the deletions durable before letting the server open the vault.
	if err := syncDir(s.dir); err != nil {
		return err
	}
	return remove(marker)
}
