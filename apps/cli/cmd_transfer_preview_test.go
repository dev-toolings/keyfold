package main

import (
	"archive/zip"
	"bytes"
	"io"
	"keyfold/internal/kftest"
	"keyfold/internal/vault"
	"os"
	"strings"
	"testing"
)

func TestPreviewImport(t *testing.T) {
	url, st, _ := kftest.SetupVault(t)
	src := kftest.FileWith(t, `{"items":[{"name":"fake-secret","type":1,"login":{"password":"fake-password"}},{"name":"fake-secret","type":1,"login":{"password":"fake-password"}},{"type":9,"name":"fake-secret"},{"name":"fake-secret","type":1,"fields":[{"name":"private","value":"fake-pin","type":1}]}]}`)
	invoke := func(flags ...string) (int, string) {
		var errs bytes.Buffer
		out := kftest.FileWith(t, "")
		args := append([]string{"-server", url, "import", "-format", "bitwarden-json"}, flags...)
		code := run(append(args, src.Name()), kftest.FileWith(t, ""), out, &errs)
		data, _ := os.ReadFile(out.Name())
		log := string(data) + errs.String()
		if strings.Contains(log, "fake-") {
			t.Fatal("source values leaked")
		}
		return code, log
	}
	code, report := invoke("-preview")
	entries, _ := st.Items()
	if code != 0 || len(entries) != 0 || !strings.Contains(report, "duplicate") || !strings.Contains(report, "unsupported-type") {
		t.Fatal("wrong preview")
	}
	_, rest, ok := strings.Cut(report, "confirmation: ")
	if !ok {
		t.Fatal("missing confirmation")
	}
	token := strings.Fields(rest)[0]
	if code, _ := invoke("-confirm", token); code != 0 {
		t.Fatal("confirmation failed")
	}
	if code, _ := invoke("-confirm", token); code == 0 {
		t.Fatal("stale confirmation accepted")
	}
	if code, _ := invoke(); code != 0 {
		t.Fatal("retry failed")
	}
	if entries, _ := st.Items(); len(entries) != 2 {
		t.Fatal("incorrect deduplication")
	}
}

func TestImportZIPRetry(t *testing.T) {
	url, st, id := kftest.SetupVault(t)
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	w, _ := writer.Create("data.json")
	w.Write([]byte(`{"items":[{"name":"fake-login","type":1}]}`))
	w, _ = writer.Create("attachments/fake-login/fake.txt")
	w.Write([]byte("fake file"))
	writer.Close()
	file := kftest.FileWith(t, buf.String())
	for range 2 {
		var stderr bytes.Buffer
		if run([]string{"-server", url, "import", "-format", "bitwarden-zip", file.Name()}, kftest.FileWith(t, ""), kftest.FileWith(t, ""), &stderr) != 0 {
			t.Fatal("failed import")
		}
	}
	entries, _ := st.Items()
	blobs, _ := st.BlobIDs()
	if len(entries) != 1 || len(blobs) != 1 {
		t.Fatal("wrong number of records or files")
	}
	_, it := item(t, st, id, "fake-login")
	if len(it.Attachments) != 1 || it.Attachments[0].ID != blobs[0] {
		t.Fatal("bad link")
	}
	f, err := st.Blob(blobs[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ct, _ := io.ReadAll(f)
	got, err := vault.Decrypt(ct, id)
	if err != nil || string(got) != "fake file" {
		t.Fatal("wrong content")
	}
}
