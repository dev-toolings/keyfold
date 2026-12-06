package store

import (
	"archive/tar"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// endEntry closes an archive: it holds the number of files before it. An
// archive cut short has no such entry, or the wrong count.
const endEntry = "complete"

// archiveName matches the entries a backup holds and the only ones a restore
// writes: the version, the database and the attachments, or the files of a
// layout 1 vault, which the next server start imports.
var archiveName = regexp.MustCompile(`^(version|keyfold\.db|blobs/[0-9a-f]{32}\.age|recipient\.txt|identity\.age|totp\.json|rekey\.json|items/[0-9a-f]{32}\.age|deposits/keys\.json|deposits/[0-9a-f]{32}\.([0-9a-f]{32}|catalog)\.age)$`)

// Backup writes the vault in dir to w, as a tar archive: the version, a copy
// of the database SQLite reads in one transaction, then the attachments. It
// takes no lock, needs only read access to dir and works next to a running
// server. An attachment file is replaced by a rename, never written in place,
// so each one read here is whole.
//
// Attachments are listed after the database is copied. A client uploads an
// attachment before the item that names it, so every attachment an archived
// item names was on disk by then. Only one removed during the backup can be
// missing: stop the server for a snapshot of one instant.
//
// The archive holds what dir holds: ciphertext, hashes of session and deposit
// tokens, and the TOTP secret in clear.
func Backup(dir string, w io.Writer) error {
	db, err := snapshot(dir)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(w)
	files := 0
	add := func(name string) error {
		added, err := addFile(tw, dir, name)
		if added {
			files++
		}
		return err
	}
	if err := add(versionFile); err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: dbFile, Mode: 0o600, Size: int64(len(db)), ModTime: time.Now(), Format: tar.FormatPAX}); err != nil {
		return err
	}
	if _, err := tw.Write(db); err != nil {
		return err
	}
	files++
	found, err := filepath.Glob(filepath.Join(dir, blobsDir, "*.age"))
	if err != nil {
		return err
	}
	for _, f := range found {
		if name := blobsDir + "/" + filepath.Base(f); archiveName.MatchString(name) {
			if err := add(name); err != nil {
				return err
			}
		}
	}
	count := strconv.Itoa(files)
	if err := tw.WriteHeader(&tar.Header{Name: endEntry, Mode: 0o600, Size: int64(len(count))}); err != nil {
		return err
	}
	if _, err := io.WriteString(tw, count); err != nil {
		return err
	}
	return tw.Close()
}

// snapshot returns a copy of the database of dir, read in one transaction: a
// write in progress is in it whole or not at all. It refuses a directory with
// no vault, and one a server of this layout has not opened yet.
func snapshot(dir string) ([]byte, error) {
	path := filepath.Join(dir, dbFile)
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("no vault in %s", dir)
	}
	db, err := openDB(path, true)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if _, err := setting(db, settingIdentity); errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("no vault in %s", dir)
	} else if err != nil {
		return nil, err
	}
	conn, err := db.Conn(context.Background())
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	var out []byte
	err = conn.Raw(func(c any) error {
		s, ok := c.(interface{ Serialize() ([]byte, error) })
		if !ok {
			return errors.New("the SQLite driver cannot copy a database")
		}
		out, err = s.Serialize()
		return err
	})
	return out, err
}

// addFile copies one file of dir into the archive and reports whether it did.
// One that does not exist (no version yet, or an attachment deleted since it
// was listed) is skipped. A link is refused: the archive would carry the file
// it points to. So is anything else that is not a regular file; O_NONBLOCK
// keeps the open of a named pipe from waiting for a writer before that check.
func addFile(tw *tar.Writer, dir, name string) (bool, error) {
	f, err := os.OpenFile(filepath.Join(dir, filepath.FromSlash(name)), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s is not a regular file", name)
	}
	h := &tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: info.ModTime(), Format: tar.FormatPAX}
	if err := tw.WriteHeader(h); err != nil {
		return false, err
	}
	_, err = io.Copy(tw, f)
	return err == nil, err
}

// Restore recreates in dir the vault of a Backup archive. dir must be missing
// or empty: a restore never writes over a vault. The files go to a directory
// next to dir first, renamed to dir once complete, so a failed restore leaves
// nothing behind and can be run again.
func Restore(dir string, r io.Reader) error {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s is not empty: restore into a new directory", dir)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), filepath.Base(dir)+".restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp) // no-op after the rename
	if err := os.Mkdir(filepath.Join(tmp, blobsDir), 0o700); err != nil {
		return err
	}
	tr := tar.NewReader(r)
	files, complete := 0, false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("not a whole keyfold backup: %w", err)
		}
		if complete || h.Typeflag != tar.TypeReg || (h.Name != endEntry && !archiveName.MatchString(h.Name)) {
			return fmt.Errorf("not a keyfold backup: unexpected entry %q", h.Name)
		}
		if h.Name == endEntry {
			count, err := io.ReadAll(io.LimitReader(tr, 32))
			if err != nil || strings.TrimSpace(string(count)) != strconv.Itoa(files) {
				return fmt.Errorf("not a whole keyfold backup: it announces %q files and holds %d", count, files)
			}
			complete = true
			continue
		}
		path := filepath.Join(tmp, filepath.FromSlash(h.Name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil { // items/ and deposits/ of layout 1
			return err
		}
		if err := writeAtomic(path, tr); err != nil {
			return err
		}
		// A layout 1 deposit is dated from its file: the import keeps the order they arrived in.
		if !h.ModTime.IsZero() {
			if err := os.Chtimes(path, h.ModTime, h.ModTime); err != nil {
				return err
			}
		}
		files++
	}
	if !complete {
		return errors.New("not a whole keyfold backup: it stops before its end")
	}
	if err := checkRestored(tmp); err != nil {
		return err
	}
	// rename replaces a missing or an empty directory, and nothing else: a
	// file or a vault that appeared at dir meanwhile makes it fail.
	if err := os.Rename(tmp, dir); err != nil {
		return fmt.Errorf("%s changed during the restore: %w", dir, err)
	}
	return syncDir(filepath.Dir(dir))
}

// checkRestored refuses a restored directory without a vault identity, or of
// a newer layout than this code reads. It opens the database it holds, so a
// damaged one fails here, before the rename.
func checkRestored(dir string) error {
	_, statErr := os.Stat(filepath.Join(dir, dbFile))
	if _, err := os.Stat(filepath.Join(dir, legacyIdentityFile)); err != nil && statErr != nil {
		return errors.New("not a keyfold backup: no vault identity in it")
	}
	if statErr != nil {
		return checkLayout(dir) // layout 1: the next start imports it
	}
	st, err := Open(dir)
	if err != nil {
		return err
	}
	defer st.Close()
	if !st.Initialized() {
		return errors.New("not a keyfold backup: no vault identity in it")
	}
	return nil
}
