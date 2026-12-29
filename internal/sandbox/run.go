// Package sandbox starts a Linux agent with only the session socket.
package sandbox

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/term"
	"keyfold/internal/access"
)

const sessionPath = "/run/session.sock"

// Run requires a trusted owner-supplied session socket and command. A standalone
// executable may be specified by absolute path. Its directory is never mounted.
func Run(ctx context.Context, socket string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	if runtime.GOOS != "linux" {
		return 1, errors.New("automatic isolation requires Linux and Bubblewrap")
	}
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return 1, errors.New("missing agent executable")
	}
	info, err := os.Lstat(socket)
	if err != nil || !filepath.IsAbs(socket) || info.Mode()&os.ModeSocket == 0 {
		return 1, errors.New("expected an absolute session socket path")
	}
	kf, err := os.Executable()
	if err != nil {
		return 1, errors.New("cannot locate kf")
	}
	options := []string{
		"--unshare-all", "--unshare-user", "--disable-userns", "--assert-userns-disabled",
		"--cap-drop", "ALL", "--new-session", "--die-with-parent", "--clearenv",
		"--setenv", "PATH", "/opt:/usr/bin:/bin", "--setenv", access.SocketEnv, sessionPath,
		"--ro-bind", "/usr/bin", "/usr/bin", "--ro-bind", "/bin", "/bin",
		"--ro-bind", "/usr/lib", "/usr/lib", "--ro-bind", "/lib", "/lib",
		"--ro-bind-try", "/usr/lib64", "/usr/lib64", "--ro-bind-try", "/lib64", "/lib64",
		"--ro-bind", kf, "/opt/kf", "--ro-bind", socket, sessionPath,
		"--dev", "/dev", "--tmpfs", "/tmp", "--tmpfs", "/work", "--chdir", "/work",
	}
	name := args[0]
	switch {
	case filepath.Dir(name) == "/bin" || filepath.Dir(name) == "/usr/bin":
	// System commands, including symlinks, resolve inside the sandbox.
	case filepath.IsAbs(name):
		file, err := os.Lstat(name)
		if err != nil || !file.Mode().IsRegular() || file.Mode().Perm()&0111 == 0 {
			return 1, errors.New("expected an executable regular file")
		}
		options = append(options, "--ro-bind", name, "/opt/agent")
		name = "/opt/agent"
	case strings.Contains(name, "/"):
		return 1, errors.New("use a command name or an absolute executable path")
	}
	options = append(options, "--", name)
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", append(options, args[1:]...)...)
	cmd.Env = []string{}
	// A pipe already isolates the producer. Passing it directly also lets
	// Wait finish on child exit when the producer keeps its end open.
	if stdin != nil && !terminal(stdin) {
		cmd.Stdin = struct{ io.Reader }{stdin}
		if f, ok := stdin.(*os.File); ok {
			if info, err := f.Stat(); err == nil && info.Mode()&os.ModeNamedPipe != 0 {
				cmd.Stdin = f
			}
		}
	}
	cmd.Stdout = output(stdout)
	cmd.Stderr = output(stderr)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return 1, ctx.Err()
		}
		if status, ok := err.(*exec.ExitError); ok && status.ExitCode() > 0 {
			return status.ExitCode(), err
		}
		return 1, errors.New("could not run isolated agent (requires /usr/bin/bwrap and user namespaces)")
	}
	return 0, nil
}

func terminal(stream any) bool {
	f, ok := stream.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func output(w io.Writer) io.Writer {
	if w == nil {
		return nil
	}
	if terminal(w) {
		return terminalWriter{w}
	}
	return struct{ io.Writer }{w}
}

type terminalWriter struct{ dst io.Writer }

func (w terminalWriter) Write(p []byte) (int, error) {
	clean := append([]byte(nil), p...)
	for i, c := range clean {
		if (c < 32 && c != '\n' && c != '\t') || c >= 127 {
			clean[i] = '?'
		}
	}
	return w.dst.Write(clean)
}
