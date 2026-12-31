// Package store keeps the vault on disk: a SQLite database for the vault state
// and one file per attachment. It only handles ciphertext.
package store

import (
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"
)

const (
	dbFile      = "keyfold.db"
	blobsDir    = "blobs"
	versionFile = "version"
	lockFile    = ".lock"
	tmpPattern  = ".tmp-*"

	// Layout is the version of the data directory layout this code reads and
	// writes: the database and the blobs directory. Layout 1 kept every record
	// in its own file; Lock imports it (see legacy.go).
	Layout = 2
)

// Names of the settings rows: the vault's single values.
const (
	settingIdentity  = "identity"
	settingRecipient = "recipient"
	settingTOTP      = "totp"
	settingRekey     = "rekey"
)

// schema creates the tables of a new database. Times are Unix nanoseconds.
// Sessions are keyed by the SHA-256 of their token, deposit keys by the one of
// theirs: the database never holds a secret a reader could replay.
const schema = `
CREATE TABLE IF NOT EXISTS settings (
	name  TEXT PRIMARY KEY,
	value BLOB NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS items (
	id         TEXT PRIMARY KEY,
	ciphertext BLOB NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS deposit_keys (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	token_hash TEXT NOT NULL,
	recipient  TEXT NOT NULL,
	created    INTEGER NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS deposits (
	key_id     TEXT NOT NULL REFERENCES deposit_keys (id) ON DELETE CASCADE,
	id         TEXT NOT NULL,
	ciphertext BLOB NOT NULL,
	created    INTEGER NOT NULL,
	PRIMARY KEY (key_id, id)
) STRICT;
CREATE TABLE IF NOT EXISTS catalogs (
	key_id     TEXT PRIMARY KEY REFERENCES deposit_keys (id) ON DELETE CASCADE,
	ciphertext BLOB NOT NULL,
	updated    INTEGER NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	last_used  INTEGER NOT NULL,
	expires    INTEGER NOT NULL,
	idle       INTEGER NOT NULL -- 0: no idle limit
) STRICT;
` + sessionSchema + trashSchema

// sessionsIdle adds the idle column to a sessions table made before it. The
// sessions open at that time keep the 15 minute limit they were made with.
const sessionsIdle = `ALTER TABLE sessions ADD COLUMN idle INTEGER NOT NULL DEFAULT 900000000000`

var idPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ValidID reports whether id is a valid item id (and so a safe file name).
func ValidID(id string) bool { return idPattern.MatchString(id) }

// ErrConflict is returned by Put when the item changed since the caller read it.
var ErrConflict = errors.New("item changed since it was read")

// Store is a vault data directory. Its database has one connection: every
// transaction runs alone, which makes each compare-and-write atomic.
type Store struct {
	factor cipher.AEAD
	dir    string
	db     *sql.DB
	lock   *os.File // held open by Lock for the life of the process
}

// querier is a *sql.DB or a *sql.Tx.
type querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Entry is one encrypted item. ETag identifies this version of the ciphertext.
type Entry struct {
	ID         string `json:"id"`
	Ciphertext []byte `json:"ciphertext"`
	ETag       string `json:"etag"`
}

// ETag returns the version tag of a ciphertext: its SHA-256, in hex.
func ETag(ciphertext []byte) string {
	sum := sha256.Sum256(ciphertext)
	return hex.EncodeToString(sum[:])
}

// Open creates the data directory and its database if needed, and refuses a
// directory written by a newer layout than this code knows. A directory
// without a version file predates it and is layout 1: Lock imports it.
func Open(dir string) (*Store, error) {
	for _, d := range []string{dir, filepath.Join(dir, blobsDir)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
		if err := os.Chmod(d, 0o700); err != nil {
			return nil, err
		}
	}
	if err := checkLayout(dir); err != nil {
		return nil, err
	}
	db, err := openDB(filepath.Join(dir, dbFile), false)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", dbFile, err)
	}
	var hasIdle bool
	err = db.QueryRow(`SELECT count(*) > 0 FROM pragma_table_info('sessions') WHERE name = 'idle'`).Scan(&hasIdle)
	if err == nil && !hasIdle {
		_, err = db.Exec(sessionsIdle)
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", dbFile, err)
	}
	return &Store{dir: dir, db: db}, nil
}

