package sandbox

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"keyfold/internal/access"
)

func TestSessionOnly(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	if err := exec.Command("/usr/bin/bwrap", "--unshare-all", "--unshare-user", "--disable-userns", "--assert-userns-disabled", "--ro-bind", "/usr/bin", "/usr/bin", "--ro-bind", "/lib", "/lib", "--ro-bind-try", "/lib64", "/lib64", "--", "/usr/bin/true").Run(); err != nil {
		t.Skip("Bubblewrap user namespaces unavailable")
	}
	dir := t.TempDir()
	socket := filepath.Join(dir, "client.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	host, err := net.Listen("unix", "@"+dir)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	t.Setenv("OWNER_FIXTURE", "unexpected")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kf", exe} {
		var out bytes.Buffer
		code, err := Run(t.Context(), socket, []string{name, "-test.run=^TestIsolatedHelper$", "--", "isolated", dir}, nil, &out, &out)
		if err != nil || code != 0 || !strings.Contains(out.String(), "connected") {
			t.Fatalf("%s: %d %v %s", name, code, err, out.String())
		}
	}
	var out bytes.Buffer
	code, _ := Run(t.Context(), socket, []string{"/bin/sh", "-c", "read x && test \"$x\" = input && exit 42"}, strings.NewReader("input\n"), &out, &out)
	if code != 42 {
		t.Fatalf("exit %d %s", code, out.String())
	}
	// A headless client's producer can outlive a short command.
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	done := make(chan error, 1)
	go func() {
		_, err := Run(t.Context(), socket, []string{"true"}, reader, nil, nil)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		writer.Close()
		<-done
		t.Fatal("command waits for input after exit")
	}
}

func TestIsolatedHelper(t *testing.T) {
	if len(os.Args) < 2 || os.Args[len(os.Args)-2] != "isolated" {
		t.Skip("child only")
	}
	for _, key := range []string{"HOME", "OWNER_FIXTURE"} {
		if _, ok := os.LookupEnv(key); ok {
			t.Fatalf("%s inherited", key)
		}
	}
	for _, path := range []string{os.Args[len(os.Args)-1], "/home", "/etc/passwd", "/proc/1/root", "/run/admin.sock"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("visible: %s", path)
		}
	}
	cwd, _ := os.Getwd()
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 || cwd != "/work" {
		t.Fatal("unexpected working directory")
	}
	if conn, err := net.Dial("unix", "@"+os.Args[len(os.Args)-1]); err == nil {
		conn.Close()
		t.Fatal("host abstract socket reachable")
	}
	c, err := net.Dial("unix", os.Getenv(access.SocketEnv))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	fmt.Println("connected")
}

func TestRefuseInvalidInput(t *testing.T) {
	for _, args := range [][]string{nil, {"sh", "-c", "echo unsafe"}, {"./program"}, {"--share-net"}} {
		var out bytes.Buffer
		code, err := Run(t.Context(), t.TempDir(), args, nil, &out, &out)
		if code == 0 || err == nil || out.Len() != 0 {
			t.Fatal("invalid input ran a command")
		}
	}
}

func TestTerminalOutput(t *testing.T) {
	var out bytes.Buffer
	_, err := terminalWriter{&out}.Write([]byte("safe\x1b[2J\r\n"))
	if err != nil || out.String() != "safe?[2J?\n" {
		t.Fatal("terminal control sequence passed through")
	}
}
