package gateway

import (
	"context"
	"keyfold/internal/access"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCommand(t *testing.T) {
	t.Setenv("UNRELATED", "never")
	file := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(file, []byte(`#!/bin/sh
echo "$PROBE"
echo "$PROBE" >&2
[ -z "$UNRELATED" ] && [ "$PROBE" = "fixture" ] && [ "$1" = 'fixed $HOME' ]
`), 0700); err != nil {
		t.Fatal(err)
	}
	r := access.Rule{Operation: access.Operation{Kind: "command", Approval: true}, Command: []string{file, "fixed $HOME"}, Ref: "kf://probe/value", Env: "PROBE"}
	got, err := Command(t.Context(), r, "fixture")
	if err != nil || got.(map[string]string)["status"] != "ok" || len(got.(map[string]string)) != 1 {
		t.Fatal("expected only success status")
	}
	if got, err = Command(t.Context(), r, "bad-fixture"); got != nil || err == nil || strings.Contains(err.Error(), "fixture") {
		t.Fatal("failure leaked output")
	}
	r.Ref, r.Env = "", ""
	r.Command = []string{"/bin/sleep", "2"}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if got, err = Command(ctx, r, ""); got != nil || err == nil {
		t.Fatal("timeout ignored")
	}
}

func TestValidateCommand(t *testing.T) {
	for _, edit := range []func(*access.Rule){
		func(r *access.Rule) { r.Approval = false },
		func(r *access.Rule) { r.Command = []string{"relative"} },
		func(r *access.Rule) { r.Arguments = map[string]any{"sql": "select"} },
		func(r *access.Rule) { r.Env = "NAME" },
		func(r *access.Rule) { r.Ref = "kf://probe/value" },
		func(r *access.Rule) { r.Ref = "kf://probe/value"; r.Env = "A=B" },
	} {
		r := access.Rule{Operation: access.Operation{Kind: "command", Approval: true}, Command: []string{"/bin/true"}}
		edit(&r)
		if ValidateCommand(r) == nil {
			t.Fatal("invalid command allowed")
		}
	}
}
