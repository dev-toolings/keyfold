package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestMachineIsolation(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Unix(1000, 0).UTC()
	a := Machine{ID: strings.Repeat("a", 32), Project: strings.Repeat("b", 32), Environment: "prod", Operation: "terraform.plan", Expires: now.Add(time.Hour)}
	b := a
	b.ID = strings.Repeat("c", 32)
	b.Project = strings.Repeat("d", 32)
	for _, m := range []Machine{a, b} {
		if err := st.ChangeMachine("enroll", m, ETag([]byte(m.ID)), now); err != nil {
			t.Fatal(err)
		}
	}
	check := func(m Machine, key string, at time.Time, want bool) {
		t.Helper()
		ok, err := st.AuthorizeMachine(m, ETag([]byte(key)), at)
		if err != nil || ok != want {
			t.Fatalf("expected authorization %t, %v", want, err)
		}
	}
	check(a, a.ID, now, true)
	check(b, a.ID, now, false)
	wrong := a
	wrong.Project = b.Project
	check(wrong, a.ID, now, false)
	wrong = a
	wrong.Environment = "local"
	check(wrong, a.ID, now, false)
	wrong = a
	wrong.Operation = "owner"
	check(wrong, a.ID, now, false)
	check(a, a.ID, a.Expires, false)
	if err := st.ChangeMachine("rotate", a, ETag([]byte("next")), now); err != nil {
		t.Fatal(err)
	}
	check(a, a.ID, now, false)
	check(a, "next", now, true)
	if err := st.ChangeMachine("disable", a, "", now); err != nil {
		t.Fatal(err)
	}
	check(a, "next", now, false)
	if err := st.ChangeMachine("revoke", a, "", now); err != nil {
		t.Fatal(err)
	}
	if err := st.ChangeMachine("rotate", a, ETag([]byte("new")), now); !errors.Is(err, ErrConflict) {
		t.Fatal("revocation not final")
	}
	check(b, b.ID, now, true)
	list, err := st.Machines()
	if err != nil || len(list) != 2 || list[0].State != "revoked" || list[0].Uses != 2 || list[1].Uses != 1 {
		t.Fatal("activity")
	}
}
