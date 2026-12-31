package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"keyfold/internal/vault"
)

func TestFamilyEnvelope(t *testing.T) {
	recipients := map[string]string{}
	var ids []vault.Identity
	for range 2 {
		id, err := vault.GenerateIdentity()
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		key := id.Recipient().String()
		recipients[fmt.Sprintf("%x", sha256.Sum256([]byte(key)))] = key
	}
	item := vault.Item{V: 2, Name: "fake", Kind: "login", Value: "synthetic-private", History: []vault.Revision{{Value: "synthetic-history"}}, Project: "local", Folder: "personal"}
	envelopes, err := familyEnvelopes(item, recipients)
	if err != nil || len(envelopes) != 2 {
		t.Fatal("missing recipient", err)
	}
	for _, id := range ids {
		key := fmt.Sprintf("%x", sha256.Sum256([]byte(id.Recipient().String())))
		it, err := vault.DecryptItem(envelopes[key], id)
		if err != nil || it.Value != item.Value || it.Project != "" || it.Folder != "" || len(it.History) > 0 {
			t.Fatal("unexpected share")
		}
	}
	item.Attachments = []vault.BlobRef{{Name: "private"}}
	if _, err := familyEnvelopes(item, recipients); err == nil {
		t.Fatal("files silently omitted")
	}
	item.Attachments = nil
	recipients["invalid"] = ids[0].Recipient().String()
	if _, err := familyEnvelopes(item, recipients); err == nil {
		t.Fatal("wrong recipient accepted")
	}
}
func TestFamilyStatus(t *testing.T) {
	var view familyView
	if err := json.Unmarshal([]byte(`{"revision":7,"self":"self","collections":{"collection":{"access":"edit","recipients":{"owner":"private-recipient"},"items":{"id":"cHJpdmF0ZQ=="}}}}`), &view); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := view.status(&out); err != nil || strings.Contains(out.String(), "private") || strings.Contains(out.String(), "cHJpdmF0ZQ==") || !strings.Contains(out.String(), "collection") {
		t.Fatal("unexpected status")
	}
}
