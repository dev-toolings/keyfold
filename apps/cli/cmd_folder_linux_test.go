package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"keyfold/internal/access"
	"keyfold/internal/agent"
	"keyfold/internal/kftest"
)

// init reexecutes kf as a detached folder session. Exercise the same entry
// point when the binary is a Go test executable.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "-server" {
		os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

func TestFolderInit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	base, _, _ := kftest.SetupVault(t)
	value := rand.Text()
	kftest.Set(t, base, "stripe.dev", value, "token")
	if err := agent.Lock(base); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	root := filepath.Join(home, "nested folder")
	if os.Chmod(home, 0700) != nil || os.Mkdir(root, 0700) != nil || os.WriteFile(filepath.Join(home, "go.mod"), nil, 0600) != nil {
		t.Fatal("fixture")
	}
	t.Chdir(root)
	t.Setenv("XDG_CONFIG_HOME", home)
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, bin, append([]string{"-server", base}, args...)...)
		cmd.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_RUNTIME_DIR=" + os.Getenv("XDG_RUNTIME_DIR")}
		return cmd
	}
	safe := func(data []byte) {
		t.Helper()
		if bytes.Contains(data, []byte(value)) || bytes.Contains(data, []byte("fake-master-123")) {
			t.Fatal("secret in output")
		}
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.CommandTransport{Command: command("mcp", "-agent")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	call := func(code string, refused bool) string {
		t.Helper()
		res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "execute", Arguments: map[string]any{"code": code}})
		if err != nil || res.IsError != refused {
			t.Fatal("unexpected MCP decision", err)
		}
		data, _ := json.Marshal(res)
		safe(data)
		if bytes.Contains(data, []byte("stripe.dev")) || bytes.Contains(data, []byte(root)) {
			t.Fatal("private binding in MCP output")
		}
		return string(data)
	}
	call("return kf.permissions()", true)
	init := func(dialog [][2]string, success bool) {
		t.Helper()
		leader, tty := openPTYPair(t)
		cmd := command("init")
		cmd.Stdin, cmd.Stderr = tty, tty
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		tty.Close()
		defer leader.Close()
		input := bufio.NewReader(leader)
		for _, step := range dialog {
			var line bytes.Buffer
			for !bytes.Contains(line.Bytes(), []byte(step[0])) {
				b, err := input.ReadByte()
				if err != nil {
					t.Fatalf("missing owner prompt %q", step[0])
				}
				line.WriteByte(b)
			}
			safe(line.Bytes())
			fmt.Fprintln(leader, step[1])
		}
		tail, _ := io.ReadAll(input)
		safe(tail)
		if err := cmd.Wait(); (err == nil) != success || success && !bytes.Contains(tail, []byte("Ready for 20 minutes")) {
			t.Fatal("unexpected init result", err)
		}
	}
	if data, err := command("init").CombinedOutput(); err == nil || !bytes.Contains(data, []byte(errNoLocalEnv.Error())) {
		t.Fatal("missing destination must fail before prompting")
	}
	target := filepath.Join(root, ".env.local")
	otherTarget := filepath.Join(root, ".env")
	if os.WriteFile(target, nil, 0600) != nil || os.WriteFile(otherTarget, nil, 0600) != nil {
		t.Fatal("target setup")
	}
	prompt := [2]string{"separated by spaces: ", "STRIPE_SECRET_KEY SECOND_TOKEN"}
	file := [2]string{"in this directory: ", "2"}
	password := [2]string{"Master password: ", "fake-master-123"}
	choice := [2]string{"[\"stripe.dev\"]: ", ""}
	second := [2]string{"(never paste a value): ", "stripe.dev"}
	init([][2]string{prompt, file, password, choice, second, {"[y/N] ", "n"}}, false)
	if _, err := os.Stat(filepath.Join(home, "keyfold", "projects")); !os.IsNotExist(err) {
		t.Fatal("cancelled selection persisted")
	}
	init([][2]string{prompt, file, password, choice, second, {"[y/N] ", "y"}}, true)
	defer command("lock").Run()
	if _, err := os.Stat(agent.SocketPath(base)); !os.IsNotExist(err) {
		t.Fatal("global unlock created")
	}
	if info, err := os.Stat(target); err != nil || info.Size() != 0 {
		t.Fatal("init wrote into the selected file")
	}
	data, err := command("agent", "permissions").Output()
	safe(data)
	if err != nil || !bytes.Contains(data, []byte("env.STRIPE_SECRET_KEY")) || bytes.Contains(data, []byte("stripe.dev")) {
		t.Fatal("wrong permissions")
	}
	other := command("agent", "permissions")
	other.Dir = home
	if other.Run() == nil {
		t.Fatal("parent inherited access")
	}
	explicit := command("agent", "permissions")
	explicit.Env = append(explicit.Env, access.SocketEnv+"=/nonexistent/session.sock")
	if explicit.Run() == nil {
		t.Fatal("ignored explicit socket")
	}
	call(`return kf.deliver({name:"env.UNKNOWN"})`, true)
	if !strings.Contains(call(`return kf.deliver({name:"env.STRIPE_SECRET_KEY"})`, false), "added") {
		t.Fatal("MCP did not deliver")
	}
	if err := command("agent", "deliver", "STRIPE_SECRET_KEY").Run(); err == nil {
		t.Fatal("grant reused across clients")
	}
	data, err = command("agent", "deliver", "SECOND_TOKEN").Output()
	safe(data)
	if err != nil || string(data) != "{\"status\":\"added\"}\n" {
		t.Fatal("CLI did not deliver", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "STRIPE_SECRET_KEY="+value+"\nSECOND_TOKEN="+value+"\n" {
		t.Fatal("wrong destination or value")
	}
	call("return kf.permissions()", true)
	again := [][2]string{{"separated by spaces: ", "SECOND_TOKEN"}, password, {"[y/N] ", "y"}}
	init(again, true)
	if err := command("agent", "revoke").Run(); err != nil {
		t.Fatal("folder revocation failed", err)
	}
	call("return kf.permissions()", true)
	init(again, true)
	if err := command("lock").Run(); err != nil {
		t.Fatal("lock failed", err)
	}
	call(`return kf.deliver({name:"env.SECOND_TOKEN"})`, true)
	init(again, true)
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := command("agent", "deliver", "SECOND_TOKEN").Run(); err == nil {
		t.Fatal("removed destination accepted")
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("CLI recreated the selected file")
	}
	if info, err := os.Stat(otherTarget); err != nil || info.Size() != 0 {
		t.Fatal("delivery fell back to another file")
	}
	if err := command("project", "unlink", "SECOND_TOKEN").Run(); err != nil {
		t.Fatal("cannot unlink a removed destination")
	}
}
