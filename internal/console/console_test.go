package console

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"keyfold/internal/access"
)

func TestConsole(t *testing.T) {
	op := access.Operation{Name: "publish", Kind: "api", Service: "repo", Method: "POST", Path: "/deploy", Cost: 3, Approval: true}
	state := access.Report{Session: access.Session{ID: "abc", Profile: "ops", Expires: time.Now().Add(time.Hour), Remaining: 5, Budget: 9, Operations: []access.Operation{op}}, Pending: []access.Pending{{ID: "a", Operation: op, Destination: "staging/APP_KEY\x1b"}, {ID: "b", Operation: op}}, Events: []access.Event{{Name: "publish", Status: "failed\x1b[2J"}}}
	var calls []string
	var out bytes.Buffer
	err := Run(strings.NewReader("refresh\napprove unknown\napprove a extra\napprove a\ndeny b\nrevoke\nquit\nrevoke\n"), &out, func() (access.Report, error) { return state, nil }, func(id string, allow bool) error {
		calls = append(calls, fmt.Sprint(id, allow))
		return errors.New("private")
	}, func() error { calls = append(calls, "revoke"); return nil })
	if err != nil || strings.Join(calls, ",") != "atrue,bfalse,revoke" {
		t.Fatalf("%v %v", err, calls)
	}
	for _, s := range []string{"abc", "ops", "staging/APP_KEY", "publish", "POST", "/deploy", "cost=3", "failed", "unknown", "invalid", "decision failed", "expires", "remaining=5", "budget=9"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("missing %q", s)
		}
	}
	if strings.ContainsAny(out.String(), "\x1b") || strings.Contains(out.String(), "private") {
		t.Fatal("unsafe output")
	}
}

func TestEmptyAndUnavailable(t *testing.T) {
	var out bytes.Buffer
	if err := Run(strings.NewReader(""), &out, func() (access.Report, error) { return access.Report{}, nil }, nil, nil); err != nil || strings.Count(out.String(), "none") < 3 {
		t.Fatal("empty state")
	}
	err := Run(strings.NewReader("revoke\n"), &out, func() (access.Report, error) { return access.Report{}, errors.New("private") }, nil, nil)
	if err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("report error")
	}
}
