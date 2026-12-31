package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTrashRoundTrip(t *testing.T) {
	st, dir := open(t)
	now := time.Now().UTC()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.Init([]byte("wrapped"), "recipient"))
	must(st.PutBlob(idB, strings.NewReader("attachment")))
	must(st.Put(idA, []byte("original"), ""))
	must(st.MoveToTrash(idA, ETag([]byte("original")), now))
	if err := st.MoveToTrash(idA, "", now); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retry: %v", err)
	}
	if entries, err := st.Items(); err != nil || len(entries) != 0 {
		t.Fatal("trash in active list")
	}
	if _, err := st.StartRekey(Rekey{}); !errors.Is(err, ErrTrashNotEmpty) {
		t.Fatalf("rekey: %v", err)
	}
	must(st.DeleteBlob(idB))
	var snapshot bytes.Buffer
	must(Backup(dir, &snapshot))
	restored := filepath.Join(t.TempDir(), "restored")
	must(Restore(restored, &snapshot))
	db, err := Open(restored)
	must(err)
	defer db.Close()
	f, err := db.Blob(idB)
	must(err)
	f.Close()
	rows, err := db.Trash(now)
	must(err)
	if len(rows) != 1 {
		t.Fatal("missing trash")
	}
	version := rows[0].Version
	if err := db.RestoreTrash(idA, "stale", ItemsVersion(nil), now); !errors.Is(err, ErrConflict) {
		t.Fatalf("version: %v", err)
	}
	must(db.Create(idB, []byte("other")))
	if err := db.RestoreTrash(idA, version, ItemsVersion(nil), now); !errors.Is(err, ErrConflict) {
		t.Fatalf("concurrent change: %v", err)
	}
	items, err := db.Items()
	must(err)
	must(db.RestoreTrash(idA, version, ItemsVersion(items), now.Add(30*24*time.Hour-time.Nanosecond)))
	items, err = db.Items()
	must(err)
	if len(items) != 2 || string(items[0].Ciphertext) != "original" {
		t.Fatal("restore lost record")
	}
	must(db.MoveToTrash(idA, "", now.Add(30*24*time.Hour)))
	if err := db.PurgeTrash(idA, version, now.Add(30*24*time.Hour)); !errors.Is(err, ErrConflict) {
		t.Fatalf("reused version: %v", err)
	}
	rows, err = db.Trash(now.Add(60 * 24 * time.Hour))
	must(err)
	if len(rows) != 0 {
		t.Fatal("expired trash visible")
	}
}
