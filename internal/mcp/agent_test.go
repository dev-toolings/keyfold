package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"keyfold/internal/access"
	"keyfold/internal/kftest"
)

func TestAgentFlags(t *testing.T) {
	t.Setenv(access.SocketEnv, "")
	if err := Run(nil, []string{"-agent"}); err == nil || !strings.Contains(err.Error(), access.SocketEnv) {
		t.Fatalf("missing socket: %v", err)
	}
	if err := Run(nil, []string{"-agent", "-deposit"}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("conflicting modes: %v", err)
	}
}

func TestAgentCodeMode(t *testing.T) {
	var calls []access.Request
	o := agentOps(func(_ context.Context, r access.Request) (json.RawMessage, error) {
		calls = append(calls, r)
		if r.Name == "revoked" {
			return nil, errors.New("private upstream error")
		}
		if r.Action == "permissions" {
			return json.RawMessage(`{"operations":[{"name":"read-status","service":"tracker","kind":"mcp"}]}`), nil
		}
		return json.RawMessage(`{"ok":true}`), nil
	})
	s := mcpSession(t, o)
	found, failed := callTool(t, s, "search", map[string]any{})
	if failed || !strings.Contains(found, "kf.request") || !strings.Contains(found, "read-status") || strings.Contains(found, "kf.listItems") || len(o.api()) != 8 {
		t.Fatal(found)
	}
	script := `
 kf.session(); kf.permissions(); kf.services();
 kf.request({service:"a",method:"GET",path:"/x"});
 kf.call({service:"b",tool:"find",arguments:{q:"hello"}});
 kf.deliver({name:"ship"}); kf.requestAccess({name:"run"});
 return [kf.invoke({name:"run"}).ok,Object.keys(kf).sort().join(",")];`
	raw, failed := callTool(t, s, "execute", map[string]any{"code": script})
	if failed || !strings.Contains(raw, "call,deliver,invoke,permissions,request,requestAccess,services,session") || !strings.Contains(raw, "true") {
		t.Fatal(raw)
	}
	want := []access.Request{{Action: "permissions"}, {Action: "session"}, {Action: "permissions"}, {Action: "services"},
		{Action: "request", Service: "a", Method: "GET", Path: "/x"},
		{Action: "call", Service: "b", Tool: "find", Arguments: map[string]any{"q": "hello"}},
		{Action: "deliver", Name: "ship"}, {Action: "requestAccess", Name: "run"}, {Action: "invoke", Name: "run"}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls: %#v", calls)
	}
	for _, code := range []string{`kf.session({})`, `kf.invoke({name:"x",action:"deliver"})`, `kf.deliver({name:"x",target:"y"})`, `kf.request({service:"a",method:"GET",path:"/x",tool:"other"})`, `kf.invoke({name:"x"}, {})`, `kf.listItems()`} {
		if _, err := execute(t.Context(), o, code); err == nil || len(calls) != len(want) {
			t.Errorf("accepted %s", code)
		}
	}
	if _, err := execute(t.Context(), o, `kf.invoke({name:"revoked"})`); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatalf("revoked: %v", err)
	}
}

func TestDeliver(t *testing.T) {
	url, _, _ := kftest.SetupVault(t)
	kftest.Set(t, url, "fixed-item", "fake-value", "token")
	path, _ := pushTarget(t, "KEEP=manual\n", 0600)
	rule := access.Rule{Operation: access.Operation{Kind: "deliver"}, Target: "fake-prod", Key: "NEW", Item: "fixed-item"}
	refuse := func(r access.Rule) {
		t.Helper()
		if out, err := Deliver(t.Context(), url, r); err == nil || out != nil || strings.Contains(err.Error(), "fake-") {
			t.Fatalf("unsafe refusal: %v %v", out, err)
		}
	}
	refuse(rule)
	rule.Approval = true
	conflict := rule
	conflict.Key = "KEEP"
	refuse(conflict)
	denied := rule
	denied.Target = "fake-ro"
	refuse(denied)
	for _, status := range []string{"added", "unchanged"} {
		out, err := Deliver(t.Context(), url, rule)
		raw, _ := json.Marshal(out)
		if err != nil || string(raw) != `{"status":"`+status+`"}` {
			t.Fatalf("status: %s %v", raw, err)
		}
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "KEEP=manual\nNEW=fake-value\n" {
		t.Fatalf("unexpected destination, read error: %v", err)
	}
}
