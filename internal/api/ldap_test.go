package api

import (
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"
)

func TestLDAPPreview(t *testing.T) {
	id := tokenHash("second")
	f := newHousehold("owner")
	f.Directory = newDirectory()
	f.Members[id] = "member"
	group := "00000000000000000000000000000012"
	cfg := ldapOptions{Groups: map[string]string{"cn=team,dc=test": group}}
	row := ldap.NewEntry("uid=test,dc=test", map[string][]string{"uid": {"sample"}, "keyfoldAccount": {id}, "accountStatus": {"active"}, "entryUUID": {"stable"}, "memberOf": {"cn=team,dc=test"}})
	result := &ldap.SearchResult{Entries: []*ldap.Entry{row, row}}
	accounts := map[string]string{id: "second"}
	if _, err := cfg.reconcile(f, result, accounts, time.Now()); err == nil {
		t.Fatal("duplicate account accepted")
	}
	result.Entries = result.Entries[:1]
	result.Referrals = []string{"other"}
	if _, err := cfg.reconcile(f, result, accounts, time.Now()); err == nil {
		t.Fatal("incomplete search accepted")
	}
	result.Referrals = nil
	diff, err := cfg.reconcile(f, result, accounts, time.Now())
	if err != nil || len(diff.Add) != 1 || !f.Groups[group][id] {
		t.Fatal("missing addition")
	}
	diff, err = cfg.reconcile(f, result, accounts, time.Now())
	if err != nil || diff.changed() {
		t.Fatal("second sync was not empty")
	}
	result.Entries = nil
	diff, err = cfg.reconcile(f, result, accounts, time.Now())
	if err != nil || len(diff.Remove) != 1 || f.Members[id] != "" {
		t.Fatal("missing removal")
	}
}
