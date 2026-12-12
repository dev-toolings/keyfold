package store

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"filippo.io/age"
	"golang.org/x/sys/unix"

	"keyfold/internal/vault"
)

const (
	backupTestPassword = "fake-backup-password"
	backupTestContent  = "fake attachment content"
)

func TestBackupKeepsAttachmentWithSnapshot(t *testing.T) {
	for _, mutation := range []string{"none", "delete", "rekey"} {
		t.Run(mutation, func(t *testing.T) {
			st, dir := open(t)
			t.Cleanup(func() { st.Close() })
			old, err := age.GenerateX25519Identity()
			if err != nil {
				t.Fatal(err)
			}
			if err := st.Init(wrapBackupTestIdentity(t, old.String()), old.Recipient().String()); err != nil {
				t.Fatal(err)
			}
			putBackupTestContent(t, st, old.Recipient())
			if err := st.Lock(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.lock.Close() })

			// The first archive output comes after the database snapshot.
			// Probe the lock in a separate process to avoid waiting on the
			// paused backup if it already protects the attachments.
			var writerWaited bool
			var archive backupTestWriter
			archive.beforeWrite = func() {
				if mutation != "none" {
					writerWaited = runBackupTestWriter(t, dir, mutation, true)
				}
			}
			if err := Backup(dir, &archive); err != nil {
				t.Fatal(err)
			}
			if writerWaited {
				runBackupTestWriter(t, dir, mutation, false)
			}

			restored := filepath.Join(t.TempDir(), "restored")
			if err := Restore(restored, &archive); err != nil {
				t.Fatal(err)
			}
			got, err := Open(restored)
			if err != nil {
				t.Fatal(err)
			}
			defer got.Close()
			wrapped, recipient, err := got.Identity()
			if err != nil || recipient != old.Recipient().String() {
				t.Fatalf("restored recipient differs from the snapshot: %v", err)
			}
			identity, err := vault.UnwrapIdentity(wrapped, backupTestPassword)
			if err != nil {
				t.Fatal(err)
			}
			entries, err := got.Items()
			if err != nil || len(entries) != 1 {
				t.Fatalf("restored items: got %d, want 1 (%v)", len(entries), err)
			}
			item, err := vault.DecryptItem(entries[0].Ciphertext, identity)
			if err != nil || len(item.Attachments) != 1 {
				t.Fatalf("restored item: got %d attachment references, want 1 (%v)", len(item.Attachments), err)
			}
			ref := item.Attachments[0]
			ciphertext, err := os.ReadFile(got.blobPath(ref.ID))
			if err != nil {
				t.Fatalf("restored reference to %s: %v", ref.ID, err)
			}
			plain, err := vault.Decrypt(ciphertext, identity)
			if err != nil {
				t.Fatalf("restored attachment cannot be decrypted with the snapshot identity: %v", err)
			}
			if ref.ID != idB || ref.SHA256 != ETag([]byte(backupTestContent)) || ETag(plain) != ref.SHA256 {
				t.Fatalf("restored attachment %s does not match the captured digest", ref.ID)
			}
		})
	}
}

func TestBackupRefusesAnEnumeratedBlobThatDisappears(t *testing.T) {
	st, dir := vaultWithContent(t)
	var archive backupTestWriter
	archive.beforeWrite = func() {
		// Enumeration precedes output. Simulate an unlink outside Keyfold,
		// which does not participate in the directory lock.
		if err := os.Remove(st.blobPath(idA)); err != nil {
			t.Fatal(err)
		}
	}
	if err := Backup(dir, &archive); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Backup = %v, want the missing attachment error", err)
	}
	if err := Restore(filepath.Join(t.TempDir(), "incomplete"), &archive); err == nil {
		t.Fatal("Restore accepted the failed capture")
	}
}

type backupTestWriter struct {
	bytes.Buffer
	beforeWrite func()
}

func (w *backupTestWriter) Write(p []byte) (int, error) {
	if w.beforeWrite != nil {
		w.beforeWrite()
		w.beforeWrite = nil
	}
	return w.Buffer.Write(p)
}

func runBackupTestWriter(t *testing.T, dir, mutation string, probe bool) bool {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestBackupWriterProcess$")
	cmd.Env = append(os.Environ(),
		"KEYFOLD_TEST_BACKUP_DIR="+dir,
		"KEYFOLD_TEST_BACKUP_MUTATION="+mutation,
		fmt.Sprintf("KEYFOLD_TEST_BACKUP_PROBE=%t", probe),
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("backup writer process: %v\n%s", err, output)
	}
	return bytes.Contains(output, []byte("snapshot lock held"))
}

func TestBackupWriterProcess(t *testing.T) {
	dir := os.Getenv("KEYFOLD_TEST_BACKUP_DIR")
	if dir == "" {
		t.Skip("helper for TestBackupKeepsAttachmentWithSnapshot")
	}
	if os.Getenv("KEYFOLD_TEST_BACKUP_PROBE") == "true" {
		f, err := os.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			fmt.Println("snapshot lock held")
			return
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	switch os.Getenv("KEYFOLD_TEST_BACKUP_MUTATION") {
	case "delete":
		if err := st.Delete(idA, ""); err != nil {
			t.Fatal(err)
		}
		if err := st.DeleteBlob(idB); err != nil {
			t.Fatal(err)
		}
	case "rekey":
		next, err := vault.GenerateIdentity()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.StartRekey(Rekey{
			Identity: wrapBackupTestIdentity(t, next.String()), Recipient: next.Recipient().String(),
		}); err != nil {
			t.Fatal(err)
		}
		putBackupTestContent(t, st, next.Recipient())
		if err := st.FinishRekey(); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("unknown backup mutation")
	}
}

func wrapBackupTestIdentity(t *testing.T, identity string) []byte {
	t.Helper()
	passphrase, err := age.NewScryptRecipient(backupTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	passphrase.SetWorkFactor(1)
	wrapped, err := vault.Encrypt([]byte(identity), passphrase)
	if err != nil {
		t.Fatal(err)
	}
	return wrapped
}

func putBackupTestContent(t *testing.T, st *Store, recipient age.Recipient) {
	t.Helper()
	plain := []byte(backupTestContent)
	ciphertext, err := vault.Encrypt(plain, recipient)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutBlob(idB, bytes.NewReader(ciphertext)); err != nil {
		t.Fatal(err)
	}
	item, err := vault.EncryptItem(vault.Item{
		V: vault.ItemVersion, Name: "fake item", Kind: "note",
		Attachments: []vault.BlobRef{{ID: idB, Name: "fake.txt", Size: int64(len(plain)), SHA256: ETag(plain)}},
	}, recipient)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Put(idA, item, ""); err != nil {
		t.Fatal(err)
	}
}
