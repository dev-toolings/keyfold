package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"filippo.io/age"

	"keyfold/internal/store"
)

func TestBackupFileIsPrivateAndNeverOverwritten(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Init([]byte("fake-identity"), "age1fake"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "vault.tar")
	if err := backupTo(data, file, ""); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 || info.Size() == 0 {
		t.Errorf("backup file: %v, %v", info, err)
	}
	if err := backupTo(data, file, ""); err == nil {
		t.Error("a second backup wrote over the first file")
	}
	if err := restoreFrom(filepath.Join(dir, "restored"), file, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Open(filepath.Join(dir, "restored")); err != nil || !got.Initialized() {
		t.Errorf("the restored directory holds no vault: %v", err)
	}

	// A failed backup leaves no file to be taken for a good one, and a
	// finished one no partial file.
	empty := filepath.Join(dir, "empty.tar")
	if err := backupTo(filepath.Join(dir, "no-vault"), empty, ""); err == nil {
		t.Error("backup of a directory without a vault succeeded")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tar*")); len(left) != 1 || left[0] != file {
		t.Errorf("archive files in the directory: %v, want %s only", left, file)
	}
}

func TestBackupFileDiscardsFailedCaptureAndAllowsRetry(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Init([]byte("fake-identity"), "age1fake"); err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(dir, "previous.tar")
	if err := backupTo(data, previous, ""); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(previous)
	if err != nil {
		t.Fatal(err)
	}

	badBlob := filepath.Join(data, "blobs", "00000000000000000000000000000001.age")
	if err := os.Mkdir(badBlob, 0o700); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(dir, "next.tar")
	if err := backupTo(data, next, ""); err == nil {
		t.Fatal("backup accepted a non-regular attachment")
	}
	if _, err := os.Stat(next); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed capture left a final archive: %v", err)
	}
	if left, err := filepath.Glob(next + ".partial-*"); err != nil || len(left) != 0 {
		t.Fatalf("failed capture left temporary archives: %v (%v)", left, err)
	}
	if got, err := os.ReadFile(previous); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("failed capture changed the preceding archive: %v", err)
	}
	if err := os.Remove(badBlob); err != nil {
		t.Fatal(err)
	}
	if err := backupTo(data, next, ""); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if err := restoreFrom(filepath.Join(dir, "restored"), next, ""); err != nil {
		t.Fatalf("restoring the retry failed: %v", err)
	}
}

func TestEncryptedBackupRoundTrip(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "vault")
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Init([]byte("sample-identity"), "sample-recipient"); err != nil {
		t.Fatal(err)
	}
	secondFactor := store.TOTP{Secret: "sample-second-factor", Enabled: true}
	if err := st.SetTOTP(secondFactor); err != nil {
		t.Fatal(err)
	}
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	recipient := filepath.Join(dir, "recipient")
	identity := filepath.Join(dir, "identity")
	if err := os.WriteFile(recipient, []byte(key.Recipient().String()+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(identity, []byte("# recovery identity\n"+key.String()+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "vault.tar.age")
	if err := backupTo(data, archive, identity); err == nil {
		t.Fatal("invalid recipient accepted")
	}
	if _, err := os.Stat(archive); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed encryption published a file")
	}
	if err := backupTo(data, archive, recipient); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(archive)
	if err != nil || !bytes.HasPrefix(raw, []byte("age-encryption.org/v1\n")) || bytes.Contains(raw, []byte(secondFactor.Secret)) {
		t.Fatal("expected an encrypted archive")
	}
	restored := filepath.Join(dir, "restored")
	if err := restoreFrom(restored, archive, identity); err != nil {
		t.Fatal(err)
	}
	got, err := store.Open(restored)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	if v, err := got.TOTP(); err != nil || v != secondFactor {
		t.Fatal("second factor did not survive the round trip")
	}
	raw[len(raw)-1] ^= 1
	if err := os.WriteFile(archive, raw, 0600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "corrupt")
	if err := restoreFrom(bad, archive, identity); err == nil {
		t.Fatal("a damaged archive restored")
	}
	if _, err := os.Stat(bad); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a failed restore was published")
	}
}

// swapStdout points os.Stdout at f for the length of the test.
func swapStdout(t *testing.T, f *os.File) {
	t.Helper()
	stdout := os.Stdout
	os.Stdout = f
	t.Cleanup(func() { os.Stdout = stdout })
}

func TestBackupToStandardOutputRestores(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	data := filepath.Join(dir, "data")
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Init([]byte("fake-identity"), "age1fake"); err != nil {
		t.Fatal(err)
	}
	piped := filepath.Join(dir, "piped.tar")
	out, err := os.Create(piped)
	if err != nil {
		t.Fatal(err)
	}
	swapStdout(t, out)
	if err := backupTo(data, "-", ""); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat("-"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("-backup - made a file named -: %v", err)
	}
	if err := restoreFrom(filepath.Join(dir, "restored"), piped, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Open(filepath.Join(dir, "restored")); err != nil || !got.Initialized() {
		t.Errorf("the restored directory holds no vault: %v", err)
	}
}

func TestBackupToStandardOutputRefusesATerminal(t *testing.T) {
	terminal, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skip("no pseudo-terminal here:", err)
	}
	defer terminal.Close()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Init([]byte("fake-identity"), "age1fake"); err != nil {
		t.Fatal(err)
	}
	swapStdout(t, terminal)
	if err := backupTo(dir, "-", ""); err == nil {
		t.Error("the archive was written to a terminal")
	}
}
