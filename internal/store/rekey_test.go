package store

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

var fakeRekey = Rekey{Identity: []byte("fake-new-identity"), Recipient: "age1pq1fake"}

// A backup taken during a conversion holds the only copy of the new key.
func TestBackupKeepsPendingRekey(t *testing.T) {
	st, dir := vaultWithContent(t)
	if _, err := st.StartRekey(fakeRekey); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := Backup(dir, &archive); err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(t.TempDir(), "restored")
	if err := Restore(restored, &archive); err != nil {
		t.Fatal(err)
	}
	got, err := Open(restored)
	if err != nil {
		t.Fatal(err)
	}
	if k, err := got.PendingRekey(); err != nil || k == nil || k.Recipient != fakeRekey.Recipient || !bytes.Equal(k.Identity, fakeRekey.Identity) {
		t.Fatalf("restored conversion = %+v, %v", k, err)
	}
}

func TestStartRekeyRefusesWaitingDeposits(t *testing.T) {
	st, _ := vaultWithContent(t)
	key := DepositKey{ID: idA, Name: "fake", TokenHash: "fake", Recipient: "age1fake", Created: time.Now()}
	if err := st.AddDepositKey(key); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutDeposit(idA, idB, []byte("fake-deposit")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.StartRekey(fakeRekey); !errors.Is(err, ErrDepositsWaiting) {
		t.Fatalf("StartRekey = %v, want ErrDepositsWaiting", err)
	}
	if keys, _ := st.DepositKeys(); len(keys) != 1 {
		t.Fatal("a refused conversion revoked the deposit keys")
	}
}

// The pending identity is wrapped with the current password and pins no
// deposit key: neither may change until the conversion ends.
func TestRekeyPendingRefusesPasswordAndDepositKeyChanges(t *testing.T) {
	st, _ := vaultWithContent(t)
	if _, err := st.StartRekey(fakeRekey); err != nil {
		t.Fatal(err)
	}
	if err := st.SetIdentity([]byte("fake-rewrapped")); !errors.Is(err, ErrRekeyPending) {
		t.Errorf("SetIdentity = %v, want ErrRekeyPending", err)
	}
	if err := st.AddDepositKey(DepositKey{ID: idA, Name: "fake", TokenHash: "fake", Recipient: "age1fake"}); !errors.Is(err, ErrRekeyPending) {
		t.Errorf("AddDepositKey = %v, want ErrRekeyPending", err)
	}
	if err := st.FinishRekey(); !errors.Is(err, ErrNotConverted) {
		t.Errorf("FinishRekey = %v, want ErrNotConverted", err)
	}
}
