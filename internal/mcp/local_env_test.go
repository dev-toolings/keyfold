package mcp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
	"keyfold/internal/access"
	"keyfold/internal/kftest"
	"keyfold/internal/vault"
)

func TestLocalEnvBinding(t *testing.T) {
	r := access.Rule{Operation: access.Operation{Kind: "deliver", Approval: true}, Key: "KEY", Item: "demo", Target: "remote"}
	if err := ValidateDelivery(r); err != nil {
		t.Fatal("omitting localEnv must keep SSH delivery")
	}
	r.LocalEnv = "/private/.env"
	if ValidateDelivery(r) == nil {
		t.Fatal("two destinations")
	}
	r.Target = ""
	if err := ValidateDelivery(r); err != nil {
		t.Fatal(err)
	}
	r.Approval = false
	if ValidateDelivery(r) == nil {
		t.Fatal("approval must be required")
	}
	r.Approval = true
	for _, path := range []string{"", ".env", "/tmp/../other/.env", "/private/.env.example", "/private/.env.sample", "/private/.env.dev.template", "/private/.env.", "/private/.env..prod", "/private/.envrc", "/private/\n/.env"} {
		r.LocalEnv = path
		if ValidateDelivery(r) == nil {
			t.Fatal("invalid destination")
		}
	}
}

func TestLocalEnvItemScope(t *testing.T) {
	base, _, _ := kftest.SetupVault(t)
	r := access.Rule{Operation: access.Operation{Kind: "deliver", Approval: true}, Key: "KEY", LocalEnv: filepath.Join(localEnvTestDir(t), ".env")}
	if err := os.WriteFile(r.LocalEnv, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, item := range []vault.Item{
		{Name: "other-env", Kind: "token", Environment: "prod", Value: "fixture"},
		{Name: "other-kind", Kind: "note", Note: "fixture"},
		{Name: "multiline", Kind: "token", Value: "first\nSECOND=two"},
		{Name: "missing"},
	} {
		if item.Kind != "" {
			kftest.StoreItem(t, base, item)
		}
		r.Item = item.Name
		if out, err := Deliver(t.Context(), base, r); err == nil || out != nil || strings.Contains(err.Error(), "fixture") || strings.Contains(err.Error(), r.LocalEnv) {
			t.Fatal("unsafe item or refusal")
		}
	}
	if info, err := os.Lstat(r.LocalEnv); err != nil || info.Size() != 0 {
		t.Fatal("refusal changed the file")
	}
}

func TestEditLocalEnv(t *testing.T) {
	item := vault.Item{Value: "next", History: []vault.Revision{{Value: "prior"}}}
	for _, tt := range []struct{ name, before, after, status string }{
		{"new", "", "API_KEY=next\n", "added"},
		{"append", "# config\r\nKEEP=1", "# config\r\nKEEP=1\r\nAPI_KEY=next\r\n", "added"},
		{"empty", "API_KEY=\n", "API_KEY=next\n", "added"},
		{"rotate", "  export API_KEY = \"prior\" # app\r\nKEEP=1", "  export API_KEY = \"next\" # app\r\nKEEP=1", "updated"},
		{"literal", "OTHER='a\nAPI_KEY=prior\nb'\n", "OTHER='a\nAPI_KEY=prior\nb'\nAPI_KEY=next\n", "added"},
		{"current", "API_KEY=next # keep\n", "", "unchanged"},
		{"unknown", "API_KEY=manual\n", "", "conflict"},
		{"duplicate", "API_KEY=prior\nAPI_KEY=\n", "", ""},
		{"truncated", "OTHER='open\nAPI_KEY=prior\n", "", ""},
		{"ambiguous", "API_KEY='prior' unexpected\n", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, status, err := editLocalEnv([]byte(tt.before), "API_KEY", item)
			if (err != nil) != (tt.status == "") || status != tt.status || string(got) != tt.after {
				t.Fatal("unexpected edit or status")
			}
		})
	}
}

