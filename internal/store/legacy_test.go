package store

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// writeLayout1 writes a layout 1 vault in dir as the previous code left it:
// one file per record, deposits dated by their files.
func writeLayout1(t *testing.T, dir string) (DepositKey, time.Time) {
	t.Helper()
	key := DepositKey{ID: strings.Repeat("c", 32), Name: "agent", TokenHash: "fake-hash", Recipient: "fake-recipient", Created: time.Unix(1_700_000_000, 0).UTC()}
	keys, _ := json.Marshal([]DepositKey{key})
	files := map[string]string{
		"version":               "1\n",
		"identity.age":          "fake-identity",
		"recipient.txt":         "age1fake\n",
		"totp.json":             `{"secret":"FAKESECRET","enabled":true}`,
		"rekey.json":            `{"identity":"ZmFrZS1uZXc=","recipient":"age1pq1fake"}`,
		"items/" + idA + ".age": "fake-ciphertext-a",
		"items/" + idB + ".age": "fake-ciphertext-b",
		"blobs/" + idA + ".age": "fake-attachment",
		"deposits/keys.json":    string(keys),
		"deposits/" + key.ID + "." + idB + ".age":              "fake deposit",
		"deposits/" + key.ID + ".catalog.age":                  "fake catalog",
		"deposits/" + strings.Repeat("d", 32) + ".catalog.age": "left by a revocation cut short",
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	arrived := time.Unix(1_800_000_000, 123).UTC()
	if err := os.Chtimes(filepath.Join(dir, "deposits", key.ID+"."+idB+".age"), arrived, arrived); err != nil {
		t.Fatal(err)
	}
	return key, arrived
}

// checkImported fails unless st holds the vault writeLayout1 wrote.
func checkImported(t *testing.T, st *Store, key DepositKey, arrived time.Time) {
	t.Helper()
	if id, rcpt, err := st.Identity(); err != nil || string(id) != "fake-identity" || rcpt != "age1fake" {
		t.Errorf("identity = %q, %q, %v", id, rcpt, err)
	}
	if totp, err := st.TOTP(); err != nil || totp != (TOTP{Secret: "FAKESECRET", Enabled: true}) {
		t.Errorf("TOTP = %+v, %v", totp, err)
	}
	if k, err := st.PendingRekey(); err != nil || k == nil || string(k.Identity) != "fake-new" || k.Recipient != "age1pq1fake" {
		t.Errorf("pending rekey = %+v, %v", k, err)
	}
	items, err := st.Items()
	if err != nil || len(items) != 2 || string(items[0].Ciphertext) != "fake-ciphertext-a" || items[1].ETag != ETag([]byte("fake-ciphertext-b")) {
		t.Errorf("items = %+v, %v", items, err)
	}
	if keys, err := st.DepositKeys(); err != nil || len(keys) != 1 || keys[0] != key {
		t.Errorf("deposit keys = %+v, %v; want %+v", keys, err, key)
	}
	if d, err := st.Deposits(); err != nil || len(d) != 1 || string(d[0].Ciphertext) != "fake deposit" || !d[0].Created.Equal(arrived) {
		t.Errorf("deposits = %+v, %v; want one dated %s", d, err, arrived)
	}
	if c, _, err := st.Catalog(key.ID); err != nil || string(c) != "fake catalog" {
		t.Errorf("catalog = %q, %v", c, err)
	}
	if _, _, err := st.Catalog(strings.Repeat("d", 32)); !os.IsNotExist(err) {
		t.Errorf("the catalog of a revoked key was imported: %v", err)
	}
}

// The vault in production is layout 1: the first start of this code must
// bring every record over, once.
func TestLockImportsALayout1Vault(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	key, arrived := writeLayout1(t, dir)
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Lock(); err != nil {
		t.Fatal(err)
	}
	checkImported(t, st, key, arrived)
	if got, err := os.ReadFile(filepath.Join(dir, "version")); err != nil || string(got) != "2\n" {
		t.Errorf("version after the import = %q, %v", got, err)
	}

	// A crash before the version was written imports again: nothing doubles.
	if err := os.WriteFile(filepath.Join(dir, "version"), []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st.lock.Close()
	if err := st.Lock(); err != nil {
		t.Fatal(err)
	}
	checkImported(t, st, key, arrived)
}

// A backup taken before the upgrade restores, and the next start imports it.
func TestRestoreOfALayout1ArchiveIsImported(t *testing.T) {
	src := filepath.Join(t.TempDir(), "old")
	key, arrived := writeLayout1(t, src)
	var archive bytes.Buffer
	if err := writeTar(&archive, src); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "restored")
	if err := Restore(dst, &archive); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Lock(); err != nil {
		t.Fatal(err)
	}
	checkImported(t, st, key, arrived)
}

// The backup unit sees the vault read-only (ReadOnlyPaths in
// keyfold-backup.service), next to a running server.
func TestBackupNeedsOnlyReadAccess(t *testing.T) {
	st, dir := vaultWithContent(t)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	var archive bytes.Buffer
	if err := Backup(dir, &archive); err != nil {
		t.Fatalf("Backup of a read-only directory: %v", err)
	}
	if err := st.Put(idA, []byte("written after the backup"), ""); err != nil {
		t.Errorf("the server cannot write after a backup: %v", err)
	}
}

// writeTar archives dir as the layout 1 Backup did: every file with its date,
// then the closing entry.
func writeTar(w io.Writer, dir string) error {
	tw := tar.NewWriter(w)
	files := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if err := tw.WriteHeader(&tar.Header{Name: filepath.ToSlash(rel), Mode: 0o600, Size: int64(len(data)), ModTime: info.ModTime(), Format: tar.FormatPAX}); err != nil {
			return err
		}
		files++
		_, err = tw.Write(data)
		return err
	})
	if err != nil {
		return err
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
