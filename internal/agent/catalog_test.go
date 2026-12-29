package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"keyfold/internal/catalog"
)

func catalogHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(config, "keyfold", "catalogs")
}

func TestCatalogPersistence(t *testing.T) {
	dir := catalogHome(t)
	noRuntimeDir(t)
	state := catalog.State{"issues": {Bindings: map[string]string{"read": catalog.Digest("read")}, Tools: map[string]string{"GET /issues/{id}": catalog.Digest("schema")}}}
	check := func(server, profile string, want catalog.State) {
		t.Helper()
		got, err := Catalog(server, profile)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("unexpected baseline", err)
		}
	}
	check(testServer, "work", catalog.State{})
	if err := ApproveCatalog(testServer, "work", state); err != nil {
		t.Fatal(err)
	}
	check(testServer, "work", state)
	check(testServer, "other", catalog.State{})
	check("https://other.example.test", "work", catalog.State{})
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || len(files[0].Name()) != 64+len(".json") {
		t.Fatal("expected one digest file", err)
	}
	path := filepath.Join(dir, files[0].Name())
	for name, mode := range map[string]os.FileMode{dir: os.ModeDir | 0700, path: 0600} {
		if info, err := os.Lstat(name); err != nil || info.Mode() != mode {
			t.Fatal("incorrect permissions", err)
		}
	}
	old, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := ApproveCatalog(testServer, "work", catalog.State{}); err != nil {
		t.Fatal(err)
	}
	current, err := os.Stat(path)
	if err != nil || os.SameFile(old, current) {
		t.Fatal("not replaced atomically", err)
	}
	check(testServer, "work", catalog.State{})
}

func TestCatalogRejectUnsafe(t *testing.T) {
	dir := catalogHome(t)
	if err := ApproveCatalog(testServer, "work", catalog.State{}); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(err)
	}
	path := filepath.Join(dir, files[0].Name())
	reject := func() {
		t.Helper()
		if _, err := Catalog(testServer, "work"); err == nil {
			t.Fatal("unsafe baseline accepted")
		}
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"{", "null", `{"issues":{}}`, strings.Repeat(" ", 1<<20) + "{}"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		reject()
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := ApproveCatalog(testServer, "work", catalog.State{}); err == nil {
		t.Fatal("replaced a symlink")
	}
}
