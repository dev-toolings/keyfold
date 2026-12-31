package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"keyfold/internal/agent"
	"keyfold/internal/api"
	"keyfold/internal/client"
	"keyfold/internal/kftest"
	"keyfold/internal/store"
	"keyfold/internal/vault"
)

func serveTestVault(t *testing.T, id vault.Identity, handler http.Handler) string {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	l, err := agent.Listen(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		agent.Serve(l, id.String(), time.Minute)
		close(done)
	}()
	t.Cleanup(func() { agent.Lock(ts.URL); <-done })
	return ts.URL
}

func TestVerifyRestoredVault(t *testing.T) {
	const (
		firstID  = "10000000000000000000000000000000"
		secondID = "20000000000000000000000000000000"
		orphanID = "30000000000000000000000000000000"
		itemID   = "40000000000000000000000000000000"
		otherID  = "50000000000000000000000000000000"
		projID   = "60000000000000000000000000000000"
		first    = "synthetic-file-content"
		second   = "file-two"
		filename = "synthetic-attachment-name"
		itemname = "synthetic-item-name"
		value    = "synthetic-item-value"
		master   = "synthetic-master-password"
	)
	putBlob := func(t *testing.T, st *store.Store, id, encrypted string) {
		t.Helper()
		if err := st.PutBlob(id, strings.NewReader(encrypted)); err != nil {
			t.Fatal(err)
		}
	}
	source := filepath.Join(t.TempDir(), "source")
	st, err := store.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	id, err := vault.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	encrypt := func(t *testing.T, plain string) string {
		t.Helper()
		ct, err := vault.Encrypt([]byte(plain), id.Recipient())
		if err != nil {
			t.Fatal(err)
		}
		return string(ct)
	}
	putItem := func(t *testing.T, st *store.Store, itemID string, it vault.Item) {
		t.Helper()
		ct, err := vault.EncryptItem(it, id.Recipient())
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Put(itemID, ct, ""); err != nil {
			t.Fatal(err)
		}
	}
	wrapped, err := vault.WrapIdentity(id, master)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Init(wrapped, id.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	firstRef := vault.BlobRef{ID: firstID, Name: filename, Size: int64(len(first)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(first)))}
	secondRef := vault.BlobRef{ID: secondID, Name: filename, Size: int64(len(second)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(second)))}
	it := vault.Item{V: vault.ItemVersion, Kind: "note", Name: itemname, Value: value, Attachments: []vault.BlobRef{firstRef, secondRef}}
	alias := firstRef
	alias.Name = "synthetic-alias-name"
	other := vault.Item{V: vault.ItemVersion, Kind: "note", Name: "synthetic-other-name", Attachments: []vault.BlobRef{alias}}
	putItem(t, st, itemID, it)
	putItem(t, st, otherID, other)
	putItem(t, st, projID, vault.Item{V: vault.ProjectVersion, Kind: vault.ProjectKind, Name: "Synthetic Project", NameKey: "synthetic project", CreatedAt: "2026-12-12T12:00:00Z", UpdatedAt: "2026-12-12T12:00:00Z"})
	putBlob(t, st, firstID, encrypt(t, first))
	putBlob(t, st, secondID, encrypt(t, second))
	var archive bytes.Buffer
	if err := store.Backup(source, &archive); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		code int
		want []string
	}{
		{"complete", 0, []string{"listed=3 readable=3 unreadable=0 inventory=complete", "referenced=2 verified=2", "listed=2 unreferenced=0", "result: complete"}},
		{"trash", 0, []string{"listed=3 readable=3 unreadable=0 inventory=complete", "referenced=2 verified=2", "listed=2 unreferenced=0", "result: complete"}},
		{"orphan", 0, []string{"referenced=2 verified=2 missing=0", "listed=3 unreferenced=1", "result: complete"}},
		{"missing", exitPartial, []string{"referenced=2 verified=1 missing=1", "listed=2 unreferenced=1", "result: incomplete"}},
		{"damaged", exitPartial, []string{"referenced=2 verified=1 missing=0 unreadable=1", "result: incomplete"}},
		{"wrong size", exitPartial, []string{"referenced=2 verified=1", "wrong_size=1", "result: incomplete"}},
		{"wrong digest", exitPartial, []string{"referenced=2 verified=1", "wrong_size=0 digest_mismatch=1", "result: incomplete"}},
		{"empty attachment", 0, []string{"referenced=2 verified=2", "result: complete"}},
		{"missing attachment size", exitPartial, []string{"referenced=2 verified=1", "invalid_references=1", "result: incomplete"}},
		{"interrupted blob", exitPartial, []string{"referenced=2 verified=1 missing=0 unreadable=1", "result: incomplete"}},
		{"unreadable project", exitPartial, []string{"listed=3 readable=2 unreadable=1", "verified=2", "unreferenced=unknown", "result: incomplete"}},
		{"short item inventory", exitPartial, []string{"listed=0 readable=0 unreadable=0 inventory=incomplete", "unreferenced=unknown", "result: incomplete"}},
		{"interrupted item inventory", exitPartial, []string{"inventory=incomplete", "unreferenced=unknown", "result: incomplete"}},
		{"short blob inventory", exitPartial, []string{"referenced=2 verified=2", "listed=0 unreferenced=unknown inventory=incomplete", "result: incomplete"}},
		{"conflicting references", exitPartial, []string{"referenced=2 verified=1", "conflicting_references=1", "result: incomplete"}},
		{"invalid reference", exitPartial, []string{"invalid_references=1", "result: incomplete"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kftest.RuntimeDir(t)
			restored := filepath.Join(t.TempDir(), "restored")
			if err := store.Restore(restored, bytes.NewReader(archive.Bytes())); err != nil {
				t.Fatal(err)
			}
			st, err := store.Open(restored)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.Close() })
			switch tc.name {
			case "trash":
				if err := st.Delete(itemID, ""); err != nil {
					t.Fatal(err)
				}
			case "missing", "orphan":
				putBlob(t, st, orphanID, encrypt(t, "orphan"))
				if tc.name == "missing" {
					if err := st.DeleteBlob(secondID); err != nil {
						t.Fatal(err)
					}
				}
			case "damaged":
				putBlob(t, st, secondID, "damaged attachment")
			case "wrong size":
				putBlob(t, st, secondID, encrypt(t, second+"!"))
			case "wrong digest":
				putBlob(t, st, secondID, encrypt(t, "file-TWO"))
			case "empty attachment", "missing attachment size":
				putBlob(t, st, secondID, encrypt(t, ""))
				emptyRef := secondRef
				emptyRef.Size = 0
				emptyRef.SHA256 = fmt.Sprintf("%x", sha256.Sum256(nil))
				if tc.name == "empty attachment" {
					withEmpty := it
					withEmpty.Attachments = []vault.BlobRef{firstRef, emptyRef}
					putItem(t, st, itemID, withEmpty)
				} else {
					plain := fmt.Sprintf(`{"v":2,"name":%q,"kind":"note","attachments":[{"id":%q,"name":%q,"sha256":%q}]}`, itemname, secondID, filename, emptyRef.SHA256)
					if err := st.Put(itemID, []byte(encrypt(t, plain)), ""); err != nil {
						t.Fatal(err)
					}
				}
			case "unreadable project":
				if err := st.Put(projID, []byte("damaged project"), ""); err != nil {
					t.Fatal(err)
				}
			case "conflicting references":
				conflict := other
				changed := firstRef
				changed.Size++
				conflict.Attachments = []vault.BlobRef{changed}
				putItem(t, st, otherID, conflict)
			case "invalid reference":
				invalid := other
				invalid.Attachments = []vault.BlobRef{{ID: "synthetic-invalid-reference", Name: filename}}
				putItem(t, st, otherID, invalid)
			}
			interrupted := ""
			if tc.name == "interrupted blob" {
				interrupted = encrypt(t, second)
			}

			var firstReads atomic.Int32
			apiHandler := api.New(st, api.Options{})
			url := serveTestVault(t, id, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /api/v1/blobs/" + firstID:
					firstReads.Add(1)
				case "GET /api/v1/blobs/" + secondID:
					if tc.name == "interrupted blob" {
						w.Header().Set("Content-Length", strconv.Itoa(len(interrupted)+1))
						io.WriteString(w, interrupted)
						return
					}
				case "GET /api/v1/items":
					if tc.name == "short item inventory" || tc.name == "interrupted item inventory" {
						if tc.name == "interrupted item inventory" {
							w.Header().Set("Content-Length", "3")
						}
						io.WriteString(w, `[]`)
						return
					}
				case "GET /api/v1/blobs":
					if tc.name == "short blob inventory" {
						io.WriteString(w, `[]`)
						return
					}
				}
				if r.Method != "GET" && r.URL.Path != "/api/v1/challenge" && r.URL.Path != "/api/v1/session" && r.URL.Path != "/api/v1/lock" {
					t.Errorf("unexpected write: %s %s", r.Method, r.URL.Path)
				}
				apiHandler.ServeHTTP(w, r)
			}))
			if tc.name == "missing" {
				if code := run([]string{"-server", url, "list"}, kftest.FileWith(t, ""), kftest.FileWith(t, ""), io.Discard); code != 0 {
					t.Fatalf("list should succeed with a missing attachment, exit=%d", code)
				}
				c := client.Client{Base: url}
				if _, _, err := c.Open(); err != nil {
					t.Fatal(err)
				}
				var ct []byte
				err := c.Do("GET", "/api/v1/blobs/"+firstID, nil, &ct)
				c.Logout()
				plain, decryptErr := vault.Decrypt(ct, id)
				if err != nil || decryptErr != nil || string(plain) != first {
					t.Fatal("the first attachment should survive the sample check")
				}
				firstReads.Store(0)
			}

			var stderr bytes.Buffer
			out := kftest.FileWith(t, "")
			code := run([]string{"-server", url, "verify"}, kftest.FileWith(t, ""), out, &stderr)
			got, err := os.ReadFile(out.Name())
			if err != nil {
				t.Fatal(err)
			}
			if code != tc.code {
				t.Errorf("exit=%d, want %d, stdout=%q, stderr=%q", code, tc.code, got, stderr.String())
			}
			for _, want := range tc.want {
				if !bytes.Contains(got, []byte(want)) {
					t.Errorf("stdout %q does not contain %q", got, want)
				}
			}
			for _, private := range []string{firstID, secondID, projID, filename, itemname, value, master, first, second, id.String(), firstRef.SHA256} {
				if bytes.Contains(got, []byte(private)) || strings.Contains(stderr.String(), private) {
					t.Fatal("verification output contains fixture data")
				}
			}
			if tc.name == "complete" && firstReads.Load() != 1 {
				t.Errorf("shared blob was downloaded %d times, want 1", firstReads.Load())
			}
		})
	}
}

func TestVerifyRedactsSessionFailure(t *testing.T) {
	kftest.RuntimeDir(t)
	id, err := vault.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	const private = "synthetic-private-diagnostic"
	url := serveTestVault(t, id, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `{"error":%q}`, private)
	}))
	var stderr bytes.Buffer
	out := kftest.FileWith(t, "")
	if code := run([]string{"-server", url, "verify"}, kftest.FileWith(t, ""), out, &stderr); code != 1 {
		t.Fatalf("exit=%d, want 1", code)
	}
	if strings.Contains(stderr.String(), private) || !strings.Contains(stderr.String(), "could not open the vault session") {
		t.Errorf("unexpected or unredacted stderr: %q", stderr.String())
	}
	if stdout, err := os.ReadFile(out.Name()); err != nil || len(stdout) != 0 {
		t.Errorf("failed authentication wrote a summary: %q (%v)", stdout, err)
	}
}
