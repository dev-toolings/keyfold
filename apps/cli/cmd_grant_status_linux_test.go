package main

import (
	"bytes"
	"os"
	"testing"
	"time"

	"keyfold/internal/client"
	"keyfold/internal/vault"
)

func TestGrantStatus(t *testing.T) {
	fakeSeal(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	original := vault.Item{Name: "panel", Kind: "token", Value: "synthetic-old", Fields: []vault.Field{{Name: "chosen", Value: "one"}}}
	if err := writeGrant("test", original, time.Now()); err != nil {
		t.Fatal(err)
	}
	grants, err := readGrants("test")
	if err != nil || len(grants) != 1 {
		t.Fatal("read sealed grant")
	}
	latest := original
	latest.Value = "synthetic-new"
	latest.Fields = []vault.Field{{Name: "chosen", Value: "two"}, {Name: "extra", Value: "private"}}
	latest.TOTP = "hidden"
	for _, tc := range []struct {
		entries  []client.Entry
		complete bool
		want     string
	}{
		{nil, false, "unknown"}, {nil, true, "deleted"}, {[]client.Entry{{Item: original}}, true, "current"}, {[]client.Entry{{Item: latest}}, true, "changed"},
	} {
		var buf bytes.Buffer
		if err := reportGrants(grants, tc.entries, tc.complete, &buf); err != nil || !bytes.Contains(buf.Bytes(), []byte(tc.want)) || bytes.Contains(buf.Bytes(), []byte("synthetic")) {
			t.Fatal(tc.want)
		}
	}
	renewed := renewFields(original, latest)
	if renewed.Value != latest.Value || renewed.TOTP != "" || len(renewed.Fields) != 1 || renewed.Fields[0].Value != "two" {
		t.Fatal("renewal changed scope")
	}
	t.Setenv("KF_AGENT_SOCKET", "restricted")
	if err := changeGrant(&client.Client{Base: "test"}, "renew", "panel", nil, nil, &bytes.Buffer{}); err == nil {
		t.Fatal("agent renewed")
	}
	read, err := readGrants("test")
	if err != nil || len(read) != 1 || !bytes.Equal(read[0].Sealed, grants[0].Sealed) {
		t.Fatal("grant changed after failure")
	}
}