func TestLocalEnvEncoding(t *testing.T) {
	for _, value := range []string{"a #b", "abc#def", "$VARIABLE", "a b", "a+b=/c"} {
		data, _, err := editLocalEnv(nil, "KEY", vault.Item{Value: value})
		keys, parsed := parseEnv(data)
		if err != nil || len(keys) != 1 || parsed["KEY"] != value {
			t.Fatal("not a literal single value")
		}
	}
	for _, value := range []string{"one\nOTHER=two", "one\rtwo", "one\x00two", "not'quoted"} {
		if data, _, err := editLocalEnv(nil, "KEY", vault.Item{Value: value}); err == nil || data != nil {
			t.Fatal("unsafe encoding")
		}
	}
}

func localEnvTestDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLocalEnvRequiresExistingTarget(t *testing.T) {
	dir := localEnvTestDir(t)
	path := filepath.Join(dir, ".env")
	if CheckLocalTarget(path) == nil {
		t.Error("missing target accepted at setup")
	}
	if _, err := writeLocalEnv(t.Context(), path, "KEY", vault.Item{Value: "fixture"}); err == nil {
		t.Error("missing target accepted at delivery")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("delivery created a missing file")
	}
	// Even a deletion after the last content check must prevent publication.
	fd, err := localEnvDir(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if err := os.WriteFile(filepath.Join(dir, "tmp"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if exchangeLocalEnv(fd, "tmp", ".env") == nil {
		t.Fatal("published to a missing name")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("exchange recreated the target")
	}
}

func TestWriteLocalEnv(t *testing.T) {
	dir := localEnvTestDir(t)
	path := filepath.Join(dir, ".env.development.local")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	item := vault.Item{Value: "initial"}
	write := func(want string) {
		t.Helper()
		if got, err := writeLocalEnv(t.Context(), path, "KEY", item); err != nil || got != want {
			t.Fatalf("expected %s, got %s (%v)", want, got, err)
		}
	}
	write("added")
	before, err := os.Stat(path)
	if err != nil || before.Mode() != 0600 {
		t.Fatal("missing or non-private file")
	}
	write("unchanged")
	item.Value = "rotated"
	write("conflict")
	now, err := os.Stat(path)
	if err != nil || !os.SameFile(before, now) {
		t.Fatal("unnecessary replacement")
	}
	item.History = []vault.Revision{{Value: "initial"}}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := writeLocalEnv(cancelled, path, "KEY", item); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored")
	}
	write("updated")
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "KEY=rotated\n" {
		t.Fatal("wrong value after rotation")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal("temporary file left behind")
	}
}

func TestLocalEnvRefusesUnsafeFiles(t *testing.T) {
	for _, kind := range []string{"file link", "directory link", "hard link", "shared file", "writable directory", "pipe", "oversize"} {
		t.Run(kind, func(t *testing.T) {
			dir := localEnvTestDir(t)
			var err error
			path, other := filepath.Join(dir, ".env"), filepath.Join(dir, "other")
			if err := os.WriteFile(other, []byte("KEEP=yes\n"), 0600); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "file link":
				err = os.Symlink(other, path)
			case "directory link":
				err = os.Symlink(dir, filepath.Join(dir, "alias"))
				path = filepath.Join(dir, "alias", ".env")
			case "hard link":
				err = os.Link(other, path)
			case "shared file":
				if err = os.WriteFile(path, nil, 0600); err == nil {
					err = os.Chmod(path, 0644)
				}
			case "writable directory":
				err = os.Chmod(dir, 0770)
			case "pipe":
				err = unix.Mkfifo(path, 0600)
			case "oversize":
				err = os.WriteFile(path, []byte(strings.Repeat("#", maxPushFile+1)), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := writeLocalEnv(t.Context(), path, "KEY", vault.Item{Value: "example"}); err == nil {
				t.Fatal("unsafe destination accepted")
			}
			if b, err := os.ReadFile(other); err != nil || string(b) != "KEEP=yes\n" {
				t.Fatal("unrelated file modified")
			}
		})
	}
}
