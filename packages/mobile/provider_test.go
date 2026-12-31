package mobile

import (
	"encoding/json"
	"strings"
	"testing"

	"keyfold/internal/vault"
)

func TestProviderMatching(t *testing.T) {
	login := vault.Item{Name: "First", Kind: "login", Value: "synthetic-private", Username: "alias", URLs: []string{"https://example.test/sign-in"}, TOTP: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"}
	s := &state{items: map[string]vault.Item{}}
	for _, key := range []string{"a", "b", "hidden", "archived", "disabled", "exact", "app"} {
		it := login
		switch key {
		case "hidden":
			it.Reprompt = true
		case "archived":
			it.Archived = true
		case "disabled":
			it.Fields = []vault.Field{{Name: "keyfold:uri-match:0", Value: "5"}}
		case "exact":
			it.Fields = []vault.Field{{Name: "keyfold:uri-match:0", Value: "3"}}
		case "app":
			it.URLs = []string{"androidapp://" + strings.Repeat("a", 64) + "@app.example"}
		}
		s.items[key] = it
		s.records = append(s.records, record{ID: key})
	}
	v := &Vault{current: s}
	list, err := v.Candidates("https://example.test", false)
	var rows []map[string]string
	if err != nil || json.Unmarshal([]byte(list), &rows) != nil || len(rows) != 2 || strings.Contains(list, "synthetic-private") || strings.Contains(list, login.TOTP) {
		t.Fatal("unsafe suggestions")
	}
	for _, bad := range []string{"https://foo.example.test", "http://example.test", "https://example.test:8080", "https://x@example.test", "https://example.test.evil", "androidapp://" + strings.Repeat("b", 64) + "@app.example"} {
		if _, err := v.Fill(bad, "a", false); err == nil {
			t.Fatal("mismatch accepted")
		}
	}
	if _, err := v.Fill("https://example.test", "disabled", false); err == nil {
		t.Fatal("never rule ignored")
	}
	if _, err := v.Fill(s.items["app"].URLs[0], "app", false); err != nil {
		t.Fatal(err)
	}
	code, err := v.Fill("https://example.test", "a", true)
	if err != nil || strings.Contains(code, login.Value) || strings.Contains(code, login.TOTP) || len(code) != 6 {
		t.Fatal("invalid code")
	}
	v.Lock()
	if _, err := v.Candidates("https://example.test", false); err == nil {
		t.Fatal("locked listing")
	}
}
