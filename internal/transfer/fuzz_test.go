package transfer

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"keyfold/internal/vault"
)

// The import parsers read files written by other tools. Each target below
// proves one thing: Import returns items or an error, and never panics. The
// seeds are the inputs of the tests of this package.

// fuzzItems is the fake vault the round trip tests export.
var fuzzItems = []vault.Item{
	{V: 2, Name: "fake-login", Kind: "login", Value: "fake-pw", Note: "fake-note", Username: "fake-user",
		URLs: []string{"https://fake.example"}, TOTP: "otpauth://totp/fake?secret=JBSWY3DPEHPK3PXP",
		Fields:   []vault.Field{{Name: "pin", Value: "fake-pin", Hidden: true}},
		History:  []vault.Revision{{Value: "fake-old", ChangedAt: "2026-01-01T00:00:00Z"}},
		Favorite: true, Folder: "fake-folder", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"},
	{V: 3, Name: "fake-classified", Kind: "token", Folder: "fake-folder", Project: "fake-project",
		Specialty: "Backend", Languages: []string{"Go", "SQL"}, Tags: []string{"fake-tag", "fake-other"}},
	{V: 2, Name: "fake-note", Kind: "note", Value: "fake-text", Environment: "preprod"},
	{V: 2, Name: "fake-key", Kind: "ssh-key",
		SSHKey: &vault.SSHKey{Private: "fake-priv", Public: "fake-pub", Fingerprint: "fake-fp"}},
}

// fuzzExport seeds f with fuzzItems written in an export format.
func fuzzExport(f *testing.F, format string) {
	f.Helper()
	data, err := Export(format, fuzzItems)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
}

// fuzz1PUX returns a .1pux file: a zip holding export.data.
func fuzz1PUX(f *testing.F, exportData string) []byte {
	f.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("export.data")
	if err != nil {
		f.Fatal(err)
	}
	if _, err := w.Write([]byte(exportData)); err != nil {
		f.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		f.Fatal(err)
	}
	return buf.Bytes()
}

func FuzzImportKeyfold(f *testing.F) {
	fuzzExport(f, "keyfold")
	f.Add([]byte(`[{"v":4,"kind":"project","name":"fake-Café","name_key":"fake-other","created_at":"2026-01-02T03:04:05Z","updated_at":"2026-01-02T03:04:05Z"}]`))
	f.Add([]byte(`[]`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, data []byte) {
		Import("keyfold", data, now)
	})
}

func FuzzImportBitwarden(f *testing.F) {
	fuzzExport(f, "bitwarden-json")
	f.Add([]byte(`{"items":[{"type":1,"name":"fake-site","fields":[{"name":"keyfold:environment","value":"prod"},{"name":"keyfold:environment","value":"staging","type":1}]}]}`))
	f.Add([]byte(`{"encrypted":false,"items":[{"type":3,"name":"fake-card"},{"type":1,"name":"fake-site","login":{"password":"fake-pw"}}]}`))
	f.Add([]byte(`{"encrypted":true}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		Import("bitwarden-json", data, now)
	})
}

func FuzzImport1PUX(f *testing.F) {
	f.Add(fuzz1PUX(f, `{"accounts":[{"vaults":[{"attrs":{"name":"fake-vault"},"items":[
	 {"categoryUuid":"001","favIndex":1,"createdAt":1700000000,"updatedAt":1700000100,"state":"active",
	  "overview":{"title":"fake-site","urls":[{"url":"https://fake.example"}]},
	  "details":{"loginFields":[{"value":"fake-user","designation":"username"},{"value":"fake-pw","designation":"password"}],
	   "notesPlain":"fake-note",
	   "sections":[{"fields":[{"title":"one-time","id":"x","value":{"totp":"otpauth://totp/fake?secret=JBSWY3DPEHPK3PXP"}},
	                          {"title":"pin","id":"y","value":{"concealed":"fake-pin"}}]}],
	   "passwordHistory":[{"value":"fake-old","time":1600000000}]}},
	 {"categoryUuid":"002","overview":{"title":"fake-card"},"details":{}}
	]}]}]}`))
	f.Add(fuzz1PUX(f, `{"accounts":[{"vaults":[{"items":[{"categoryUuid":"114","overview":{"title":"fake-key"},
	 "details":{"sections":[{"fields":[{"title":"private key","id":"private_key",
	  "value":{"sshKey":{"privateKey":"fake-priv","metadata":{"publicKey":"fake-pub","fingerprint":"fake-fp"}}}}]}]}}]}]}]}`))
	f.Add(fuzz1PUX(f, `{}`))
	f.Add([]byte("PK\x05\x06" + strings.Repeat("\x00", 18))) // a zip with no file
	f.Fuzz(func(t *testing.T, data []byte) {
		Import("1password-1pux", data, now)
	})
}

func FuzzImportCSV(f *testing.F) {
	f.Add([]byte("\xef\xbb\xbfname,url,username,password,note\nfake-site,https://fake.example,fake-user,fake-pw,\"fake, note\"\n"))
	f.Add([]byte("title,website,user,login_password,otpauth,extra,grouping,fav,type\nfake-note,,,,,fake-text,fake-folder,yes,note\n"))
	f.Add([]byte("url,password\nhttps://fake.example\n,\n"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, data []byte) {
		Import("csv", data, now)
	})
}