// Close closes the database. The writer lock stays until the process exits.
func (s *Store) Close() error { return s.db.Close() }

// checkLayout refuses a directory written by a newer layout than this code reads.
func checkLayout(dir string) error {
	path := filepath.Join(dir, versionFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	v, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return fmt.Errorf("%s does not hold a layout version", path)
	}
	if v > Layout {
		return fmt.Errorf("%s has layout version %d, this keyfold-server reads up to %d: use a newer one", dir, v, Layout)
	}
	return nil
}

// openDB opens the database at path with one connection. A writer gets WAL
// mode, so a backup reads next to it, and a full sync on each commit: a change
// the caller was told is done survives a power loss. A read-only open never
// creates the file and needs no write access to the directory.
func openDB(path string, readOnly bool) (*sql.DB, error) {
	q := "_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)&_pragma=temp_store(memory)&_txlock=immediate"
	if readOnly {
		q = "mode=ro&" + q
	} else {
		// SQLite gives its -wal and -shm files the mode of the database file.
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return nil, err
		}
		f.Close()
		q += "&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)"
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?"+q)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return db, nil
}

// write runs fn in a transaction and commits it when fn returns nil.
func (s *Store) write(fn func(tx *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// setting returns a settings value, or sql.ErrNoRows.
func setting(q querier, name string) ([]byte, error) {
	var v []byte
	err := q.QueryRow(`SELECT value FROM settings WHERE name = ?`, name).Scan(&v)
	return v, err
}

func putSetting(q querier, name string, value []byte) error {
	_, err := q.Exec(`INSERT INTO settings (name, value) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`, name, value)
	return err
}

// ErrInUse is returned by Lock when another process serves the directory.
var ErrInUse = errors.New("the data directory is in use by another keyfold-server")

// lockSnapshot coordinates backups with writers across processes. The vault
// directory is a stable inode that a read-only backup can lock without
// creating files. This lock is independent of the lifetime writer lock.
func lockSnapshot(dir string, mode int) (*os.File, error) {
	f, err := os.OpenFile(dir, os.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	for {
		err := unix.Flock(int(f.Fd()), mode)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("lock vault snapshot in %s: %w", dir, err)
		}
		return f, nil
	}
}

// Lock makes this process the only server of the directory, until it exits.
// It then removes the temp files a killed blob writer left behind and brings
// the directory to Layout: both are only safe once no other server can be in
// the middle of a write.
func (s *Store) Lock() error {
	return s.acquireLock(false)
}

func (s *Store) acquireLock(offline bool) (lockErr error) {
	f, err := os.OpenFile(filepath.Join(s.dir, lockFile), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if lockErr != nil {
			f.Close()
		}
	}()
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return ErrInUse
		}
		return err
	}
	if !offline {
		if _, err := os.Lstat(filepath.Join(s.dir, maintenanceFile)); err == nil {
			return fmt.Errorf("offline maintenance was interrupted in %s: run make reset for that DATA directory", s.dir)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	snapshotLock, err := lockSnapshot(s.dir, unix.LOCK_EX)
	if err != nil {
		return err
	}
	defer snapshotLock.Close()
	for _, d := range []string{s.dir, filepath.Join(s.dir, legacyItemsDir), filepath.Join(s.dir, blobsDir)} {
		left, err := filepath.Glob(filepath.Join(d, tmpPattern))
		if err != nil {
			return err
		}
		for _, tmp := range left {
			if err := os.Remove(tmp); err != nil {
				return err
			}
		}
	}
	if err := s.upgrade(); err != nil {
		return err
	}
	s.lock = f
	return nil
}

// Initialized reports whether the vault has an identity. Init writes it with
// the recipient in one transaction, so its presence means the vault is complete.
func (s *Store) Initialized() bool {
	_, err := setting(s.db, settingIdentity)
	return err == nil
}

// Init stores the encrypted identity and its recipient. The caller makes
// sure the vault is not initialized yet.
func (s *Store) Init(identity []byte, recipient string) error {
	return s.write(func(tx *sql.Tx) error {
		if err := putSetting(tx, settingRecipient, []byte(recipient)); err != nil {
			return err
		}
		return putSetting(tx, settingIdentity, identity)
	})
}

// SetIdentity replaces the encrypted identity, after a master password change.
// The recipient does not change: it is the same identity, wrapped anew. It is
// refused during a key conversion, whose pending identity keeps the old password.
func (s *Store) SetIdentity(identity []byte) error {
	return s.write(func(tx *sql.Tx) error {
		if k, err := pendingRekey(tx); err != nil {
			return err
		} else if k != nil {
			return ErrRekeyPending
		}
		return putSetting(tx, settingIdentity, identity)
	})
}

// TOTP is the login factor. ProtectFactor optionally encrypts it at rest.
type TOTP struct {
	Secret  string `json:"secret"`
	Enabled bool   `json:"enabled"`
}

// TOTP returns the second factor state; the zero value when none is set.
func (s *Store) TOTP() (TOTP, error) {
	return s.readTOTP(s.db)
}

// SetTOTP stores the second factor state.
func (s *Store) SetTOTP(t TOTP) error {
	return s.storeFactor(s.db, t)
}

// ClearTOTP removes the second factor. Removing a missing one is not an error.
// It also removes the layout 1 file, which a directory not imported yet holds:
// the import must not bring the second factor back.
func (s *Store) ClearTOTP() error {
	if err := s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM settings WHERE name IN (?,?,?)`, settingTOTP, settingRecovery, settingWebAuthn); err != nil {
			return err
		}
		if s.factor != nil {
			return s.storeFactor(tx, TOTP{})
		}
		return nil
	}); err != nil {
		return err
	}
	if err := remove(filepath.Join(s.dir, legacyTOTPFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Identity returns the encrypted identity and the recipient. A vault not
// initialized returns an error matching os.ErrNotExist.
func (s *Store) Identity() ([]byte, string, error) {
	id, err := setting(s.db, settingIdentity)
	if err != nil {
		return nil, "", notExist(err)
	}
	rcpt, err := setting(s.db, settingRecipient)
	if err != nil {
		return nil, "", notExist(err)
	}
	return id, string(rcpt), nil
}

// notExist turns sql.ErrNoRows into os.ErrNotExist, the error callers check.
func notExist(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return os.ErrNotExist
	}
	return err
}

// Items returns every encrypted item, by id.
func (s *Store) Items() ([]Entry, error) {
	return items(s.db)
}

func items(q querier) ([]Entry, error) {
	rows, err := q.Query(`SELECT id, ciphertext FROM items ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Ciphertext); err != nil {
			return nil, err
		}
		e.ETag = ETag(e.Ciphertext)
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// item returns the ciphertext of one item, or sql.ErrNoRows.
func item(q querier, id string) ([]byte, error) {
	var c []byte
	err := q.QueryRow(`SELECT ciphertext FROM items WHERE id = ?`, id).Scan(&c)
	return c, err
}

// Put writes an item. id must be valid. A non-empty ifMatch must be the ETag
// of the stored item, or Put returns ErrConflict and writes nothing.
func (s *Store) Put(id string, ciphertext []byte, ifMatch string) error {
	if !ValidID(id) {
		return errors.New("invalid item id")
	}
	return s.write(func(tx *sql.Tx) error {
		if ifMatch != "" {
			current, err := item(tx, id)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrConflict
			}
			if err != nil {
				return err
			}
			if ETag(current) != ifMatch {
				return ErrConflict
			}
		}
		_, err := tx.Exec(`INSERT INTO items (id, ciphertext) VALUES (?, ?)
			ON CONFLICT (id) DO UPDATE SET ciphertext = excluded.ciphertext`, id, ciphertext)
		return err
	})
}

// Create writes an item that must not exist yet, or returns ErrConflict and
// writes nothing.
func (s *Store) Create(id string, ciphertext []byte) error {
	if !ValidID(id) {
		return errors.New("invalid item id")
	}
	res, err := s.db.Exec(`INSERT INTO items (id, ciphertext) VALUES (?, ?) ON CONFLICT (id) DO NOTHING`, id, ciphertext)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrConflict
	}
	return nil
}

