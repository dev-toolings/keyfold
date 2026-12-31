package api

import (
	"keyfold/internal/vault"
	"testing"
	"time"
)

func TestEmergencyAccess(t *testing.T) {
	f := newHousehold("owner")
	f.Members["friend"] = "member"
	f.Members["other"] = "admin"
	now := time.Now()
	contact, err := vault.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := vault.Encrypt([]byte("selected"), contact.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	act := func(actor, op, target string, want bool) {
		t.Helper()
		q := familyChange{Action: "emergency-" + op, Target: target, Delay: 1}
		if op == "confirm" {
			q.Envelopes = map[string][]byte{"friend": sealed}
		}
		if f.change(actor, q, now) != want {
			t.Fatalf("unexpected result for %s / %s", actor, op)
		}
	}
	invite := func() {
		act("owner", "invite", "friend", true)
		act("friend", "accept", "owner", true)
		act("owner", "confirm", "friend", true)
		act("friend", "request", "owner", true)
	}
	act("friend", "accept", "owner", false)
	act("owner", "invite", "friend", true)
	act("owner", "confirm", "friend", false)
	act("other", "accept", "owner", false)
	now = now.Add(24 * time.Hour)
	act("friend", "accept", "owner", false)
	invite()
	act("friend", "release", "owner", false)
	act("owner", "deny", "friend", true)
	now = now.Add(24 * time.Hour)
	act("friend", "release", "owner", false)
	invite()
	act("friend", "cancel", "owner", true)
	act("friend", "request", "owner", true)
	now = now.Add(24 * time.Hour)
	act("friend", "release", "owner", true)
	if len(f.emergencyView("other", now)) != 0 || len(f.emergencyView("owner", now)[0].Envelope) != 0 || len(f.emergencyView("friend", now)[0].Envelope) == 0 {
		t.Fatal("incorrect emergency scope")
	}
	now = now.Add(24 * time.Hour)
	if len(f.emergencyView("friend", now)[0].Envelope) != 0 {
		t.Fatal("expired disclosure")
	}
	invite()
	act("owner", "revoke", "friend", true)
	act("friend", "release", "owner", false)
	invite()
	if !f.change("friend", familyChange{Action: "leave"}, now) {
		t.Fatal("leave failed")
	}
	if len(f.Emergency) != 0 {
		t.Fatal("removed member retained a grant")
	}
}
