package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"keyfold/internal/access"
	"keyfold/internal/agent"
	"keyfold/internal/kftest"
)

func TestBrokerMCPChild(t *testing.T) {
	if os.Getenv("KF_TEST_MCP_CHILD") == "1" {
		os.Exit(run([]string{"mcp", "-agent"}, os.Stdin, os.Stdout, os.Stderr))
	}
}

func brokerMCP(t *testing.T, ctx context.Context, socket string) *sdk.ClientSession {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestBrokerMCPChild$")
	cmd.Env = []string{"KF_TEST_MCP_CHILD=1", access.SocketEnv + "=" + socket}
	cli := sdk.NewClient(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
	session, err := cli.Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func launchSession(t *testing.T, base string, p access.Profile) (string, string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "profile.json")
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := serveBroker(ctx, base, path, nil, nil, writer, io.Discard, false)
		writer.CloseWithError(err)
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
		reader.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	var session struct{ ID, Socket string }
	if err := json.NewDecoder(reader).Decode(&session); err != nil {
		t.Fatal(err)
	}
	return session.ID, session.Socket, path
}

func TestAgentWorkflow(t *testing.T) {
	base, _, _ := kftest.SetupVault(t)
	kftest.Set(t, base, "test-key", fakeProxySecret, "token")
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+fakeProxySecret || r.URL.Path != "/status" || r.Method != "GET" {
			t.Error("wrong credential or operation")
		}
		fmt.Fprintf(w, `{"state":"ready","private":%q}`, fakeProxySecret)
	}))
	defer upstream.Close()
	p := access.Profile{Name: "local", TTLSeconds: 120, MaxCalls: 6, Rules: []access.Rule{
		{Operation: access.Operation{Name: "check", Service: "project", Kind: "api", Method: "GET", Path: "/status"}, Origin: upstream.URL, Ref: "kf://test-key/value", Fields: []string{"state"}},
		{Operation: access.Operation{Name: "probe", Service: "infra", Kind: "command", Approval: true}, Command: []string{"/bin/true"}},
	}}
	id, socket, _ := launchSession(t, base, p)
	t.Setenv(access.SocketEnv, socket)
	send := access.Client(socket)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for _, req := range []access.Request{{Action: "request", Method: "DELETE", Path: "/status", Service: "project"}, {Action: "report"}, {Action: "approve"}, {Action: "revoke"}, {Action: "invoke", Name: "probe", Path: "/other"}} {
		if _, err := send(ctx, req); err == nil {
			t.Fatal("unexpected permission")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("denied operation dispatched")
	}
	var output bytes.Buffer
	if err := cmdAPI([]string{"project", "GET", "/status"}, &output); err != nil || output.String() != "{\"state\":\"ready\"}\n" {
		t.Fatal("API response was not projected", err)
	}
	output.Reset()
	if err := manageBroker(base, "sessions", nil, nil, &output); err != nil || !strings.Contains(output.String(), id) || strings.Contains(output.String(), "test-key") {
		t.Fatal("bad owner listing", err)
	}
	session := brokerMCP(t, ctx, socket)
	defer session.Close()
	call := func(failed bool) {
		res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "execute", Arguments: map[string]any{"code": `return [kf.services(),kf.invoke({name:"check"})];`}})
		if err != nil || res.IsError != failed {
			t.Fatal("unexpected MCP outcome", err)
		}
		data, _ := json.Marshal(res)
		if bytes.Contains(data, []byte(fakeProxySecret)) || (!failed && !bytes.Contains(data, []byte("ready"))) {
			t.Fatal("unexpected MCP projection")
		}
	}
	call(false)
	probe := access.Request{Action: "invoke", Name: "probe"}
	pending := func() string {
		data, err := send(ctx, probe)
		var request struct{ ID, Status string }
		if err != nil || json.Unmarshal(data, &request) != nil || request.Status != "pending" || request.ID == "" {
			t.Fatal("expected approval request", err)
		}
		return request.ID
	}
	request := pending()
	if _, err := send(ctx, access.Request{Action: "approve", Name: request}); err == nil {
		t.Fatal("agent approved its own operation")
	}
	report, err := ownerReport(ownerClient(base, id))
	if err != nil || len(report.Pending) != 1 || report.Pending[0].Destination != `["/bin/true"]` {
		t.Fatal("missing destination", err)
	}
	if err := manageBroker(base, "approve", []string{id, request}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	result, err := send(ctx, probe)
	if err != nil || string(result) != `{"status":"ok"}` {
		t.Fatal("approved command failed", err)
	}
	if request == pending() {
		t.Fatal("approval reused")
	}
	if err := manageBroker(base, "revoke", []string{"--all"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	call(true)
	if err := cmdAPI([]string{"project", "GET", "/status"}, io.Discard); err == nil || calls.Load() != 2 {
		t.Fatal("request after revocation")
	}
}

func TestLocalEnvDelivery(t *testing.T) {
	base, _, _ := kftest.SetupVault(t)
	kftest.Set(t, base, "private-item", fakeProxySecret, "token")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil || os.Chmod(dir, 0700) != nil {
		t.Fatal("cannot create private destination")
	}
	rule := access.Rule{Operation: access.Operation{Name: "configure", Service: "demo", Kind: "deliver", Approval: true},
		LocalEnv: filepath.Join(dir, ".env"), Item: "private-item", Key: "API_KEY"}
	if err := os.WriteFile(rule.LocalEnv, nil, 0600); err != nil {
		t.Fatal(err)
	}
	p := access.Profile{Name: "demo", TTLSeconds: 60, MaxCalls: 5, Rules: []access.Rule{rule}}
	id, socket, profile := launchSession(t, base, p)
	t.Setenv(access.SocketEnv, socket)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	session := brokerMCP(t, ctx, socket)
	defer session.Close()
	call := func(code string, fail bool) []byte {
		t.Helper()
		res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "execute", Arguments: map[string]any{"code": code}})
		if err != nil || res.IsError != fail {
			t.Fatal("unexpected MCP delivery result", err)
		}
		raw, _ := json.Marshal(res)
		for _, private := range []string{rule.LocalEnv, rule.Item, rule.Key, fakeProxySecret} {
			if bytes.Contains(raw, []byte(private)) {
				t.Fatal("MCP exposed a private binding or value")
			}
		}
		return raw
	}
	call(`return kf.permissions()`, false)
	call(`return kf.deliver({name:"configure",localEnv:"/other/.env"})`, true)
	call(`return kf.deliver({name:"configure",key:"OTHER"})`, true)
	const script = `return kf.deliver({name:"configure"})`
	approve := func() {
		t.Helper()
		var reply struct {
			StructuredContent struct{ Result struct{ ID, Status string } }
		}
		if json.Unmarshal(call(script, false), &reply) != nil || reply.StructuredContent.Result.Status != "pending" {
			t.Fatal("expected a fresh decision")
		}
		request := reply.StructuredContent.Result.ID
		report, err := ownerReport(ownerClient(base, id))
		if err != nil || len(report.Pending) != 1 || report.Pending[0].ID != request ||
			report.Pending[0].Destination != rule.Item+" -> local "+rule.LocalEnv+" "+rule.Key {
			t.Fatal("owner cannot verify destination")
		}
		if err := manageBroker(base, "approve", []string{id, request}, nil, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	approve()
	if info, err := os.Lstat(rule.LocalEnv); err != nil || info.Size() != 0 {
		t.Fatal("approval alone wrote the file")
	}
	var reply struct {
		StructuredContent struct{ Result json.RawMessage }
	}
	if json.Unmarshal(call(script, false), &reply) != nil || string(reply.StructuredContent.Result) != `{"status":"added"}` {
		t.Fatal("expected status only")
	}
	if data, err := os.ReadFile(rule.LocalEnv); err != nil || string(data) != "API_KEY="+fakeProxySecret+"\n" {
		t.Fatal("approved variable was not written")
	}
	approve()
	var out bytes.Buffer
	if _, err := cmdBroker(base, []string{"deliver", rule.Name}, nil, &out, io.Discard); err != nil || out.String() != "{\"status\":\"unchanged\"}\n" {
		t.Fatal("CLI delivery was not idempotent")
	}
	approve()
	if err := os.Remove(rule.LocalEnv); err != nil {
		t.Fatal(err)
	}
	call(script, true)
	if _, err := os.Lstat(rule.LocalEnv); !os.IsNotExist(err) {
		t.Fatal("MCP recreated a removed destination")
	}
	if err := cmdCatalog(base, []string{"validate", "-profile", profile}, io.Discard, io.Discard); err == nil {
		t.Fatal("validated missing destination")
	}
	if err := os.WriteFile(rule.LocalEnv, nil, 0600); err != nil {
		t.Fatal(err)
	}
	approve()
	p.Rules[0].LocalEnv = filepath.Join(dir, "other", ".env")
	changed, _ := json.Marshal(p)
	if err := os.WriteFile(profile, changed, 0600); err != nil {
		t.Fatal(err)
	}
	call(script, true)
	if report, err := ownerReport(ownerClient(base, id)); err != nil || !report.Session.Revoked {
		t.Fatal("a change of destination must revoke the session")
	}
}

func TestBrokerLock(t *testing.T) {
	base, _, _ := kftest.SetupVault(t)
	p := access.Profile{Name: "demo", TTLSeconds: 60, MaxCalls: 1, Rules: []access.Rule{{Operation: access.Operation{Name: "probe", Kind: "command", Service: "demo", Approval: true}, Command: []string{"/bin/true"}}}}
	_, socket, _ := launchSession(t, base, p)
	if err := agent.Lock(base); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Client(socket)(t.Context(), access.Request{Action: "session"}); err == nil {
		t.Fatal("lock ignored")
	}
}

func TestProfileChangeRevokesSession(t *testing.T) {
	base, _, _ := kftest.SetupVault(t)
	p := access.Profile{Name: "local", TTLSeconds: 60, MaxCalls: 5, Rules: []access.Rule{{Operation: access.Operation{Name: "check", Service: "infra", Kind: "command", Approval: true}, Command: []string{"/bin/true"}}}}
	id, socket, path := launchSession(t, base, p)
	p.MaxCalls = 1
	changed, _ := json.Marshal(p)
	if err := os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Client(socket)(t.Context(), access.Request{Action: "permissions"}); err == nil {
		t.Fatal("old policy still active")
	}
	report, err := ownerReport(ownerClient(base, id))
	if err != nil || !report.Session.Revoked {
		t.Fatal("owner cannot see revocation")
	}
}

func TestProfileBoundary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile")
	for _, data := range []string{`{"unknown":true}`, `{}{}`, `{"rules":[{"kind":"command","command":["/bin/true"]}]}`, `{"rules":[{"kind":"deliver","target":"prod","key":"FOO","item":"x"}]}`, `{"rules":[{"kind":"api","method":"POST","origin":"https://example.org","path":"/","ref":"kf://test","fields":["id"]}]}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readProfile(path); err == nil {
			t.Fatal("unsafe profile accepted")
		}
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readProfile(path); err == nil {
		t.Fatal("nonprivate file accepted")
	}
}

// Exercise the published SSH, Shuttle and PostgreSQL rules without running
// those programs. Only the executable is replaced by a trusted local fixture.
func TestOwnerAdapterExamples(t *testing.T) {
	docs, err := os.ReadFile("../../docs/agent-adapters.md")
	if err != nil {
		t.Fatal(err)
	}
	base, _, _ := kftest.SetupVault(t)
	kftest.Set(t, base, "db-probe", fakeProxySecret, "token")
	fixture := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(fixture, []byte(`#!/bin/sh
echo "$PGPASSWORD"
case "$1" in
  status) test "$5" = staging ;;
  -F) test "$2" = /dev/null ;;
  -X) test -n "$PGPASSWORD" && test "$8" = "SELECT 1" ;;
  *) exit 1 ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	p := access.Profile{Name: "fixtures", TTLSeconds: 120, MaxCalls: 5}
	for _, block := range strings.Split(string(docs), "```json\n")[1:] {
		data, _, _ := strings.Cut(block, "```")
		var r access.Rule
		if err := access.Decode(strings.NewReader(data), &r, 65536); err != nil {
			t.Fatal(err)
		}
		if err := validateBinding(r); err != nil {
			t.Fatal(err)
		}
		if r.Kind == "command" {
			r.Command[0] = fixture
			p.Rules = append(p.Rules, r)
		}
	}
	if len(p.Rules) != 3 {
		t.Fatal("expected three command examples")
	}
	id, socket, _ := launchSession(t, base, p)
	send := access.Client(socket)
	for _, r := range p.Rules {
		t.Run(r.Service, func(t *testing.T) {
			req := access.Request{Action: "invoke", Name: r.Name}
			changed := req
			changed.Arguments = map[string]any{"host": "other", "sql": "SELECT 2"}
			if _, err := send(t.Context(), changed); err == nil {
				t.Fatal("accepted additional arguments")
			}
			raw, err := send(t.Context(), req)
			var pending struct{ ID string }
			if err != nil || json.Unmarshal(raw, &pending) != nil || pending.ID == "" {
				t.Fatal("expected pending", err)
			}
			if err := manageBroker(base, "approve", []string{id, pending.ID}, nil, io.Discard); err != nil {
				t.Fatal(err)
			}
			raw, err = send(t.Context(), req)
			if err != nil || string(raw) != `{"status":"ok"}` {
				t.Fatal("expected status only", err)
			}
		})
	}
}
