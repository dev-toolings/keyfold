package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// openPTY returns the follower side of a new pseudo terminal.
func openPTY(t *testing.T) *os.File {
	t.Helper()
	_, follower := openPTYPair(t)
	return follower
}

func openPTYPair(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	leader, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pty available: %v", err)
	}
	t.Cleanup(func() { leader.Close() })
	if err := unix.IoctlSetPointerInt(int(leader.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(leader.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	follower, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { follower.Close() })
	return leader, follower
}

type promptProbe func([]byte) (int, error)

func (write promptProbe) Write(data []byte) (int, error) { return write(data) }

// A fast terminal client can send input as soon as the prompt is visible.
// Check the terminal at that exact point without relying on process timing.
func TestPasswordEchoBeforePrompt(t *testing.T) {
	leader, tty := openPTYPair(t)
	state := func() unix.Termios {
		t.Helper()
		flags, err := unix.IoctlGetTermios(int(tty.Fd()), unix.TCGETS)
		if err != nil {
			t.Fatal(err)
		}
		return *flags
	}
	before := state()
	if before.Lflag&unix.ECHO == 0 {
		t.Fatal("expected a terminal with echo initially enabled")
	}
	typed := rand.Text()
	atPrompt := promptProbe(func(data []byte) (int, error) {
		if string(data) == "Master password: " {
			if state().Lflag&unix.ECHO != 0 {
				t.Error("terminal echo still enabled when password prompt becomes visible")
			}
			if _, err := fmt.Fprintln(leader, typed); err != nil {
				t.Fatal(err)
			}
		}
		return len(data), nil
	})
	got, err := readPassword(tty, atPrompt, "Master password: ")
	if err != nil || got != typed || state() != before {
		t.Fatal("input lost or terminal state not restored")
	}
}

func TestPasswordInterrupt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	leader, tty := openPTYPair(t)
	fd := int(tty.Fd())
	before, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	// set reads a terminal value before talking to the vault.
	cmd := exec.CommandContext(ctx, os.Args[0], "-server", "http://127.0.0.1:1", "set", "fixture")
	cmd.Stdin, cmd.Stderr = tty, tty
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(leader, make([]byte, len("Value: "))); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if cmd.Wait() == nil || ctx.Err() != nil {
		t.Fatal("interruption did not cancel the prompt")
	}
	after, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil || *after != *before {
		t.Fatal("interrupted secret prompt left the terminal in a different state")
	}
}
