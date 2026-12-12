package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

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
	if err := backupTo(data, file); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 || info.Size() == 0 {
		t.Errorf("backup file: %v, %v", info, err)
	}
	if err := backupTo(data, file); err == nil {
		t.Error("a second backup wrote over the first file")
	}
	if err := restoreFrom(filepath.Join(dir, "restored"), file); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Open(filepath.Join(dir, "restored")); err != nil || !got.Initialized() {
		t.Errorf("the restored directory holds no vault: %v", err)
	}

	// A failed backup leaves no file to be taken for a good one, and a
	// finished one no partial file.
	empty := filepath.Join(dir, "empty.tar")
	if err := backupTo(filepath.Join(dir, "no-vault"), empty); err == nil {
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
	if err := backupTo(data, previous); err != nil {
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
	if err := backupTo(data, next); err == nil {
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
	if err := backupTo(data, next); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if err := restoreFrom(filepath.Join(dir, "restored"), next); err != nil {
		t.Fatalf("restoring the retry failed: %v", err)
	}
}