// Delete removes an item. id must be valid. Deleting a missing item returns
// an error matching os.ErrNotExist. A non-empty ifMatch must be the ETag of
// the stored item, or Delete returns ErrConflict and removes nothing.
func (s *Store) Delete(id, ifMatch string) error {
	return s.MoveToTrash(id, ifMatch, time.Now())
}

// PutBlob streams an encrypted attachment to disk. id must be valid. Nothing
// is stored if r fails before its end.
func (s *Store) PutBlob(id string, r io.Reader) error {
	if !ValidID(id) {
		return errors.New("invalid blob id")
	}
	return writeAtomicRename(s.blobPath(id), r, func(old, new string) error {
		lock, err := lockSnapshot(s.dir, unix.LOCK_EX)
		if err != nil {
			return err
		}
		defer lock.Close()
		return os.Rename(old, new)
	})
}

// Blob opens an encrypted attachment. A missing one returns an error matching
// os.ErrNotExist.
func (s *Store) Blob(id string) (*os.File, error) {
	if !ValidID(id) {
		return nil, errors.New("invalid blob id")
	}
	return os.Open(s.blobPath(id))
}

// BlobIDs lists the stored attachments.
func (s *Store) BlobIDs() ([]string, error) {
	files, err := filepath.Glob(filepath.Join(s.dir, blobsDir, "*.age"))
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, f := range files {
		if id := strings.TrimSuffix(filepath.Base(f), ".age"); ValidID(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// DeleteBlob removes an attachment. A missing one returns an error matching
// os.ErrNotExist.
func (s *Store) DeleteBlob(id string) error {
	if !ValidID(id) {
		return errors.New("invalid blob id")
	}
	lock, err := lockSnapshot(s.dir, unix.LOCK_EX)
	if err != nil {
		return err
	}
	defer lock.Close()
	// Legacy clients eagerly delete attachments after deleting an item.
	// The server cannot tell which encrypted records refer to a blob. Leave
	// ciphertext in place whenever a recoverable record might reference it.
	return s.write(func(tx *sql.Tx) error {
		var protected bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM trash)").Scan(&protected); err != nil {
			return err
		}
		if protected {
			return nil
		}
		return remove(s.blobPath(id))
	})
}

// Usage counts the stored items and attachments, and the free space left on
// the data directory's file system.
type Usage struct {
	Items     int    `json:"items"`
	Blobs     int    `json:"blobs"`
	BlobBytes int64  `json:"blob_bytes"`
	FreeBytes uint64 `json:"free_bytes"`
}

func (s *Store) Usage() (Usage, error) {
	var u Usage
	if err := s.db.QueryRow(`SELECT count(*) FROM items`).Scan(&u.Items); err != nil {
		return u, err
	}
	blobs, err := filepath.Glob(filepath.Join(s.dir, blobsDir, "*.age"))
	if err != nil {
		return u, err
	}
	for _, b := range blobs {
		info, err := os.Stat(b)
		if err != nil {
			return u, err
		}
		u.Blobs++
		u.BlobBytes += info.Size()
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(s.dir, &fs); err != nil {
		return u, err
	}
	u.FreeBytes = fs.Bavail * uint64(fs.Bsize)
	return u, nil
}

func (s *Store) blobPath(id string) string {
	return filepath.Join(s.dir, blobsDir, id+".age")
}

// writeAtomic streams r to a 0600 temp file in the target directory, renames
// it over path, then flushes the directory. Nothing is stored if r fails
// before its end.
func writeAtomic(path string, r io.Reader) error {
	return writeAtomicRename(path, r, os.Rename)
}

// writeAtomicRename allows a caller to lock just the publication step, after
// the reader has streamed to disk.
func writeAtomicRename(path string, r io.Reader, rename func(old, new string) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), tmpPattern)
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // no-op after a successful rename
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := rename(tmp, path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

// syncDir flushes a directory: without it, a file renamed or removed there can
// be back in its former state after a power loss, although the caller was told
// the change was done. Its error says the change is made and not flushed, so
// that nobody takes it for a change that did not happen.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err == nil {
		err = d.Sync()
		d.Close()
	}
	if err != nil {
		return fmt.Errorf("the change in %s is made but not flushed to disk: %w", dir, err)
	}
	return nil
}

// remove deletes a file and flushes its directory.
func remove(path string) error {
	if err := os.Remove(path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}
