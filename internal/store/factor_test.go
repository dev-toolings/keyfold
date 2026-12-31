package store

import (
	"bytes"
	"crypto/rand"
	"path/filepath"
	"testing"
)

func TestFactorProtection(t *testing.T) {
	dir := t.TempDir()
	open := func(dir string) *Store {
		st, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		return st
	}
	st := open(dir)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.Init([]byte("wrapped"), "synthetic-recipient"))
	key, rotated := make([]byte, 32), make([]byte, 32)
	rand.Read(key)
	rand.Read(rotated)
	factor := TOTP{Secret: "synthetic-factor-for-storage-test", Enabled: true}
	must(st.SetTOTP(factor))
	must(st.ProtectFactor(key, nil))
	check := func(s *Store) {
		t.Helper()
		v, err := s.TOTP()
		if err != nil || v != factor {
			t.Fatal("factor not readable")
		}
	}
	check(st)
	protected, err := setting(st.db, settingTOTP)
	must(err)
	if bytes.Contains(protected, []byte(factor.Secret)) {
		t.Fatal("unprotected seed")
	}
	must(st.Close())
	st = open(dir)
	if st.ProtectFactor(nil, nil) == nil || st.ProtectFactor(rotated, nil) == nil {
		t.Fatal("wrong or missing factor key accepted")
	}
	must(st.ProtectFactor(rotated, key))
	check(st)
	must(st.ProtectFactor(rotated, key))
	must(st.SetTOTP(factor))
	var archive bytes.Buffer
	must(Backup(dir, &archive))
	if bytes.Contains(archive.Bytes(), []byte(factor.Secret)) {
		t.Fatal("archive contains seed")
	}
	restored := filepath.Join(t.TempDir(), "restored")
	must(Restore(restored, &archive))
	copy := open(restored)
	if copy.ProtectFactor(key, nil) == nil {
		t.Fatal("old key accepted")
	}
	must(copy.ProtectFactor(rotated, nil))
	check(copy)
	must(copy.ClearTOTP())
	if copy.ProtectFactor(nil, nil) == nil {
		t.Fatal("missing key on disabled factor")
	}
}
