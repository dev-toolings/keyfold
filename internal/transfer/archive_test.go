package transfer

import (
	"archive/zip"
	"bytes"
	"keyfold/internal/vault"
	"testing"
)

func bwZIP(t *testing.T, document string, paths ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, _ := zw.Create("data.json")
	w.Write([]byte(document))
	for _, name := range paths {
		w, _ = zw.Create(name)
		w.Write([]byte("fake file"))
	}
	zw.Close()
	return b.Bytes()
}
func TestIndividualZIP(t *testing.T) {
	const doc = `{"items":[{"name":"a:b","type":1,"attachments":[{"fileName":"example.pdf"}]}]}`
	var report Report
	good := bwZIP(t, doc, "attachments/a_b/example.pdf")
	items, _, err := Parse("bitwarden-zip", good, now, &report)
	if err != nil || len(items) != 1 || len(items[0].Attachments) != 1 || report.Rows[0].Status != "complete" {
		t.Fatal("missing document")
	}
	for _, bad := range [][]byte{bwZIP(t, doc), bwZIP(t, doc, "attachments/a_b/../example.pdf"), bwZIP(t, doc, "attachments/nonexistent/example.pdf"), bwZIP(t, doc, "attachments/a_b/example.pdf", "attachments/a_b/example.pdf"), bwZIP(t, `{"items":[{"name":"a","type":1},{"name":"a","type":1}]}`, "attachments/a/example.pdf")} {
		if _, _, err := Parse("bitwarden-zip", bad, now, &report); err == nil {
			t.Fatal("invalid links accepted")
		}
	}
}
func TestPortable(t *testing.T) {
	ref := NewRef("example.txt", []byte("fake"))
	items := []vault.Item{{V: 2, Name: "test", Kind: "login", Attachments: []vault.BlobRef{ref, ref}}}
	archive, err := Portable(items, map[string][]byte{ref.ID: []byte("fake")})
	if err != nil {
		t.Fatal(err)
	}
	var report Report
	got, _, err := Parse("portable", archive, now, &report)
	if err != nil || len(got) != 1 || len(got[0].Attachments) != 2 || len(report.Blobs) != 1 {
		t.Fatal("missing attachments")
	}
	if _, err := Portable(items, map[string][]byte{ref.ID: []byte("lost")}); err == nil {
		t.Fatal("bad digest accepted")
	}
	if _, err := Portable(items, nil); err == nil {
		t.Fatal("missing data accepted")
	}
}
