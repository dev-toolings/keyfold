package api

import (
	"encoding/json"
	"testing"
	"time"

	"keyfold/internal/vault"
)

func TestFamilyLifecycle(t *testing.T) {
	a, b, c := "first", "second", "third"
	now := time.Now()
	f := newHousehold(a)
	change := func(actor, action, target, role string, want bool) {
		t.Helper()
		ok := f.change(actor, familyChange{Action: action, Target: target, Role: role}, now)
		if ok != want {
			t.Fatalf("%s by %s accepted=%v", action, actor, ok)
		}
	}
	change(b, "accept", "", "", false)
	change(a, "invite", b, "", true)
	now = now.Add(25 * time.Hour)
	change(b, "accept", "", "", false)
	change(a, "invite", b, "", true)
	change(a, "revoke", b, "", true)
	change(b, "accept", "", "", false)
	change(a, "invite", b, "", true)
	change(b, "accept", "", "", true)
	change(b, "role", b, "admin", false)
	change(a, "invite", b, "", false)
	change(a, "leave", "", "", false)
	change(a, "transfer", b, "", true)
	change(c, "accept-transfer", "", "", false)
	change(b, "accept-transfer", "", "", true)
	change(b, "remove", a, "", true)
	change(a, "invite", c, "", false)
	data, _ := json.Marshal(f)
	var restored household
	if json.Unmarshal(data, &restored) != nil || restored.Members[b] != "owner" || restored.Members[a] != "" {
		t.Fatal("restore lost policy")
	}
}

func TestFamilyCollection(t *testing.T) {
	a, b := "first", "second"
	now := time.Now()
	f := newHousehold(a)
	f.Members[b] = "member"
	const collection = "00000000000000000000000000000001"
	const item = "00000000000000000000000000000002"
	cmd := familyChange{Action: "create", Collection: collection}
	if !f.change(a, cmd, now) {
		t.Fatal("create")
	}
	cmd.Action = "grant"
	cmd.Target = b
	cmd.Role = "view"
	if !f.change(a, cmd, now) {
		t.Fatal("grant")
	}
	identity, err := vault.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ct, err := vault.Encrypt([]byte("test"), identity.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	cmd = familyChange{Action: "put", Collection: collection, Item: item, Envelopes: map[string][]byte{a: ct, b: ct}}
	if f.change(b, cmd, now) || !f.change(a, cmd, now) {
		t.Fatal("edit policy")
	}
	if !f.change(a, familyChange{Action: "grant", Collection: collection, Target: b, Role: "deny"}, now) {
		t.Fatal("deny")
	}
	if f.Collections[collection].Items[item][b] != nil || f.change(a, cmd, now) {
		t.Fatal("revocation retained member")
	}
}

func TestGroupInheritanceAndDenial(t *testing.T) {
	f := newHousehold("owner")
	f.Members["admin"] = "admin"
	f.Members["member"] = "member"
	const group = "00000000000000000000000000000001"
	const collection = "00000000000000000000000000000002"
	cmd := familyChange{Action: "group-add", Group: group, Target: "member"}
	now := time.Now()
	if f.change("admin", cmd, now) || !f.change("owner", cmd, now) {
		t.Fatal("group administration")
	}
	cmd = familyChange{Action: "create", Collection: collection}
	if !f.change("owner", cmd, now) {
		t.Fatal("collection creation")
	}
	cmd.Action = "grant"
	cmd.Target = group
	cmd.Role = "edit"
	if !f.change("owner", cmd, now) || f.access(f.Collections[collection], "member") != "edit" {
		t.Fatal("inherited grant")
	}
	cmd.Target = "member"
	cmd.Role = "deny"
	if !f.change("owner", cmd, now) || f.access(f.Collections[collection], "member") != "" {
		t.Fatal("explicit denial")
	}
}
