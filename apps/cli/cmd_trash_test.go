package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"keyfold/internal/kftest"
	"keyfold/internal/vault"
)

func TestTrashCommands(t *testing.T) {
	url, st, id := kftest.SetupVault(t)
	const itemID = "00000000000000000000000000000001"
	ct, err := vault.Encrypt([]byte(`{"name":"old","kind":"password","value":"synthetic-value","note":"synthetic-note"}`), id.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Put(itemID, ct, ""); err != nil {
		t.Fatal(err)
	}
	invoke := func(success bool, args ...string) string {
		t.Helper()
		var stderr bytes.Buffer
		out := kftest.FileWith(t, "")
		code := run(append([]string{"-server", url}, args...), kftest.FileWith(t, ""), out, &stderr)
		b, err := os.ReadFile(out.Name())
		if err != nil {
			t.Fatal(err)
		}
		if (code == 0) != success {
			t.Fatalf("%v: exit %d", args, code)
		}
		if strings.Contains(string(b)+stderr.String(), "synthetic-") {
			t.Fatal("secret in output")
		}
		return string(b)
	}
	invoke(true, "rm", "old")
	if !strings.Contains(invoke(true, "trash", "list"), itemID) {
		t.Fatal("missing row")
	}
	invoke(false, "trash", "purge", itemID)
	invoke(true, "trash", "restore", itemID)
	rows, err := st.Items()
	if err != nil || len(rows) != 1 || !bytes.Equal(rows[0].Ciphertext, ct) {
		t.Fatal("wrong restored record")
	}
	invoke(true, "rm", "old")
	if err := st.Put("00000000000000000000000000000002", ct, ""); err != nil {
		t.Fatal(err)
	}
	invoke(false, "trash", "restore", itemID)
	invoke(true, "trash", "purge", itemID, "--confirm")
	if invoke(true, "trash") != "" {
		t.Fatal("purged item still present")
	}
}
