package main

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestFactorKeyLocation(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "key")
	data := make([]byte, 32)
	rand.Read(data)
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readFactorKey(file, []string{dir}); err == nil {
		t.Fatal("accepted key in archive root")
	}
	if _, err := readFactorKey(file, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readFactorKey(file, nil); err == nil {
		t.Fatal("accepted public file")
	}
}
