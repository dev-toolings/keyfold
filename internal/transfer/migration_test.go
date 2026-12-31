package transfer

import (
	"archive/zip"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"keyfold/internal/vault"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStructuredRoundTrip(t *testing.T) {
	data := []byte(`{"items":[{"name":"a","type":3,"card":{"number":"fake-number","code":"fake-code","brand":"fake"}},{"name":"b","type":4,"identity":{"firstName":"fake","ssn":"fake"}},{"name":"c","type":1,"login":{"uris":[{"uri":"https://example.test","match":3},{"uri":"https://other.test","match":0}]},"reprompt":1}]}`)
	items, skip, err := Import("bitwarden-json", data, now)
	if err != nil || len(skip) != 0 || len(items) != 3 {
		t.Fatal("missing records")
	}
	out, err := Export("bitwarden-json", items)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"card":`, `"identity":`, `"reprompt": 1`, `"match": 0`, `"match": 3`} {
		if !strings.Contains(string(out), field) {
			t.Fatal(field)
		}
	}
	got, _, err := Import("bitwarden-json", out, now)
	if err != nil || !reflect.DeepEqual(items, got) {
		t.Fatal("round-trip changed the record")
	}
	for _, it := range got[:2] {
		for _, f := range it.Fields {
			if (f.Name == "number" || f.Name == "ssn" || f.Name == "code") && !f.Hidden {
				t.Fatal("unmasked")
			}
		}
	}
}
func TestKeePass(t *testing.T) {
	xml := []byte(`<KeePassFile><Root><Group><Name>Top</Name><Group><Name>Inner</Name><Entry><String><Key>Title</Key><Value>fake</Value></String><String><Key>Password</Key><Value>fake</Value></String><String><Key>otp</Key><Value>fake</Value></String><String><Key>custom</Key><Value ProtectInMemory="True">fake</Value></String><History><Entry/></History></Entry></Group></Group></Root></KeePassFile>`)
	items, _, err := Import("keepass-xml", xml, now)
	if err != nil || len(items) != 1 || items[0].Folder != "Top/Inner" || items[0].TOTP != "fake" || len(items[0].Fields) != 1 || !items[0].Fields[0].Hidden {
		t.Fatal("KeePass fields lost")
	}
	for _, data := range []string{"<KeePassFile>", "<other/>", strings.Repeat("<a>", 100) + strings.Repeat("</a>", 100)} {
		if _, _, err := Import("keepass-xml", []byte(data), now); err == nil {
			t.Fatal("malformed file accepted")
		}
	}
}
func TestOptionalMetadata(t *testing.T) {
	items, _, err := Import("keyfold", []byte(`[{"v":2,"name":"fake","kind":"login","reprompt":true,"archived":true}]`), now)
	data, _ := json.Marshal(items)
	if err != nil || !strings.Contains(string(data), `"archived":true`) || !strings.Contains(string(data), `"reprompt":true`) {
		t.Fatal("optional flags lost")
	}
}

func TestPasskeyRoundTrip(t *testing.T) {
	input := []byte(`{"items":[{"name":"fake","type":1,"login":{"fido2Credentials":[{"credentialId":"fake-id","keyType":"public-key","keyAlgorithm":"ECDSA","keyCurve":"P-256","keyValue":"unsupported","rpId":"example.test","userHandle":"fake","counter":"0"}]}}]}`)
	var report Report
	items, _, err := Parse("bitwarden-json", input, now, &report)
	if err != nil || len(items) != 1 || report.Rows[0].Status != "partial" || len(items[0].Passkeys) > 0 {
		t.Fatal("missing warning")
	}
}

func TestOnePasswordDocumentsAndCards(t *testing.T) {
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	w, _ := writer.Create("export.data")
	w.Write([]byte(`{"accounts":[{"vaults":[{"attrs":{"name":"first"},"items":[
 {"categoryUuid":"002","overview":{"title":"fake","tags":["tag"]},"details":{"sections":[{"fields":[{"id":"ccnum","value":{"creditCardNumber":"fake"}},{"id":"expiry","value":{"monthYear":203001}},{"value":{"file":{"documentId":"abc","fileName":"demo.txt"}}}]}]}},
 {"categoryUuid":"001","state":"trashed"},
 {"categoryUuid":"999"}]},{"attrs":{"name":"second"},"items":[{"categoryUuid":"006","overview":{"title":"fake"},"details":{"documentAttributes":{"documentId":"lost","fileName":"missing.txt"}}}]}]}]}`))
	w, _ = writer.Create("files/abc__demo.txt")
	w.Write([]byte("fake file"))
	writer.Close()
	var r Report
	items, _, err := Parse("1password-1pux", buf.Bytes(), now, &r)
	if err != nil || len(items) != 2 || len(r.Rows) != 4 || len(r.Blobs) != 1 || len(items[0].Attachments) != 1 || len(items[0].Fields) != 3 || !items[0].Fields[0].Hidden || items[0].Fields[0].Name != "number" || len(items[0].Tags) != 1 || items[1].Folder != "second" || r.Rows[3].Omitted != 1 || r.Rows[1].Reasons[0] != "trashed" || r.Rows[2].Reasons[0] != "unsupported-category" {
		t.Fatal("incorrect 1PUX conversion")
	}
}

func TestES256Credentials(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	it := newItem("synthetic", "login", now.Format(time.RFC3339))
	it.Passkeys = []vault.Passkey{{CredentialID: "example", RPID: "example.test", UserHandle: "example-user", PrivateKey: base64.StdEncoding.EncodeToString(der), Counter: 2, CreatedAt: it.CreatedAt}}
	exported, err := Export("bitwarden-json", []vault.Item{it})
	if err != nil {
		t.Fatal(err)
	}
	items, _, err := Import("bitwarden-json", exported, now)
	if err != nil || len(items) != 1 || !reflect.DeepEqual(it.Passkeys, items[0].Passkeys) {
		t.Fatal("credential data changed")
	}
}

func TestMixedReport(t *testing.T) {
	raw := []byte(`{"items":[{"name":"test","type":1},{"name":"synthetic-private","type":"broken"},{"name":"identity","type":4,"identity":{"firstName":"test"},"fields":[{"type":3,"name":"extra"}],"attachments":[{}]},{"type":999}]}`)
	var r Report
	_, _, err := Parse("bitwarden-json", raw, now, &r)
	if err == nil || len(r.Rows) != 4 || r.Rows[0].Status != "complete" || r.Rows[1].Status != "failed" || r.Rows[2].Status != "partial" || r.Rows[2].Omitted != 1 || r.Rows[3].Status != "skipped" {
		t.Fatal("mixed report missing outcomes")
	}
	data, _ := json.Marshal(r)
	if strings.Contains(string(data)+err.Error(), "synthetic-private") {
		t.Fatal("sensitive source value leaked")
	}
}
